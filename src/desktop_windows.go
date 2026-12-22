package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	view "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/text/encoding/simplifiedchinese"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

var user = windows.NewLazySystemDLL("user32.dll")

func ptr(s string) uintptr { p, _ := windows.UTF16PtrFromString(s); return uintptr(unsafe.Pointer(p)) }
func alert(s string)       { user.NewProc("MessageBoxW").Call(0, ptr(s), ptr("NetDesk"), 16) }
func lockInstance(f *os.File) error {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if err == windows.ERROR_LOCK_VIOLATION {
		return errDataDirBusy
	}
	return err
}

func desktop(link string) {
	if v, e := webviewloader.GetInstalledVersion(); e != nil || v == "" {
		alert("请先安装 Microsoft Edge WebView2 Runtime（x64），再打开 NetDesk。")
		return
	}
	user.NewProc("SetProcessDPIAware").Call()
	w := view.NewWithOptions(view.WebViewOptions{AutoFocus: true, DataPath: filepath.Join(home, "View"), WindowOptions: view.WindowOptions{Title: "NetDesk · 网络运维工具箱", Width: 1220, Height: 790, Center: true}})
	if w == nil {
		alert("请检查 WebView2 运行环境")
		return
	}
	defer w.Destroy()
	w.SetSize(640, 420, view.HintMin)
	hw := uintptr(w.Window())
	clipboardOwner.Store(hw)
	defer clipboardOwner.Store(0)
	type notifyIcon struct {
		Size                uint32
		Wnd                 uintptr
		ID, Flags, Callback uint32
		Icon                uintptr
		Tip                 [128]uint16
		Rest                [680]byte
	}
	exe, _ := os.Executable()
	icon, _, _ := windows.NewLazySystemDLL("shell32.dll").NewProc("ExtractIconW").Call(0, ptr(exe), 0)
	if icon <= 1 {
		icon, _, _ = user.NewProc("LoadIconW").Call(0, 32512)
	} else {
		defer user.NewProc("DestroyIcon").Call(icon)
	}
	user.NewProc("SendMessageW").Call(hw, 128, 1, icon)
	data := notifyIcon{Size: 976, Wnd: hw, ID: 1, Flags: 7, Callback: 0x8051, Icon: icon}
	copy(data.Tip[:], utf16.Encode([]rune("NetDesk · 左键打开，右键退出")))
	tray := windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	add := func() bool { x, _, _ := tray.Call(0, uintptr(unsafe.Pointer(&data))); return x != 0 }
	active := add()
	defer tray.Call(2, uintptr(unsafe.Pointer(&data)))
	restart, _, _ := user.NewProc("RegisterWindowMessageW").Call(ptr("TaskbarCreated"))
	var old uintptr
	callback := syscall.NewCallback(func(h, msg, wp, lp uintptr) uintptr {
		if msg == restart {
			active = add()
			if !active {
				user.NewProc("ShowWindow").Call(h, 5)
			}
			return 0
		}
		if msg == 16 && active {
			user.NewProc("ShowWindow").Call(h, 0)
			return 0
		}
		if msg == 0x8051 {
			switch lp {
			case 0x202:
				user.NewProc("ShowWindow").Call(h, 9)
				user.NewProc("SetForegroundWindow").Call(h)
			case 0x205:
				ans, _, _ := user.NewProc("MessageBoxW").Call(0, ptr("退出并停止监测？"), ptr("NetDesk"), 0x124)
				if ans == 6 {
					w.Terminate()
				}
			}
			return 0
		}
		v, _, _ := user.NewProc("CallWindowProcW").Call(old, h, msg, wp, lp)
		return v
	})
	old, _, _ = user.NewProc("SetWindowLongPtrW").Call(hw, ^uintptr(3), callback)
	if old != 0 {
		defer user.NewProc("SetWindowLongPtrW").Call(hw, ^uintptr(3), old)
	}
	w.Navigate(link)
	w.Run()
}

const regPath = `Software\Microsoft\Windows\CurrentVersion\Run`

func autoEnabled() bool {
	k, e := registry.OpenKey(registry.CURRENT_USER, regPath, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer k.Close()
	_, _, e = k.GetStringValue("NetDesk")
	return e == nil
}
func setAuto(b bool) error {
	k, _, e := registry.CreateKey(registry.CURRENT_USER, regPath, registry.SET_VALUE)
	if e != nil {
		return e
	}
	defer k.Close()
	if !b {
		return k.DeleteValue("NetDesk")
	}
	p, e := os.Executable()
	if e != nil {
		return e
	}
	return k.SetStringValue("NetDesk", `"`+p+`"`)
}
func sysdir() string { p, _ := windows.GetSystemDirectory(); return p }
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c
}
func routeCmd() string { return filepath.Join(sysdir(), "tracert.exe") }
func ps(ctx context.Context, script string) (string, error) {
	b, e := command(ctx, filepath.Join(sysdir(), `WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding=[Text.UTF8Encoding]::new();$ErrorActionPreference='Stop';"+script).CombinedOutput()
	return strings.TrimSpace(string(b)), e
}
func serviceNames(ctx context.Context) []string {
	b, e := ps(ctx, "Get-NetAdapter | ForEach-Object { [string]$_.ifIndex + ' · ' + $_.Name }")
	check(e)
	return strings.Split(strings.ReplaceAll(b, "\r", ""), "\n")
}
func ifIndex(name string) string {
	a := strings.Split(name, " ")[0]
	for _, c := range a {
		if c < '0' || c > '9' {
			panic("网卡编号无效")
		}
	}
	if a == "" {
		panic("未选择网卡")
	}
	return a
}
func snapshot(ctx context.Context, name string) string {
	s, e := ps(ctx, "netsh interface ipv4 show config name="+ifIndex(name)+";if($LASTEXITCODE -ne 0){exit 1}")
	check(e)
	if s == "" {
		panic("读取网络配置失败，系统返回了空结果")
	}
	return s
}
func applyNetwork(ctx context.Context, c Config) error {
	idx := ifIndex(c.Name)
	script := "$ErrorActionPreference='Stop';"
	if c.Mode != "keep" {
		s := "dhcp"
		if c.Mode == "static" {
			s = "static " + c.IP + " " + c.Mask + " " + c.Gateway
		}
		script += "netsh interface ipv4 set address name=" + idx + " source=" + s + ";if($LASTEXITCODE){exit 1};"
	}
	if c.DNS != "" {
		if c.DNS == "Empty" {
			script += "Set-DnsClientServerAddress -InterfaceIndex " + idx + " -ResetServerAddresses"
		} else {
			script += "Set-DnsClientServerAddress -InterfaceIndex " + idx + " -ServerAddresses @('" + strings.ReplaceAll(c.DNS, ",", "','") + "')"
		}
	}
	return elevate(ctx, script)
}
func elevate(ctx context.Context, script string) error {
	a := []byte{}
	for _, v := range utf16.Encode([]rune(script)) {
		a = binary.LittleEndian.AppendUint16(a, v)
	}
	_, e := ps(ctx, "$p=Start-Process -FilePath ($PSHOME+'\\powershell.exe') -Verb RunAs -PassThru -Wait -ArgumentList '-NoProfile -EncodedCommand "+base64.StdEncoding.EncodeToString(a)+"';if(!$p -or $p.ExitCode){throw '未能应用配置'}")
	return e
}

func openSpeedSite(url string) error {
	path, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, path, nil, nil, 1)
}

func changeFirewall(ctx context.Context, proto, port string, allow bool) error {
	name := "NetDesk-Private-" + proto + "-" + port
	script := "$ErrorActionPreference='Stop';$r=Get-NetFirewallRule -Name '" + name + "' -ErrorAction SilentlyContinue;if($r -and $r.Group -ne 'NetDesk'){throw 'conflict'};"
	if allow {
		script += "if($r){throw 'duplicate'}; New-NetFirewallRule -Name '" + name + "' -Group 'NetDesk' -DisplayName '" + name + "' -Direction Inbound -Action Allow -Profile Private -RemoteAddress LocalSubnet -Protocol " + proto + " -LocalPort " + port
	} else {
		script += "if(!$r){throw 'missing'}; $r | Remove-NetFirewallRule"
	}
	if elevate(ctx, script) != nil {
		return fmt.Errorf("未应用规则，请检查授权、同名规则及组策略")
	}
	return nil
}
func wireless(ctx context.Context) M {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	run := func(args ...string) string {
		b, _ := command(ctx, filepath.Join(sysdir(), "netsh.exe"), args...).CombinedOutput()
		if !utf8.Valid(b) {
			b, _ = simplifiedchinese.GBK.NewDecoder().Bytes(b)
		}
		return strings.TrimSpace(string(b))
	}
	current := run("wlan", "show", "interfaces")
	raw := run("wlan", "show", "networks", "mode=bssid")
	return parseWLAN(current, raw)
}

func systemServiceRule(ctx context.Context, r serviceRule, add bool) (bool, error) {
	exe, e := os.Executable()
	if e != nil {
		return false, e
	}
	err := elevate(ctx, r.windowsScript(add, exe))
	return add && (err == nil || ctx.Err() != nil), err
}
func pickShare(ctx context.Context, dir bool) (string, error) {
	picker := "$d=New-Object System.Windows.Forms.OpenFileDialog;$prop='FileName';"
	if dir {
		picker = "$d=New-Object System.Windows.Forms.FolderBrowserDialog;$prop='SelectedPath';"
	}
	return ps(ctx, "Add-Type -AssemblyName System.Windows.Forms;"+picker+"try{if($d.ShowDialog() -eq 'OK'){$d.$prop}}finally{$d.Dispose()}")
}
