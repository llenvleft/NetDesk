package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"time"
)

type Settings struct {
	Detail, Hour, Event, Day, Speed int
	Auto                            bool
}

func prefs() Settings { p := Settings{7, 90, 365, 365, 365, false}; loadJSON("settings", &p); return p }
func initDB() {
	_, e := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;
 CREATE TABLE IF NOT EXISTS kv(k TEXT PRIMARY KEY,v BLOB);
 CREATE TABLE IF NOT EXISTS detail(t INTEGER,k TEXT,s TEXT,ms REAL);
 CREATE INDEX IF NOT EXISTS dt ON detail(t);
 CREATE TABLE IF NOT EXISTS event(t INTEGER,k TEXT,s TEXT,ms REAL);
 CREATE INDEX IF NOT EXISTS et ON event(t);
 CREATE TABLE IF NOT EXISTS clients(id TEXT PRIMARY KEY,t INTEGER,k TEXT,kind TEXT,local TEXT,peer TEXT,action TEXT,first INTEGER,n INTEGER,ended INTEGER NOT NULL DEFAULT 0);
 CREATE INDEX IF NOT EXISTS client_time ON clients(t);
 CREATE TABLE IF NOT EXISTS speed(t INTEGER,k TEXT,s TEXT,ms REAL);
 CREATE TABLE IF NOT EXISTS hourly(t INTEGER,k TEXT,n INTEGER,ok INTEGER,total REAL,PRIMARY KEY(t,k)) WITHOUT ROWID;
 CREATE TABLE IF NOT EXISTS daily(t INTEGER,k TEXT,n INTEGER,ok INTEGER,total REAL,PRIMARY KEY(t,k)) WITHOUT ROWID;`)
	check(e)
}
func saveJSON(k string, v any) {
	b, e := json.Marshal(v)
	check(e)
	_, e = db.Exec("INSERT OR REPLACE INTO kv VALUES (?,?)", k, b)
	check(e)
}
func loadJSON(k string, v any) {
	var b []byte
	e := db.QueryRow("SELECT v FROM kv WHERE k=?", k).Scan(&b)
	if e == sql.ErrNoRows {
		return
	}
	check(e)
	check(json.Unmarshal(b, v))
}

var clean sync.Mutex

func prune() {
	clean.Lock()
	defer clean.Unlock()
	defer func() { recover() }()
	p := prefs()
	for name, days := range map[string]int{"detail": p.Detail, "hourly": p.Hour, "event": p.Event, "daily": p.Day, "speed": p.Speed, "clients": p.Event} {
		cutoff := time.Now().AddDate(0, 0, -days).Unix()
		for {
			r, e := db.Exec("DELETE FROM "+name+" WHERE t IN (SELECT t FROM "+name+" WHERE t<? ORDER BY t LIMIT 2000)", cutoff)
			if e != nil {
				break
			}
			n, _ := r.RowsAffected()
			if n == 0 {
				break
			}
			time.Sleep(40 * time.Millisecond)
		}
	}
}

type point struct {
	t           int64
	k, s        string
	ms          float64
	ok, changed bool
}

func record(batch []point) error {
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for _, p := range batch {
		for _, table := range []string{"detail", "event"} {
			if table == "event" && !p.changed {
				continue
			}
			if _, e = tx.Exec("INSERT INTO "+table+" VALUES(?,?,?,?)", p.t, p.k, p.s, p.ms); e != nil {
				return e
			}
		}
		t := time.Unix(p.t, 0)
		for _, tab := range []string{"hourly", "daily"} {
			h := t.Hour()
			if tab == "daily" {
				h = 0
			}
			bucket := time.Date(t.Year(), t.Month(), t.Day(), h, 0, 0, 0, t.Location()).Unix()
			ms := p.ms
			if !p.ok {
				ms = 0
			}
			if _, e = tx.Exec("INSERT INTO "+tab+" VALUES(?,?,1,?,?) ON CONFLICT(t,k) DO UPDATE SET n=n+1,ok=ok+excluded.ok,total=total+excluded.total", bucket, p.k, p.ok, ms); e != nil {
				return e
			}
		}
	}
	return tx.Commit()
}
func history(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Tab, Search string
		Offset      int
		From, Until int64
	}
	decode(r, &q)
	if q.Until == 0 {
		q.Until = time.Now().Unix() + 1
	}
	if q.Tab == "clients" {
		clientHistory(w, q.From, q.Until, q.Search, q.Offset)
		return
	}
	cols := "t,k,s,ms,0,0"
	switch q.Tab {
	case "hourly", "daily":
		cols = "t,k,'汇总',coalesce(total/nullif(ok,0),0),n,ok"
	case "detail", "event", "speed":
	default:
		panic("无效记录类别")
	}

	rows, e := db.Query("SELECT "+cols+" FROM "+q.Tab+" WHERE t>=? AND t<? AND instr(k,?)>0 ORDER BY t DESC,k LIMIT 101 OFFSET ?", q.From, q.Until, q.Search, q.Offset)
	check(e)
	defer rows.Close()
	out := []M{}
	for rows.Next() {
		var t, n, ok int64
		var k, s string
		var ms float64
		check(rows.Scan(&t, &k, &s, &ms, &n, &ok))
		out = append(out, M{"T": t, "Key": k, "Status": s, "MS": ms, "N": n, "OK": ok})
	}
	check(rows.Err())
	jsonOut(w, out)
}

// History deletion never includes application preferences, inventory or live job state.
func clearHistory(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Scope, Tab, Search string
		From, Until        int64
		Confirm            bool
	}
	decode(r, &q)
	if !q.Confirm {
		panic("请确认清理范围")
	}
	tables := []string{"event", "detail", "hourly", "daily", "speed", "clients"}
	switch q.Scope {
	case "history":
	case "category", "filtered":
		if !slices.Contains(tables, q.Tab) {
			panic("无效记录类别")
		}
		tables = []string{q.Tab}
	default:
		panic("清理范围无效")
	}
	where := ""
	var params []any
	if q.Scope == "filtered" {
		if q.Search == "" && q.Until == 0 || q.Until != 0 && q.Until <= q.From || q.From != 0 && q.Until == 0 {
			panic("请先设置查询条件")
		}
		where = " WHERE instr(k,?)>0"
		if q.Tab == "clients" {
			where = " WHERE instr(lower(k),lower(?))>0"
		}
		params = append(params, q.Search)
		if q.Until != 0 {
			where += " AND t>=? AND t<?"
			params = append(params, q.From, q.Until)
		}
	}
	clean.Lock()
	defer clean.Unlock()
	tx, err := db.BeginTx(r.Context(), nil)
	check(err)
	defer tx.Rollback()
	var count int64
	for _, table := range tables {
		result, e := tx.ExecContext(r.Context(), "DELETE FROM "+table+where, params...)
		check(e)
		n, e := result.RowsAffected()
		check(e)
		count += n
	}
	check(tx.Commit())
	if slices.Contains(tables, "clients") {
		clientCleanup.Add(1)
	}
	jsonOut(w, M{"Deleted": count})
}
