package main

import (
	"database/sql"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Recheck only affected rows on the next real request after a history clear.
// An idle TCP connection or a delayed UDP flush must never restore erased data.
var clientCleanup atomic.Uint64

// Peers are derived from the socket, never from user-controlled HTTP
// headers or message bodies. UDP observations are not live connections.
type clientVisit struct {
	Kind, Local, Peer, Action string
	Ended, First, Last, Count int64
	TCP                       bool
	id                        string
	revision                  uint64
	dirty                     bool
}
type clientTracker struct {
	mu                    sync.Mutex
	visits                map[string]*clientVisit
	timer                 *time.Timer
	stopped, failed, full bool
}

func (s *localService) httpState(c net.Conn, state http.ConnState) {
	peer := c.RemoteAddr().String()
	switch state {
	case http.StateNew:
		if s.allowed(c.RemoteAddr().(*net.TCPAddr).IP.String()) {
			s.observe(peer, "已连接", 0)
		}
	case http.StateClosed, http.StateHijacked:
		s.tracker.disconnect(peer)
	}
}

// A DHCP client may not have an IP yet. Include both its MAC and the
// assigned address in the searchable identity, even for 0.0.0.0:68.
func (v *clientVisit) searchKey() string {
	key := strings.Join([]string{v.Kind, v.Local, v.Peer}, " ")
	if v.Kind == "DHCP" {
		key += " " + v.Action
	}
	return key
}
func (s *localService) observe(peer, action string, n int64) {
	t := &s.tracker
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopped {
		return
	}
	if t.visits == nil {
		t.visits = make(map[string]*clientVisit)
	}
	now := time.Now().Unix()
	v := t.visits[peer]
	rev := clientCleanup.Load()
	if v != nil && v.revision != rev && db != nil {
		var present int
		if db.QueryRow("SELECT 1 FROM clients WHERE id=?", v.id).Scan(&present) == sql.ErrNoRows {
			v = nil
		} else {
			v.revision = rev
		}
	}
	if v != nil && !v.TCP && now-v.Last >= 60 {
		t.flush(v)
		v = nil
	}
	if v == nil {
		if len(t.visits) >= 2048 && t.visits[peer] == nil {
			t.expire(now)
		}
		if len(t.visits) >= 2048 && t.visits[peer] == nil {
			t.full = true
			return
		}
		v = &clientVisit{id: token(), revision: rev, Kind: s.Kind, Local: net.JoinHostPort(s.Bind, strconv.Itoa(s.Port)), Peer: peer, First: now, TCP: s.Kind == "HTTP" || s.Kind == "FTP"}
		t.visits[peer] = v
	}
	fresh := v.Last == 0
	v.Last = now
	v.Action = action
	v.Count += n
	v.dirty = true
	if fresh {
		if db == nil {
			return
		}
		key := v.searchKey()
		_, err := db.Exec("INSERT INTO clients(id,t,k,kind,local,peer,action,first,n) VALUES(?,?,?,?,?,?,?,?,?)", v.id, v.Last, key, v.Kind, v.Local, v.Peer, v.Action, v.First, v.Count)
		v.dirty = err != nil
		if err != nil {
			t.failed = true
		}
	} else if v.TCP {
		t.flush(v)
	} else if t.timer == nil {
		// Group bursts from chatty UDP senders into one history update per second.
		t.timer = time.AfterFunc(time.Second, func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			if t.stopped {
				return
			}
			for _, v := range t.visits {
				t.flush(v)
			}
			t.timer = nil
		})
	}
}
func (t *clientTracker) flush(v *clientVisit) {
	if !v.dirty || db == nil {
		return
	}
	// Never recreate rows removed by the history cleanup action.
	_, err := db.Exec("UPDATE clients SET t=?,action=?,n=?,ended=?,k=? WHERE id=?", v.Last, v.Action, v.Count, v.Ended, v.searchKey(), v.id)
	if err != nil {
		t.failed = true
		return
	}
	v.dirty = false
}
func (t *clientTracker) finish(v *clientVisit) {
	if v.TCP {
		v.Ended = time.Now().Unix()
		v.dirty = true
	}
	t.flush(v)
}
func (t *clientTracker) disconnect(peer string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if v := t.visits[peer]; v != nil {
		t.finish(v)
		delete(t.visits, peer)
	}
}
func (t *clientTracker) expire(now int64) {
	for k, v := range t.visits {
		if !v.TCP && now-v.Last >= 60 {
			t.flush(v)
			delete(t.visits, k)
		}
	}
}
func (t *clientTracker) snapshot() ([]clientVisit, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.expire(time.Now().Unix())
	out := make([]clientVisit, 0, len(t.visits))
	for _, v := range t.visits {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Last == out[j].Last {
			return out[i].Peer < out[j].Peer
		}
		return out[i].Last > out[j].Last
	})
	return out, t.failed || t.full
}
func (t *clientTracker) shutdown() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopped = true
	if t.timer != nil {
		t.timer.Stop()
	}
	for _, v := range t.visits {
		t.finish(v)
	}
	clear(t.visits)
}

func clientHistory(w http.ResponseWriter, from, until int64, search string, offset int) {
	rows, err := db.Query("SELECT kind,local,peer,action,first,t,n,ended FROM clients WHERE t>=? AND t<? AND instr(lower(k),lower(?))>0 ORDER BY t DESC,rowid DESC LIMIT 101 OFFSET ?", from, until, search, offset)
	check(err)
	defer rows.Close()
	out := []clientVisit{}
	for rows.Next() {
		var v clientVisit
		check(rows.Scan(&v.Kind, &v.Local, &v.Peer, &v.Action, &v.First, &v.Last, &v.Count, &v.Ended))
		v.TCP = v.Kind == "HTTP" || v.Kind == "FTP"
		out = append(out, v)
	}
	check(rows.Err())
	jsonOut(w, out)
}
