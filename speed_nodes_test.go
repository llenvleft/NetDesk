package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSmartRankingAndSources(t *testing.T) {
	ids := map[string]bool{}
	for _, n := range builtins() {
		if n.ID == "" || ids[n.ID] || n.Custom || !strings.HasPrefix(n.Base, "https://") {
			t.Fatal(n)
		}
		ids[n.ID] = true
	}
	if len(ids) != 58 {
		t.Fatal(ids)
	}
	r := rankNodes([]probeResult{
		{speedNode{ID: "down"}, 0},
		{speedNode{ID: "other", Operator: "移动"}, 16},
		{speedNode{ID: "same", Operator: "联通"}, 20},
		{speedNode{ID: "local", Operator: "联通", Region: "浙江杭州"}, 22},
		{speedNode{ID: "private", Custom: true}, 1},
		{speedNode{ID: "browser", Kind: "ustc"}, 1},
	}, exitInfo{Operator: "联通", Region: "浙江杭州"})
	if len(r) != 4 || r[0].ID != "local" || r[1].ID != "same" || r[2].ID != "other" || r[3].ID != "browser" {
		t.Fatal(r)
	}
}

func TestCustomValidation(t *testing.T) {
	for _, bad := range []string{"", "https://a.example:0", "https://a.example:65536", "http://example.org", "file:///etc", "https://user:pass@x.org", "https://x.org/?k=2", "https://x.org/#hash", "https://x.org/../admin", "https://x.org/%2f", "http://192.168.1.1:", "ftp://localhost", "https://x.org/a b"} {
		if _, e := validateNode(speedNode{Base: bad, Kind: "libre", Name: "自建"}); e == nil {
			t.Error(bad)
		}
	}
	if _, e := validateNode(speedNode{Base: "https://a.example", Name: "abc", Kind: "ustc"}); e == nil {
		t.Fatal("invalid kind")
	}
	for _, url := range []string{"https://speed.example.org", "http://192.168.0.1:8080/backend", "http://localhost:9876"} {
		n, e := validateNode(speedNode{Base: url + "/", Name: "自建", Kind: "libre"})
		if e != nil || n.Base != url || !n.Custom {
			t.Fatal(n, e)
		}
	}
}

func TestNodeSettingsAndManualRun(t *testing.T) {
	testDB(t)
	var bad atomic.Bool
	var hits atomic.Int64
	data := make([]byte, sampleBytes)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("X-Pair") != "" || r.Header.Get("X-NetDesk") != "" {
			t.Error("private fields forwarded")
		}
		switch r.URL.Path {
		case "/backend/getIP.php":
			fmt.Fprint(w, `{"processedString":"8.8.4.4 (fixture)"}`)
		case "/backend/empty.php":
			if r.Method == "POST" {
				n, e := io.Copy(io.Discard, r.Body)
				if n != sampleBytes || e != nil {
					t.Error(n, e)
				}
			}
			w.WriteHeader(204)
		case "/backend/garbage.php":
			if r.URL.Query().Get("ckSize") != "4" {
				t.Error("wrong size")
			}
			if bad.Load() {
				fmt.Fprint(w, "short")
				return
			}
			w.Write(data)
		default:
			t.Error(r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	handler := serve("localhost", "private")
	post := func(path string, v any, code int) []byte {
		t.Helper()
		body, e := json.Marshal(v)
		check(e)
		r := httptest.NewRequest("POST", path, bytes.NewReader(body))
		r.Host = "localhost"
		r.Header.Set("X-NetDesk", "private")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	n := speedNode{ID: "ustc", Name: "测试", Kind: "libre", Base: server.URL + "/backend"}
	post("/speed-nodes", M{"Op": "save", "Node": n}, 200)
	id := readNodes().Selected
	if !strings.HasPrefix(id, "local-") || hits.Load() != 0 {
		t.Fatal(id, hits.Load())
	}
	post("/speed-nodes", M{"Op": "delete", "ID": "ustc"}, 400)
	post("/speed-nodes", M{"Op": "save", "ID": "ustc", "Node": n}, 400)
	post("/live-speed", M{"ID": "no-such-id"}, 400)
	post("/speed-nodes", M{"Op": "select", "ID": "auto"}, 200)
	if readNodes().Selected != "auto" {
		t.Fatal("selection not saved")
	}
	n.Name = "新名称"
	post("/speed-nodes", M{"Op": "save", "ID": id, "Node": n}, 200)
	if s := readNodes(); s.Selected != id || len(s.Custom) != 1 || s.find(id).Name != n.Name {
		t.Fatal(s)
	}
	var delays map[string]float64
	check(json.Unmarshal(post("/speed-probe", M{"ID": id}, 200), &delays))
	if len(delays) != 1 || delays[id] <= 0 {
		t.Fatal(delays)
	}
	for _, fail := range []bool{false, true} {
		bad.Store(fail)
		lines := bytes.Split(bytes.TrimSpace(post("/live-speed", M{"ID": id}, 200)), []byte("\n"))
		var last liveReading
		for _, b := range lines {
			check(json.Unmarshal(b, &last))
			if last.Stage != "连接节点" && last.NodeIP != "8.8.4.4" {
				t.Fatal("missing node client address")
			}
			if last.Node != "新名称" || "http://"+last.Host != n.Base {
				t.Fatal("wrong node", last)
			}
		}
		if fail && (last.Stage != "未完成" || last.Down != 0 || last.Up != 0) {
			t.Fatal(last)
		}
		if !fail && (last.Stage != "测速完成" || last.Down <= 0 || last.Up <= 0) {
			t.Fatal(last)
		}
	}
	var count int
	check(db.QueryRow("select count(*) from speed").Scan(&count))
	if count != 1 {
		t.Fatal(count)
	}
	post("/speed-nodes", M{"Op": "delete", "ID": id}, 200)
	if s := readNodes(); len(s.Custom) != 0 || s.Selected != "auto" {
		t.Fatal(s)
	}
}

func TestNoRedirectOnSpeedRequest(t *testing.T) {
	var hit atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/secret" {
			hit.Store(true)
		}
		http.Redirect(w, r, "/secret", 302)
	}))
	defer srv.Close()
	c := speedConnection()
	defer c.CloseIdleConnections()
	if _, e := nodeDelay(context.Background(), c, speedNode{Base: srv.URL, Kind: "libre"}); e == nil || hit.Load() {
		t.Fatal(e, hit.Load())
	}
}

func TestProbeCatalogSeparation(t *testing.T) {
	normal, extra := publicGroup(false), publicGroup(true)
	if len(normal) != 37 || len(extra) != 21 {
		t.Fatal("unexpected directory size")
	}
	seen := map[string]bool{}
	for _, n := range builtins() {
		if seen[n.Base] || n.ID == "nju" {
			t.Fatal("duplicate or browser-only node", n.ID)
		}
		seen[n.Base] = true
	}
	if !seen["https://speed.nuaa.edu.cn/backend"] || !seen["https://test.ustc.edu.cn"] {
		t.Fatal("missing university")
	}
	var options []probeResult
	for _, n := range extra {
		options = append(options, probeResult{n, 1})
	}
	if len(rankNodes(options, exitInfo{})) != 0 {
		t.Fatal("manual-only server entered auto selection")
	}
}

func TestProbeRealTransferRequired(t *testing.T) {
	cases := []struct{ mode, kind, status string }{
		{"libre", "libre", "双向通过"},
		{"fixed", "speedtest", "双向通过"},
		{"empty", "speedtest", "下载失败"},
		{"html", "libre", "下载失败"},
		{"badUpload", "libre", "上传失败"},
		{"refused", "speedtest", "上传失败"},
		{"page", "ustc", "官网可达"},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			var uploads atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.mode == "page" {
					if r.Method != "HEAD" || r.URL.Path != "/" {
						t.Error("official page must handle its own transfer")
					}
					return
				}
				switch r.URL.Path {
				case "/hello":
					fmt.Fprint(w, "hello")
				case "/empty.php", "/upload":
					if tc.kind == "libre" {
						w.Header().Set("Content-Type", "text/html; charset=UTF-8")
					} else {
						w.Header().Set("Content-Type", "text/plain")
					}
					if r.Method == "GET" {
						return
					}
					size, err := io.Copy(io.Discard, r.Body)
					if err != nil || size != 8192 {
						t.Error("incorrect upload sample")
					}
					uploads.Add(1)
					if tc.mode == "refused" {
						w.WriteHeader(403)
					}
					if tc.mode == "badUpload" {
						fmt.Fprint(w, "<html>login</html>")
					}
				case "/garbage.php", "/download":
					if tc.mode == "empty" {
						return
					}
					if tc.mode == "html" {
						w.Header().Set("Content-Type", "text/html")
						w.Write(make([]byte, 16<<10))
						return
					}
					w.Header().Set("Content-Type", "application/octet-stream")
					if tc.kind == "libre" {
						if r.URL.Query().Get("ckSize") != "1" {
							t.Error("incorrect size")
						}
						w.(http.Flusher).Flush()
					} else if tc.mode == "fixed" {
						w.Header().Set("Content-Length", "10485760")
					}
					w.Write(make([]byte, 48<<10))
				default:
					t.Error("unexpected path")
				}
			}))
			defer srv.Close()
			ms, status := probeOne(context.Background(), srv.Client(), speedNode{Base: srv.URL, Kind: tc.kind})
			if status != tc.status || (ms > 0) != (tc.status == "双向通过" || tc.status == "官网可达") {
				t.Fatal(status, ms)
			}
			if tc.status == "双向通过" && uploads.Load() != 1 {
				t.Error("skipped upload")
			}
		})
	}
}
