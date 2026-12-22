package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/windows"
)

func defaultCharset() string {
	cp := windows.GetACP()
	switch cp {
	case 936:
		return "gbk"
	case 950:
		return "big5"
	case 932:
		return "shift_jis"
	case 949:
		return "euc-kr"
	case 874, 1250, 1251, 1252, 1253, 1254, 1255, 1256, 1257, 1258:
		return "windows-" + strconv.Itoa(int(cp))
	default:
		return "utf-8"
	}
}
func openDesktopStore() error { return fmt.Errorf("Windows 使用系统自带的远程桌面连接") }
func launchDesktop(q remoteRequest) error {
	if q.Kind != "rdp" {
		return fmt.Errorf("请选择 RDP")
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	return launchRDP(q, func(path string) error {
		cmd := exec.Command(filepath.Join(dir, "mstsc.exe"), path, "/prompt")
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("无法启动系统远程桌面，请检查 mstsc.exe 是否可用")
		}
		go cmd.Wait()
		return nil
	})
}
