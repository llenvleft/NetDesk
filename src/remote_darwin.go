package main

import (
	"fmt"
	"os"
	"os/exec"
	"time"
)

func defaultCharset() string { return "utf-8" }
func openDesktopStore() error {
	return exec.Command("/usr/bin/open", "https://apps.apple.com/app/id1295203466").Run()
}
func launchDesktop(q remoteRequest) error {
	if q.Kind == "vnc" {
		return exec.Command("/usr/bin/open", "-b", "com.apple.ScreenSharing", "vnc://"+q.address()).Run()
	}
	data := q.rdpFile()
	f, err := os.CreateTemp("", "NetDesk-*.rdp")
	if err != nil {
		return err
	}
	path := f.Name()
	_, err = f.WriteString(data)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		os.Remove(path)
		return fmt.Errorf("无法生成临时 RDP 配置")
	}
	if err = exec.Command("/usr/bin/open", "-b", "com.microsoft.rdc.macos", path).Run(); err != nil {
		os.Remove(path)
		return fmt.Errorf("未能打开 Microsoft Windows App，请安装客户端，或导出 RDP 文件后用兼容客户端打开")
	}
	time.AfterFunc(90*time.Second, func() { os.Remove(path) })
	return nil
}
