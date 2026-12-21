package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
)

// Only an isolated WebView2 controller, no dashboard bindings or clipboard access.
func runUSTC() {
	user.NewProc("SetProcessDPIAware").Call()
	dir, err := os.MkdirTemp("", "NetDesk-speed-*")
	if err != nil {
		os.Exit(1)
	}
	defer os.RemoveAll(dir)
	browser := edge.NewChromium()
	browser.DataPath = filepath.Join(dir, "View")
	browser.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	h, _, _ := user.NewProc("CreateWindowExW").Call(0, ptr("STATIC"), ptr("NetDesk · 中国科学技术大学测速网站 · test.ustc.edu.cn"), 0x00cf0000|0x02000000, 0x80000000, 0, 970, 720, 0, 0, 0, 0)
	if h == 0 {
		return
	}
	var old uintptr
	cb := syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		switch msg {
		case 5:
			browser.Resize()
		case 2:
			user.NewProc("PostQuitMessage").Call(0)
			return 0
		}
		v, _, _ := user.NewProc("CallWindowProcW").Call(old, hwnd, msg, wp, lp)
		return v
	})
	old, _, _ = user.NewProc("SetWindowLongPtrW").Call(h, ^uintptr(3), cb)
	if old == 0 || !browser.Embed(h) {
		return
	}
	sent := false
	browser.MessageCallback = func(msg string) {
		if sent || len(msg) > 512 {
			return
		}
		fmt.Println(msg)
		if len(msg) > 0 && msg[0] == '~' {
			return
		}
		sent = true
		user.NewProc("PostMessageW").Call(h, 16, 0, 0)
	}
	browser.Init(speedObserver())
	browser.Resize()
	if os.Args[1] != "--ustc-live" {
		user.NewProc("ShowWindow").Call(h, 5)
		user.NewProc("SetForegroundWindow").Call(h)
	}
	browser.Navigate(ustcURL)
	var msg [8]uintptr
	for {
		r, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg[0])))
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg[0])))
	}
}
