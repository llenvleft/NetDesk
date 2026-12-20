package main

import (
	"encoding/binary"
	"golang.org/x/sys/windows"
	"net"
	"time"
	"unsafe"
)

var iphlp = windows.NewLazySystemDLL("iphlpapi.dll")

func ping(ip string, d time.Duration) (string, bool) {
	h, _, _ := iphlp.NewProc("IcmpCreateFile").Call()
	if h == 0 || h == ^uintptr(0) {
		return "ICMP 不可用", false
	}
	defer iphlp.NewProc("IcmpCloseHandle").Call(h)
	var data [16]byte
	var reply [512]byte
	n, _, e := iphlp.NewProc("IcmpSendEcho").Call(h, uintptr(binary.LittleEndian.Uint32(net.ParseIP(ip).To4())), uintptr(unsafe.Pointer(&data[0])), 16, 0, uintptr(unsafe.Pointer(&reply[0])), 512, uintptr(d.Milliseconds()))
	if n > 0 && binary.LittleEndian.Uint32(reply[4:]) == 0 {
		return "正常", true
	}
	if e == windows.Errno(11010) {
		return "超时", false
	}
	return "不可达", false
}
