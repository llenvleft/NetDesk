package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (q remoteRequest) desktopSize() (int, int) {
	switch q.Display {
	case "full":
		return 0, 0
	case "1280x720":
		return 1280, 720
	case "1600x900":
		return 1600, 900
	case "1920x1080":
		return 1920, 1080
	default:
		panic("请选择远程桌面分辨率")
	}
}

// Generate only fixed RDP properties. Credentials and certificate decisions
// stay with the system client. Never import arbitrary .rdp file contents.
func (q remoteRequest) rdpFile() string {
	if q.Kind != "rdp" {
		panic("不支持的远程桌面协议")
	}
	w, h := q.desktopSize()
	size := "screen mode id:i:2"
	if w != 0 {
		size = fmt.Sprintf("screen mode id:i:1\r\ndesktopwidth:i:%d\r\ndesktopheight:i:%d", w, h)
	}
	return strings.Join([]string{"full address:s:" + q.address(), size,
		"prompt for credentials:i:1", "authentication level:i:2", "enablecredsspsupport:i:1",
		"redirectclipboard:i:0", "redirectprinters:i:0", "redirectcomports:i:0", "drivestoredirect:s:", ""}, "\r\n")
}

func exportDesktop(q remoteRequest) string {
	data := q.rdpFile()
	home, err := os.UserHomeDir()
	check(err)
	dir := filepath.Join(home, "Downloads", "NetDesk")
	check(os.MkdirAll(dir, 0700))
	f, err := os.CreateTemp(dir, "NetDesk-*.rdp")
	check(err)
	_, err = f.WriteString(data)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		os.Remove(f.Name())
		panic("无法保存 RDP 文件")
	}
	return f.Name()
}
