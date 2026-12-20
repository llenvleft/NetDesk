package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShareBoundaries(t *testing.T) {
	dir := t.TempDir()
	check(os.Mkdir(filepath.Join(dir, "sub"), 0700))
	check(os.WriteFile(filepath.Join(dir, "sub", "a b#.txt"), []byte("test"), 0600))
	check(os.WriteFile(filepath.Join(dir, ".env"), []byte("private"), 0600))
	if e := os.Symlink(filepath.Join(dir, ".env"), filepath.Join(dir, "link")); e != nil {
		t.Log("symlink unavailable", e)
	}
	h := &serviceHub{}
	s := &localService{serviceConfig: serviceConfig{File: dir, Kind: "HTTP", ShareMode: "directory"}, hub: h}
	s.openShare()
	defer s.shutdown()
	var err error
	s.clients, s.Peer, err = parseClients("10.0.0.1，10.0.0.2\n10.0.0.1")
	check(err)
	if !s.allowed("10.0.0.2") || s.allowed("10.0.0.3") || len(s.clients) != 2 {
		t.Fatal("client filter")
	}
	for _, input := range []string{"", "*,10.0.0.1", "127.0.0.1;bad", "0.0.0.0", "224.0.0.1"} {
		if _, _, e := parseClients(input); e == nil {
			t.Fatal(input)
		}
	}
	get := func(url, peer string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", url, nil)
		r.RemoteAddr = peer + ":3222"
		w := httptest.NewRecorder()
		s.download(w, r)
		return w
	}
	for _, url := range []string{"/.env", "/link", "/sub/../.env", "/..%2Foutside", "/sub%5Cfile", "/sub/a%20b%23.txt:stream"} {
		if get(url, "10.0.0.1").Code != 404 {
			t.Error(url)
		}
	}
	if get("/", "10.0.0.3").Code != 404 {
		t.Error("unlisted IP")
	}
	if listing := get("/", "10.0.0.1").Body.String(); !strings.Contains(listing, "sub/") || strings.Contains(listing, "link") || strings.Contains(listing, ".env") {
		t.Fatal(listing)
	}
	if w := get("/sub/a%20b%23.txt", "10.0.0.2"); w.Code != 200 || w.Body.String() != "test" {
		t.Fatal(w.Code)
	}
	s.Peer = "*"
	if get("/sub/", "10.0.0.3").Code != 200 {
		t.Error("all IPs")
	}
	if rel, ok := sharePath("sub", "..", true); !ok || rel != "" {
		t.Error("ascend")
	}
	if _, ok := sharePath("", "../foo", true); ok {
		t.Error("root escape")
	}
}

func TestAutoFirewallLifecycle(t *testing.T) {
	testDB(t)
	var seen []serviceRule
	fail := false
	h := &serviceHub{manage: func(ctx context.Context, r serviceRule, add bool) (bool, error) {
		seen = append(seen, r)
		if fail {
			return false, errors.New("denied")
		}
		return add, nil
	}}
	h.recoverRules()
	s := &localService{serviceConfig: serviceConfig{Kind: "FTP", Bind: "192.168.1.1", Peer: "192.168.1.2, 192.168.1.3"}, ports: []int{2121, 50101}, hub: h}
	s.enableSharing()
	if len(seen) != 1 || s.ruleID == "" {
		t.Fatal("missing rule")
	}
	r := seen[0]
	win, pf := r.windowsScript(true, "test.exe"), r.pfScript(true)
	for _, part := range []string{"192.168.1.1", "192.168.1.2", "192.168.1.3", "2121", "50101", r.ID} {
		if !strings.Contains(win, part) || !strings.Contains(pf, part) {
			t.Fatal(part)
		}
	}
	if !strings.Contains(win, "-Program $exe") || !strings.Contains(pf, "proto tcp") {
		t.Fatal("wrong scope")
	}
	fail = true
	s.shutdown()
	if !h.pending[r.ID] {
		t.Fatal("pending deletion lost")
	}
	h.recoverRules()
	if !h.pending[r.ID] {
		t.Fatal("pending deletion not persisted")
	}
	fail = false
	h.withdraw(r.ID)
	h.recoverRules()
	if len(h.pending) != 0 || len(seen) != 3 || seen[1].ID != r.ID || seen[2].ID != r.ID {
		t.Fatal("cleanup")
	}
	r.Clients = "*"
	r.Protocol = "UDP"
	r.Ports = []int{1069}
	if !strings.Contains(r.windowsScript(true, "app"), "-RemoteAddress Any -Protocol UDP") || !strings.Contains(r.pfScript(true), "proto udp from any") {
		t.Fatal("all clients")
	}
	r.Clients = "bad"
	if r.validate(true) == nil {
		t.Fatal("invalid clients")
	}
	r.ID = "bad"
	if r.validate(false) == nil {
		t.Fatal("invalid id")
	}
	s.Bind = "127.0.0.1"
	s.enableSharing()
	if len(seen) != 3 {
		t.Fatal("loopback must not trigger elevation")
	}
}

func TestClearHistory(t *testing.T) {
	testDB(t)
	mux := serve("127.0.0.1", "session")
	saveJSON("devices", []Device{{IP: "127.0.0.1"}})
	check(record([]point{{1000, "target-a", "ok", 1, true, true}, {2000, "target-a", "bad", 0, false, true}, {1000, "target-b", "ok", 1, true, false}}))
	_, e := db.Exec("INSERT INTO speed VALUES(1,'test','ok',1)")
	check(e)
	run := func(q M, want int) {
		b, _ := json.Marshal(q)
		req := httptest.NewRequest("POST", "/clear-history", bytes.NewReader(b))
		req.Host = "127.0.0.1"
		req.Header.Set("X-NetDesk", "session")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	count := func(table string) int {
		var n int
		check(db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n))
		return n
	}
	run(M{"Scope": "history"}, 400)
	run(M{"Scope": "category", "Tab": "kv", "Confirm": true}, 400)
	run(M{"Scope": "filtered", "Tab": "detail", "Confirm": true}, 400)
	run(M{"Scope": "filtered", "Tab": "detail", "Search": "target-a", "From": 999, "Until": 2000, "Confirm": true}, 200)
	if count("detail") != 2 || count("event") != 2 {
		t.Fatal("filter mismatch")
	}
	run(M{"Scope": "category", "Tab": "event", "Confirm": true}, 200)
	if count("event") != 0 || count("detail") != 2 || count("speed") != 1 {
		t.Fatal("wrong scope")
	}
	run(M{"Scope": "history", "Confirm": true}, 200)
	for _, tab := range []string{"speed", "detail", "event", "daily", "hourly"} {
		if count(tab) != 0 {
			t.Fatal(tab)
		}
	}
	if count("kv") != 1 {
		t.Fatal("lost inventory")
	}
}

func TestSyslogClientScope(t *testing.T) {
	for _, tc := range []struct {
		input, normalized string
		want              [3]bool
	}{
		{"192.0.2.1", "192.0.2.1", [3]bool{true, false, false}},
		{"192.0.2.1，198.51.100.2\n192.0.2.1", "192.0.2.1, 198.51.100.2", [3]bool{true, true, false}},
		{"*", "*", [3]bool{true, true, true}},
	} {
		clients, peer, err := parseClients(tc.input)
		if err != nil || peer != tc.normalized {
			t.Fatalf("parse %q: %q, %v", tc.input, peer, err)
		}
		s := &localService{serviceConfig: serviceConfig{Kind: "Syslog", Peer: peer}, clients: clients}
		for i, ip := range []string{"192.0.2.1", "198.51.100.2", "203.0.113.3"} {
			if s.allowed(ip) != tc.want[i] {
				t.Errorf("scope %q, sender %s: want %v", tc.input, ip, tc.want[i])
			}
		}
	}
	for _, invalid := range []string{"", "*,192.0.2.1", "192.0.2.1 bad", "::1", strings.Repeat("192.0.2.1 ", 257)} {
		if _, _, err := parseClients(invalid); err == nil {
			t.Errorf("unexpectedly accepted %q", invalid)
		}
	}
	if fileService("Syslog") || fileService("RADIUS") || fileService("DHCP") {
		t.Fatal("UDP client controls must remain independent of file sharing")
	}
}
