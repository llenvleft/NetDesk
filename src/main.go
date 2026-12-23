package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
	"io"
	"io/fs"
	"net"
	"net/http"

	"golang.org/x/net/websocket"
	"netdesk/diag"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed web/*
var ui embed.FS
var db *sql.DB
var home string

type M = map[string]any

func check(e error) {
	if e != nil {
		panic(e)
	}
}
func decode(r *http.Request, v any) {
	if json.NewDecoder(r.Body).Decode(v) != nil {
		panic("请求格式错误")
	}
}
func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func read(r *http.Request) []byte { d, e := io.ReadAll(r.Body); check(e); return d }
func token() string {
	b := make([]byte, 24)
	_, e := rand.Read(b)
	check(e)
	return hex.EncodeToString(b)
}
func saveFile(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	ext := strings.ToLower(filepath.Ext(name))
	if len(name) > 150 || strings.ContainsAny(name, "\\/:*?\"<>|\r\n") || !strings.Contains("|.xlsx|.csv|.txt|.pcap|.pcapng|.json|.png|", "|"+ext+"|") {
		panic("文件名无效")
	}
	base, e := os.UserHomeDir()
	check(e)
	dir := filepath.Join(base, "Downloads", "NetDesk")
	check(os.MkdirAll(dir, 0700))
	path := filepath.Join(dir, strings.TrimSuffix(name, filepath.Ext(name))+"-"+time.Now().Format("20060102-150405.000")+ext)
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	check(e)
	_, e = io.Copy(f, r.Body)
	ce := f.Close()
	if e != nil || ce != nil {
		os.Remove(path)
		panic("保存失败，请检查空间和权限")
	}
	jsonOut(w, path)
}
func serve(addr, key string) http.Handler { return serveHub(addr, key, &serviceHub{}) }
func serveHub(addr, key string, services *serviceHub) http.Handler {
	mux := http.NewServeMux()
	var profiles []diag.Profile
	loadJSON("model_profiles", &profiles)
	resetDiag := diag.RegisterProfiles(mux, profiles, func(p []diag.Profile) { saveJSON("model_profiles", p) })
	local := &diagnosticAPI{slot: make(chan struct{}, 1)}
	mux.HandleFunc("/diag/access", local.manage)
	mux.HandleFunc("/save", saveFile)
	mux.HandleFunc("/remote-library", remoteLibrary)
	mux.HandleFunc("/ssh-files", services.remote.files)
	mux.HandleFunc("/remote", services.remote.handle)
	mux.HandleFunc("/topology", topologyStore)
	var gate sync.RWMutex
	registerOperations(mux, local, resetDiag, services)
	mux.HandleFunc("/info", func(w http.ResponseWriter, r *http.Request) {
		options := map[string]M{}
		for k := range jobs {
			options[k] = jobSettings(k)
		}
		jsonOut(w, M{"Options": options, "Encodings": terminalEncodings, "SystemCharset": defaultCharset(), "OS": runtime.GOOS, "Prefs": prefs(), "Auto": autoEnabled(), "Home": home})
	})
	mux.HandleFunc("/prefs", func(w http.ResponseWriter, r *http.Request) {
		var p Settings
		decode(r, &p)
		for _, d := range []int{p.Detail, p.Hour, p.Event, p.Day, p.Speed} {
			if d < 1 || d > 3650 {
				panic("保存天数应在 1 至 3650 之间")
			}
		}
		if p.Auto != autoEnabled() {
			check(setAuto(p.Auto))
		}
		saveJSON("settings", p)
		go prune()
		jsonOut(w, true)
	})
	mux.HandleFunc("/inventory", inventory)
	mux.HandleFunc("/monitor", monitor)
	mux.HandleFunc("/history", history)
	mux.HandleFunc("/clear-history", clearHistory)
	mux.HandleFunc("/tool", tool)
	mux.HandleFunc("/speed-nodes", speedNodes)
	mux.HandleFunc("/speed-probe", probeNodes)
	mux.HandleFunc("/speed-site", speedSite)
	mux.HandleFunc("/live-speed", exclusiveSpeed(liveSpeed))
	mux.HandleFunc("/lan", lan)
	mux.HandleFunc("/stop-speed", stopSpeed)
	mux.HandleFunc("/network", network)
	sub, _ := fs.Sub(ui, "web")
	assets := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				http.Error(w, fmt.Sprint(err), 400)
			}
		}()
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' ws://"+addr+"/terminal-stream; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; frame-ancestors 'none'; object-src 'none'; base-uri 'none'")
		if r.Host != addr {
			http.Error(w, "无效主机", 403)
			return
		}
		if r.URL.Path == diagnosticPath {
			local.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/terminal-stream" {
			if r.Method != "GET" || r.Header.Get("Origin") != "http://"+addr || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
				http.Error(w, "无效终端请求", 403)
				return
			}
			websocket.Server{Handler: func(ws *websocket.Conn) { services.remote.stream(ws, key) }}.ServeHTTP(w, r)
			return
		}
		if r.Method == "GET" {
			assets.ServeHTTP(w, r)
			return
		}
		if r.Method != "POST" || r.Header.Get("X-NetDesk") != key || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+addr) {
			http.Error(w, "会话失效，请重启应用", 403)
			return
		}
		limit := int64(64 << 20)
		if r.URL.Path == "/ssh-files" {
			limit = maxTransfer + 16384
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if r.URL.Path == "/erase" {
			if !gate.TryLock() {
				panic("有任务正在处理，请稍后再试")
			}
			defer gate.Unlock()
		} else {
			gate.RLock()
			defer gate.RUnlock()
		}
		mux.ServeHTTP(w, r)
	})
}

var errDataDirBusy = errors.New("NetDesk 已在使用此数据目录。请从系统托盘或菜单栏重新打开已有窗口。")

// Keep the lock file in place. Closing its handle releases the OS lock,
// including when the process exits unexpectedly.
func lockDataDir(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, "desk.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockInstance(f); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func init() { runtime.LockOSThread() }
func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--ustc-window" || os.Args[1] == "--ustc-live") {
		runUSTC()
		return
	}
	defer func() {
		if e := recover(); e != nil {
			alert(fmt.Sprint(e))
		}
	}()
	base, e := os.UserConfigDir()
	check(e)
	home = filepath.Join(base, "NetDesk")
	if d := os.Getenv("NETDESK_DATA"); d != "" {
		home = d
	}
	check(os.MkdirAll(home, 0700))
	lock, e := lockDataDir(home)
	check(e)
	defer lock.Close()
	db, e = sql.Open("sqlite3", filepath.Join(home, "desk.sqlite"))
	check(e)
	db.SetMaxOpenConns(1)
	defer db.Close()
	initDB()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	check(e)
	addr := l.Addr().String()
	key := token()
	hub := &serviceHub{}
	srv := http.Server{Handler: serveHub(addr, key, hub), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 90 * time.Second}
	go func() {
		if e := srv.Serve(l); e != nil && !errors.Is(e, http.ErrServerClosed) {
			fmt.Println(e)
		}
	}()
	go func() {
		for {
			prune()
			time.Sleep(6 * time.Hour)
		}
	}()
	link := "http://" + addr + "/#" + key
	if os.Getenv("NETDESK_TEST") == "1" {
		fmt.Println(link)
		select {}
	} else {
		desktop(link)
	}
	stopAll()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	hub.remote.stopAll()
	srv.Shutdown(ctx)
	hub.remote.stopAll()
	if hub.shutdownAll() > 0 {
		alert("仍有临时防火墙规则待撤销，请重新打开 NetDesk，在本地服务页重试。")
	}
}
