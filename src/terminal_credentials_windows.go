package main

import (
	"fmt"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DPAPI protects each value for the signed-in Windows user. The terminal
// binding is supplied as optional entropy for both operations.
func terminalDPAPI(data, binding []byte, seal bool) ([]byte, error) {
	if len(data) == 0 || len(binding) == 0 {
		return nil, errCredential
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	scope := windows.DataBlob{Size: uint32(len(binding)), Data: &binding[0]}
	var out windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&in, nil, &scope, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &scope, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil || out.Data == nil {
		return nil, errCredential
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := unsafe.Slice(out.Data, out.Size)
	defer clear(buf)
	return append([]byte(nil), buf...), nil
}
func protectTerminal(data, binding []byte) ([]byte, error) { return terminalDPAPI(data, binding, true) }
func unprotectTerminal(data, binding []byte) ([]byte, error) {
	return terminalDPAPI(data, binding, false)
}

var clipboardOwner atomic.Uintptr
var clipboardKernel = windows.NewLazySystemDLL("kernel32.dll")
var clipboardMove = windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlMoveMemory")

func putClipboard(format uintptr, data []uint16) bool {
	if format == 0 || len(data) == 0 {
		return false
	}
	size := uintptr(len(data) * 2)
	h, _, _ := clipboardKernel.NewProc("GlobalAlloc").Call(2, size) // GMEM_MOVEABLE
	if h == 0 {
		return false
	}
	dest, _, _ := clipboardKernel.NewProc("GlobalLock").Call(h)
	if dest != 0 {
		clipboardMove.Call(dest, uintptr(unsafe.Pointer(&data[0])), size)
		clipboardKernel.NewProc("GlobalUnlock").Call(h)
		if result, _, _ := user.NewProc("SetClipboardData").Call(format, h); result != 0 {
			return true
		}
	}
	clipboardKernel.NewProc("GlobalFree").Call(h)
	return false
}
func copyDesktopLogin(value string) error {
	text, err := windows.UTF16FromString(value)
	if err != nil {
		return errCredential
	}
	defer clear(text)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	owner := clipboardOwner.Load()
	fail := fmt.Errorf("无法写入剪贴板，请重试")
	if owner == 0 {
		return fail
	}
	if ok, _, _ := user.NewProc("OpenClipboard").Call(owner); ok == 0 {
		return fail
	}
	defer user.NewProc("CloseClipboard").Call()
	if ok, _, _ := user.NewProc("EmptyClipboard").Call(); ok == 0 {
		return fail
	}
	// Ask Windows to exclude this item from history and cloud clipboard.
	for _, marker := range []string{"CanUploadToCloudClipboard", "CanIncludeInClipboardHistory"} {
		name, _ := windows.UTF16PtrFromString(marker)
		format, _, _ := user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(name)))
		if !putClipboard(format, []uint16{0, 0}) {
			return fail
		}
	}
	if !putClipboard(13, text) {
		return fail
	} // CF_UNICODETEXT
	stamp, _, _ := user.NewProc("GetClipboardSequenceNumber").Call()
	time.AfterFunc(20*time.Second, func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if ok, _, _ := user.NewProc("OpenClipboard").Call(owner); ok == 0 {
			return
		}
		defer user.NewProc("CloseClipboard").Call()
		if now, _, _ := user.NewProc("GetClipboardSequenceNumber").Call(); stamp != 0 && now == stamp {
			user.NewProc("EmptyClipboard").Call()
		}
	})
	return nil
}
