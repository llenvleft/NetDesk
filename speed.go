package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"
)

var station struct {
	sync.Mutex
	server    *http.Server
	host, key string
	until     time.Time
}

func localIPs() []string {
	a, _ := net.InterfaceAddrs()
	out := []string{}
	for _, ip := range a {
		if n, ok := ip.(*net.IPNet); ok && n.IP.To4() != nil && (n.IP.IsPrivate() || n.IP.IsLoopback()) {
			out = append(out, n.IP.String())
		}
	}
	return out
}
func lan(w http.ResponseWriter, r *http.Request) {
	var q struct{ Op, IP string }
	decode(r, &q)
	station.Lock()
	defer station.Unlock()
	ips := localIPs()
	if q.Op == "stop" && station.server != nil {
		station.server.Close()
		station.server = nil
	}
	if q.Op == "start" && station.server == nil {
		if !slices.Contains(ips, q.IP) {
			panic("请选择本机内网地址")
		}
		l, e := net.Listen("tcp4", q.IP+":49771")
		check(e)
		key := token()[:12]
		slot := make(chan bool, 1)
		buf := make([]byte, 256<<10)
		rand.Read(buf)
		srv := &http.Server{ReadTimeout: 45 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 15 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip, _, _ := net.SplitHostPort(r.RemoteAddr)
			addr := net.ParseIP(ip)
			if (!addr.IsPrivate() && !addr.IsLoopback()) || r.Header.Get("X-Pair") != key {
				http.Error(w, "未配对", 403)
				return
			}
			select {
			case slot <- true:
				defer func() { <-slot }()
			default:
				http.Error(w, "正在测速", 409)
				return
			}
			switch r.URL.Path {
			case "/__down":
				n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
				if n < 0 || n > 64<<20 {
					http.Error(w, "过大", 400)
					return
				}
				w.Header().Set("Content-Length", strconv.Itoa(n))
				for n > 0 {
					k := min(n, len(buf))
					if _, e := w.Write(buf[:k]); e != nil {
						return
					}
					n -= k
				}
			case "/__up":
				if _, e := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, 64<<20)); e != nil {
					http.Error(w, "读取失败", 400)
					return
				}
				fmt.Fprint(w, "ok")
			default:
				http.NotFound(w, r)
			}
		})}
		station.server = srv
		station.host = q.IP
		station.key = key
		station.until = time.Now().Add(15 * time.Minute)
		go srv.Serve(l)
		time.AfterFunc(15*time.Minute, func() {
			station.Lock()
			defer station.Unlock()
			if station.server == srv {
				srv.Close()
				station.server = nil
			}
		})
	}
	d := M{"IPs": ips, "Active": station.server != nil}
	if station.server != nil {
		d["Host"] = station.host
		d["Key"] = station.key
		d["Until"] = station.until.Format("15:04:05")
	}
	jsonOut(w, d)
}

// Use an explicit stop signal as some embedded browsers buffer a streaming
// response even after the page has stopped reading it.
var speedRun struct {
	sync.Mutex
	id     string
	cancel context.CancelFunc
	done   chan struct{}
}

func exclusiveSpeed(run http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		speedRun.Lock()
		if speedRun.cancel != nil {
			speedRun.Unlock()
			panic("测速正在运行")
		}
		ctx, cancel := context.WithCancel(r.Context())
		speedRun.id = r.Header.Get("X-Speed-Run")
		speedRun.cancel = cancel
		speedRun.done = make(chan struct{})
		speedRun.Unlock()
		defer func() {
			cancel()
			speedRun.Lock()
			speedRun.cancel = nil
			close(speedRun.done)
			speedRun.Unlock()
		}()
		run(w, r.WithContext(ctx))
	}
}
func stopSpeed(w http.ResponseWriter, r *http.Request) {
	var q struct{ ID string }
	decode(r, &q)
	speedRun.Lock()
	if q.ID != "" && q.ID == speedRun.id && speedRun.cancel != nil {
		speedRun.cancel()
		done := speedRun.done
		speedRun.Unlock()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	} else {
		speedRun.Unlock()
	}
	jsonOut(w, true)
}
