package main

import (
	"crypto/subtle"
	"net/http"
	"netdesk/diag"
	"sync"
	"time"
)

const diagnosticPath = "/api/v1/diagnose"

type diagnosticAPI struct {
	mu   sync.Mutex
	key  string
	slot chan struct{}
}

func (a *diagnosticAPI) manage(w http.ResponseWriter, r *http.Request) {
	var q struct{ Action string }
	decode(r, &q)
	a.mu.Lock()
	defer a.mu.Unlock()
	switch q.Action {
	case "enable":
		if a.key == "" {
			a.key = token()
		}
	case "rotate":
		if a.key != "" {
			a.key = token()
		}
	case "disable":
		a.key = ""
	case "status":
	default:
		http.Error(w, "不支持的操作", 400)
		return
	}
	jsonOut(w, M{"token": a.key, "url": "http://" + r.Host + diagnosticPath})
}
func (a *diagnosticAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, message string) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		jsonOut(w, M{"error": message})
	}
	a.mu.Lock()
	key := a.key
	a.mu.Unlock()
	if key == "" {
		fail(404, "接口未启用")
		return
	}
	if r.Method != "POST" || r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" || r.URL.RawQuery != "" {
		fail(403, "仅允许本机程序 POST")
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+key)) != 1 {
		fail(401, "令牌无效")
		return
	}
	select {
	case a.slot <- struct{}{}:
		defer func() { <-a.slot }()
	default:
		fail(429, "正在诊断其他文件")
		return
	}
	const limit = 65 << 20
	if r.ContentLength > limit {
		fail(413, "请求超过 65 MiB")
		return
	}
	rc := http.NewResponseController(w)
	if rc.SetReadDeadline(time.Now().Add(90*time.Second)) == nil {
		defer rc.SetReadDeadline(time.Time{})
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	answer, err := diag.DiagnoseUpload(r)
	if err != nil {
		fail(400, err.Error())
		return
	}
	jsonOut(w, answer)
}
