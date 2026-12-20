package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestInventory(t *testing.T) {
	p := parseFile([]byte("设备名称\tIP 地址\t端口\t协议\t分组\r\n网关\t192.0.2.1\t\t\t上海\n127.0.0.1 80 TCP\n127.0.0.1 80 TCP\n127.0.0.1 80 UDP\n127.0.0.1 99999\nbad"), false)
	if len(p.Rows) != 3 || p.Errors != 2 || p.Duplicates != 1 || p.Rows[0].Group != "上海" || p.Rows[2].Proto != "UDP" {
		t.Fatalf("%+v", p)
	}
}
func TestLargeWorkbook(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	for _, n := range []int{10001, 50000} {
		start := time.Now()
		var txt, buf bytes.Buffer
		rows := [][]string{{"设备名称", "IP 地址", "端口", "协议", "分组"}}
		for i := 1; i <= n; i++ {
			s := fmt.Sprint("机房", i)
			rows = append(rows, []string{s, "192.0.2.1", "443", "TCP", "演示"})
			fmt.Fprintf(&txt, "%s 192.0.2.1 443 TCP 演示\n", s)
		}
		if len(parseFile(txt.Bytes(), false).Rows) != n {
			t.Fatal("TXT truncated")
		}
		excel(&buf, rows)
		p := parseFile(buf.Bytes(), true)
		if len(p.Rows) != n || p.Rows[10000].Name != "机房10001" || p.Rows[n-1].Name != rows[n][0] {
			t.Fatal("xlsx mismatch", len(p.Rows))
		}
		t.Logf("TXT parse + XLSX export and reimport %d rows in %s", n, time.Since(start))
	}
}
func TestTrace(t *testing.T) {
	a := parseTrace(" 1 127.0.0.1  1.3 ms\n 2 * * *\n 3   <1 ms  1 ms  2 ms  192.0.2.2")
	if len(a) != 3 || a[0]["Sum"] != 1.3 || a[1]["Miss"] != 3 || a[2]["OK"] != 3 {
		t.Fatal(a)
	}
}
func TestLoopback(t *testing.T) {
	c, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	u, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer u.Close()
	go func() {
		var b [32]byte
		n, addr, err := u.ReadFrom(b[:])
		if err == nil {
			u.WriteTo(b[:n], addr)
		}
	}()
	for _, tc := range []Target{{"127.0.0.1", "TCP", c.Addr().(*net.TCPAddr).Port}, {"127.0.0.1", "UDP", u.LocalAddr().(*net.UDPAddr).Port}, {"127.0.0.1", "ICMP", 0}} {
		status, ok := probe(context.Background(), tc, time.Second)
		if !ok {
			t.Fatal(tc.Proto, status)
		}
	}
	if s, ok := probe(context.Background(), Target{"127.0.0.1", "UDP", u.LocalAddr().(*net.UDPAddr).Port}, 100*time.Millisecond); ok || s != "无响应" {
		t.Fatal(s)
	}
}
func testDB(t *testing.T) {
	var e error
	db, e = sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	db.SetMaxOpenConns(1)
	initDB()
	t.Cleanup(func() { db.Close() })
}
func TestRetention(t *testing.T) {
	testDB(t)
	now := time.Now().Unix()
	if e := record([]point{{now, "test", "正常", 2, true, false}, {now, "test", "超时", 0, false, true}, {now - 8*86400, "test", "超时", 0, false, true}, {now - 400*86400, "test", "超时", 0, false, true}}); e != nil {
		t.Fatal(e)
	}
	prune()
	for table, want := range map[string]int{"detail": 2, "event": 2, "hourly": 2, "daily": 2} {
		var n int
		if e := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); e != nil || n != want {
			t.Fatal(table, n, e)
		}
	}
	var n, ok int
	var total float64
	if e := db.QueryRow("SELECT n,ok,total FROM daily ORDER BY t DESC LIMIT 1").Scan(&n, &ok, &total); e != nil || n != 2 || ok != 1 || total != 2 {
		t.Fatal(n, ok, total, e)
	}
}
func TestService(t *testing.T) {
	testDB(t)
	mux := serve("127.0.0.1:80", "token")
	call := func(path string, v any, key string) *httptest.ResponseRecorder {
		t.Helper()
		b, _ := json.Marshal(v)
		r := httptest.NewRequest("POST", path, bytes.NewReader(b))
		r.Host = "127.0.0.1:80"
		r.Header.Set("X-NetDesk", key)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if key == "token" && w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w
	}
	if call("/info", nil, "").Code != 403 {
		t.Fatal("missing token")
	}
	call("/inventory?op=save", []Device{{IP: "127.0.0.1"}, {IP: "127.0.0.1", Port: 53}}, "token")
	call("/monitor", requestJob{Op: "start", Kind: "ping", Interval: 2, Timeout: 1000, IDs: []int{0, 1}, Loop: true}, "token")
	time.Sleep(450 * time.Millisecond)
	call("/monitor", requestJob{Op: "pause", Kind: "ping"}, "token")
	j := jobs["ping"]
	j.Lock()
	ok := j.Paused && j.Total == 1 && j.Done == 1
	j.Unlock()
	stopAll()
	if !ok {
		t.Fatal("pause or dedup")
	}
	if body := call("/history", M{"Tab": "detail"}, "token").Body.String(); !bytes.Contains([]byte(body), []byte("正常")) {
		t.Fatal(body)
	}
	// A disabled interval must not prevent a single test from starting.
	call("/monitor", requestJob{Op: "start", Kind: "ping", Interval: -1, Timeout: 1000, IDs: []int{0}}, "token")
	stopAll()
	start := call("/lan", M{"Op": "start", "IP": "127.0.0.1"}, "token")
	defer call("/lan", M{"Op": "stop"}, "token")
	var d M
	json.Unmarshal(start.Body.Bytes(), &d)
	response := call("/live-speed", M{"ID": "lan", "IP": "127.0.0.1", "Size": 4, "Key": d["Key"]}, "token")
	var speed M
	lines := bytes.Split(bytes.TrimSpace(response.Body.Bytes()), []byte("\n"))
	check(json.Unmarshal(lines[len(lines)-1], &speed))
	if speed["Down"].(float64) <= 0 || speed["Up"].(float64) <= 0 {
		t.Fatal(speed)
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer web.Close()
	if !bytes.Contains(call("/tool", ToolQuery{ID: "http", Target: web.URL}, "token").Body.Bytes(), []byte("204")) {
		t.Fatal("status")
	}
}

func TestDataDirLock(t *testing.T) {
	dir := t.TempDir()
	first, err := lockDataDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := lockDataDir(dir); err != errDataDirBusy {
		if second != nil {
			second.Close()
		}
		t.Errorf("second lock returned %v, want contention", err)
	}
	other, err := lockDataDir(t.TempDir())
	if err != nil {
		t.Error(err)
	} else {
		defer other.Close()
	}
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := lockDataDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Close()
}

func TestSingleMonitor(t *testing.T) {
	testDB(t)
	defer stopAll()
	mux := serve("127.0.0.1:80", "key")
	call := func(q requestJob, code int) {
		t.Helper()
		data, _ := json.Marshal(q)
		req := httptest.NewRequest("POST", "http://127.0.0.1:80/monitor", bytes.NewReader(data))
		req.Header.Set("X-NetDesk", "key")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("response: %d %s", w.Code, w.Body.String())
		}
	}
	for _, q := range []requestJob{
		{Kind: "pingOne", IP: "127.0.0.1", Port: 80},
		{Kind: "pingOne", IP: "127.0.0.1", IDs: []int{0}},
		{Kind: "pingOne", IP: "127.0.0.1/24"},
		{Kind: "pingOne", IP: "224.0.0.1"},
		{Kind: "portOne", IP: "127.0.0.1", Port: 0, Default: "TCP"},
		{Kind: "portOne", IP: "127.0.0.1", Port: 65536, Default: "UDP"},
		{Kind: "portOne", IP: "127.0.0.1", Port: 53, Default: "other"},
	} {
		q.Op = "start"
		q.Timeout = 1000
		call(q, 400)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	call(requestJob{Op: "start", Kind: "pingOne", IP: "127.0.0.1", Timeout: 1000}, 200)
	call(requestJob{Op: "start", Kind: "portOne", IP: "127.0.0.1", Timeout: 1000, Port: l.Addr().(*net.TCPAddr).Port, Default: "TCP"}, 200)
	for _, k := range []string{"pingOne", "portOne"} {
		j := jobs[k]
		select {
		case <-j.end:
		case <-time.After(4 * time.Second):
			t.Fatal("single monitor timed out")
		}
		j.Lock()
		ok := !j.Running && j.Done == 1 && j.Total == 1 && len(j.recent) == 1 && j.recent[0].OK == 1
		j.Unlock()
		if !ok || jobSettings(k)["ip"] != "127.0.0.1" {
			t.Fatal(k)
		}
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM detail").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM kv WHERE k='devices'").Scan(&n); err != nil || n != 0 {
		t.Fatal("inventory changed", n, err)
	}
}

func TestUSTCResults(t *testing.T) {
	testDB(t)
	for _, b := range []string{"", "[]", "[1,2,3]", "[12,null,5,1]", "[0,1,2,3]", "[1,2,-1,0]", "[1,2,3,4,5]", "[1,2,3,1e999]"} {
		if _, err := parseUSTC([]byte(b)); err == nil {
			t.Fatal(b)
		}
	}
	m, err := parseUSTC([]byte("[12.34,9.01,13.5,0]"))
	if err != nil || m != (measurements{12.34, 9.01, 13.5, 0}) {
		t.Fatal(m, err)
	}
	check(recordSpeed(context.Background(), "公网 · 中国科学技术大学", m))
	var node string
	var delay float64
	if err := db.QueryRow("SELECT k,ms FROM speed").Scan(&node, &delay); err != nil || node != "公网 · 中国科学技术大学" || delay != 13.5 {
		t.Fatal(node, delay, err)
	}
}
