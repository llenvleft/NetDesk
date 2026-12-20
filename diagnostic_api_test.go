package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalDiagnosisBoundary(t *testing.T) {
	testDB(t)
	const addr = "127.0.0.1:12345"
	service := serve(addr, "admin")
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	form.WriteField("question", "全局")
	file, _ := form.CreateFormFile("pcap", "x.pcap")
	// PCAP 2.4 with one 14-byte Ethernet header.
	binary.Write(file, binary.LittleEndian, []uint32{0xa1b2c3d4, 0x00040002, 0, 0, 65535, 1, 1, 0, 14, 14})
	file.Write(make([]byte, 14))
	form.Close()
	request := func(key, origin string, status int) {
		t.Helper()
		req := httptest.NewRequest("POST", "http://"+addr+diagnosticPath, bytes.NewReader(b.Bytes()))
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		service.ServeHTTP(w, req)
		if w.Code != status || status == 200 && !strings.Contains(w.Body.String(), `"Matched":1`) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	manage := func(action string) string {
		req := httptest.NewRequest("POST", "http://"+addr+"/diag/access", strings.NewReader(`{"Action":"`+action+`"}`))
		req.Header.Set("X-NetDesk", "admin")
		w := httptest.NewRecorder()
		service.ServeHTTP(w, req)
		var reply struct{ Token string }
		if json.Unmarshal(w.Body.Bytes(), &reply) != nil {
			t.Fatal("bad response")
		}
		return reply.Token
	}
	request("admin", "", 404)
	old := manage("enable")
	request("admin", "", 401)
	request(old, "https://example.org", 403)
	request(old, "", 200)
	req := httptest.NewRequest("POST", "http://"+addr+"/diag/providers", nil)
	req.Header.Set("X-NetDesk", old)
	w := httptest.NewRecorder()
	service.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal("elevated privileges")
	}
	key := manage("rotate")
	request(old, "", 401)
	request(key, "", 200)
	manage("disable")
	request(key, "", 404)
}

func TestSessionKeyNotPersisted(t *testing.T) {
	testDB(t)
	const addr = "127.0.0.1:12345"
	handler := serve(addr, "admin")
	call := func(data string) string {
		req := httptest.NewRequest("POST", "http://"+addr+"/diag/providers", strings.NewReader(data))
		req.Header.Set("X-NetDesk", "admin")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != 200 || strings.Contains(w.Body.String(), "sample-secret") {
			t.Fatal("provider store failed")
		}
		return w.Body.String()
	}
	saved := call(`{"Action":"save","Key":"sample-secret","Profile":{"Name":"demo","Model":"chat","Protocol":"openai","Base":"https://example.org/v1"}}`)
	if !strings.Contains(saved, "true") {
		t.Fatal("lost session key")
	}
	var raw string
	if e := db.QueryRow("select v from kv where k='model_profiles'").Scan(&raw); e != nil || strings.Contains(raw, "sample-secret") {
		t.Fatal("invalid storage")
	}
	handler = serve(addr, "admin")
	reloaded := call(`{"Action":"list"}`)
	if !strings.Contains(reloaded, "demo") || !strings.Contains(reloaded, "false") {
		t.Fatal("incorrect restart behaviour")
	}
}
