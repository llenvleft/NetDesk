package main

import (
	"fmt"
	"os/exec"
)

func defaultCharset() string { return "utf-8" }
func openDesktopStore() error {
	return exec.Command("/usr/bin/open", "https://apps.apple.com/app/id1295203466").Run()
}
func launchDesktop(q remoteRequest) error {
	if q.Kind == "vnc" {
		return exec.Command("/usr/bin/open", "-b", "com.apple.ScreenSharing", "vnc://"+q.address()).Run()
	}
	return launchRDP(q, func(path string) error {
		if err := exec.Command("/usr/bin/open", "-b", "com.microsoft.rdc.macos", path).Run(); err != nil {
			return fmt.Errorf("未能打开 Microsoft Windows App，请安装客户端，或导出 RDP 文件后用兼容客户端打开")
		}
		return nil
	})
}
