package diag

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
)

func testAnswer(t *testing.T, b buffer, questions ...string) answer {
	t.Helper()
	f, e := parseFocus(questions)
	if e != nil {
		t.Fatal(e)
	}
	a, e := investigate(context.Background(), b.headers, b.total, f)
	if e != nil {
		t.Fatal(e)
	}
	return a
}

func TestFocus(t *testing.T) {
	f, e := parseFocus([]string{"网闸主备 TCP 代理，172.20.0.1:56443 超时", "源端口 59096 呢？", "为什么会丢包？"})
	if e != nil || !f.ha || !f.proxy || f.topic != "loss" || f.label() != "172.20.0.1 · TCP · 端口 59096" {
		t.Fatal(f, e)
	}
	for _, tc := range []struct{ q, label string }{
		{"看 192.0.2.1 到 192.0.2.2 的 443 端口", "192.0.2.1 · 192.0.2.2 · 端口 443"},
		{"分析 [2001:db8::a]:443", "2001:db8::a · 端口 443"},
		{"#263 为什么超时？", "#263 所在双向流"},
		{"第 5 个包", "#5 所在双向流"},
		{"TCP/443 怎么了", "TCP · 端口 443"},
		{"DNS 解析很慢", "DNS"},
	} {
		f, e := parseFocus([]string{tc.q})
		if e != nil || f.label() != tc.label {
			t.Error(tc, f.label(), e)
		}
	}
	for _, q := range []string{"端口 65536", "IP 10.0.300.2", "端口 0", "#0"} {
		if _, e := parseFocus([]string{q}); e == nil {
			t.Fatal(q)
		}
	}
}
func TestQuestionScope(t *testing.T) {
	b, e := readPCAP(bytes.NewReader(sample(t)))
	if e != nil {
		t.Fatal(e)
	}
	a := testAnswer(t, b, "判断 TCP 443 端口为什么有重传？")
	raw, _ := json.Marshal(a)
	if a.Matched != 6 || !bytes.Contains(raw, []byte("数据段重复 1 次")) || bytes.Contains(raw, []byte("test-secret-string")) || bytes.Contains(raw, []byte("NXDOMAIN")) {
		t.Fatal(a)
	}
	a = testAnswer(t, b, "TCP 443", "DNS 呢？")
	if a.Matched != 1 || !strings.Contains(a.Findings[0].Fact, "NXDOMAIN") {
		t.Fatal(a)
	}
	a = testAnswer(t, b, "IP 198.51.100.9", "全局 #1", "这条连接是否有 RST？")
	if a.Matched != 6 || !strings.Contains(a.Summary, "未见 TCP 复位") {
		t.Fatal(a)
	}
	a = testAnswer(t, b, "IP 198.51.100.9")
	if a.Matched != 0 || len(a.Findings) != 0 {
		t.Fatal(a)
	}
	// Retain the opening handshake even after the raw ring has rolled over.
	for i := 0; i < maxRows; i++ {
		b.add(frame{data: []byte{0}})
	}
	a = testAnswer(t, b, "#2 这条连接")
	if a.Matched != 6 || !strings.Contains(a.Findings[0].Fact, "完整握手 1 次") {
		t.Fatal(a)
	}
}
func TestTCPStages(t *testing.T) {
	b := buffer{link: 1}
	add := func(flags byte, seq, ackNo uint32, reverse bool) {
		raw := tcpPacket(flags, seq, ackNo, reverse, "")
		be.PutUint16(raw[48:], 3000)
		b.add(frame{raw, gopacket.CaptureInfo{Timestamp: time.UnixMicro(int64(b.total+1) * 222), Length: len(raw)}})
	}
	add(syn, 10, 0, false)
	add(syn, 10, 0, false)
	add(syn|ack, 30, 99, true)
	a := testAnswer(t, b, "双机主备网闸代理为什么有丢包")
	if a.Missing != 1 || a.Incomplete[0].Count != 2 || !strings.Contains(a.Findings[0].Next, "主备") {
		t.Fatal(a)
	}
	add(syn|ack, 30, 11, true)
	if a := testAnswer(t, b, "握手"); a.Incomplete[0].Reason != "缺少第三次 ACK" {
		t.Fatal(a)
	}
	add(ack, 11, 31, false)
	if a := testAnswer(t, b, "握手"); a.Missing != 0 || !strings.Contains(a.Findings[len(a.Findings)-1].Fact, "0.888 ms") {
		t.Fatal(a)
	}
	add(syn, 40, 0, false)
	add(rst|ack, 0, 41, true)
	if a := testAnswer(t, b, "复位"); a.Missing != 1 || a.Incomplete[0].Reason != "收到复位" || a.Findings[0].Evidence[0].ID != 7 {
		t.Fatal(a)
	}
}
func TestICMPEcho(t *testing.T) {
	b := buffer{link: 1}
	for i, typ := range []byte{8, 0, 8, 3} {
		raw := tcpPacket(0, 0, 0, i == 1, "")
		raw[23] = 1
		raw[34] = typ
		raw[35] = 0
		b.add(frame{raw, gopacket.CaptureInfo{Timestamp: time.UnixMilli(int64(i) * 7), Length: len(raw)}})
	}
	a := testAnswer(t, b, "ping 丢包")
	for _, want := range []string{"请求 2 个", "1 个回复", "1 个目标不可达", "7.000 ms"} {
		if !strings.Contains(a.Findings[0].Fact, want) {
			t.Error(want, a)
		}
	}
}

type modelStub func(*http.Request) (*http.Response, error)

func (m modelStub) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }
func TestLocalModelBoundary(t *testing.T) {
	var sent int
	old := ollama
	defer func() { ollama = old }()
	ollama = &http.Client{Transport: modelStub(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "127.0.0.1:11434" {
			t.Fatal("non-loopback destination")
		}
		var data string
		switch r.URL.Path {
		case "/api/tags":
			data = `{"models":[{"name":"fixture","size":2000000},{"name":"cloud:latest","size":2000000},{"name":"remote","remote_host":"example.com","size":2000000}]}`
		case "/api/show":
			data = `{"model_info":{"general.architecture":"fixture"}}`
		case "/api/chat":
			body, e := io.ReadAll(r.Body)
			if e != nil || bytes.Contains(body, []byte("test-secret-string")) || !bytes.Contains(body, []byte("为什么会丢包")) || !bytes.Contains(body, []byte("重复 SYN")) {
				t.Fatal("unexpected model context")
			}
			sent++
			data = `{"message":{"content":"模拟解读 #1"},"done":true}`
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	c := capture{}
	if e := c.replace(bytes.NewReader(sample(t))); e != nil {
		t.Fatal(e)
	}
	req := func(name string) *http.Request {
		return httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"Revision":1,"Turns":["为什么会丢包"],"Model":"%s"}`, name)))
	}
	if _, e := c.ask(req("fixture")); e != nil || sent != 0 {
		t.Fatal(e)
	}
	if _, e := c.explain(req("remote")); e == nil {
		t.Fatal("accepted cloud")
	}
	if _, e := c.explain(req("fixture")); e != nil || sent != 1 {
		t.Fatal(e, sent)
	}
	if e := c.replace(bytes.NewReader(sample(t))); e != nil {
		t.Fatal(e)
	}
	if _, e := c.explain(req("fixture")); e == nil || sent != 1 {
		t.Fatal("stale data")
	}
	c.revision = 1
	c.cancel = func() {}
	if _, e := c.ask(req("fixture")); e == nil {
		t.Fatal("analysis while recording")
	}
}
func TestClockScope(t *testing.T) {
	at := func(hh, mm, ss int) packet {
		return packet{Time: time.Date(2026, 12, 18, hh, mm, ss, 0, time.Local).UnixMilli(), Proto: "TCP", DP: 443}
	}
	f, e := parseFocus([]string{"23:59:57 到 00:00:01 期间 TCP 443 端口的连接"})
	if e != nil || !f.includes(at(23, 59, 57)) || !f.includes(at(0, 0, 0)) || f.includes(at(0, 0, 2)) {
		t.Fatal(f, e)
	}
	f, e = parseFocus([]string{"19:59:40.123 发生什么了"})
	if e != nil || !f.includes(at(19, 59, 40)) || f.includes(at(19, 59, 41)) {
		t.Fatal(f, e)
	}
}

func TestLargeStatusClose(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux)
	s := httptest.NewServer(mux)
	defer s.Close()
	b := sample(t)
	data := append([]byte(nil), b[:24]...)
	for range 350 {
		data = append(data, b[24:]...)
	}
	do := func(path string, data []byte) []byte {
		t.Helper()
		req, err := http.NewRequest("POST", s.URL+"/diag/"+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Close = true
		resp, err := s.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != 200 {
			t.Fatal(err, resp.StatusCode)
		}
		return raw
	}
	do("import", data)
	var state struct {
		Rows    []packet
		Headers int
	}
	if err := json.Unmarshal(do("state", []byte("{}")), &state); err != nil || len(state.Rows) != maxRows || state.Headers != 2450 {
		t.Fatal(err, len(state.Rows), state.Headers)
	}
}
