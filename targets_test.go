package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestNameInput(t *testing.T) {
	for _, bad := range []string{"", "bad", "10.999.2.1", "0.0.0.0", "255.255.255.255", "224.0.0.1", "127.0.0.1/24", "192.168.20.10.", "a..test", "abc-.com", "-a.com", "name:443", "ftp://a.com", "a.com/", "a.com?q=1", "a b.com", "a_1.net", "::1", strings.Repeat("x", 64) + ".com"} {
		if n := monitorHost(bad); n != "" {
			t.Errorf("accepted %q as %q", bad, n)
		}
	}
	for host, want := range map[string]string{" WWW.Example.COM. ": "www.example.com", "localhost": "localhost", "例子.测试": "例子.测试", "xn--fsqu00a.xn--0zwm56d": "例子.测试", "10.0.0.1": "10.0.0.1"} {
		if n := monitorHost(host); n != want {
			t.Errorf("host %q => %q", host, n)
		}
	}
	p := parseFile([]byte("example.com 443 TCP\nExample.Com. 443 TCP\n192.0.2.8\n本机 localhost 53 UDP 分组\n门户 例子.测试\ninternal.test 192.0.2.9\nbad"), false)
	if len(p.Rows) != 5 || p.Duplicates != 1 || p.Errors != 1 || p.Rows[4].Name != "internal.test" {
		t.Fatal(p)
	}
	for _, h := range []string{"域名", "IP / 域名", "host", "IP 地址"} {
		var buf bytes.Buffer
		excel(&buf, [][]string{{"设备名称", h, "端口", "协议", "分组"}, {"本机", "LOCALHOST", "8080", "TCP", "测试"}, {"外部", "example.org", "", "", "测试"}})
		q := parseFile(buf.Bytes(), true)
		if q.Errors != 0 || len(q.Rows) != 2 || q.Rows[0].IP != "localhost" || q.Rows[1].IP != "example.org" {
			t.Fatal(h, q)
		}
	}
	ip, status := resolveTarget(context.Background(), "localhost", time.Second)
	if status != "" || ip != "127.0.0.1" {
		t.Fatal(ip, status)
	}
}
func TestLiveMeter(t *testing.T) {
	var v liveReading
	if !applyLiveSample(&v, []byte("[1,123.4,0,8.5,1.2,0.78,0]")) || v.Stage != "下载测速" || v.Progress != .78 || v.Down != 123.4 {
		t.Fatal(v)
	}
	if applyLiveSample(&v, []byte("[8,3,7]")) || applyLiveSample(&v, []byte("[3,5,-4,1,0,0,0]")) {
		t.Fatal(v)
	}
	data := bytes.Repeat([]byte{0xb}, sampleBytes)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hello":
			fmt.Fprint(w, "hello")
		case "/download":
			n, _ := strconv.Atoi(r.URL.Query().Get("size"))
			w.Write(data[:n])
		case "/upload":
			if size, err := io.Copy(io.Discard, r.Body); err != nil || size != r.ContentLength || size < 65536 || size > sampleBytes {
				w.WriteHeader(400)
				return
			}
			fmt.Fprint(w, "ok")
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	stages := map[string]bool{}
	v = liveReading{}
	e := liveNode(context.Background(), srv.Client(), speedNode{Name: "test", Base: srv.URL, Kind: "speedtest"}, &v, func() { stages[v.Stage] = true })
	if e != nil || v.Down <= 0 || v.Up <= 0 || !stages["下载测速"] || !stages["上传测速"] || v.RTT <= 0 {
		t.Fatal(e, v, stages)
	}
}
func TestStopMeter(t *testing.T) {
	running := make(chan struct{})
	h := exclusiveSpeed(func(w http.ResponseWriter, r *http.Request) {
		close(running)
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second * 3):
			t.Error("not stopped")
		}
	})
	r := httptest.NewRequest("POST", "/live-speed", nil)
	r.Header.Set("X-Speed-Run", "job")
	go h(httptest.NewRecorder(), r)
	<-running
	stopSpeed(httptest.NewRecorder(), httptest.NewRequest("POST", "/stop-speed", strings.NewReader(`{"ID":"job"}`)))
	speedRun.Lock()
	defer speedRun.Unlock()
	if speedRun.cancel != nil {
		t.Fatal("still locked")
	}
}
