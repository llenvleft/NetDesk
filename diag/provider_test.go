package diag

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProviderURLs(t *testing.T) {
	for _, bad := range []string{"http://example.org/v1", "http://192.0.2.4", "https://u:p@example.org", "https://example.org?key=a", "https://example.org/#a", "https://example.org/../v1", "file:///tmp/model", "https://x:99999", "http://127.0.0.1.example.org"} {
		p := Profile{Base: bad, Protocol: "openai"}
		if p.normalize(false) == nil {
			t.Error(bad)
		}
	}
	for base, want := range map[string]string{"http://localhost:1234/v1/chat/completions": "http://127.0.0.1:1234/v1", "http://[::1]:8000/v1/": "http://[::1]:8000/v1", "https://example.org/gateway/v1/messages": "https://example.org/gateway/v1", "http://10.1.2.3:8080/v1": "http://10.1.2.3:8080/v1"} {
		p := Profile{Base: base, Protocol: "openai"}
		if p.normalize(false) != nil || p.Base != want {
			t.Error(p.Base)
		}
	}
}

func TestAliasCoverage(t *testing.T) {
	q := question{Turns: []string{"private history", "IP:192.0.2.1:80 到 [2001:db8::1]:443，::ffff:192.0.2.2"}}
	a := answer{Scope: "2001:db8::1", Findings: []finding{{Fact: "[2001:db8::1]:443 应答 192.0.2.1:80", Evidence: []packet{{Src: "192.0.2.1", Dst: "2001:db8::1"}}}}}
	text, aliases := modelContext(q, a)
	if len(aliases) != 3 || contains(text, "private history", "192.0.2.", "2001:db8", "::ffff") || !strings.Contains(text, "主机2:80") || !strings.Contains(text, "[主机1]:443") {
		t.Fatal(aliases, text)
	}
}

func TestModelApproval(t *testing.T) {
	var count atomic.Int32
	var sent atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-NetDesk") != "" || r.Header.Get("Authorization") != "Bearer private-sample" || r.URL.Path != "/v1/chat/completions" {
			t.Error("wrong request or key")
		}
		b, _ := io.ReadAll(r.Body)
		sent.Store(string(b))
		count.Add(1)
		io.WriteString(w, `{"choices":[{"message":{"content":"ok #1"}}]}`)
	}))
	defer srv.Close()
	mux := http.NewServeMux()
	var saved []Profile
	RegisterProfiles(mux, nil, func(ps []Profile) { saved = ps })
	call := func(path string, args any, status int) []byte {
		t.Helper()
		b, ok := args.([]byte)
		if !ok {
			b, _ = json.Marshal(args)
		}
		req := httptest.NewRequest("POST", "/diag/"+path, bytes.NewReader(b))
		req.Header.Set("X-NetDesk", "admin")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != status || strings.Contains(w.Body.String(), "private-sample") {
			t.Fatalf("%s %d", path, w.Code)
		}
		return w.Body.Bytes()
	}
	p := Profile{Base: srv.URL + "/v1", Name: "demo", Protocol: "openai", Model: "chat"}
	call("providers", map[string]any{"Action": "save", "Profile": p, "Key": "private-sample"}, 200)
	p = saved[0]
	call("import", sample(t), 200)
	preview := func() modelPreview {
		var v modelPreview
		data := call("preview", question{Model: p.ID, Turns: []string{"private history", "192.0.2.1:443 重传？"}, Revision: 1}, 200)
		if json.Unmarshal(data, &v) != nil || v.Ticket == "" || len(v.Aliases) != 2 || contains(v.Body, "private history", "192.0.2.", "test-secret-string") {
			t.Fatal("invalid preview")
		}
		return v
	}
	submit := func(v modelPreview, confirm bool, status int) {
		call("interpret", map[string]any{"Ticket": v.Ticket, "Confirm": confirm}, status)
	}
	v := preview()
	submit(v, false, 200)
	submit(v, true, 400)
	v = preview()
	if count.Load() != 0 {
		t.Fatal("unapproved request")
	}
	submit(v, true, 200)
	submit(v, true, 400)
	if sent.Load() != v.Body {
		t.Fatal("body changed")
	}
	v = preview()
	call("import", sample(t), 200)
	submit(v, true, 400)
	if count.Load() != 1 {
		t.Fatal("sent stale or duplicate")
	}
	p.Base += "/other"
	res := call("providers", map[string]any{"Action": "save", "Profile": p}, 200)
	if strings.Contains(string(res), "true") {
		t.Fatal("key reuse on base change")
	}
}

func TestAnthropicAndProviderErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/messages":
			if r.Header.Get("X-Api-Key") != "secret" || r.Header.Get("Authorization") != "" || r.Header.Get("Anthropic-Version") == "" {
				t.Error("auth")
			}
			var v struct {
				System   string
				Messages []struct{ Role, Content string }
			}
			if json.NewDecoder(r.Body).Decode(&v) != nil || v.System != "prompt" || len(v.Messages) != 1 || v.Messages[0].Role != "user" {
				t.Error("invalid messages")
			}
			io.WriteString(w, `{"content":[{"type":"thinking","thinking":"ignore"},{"type":"text","text":"answer"}]}`)
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"demo"}]}`)
		case "/redirect/messages":
			http.Redirect(w, r, "/v1/messages", 307)
		case "/deny/messages":
			http.Error(w, "secret", 401)
		case "/large/messages":
			io.WriteString(w, strings.Repeat("x", 3<<20))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	p := Profile{Protocol: "anthropic", Base: srv.URL + "/v1", Model: "demo"}
	ctx := context.Background()
	if ids, err := p.list(ctx, "secret"); err != nil || len(ids) != 1 || ids[0] != "demo" {
		t.Fatal(ids, err)
	}
	body := p.body("prompt", "input")
	if text, err := p.chat(ctx, "secret", body); err != nil || text != "answer" {
		t.Fatal(text, err)
	}
	for _, path := range []string{"/redirect", "/deny", "/large"} {
		p.Base = srv.URL + path
		if _, err := p.chat(ctx, "secret", body); err == nil || strings.Contains(err.Error(), "secret") {
			t.Error(path, err)
		}
	}
}
