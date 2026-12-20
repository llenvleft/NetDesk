package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework CoreWLAN -framework CoreLocation
char *deskWiFi(void);
#include <stdlib.h>
void runWindow(const char *url);
void ustcWindow(const char *url, const char *observer, int live);
void showAlert(const char *text);
*/
import "C"
import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

func lockInstance(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err == unix.EWOULDBLOCK {
		return errDataDirBusy
	}
	return err
}

func desktop(link string) { c := C.CString(link); defer C.free(unsafe.Pointer(c)); C.runWindow(c) }
func alert(s string)      { c := C.CString(s); defer C.free(unsafe.Pointer(c)); C.showAlert(c) }
func autoPath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Library", "LaunchAgents", "cn.netdesk.toolbox.plist")
}
func autoEnabled() bool { _, e := os.Stat(autoPath()); return e == nil }
func setAuto(enable bool) error {
	p := autoPath()
	if !enable {
		return os.Remove(p)
	}
	path, e := os.Executable()
	if e != nil {
		return e
	}
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(path))
	if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		return e
	}
	return os.WriteFile(p, []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Label</key><string>cn.netdesk.toolbox</string><key>ProgramArguments</key><array><string>`+b.String()+`</string></array><key>RunAtLoad</key><true/></dict></plist>`), 0600)
}
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, name, args...)
	c.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	return c
}
func routeCmd() string { return "/usr/sbin/traceroute" }
func serviceNames(ctx context.Context) []string {
	b, e := command(ctx, "/usr/sbin/networksetup", "-listallnetworkservices").Output()
	check(e)
	a := strings.Split(strings.TrimSpace(string(b)), "\n")
	out := []string{}
	for _, s := range a[1:] {
		if s != "" && !strings.HasPrefix(s, "*") && !strings.HasPrefix(s, "-") {
			out = append(out, s)
		}
	}
	return out
}
func snapshot(ctx context.Context, name string) string {
	readConfig := func(flag string) string {
		out, err := command(ctx, "/usr/sbin/networksetup", flag, name).Output()
		check(err)
		if strings.TrimSpace(string(out)) == "" {
			panic("读取网络配置失败，系统返回了空结果")
		}
		return string(out)
	}
	info := readConfig("-getinfo")
	// When DNS is automatic, networksetup returns a nonempty explanatory message.
	dns := readConfig("-getdnsservers")
	return info + "\nDNS\n" + dns
}
func applyNetwork(ctx context.Context, c Config) error {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	cmd := "/usr/sbin/networksetup "
	lines := []string{}
	if c.Mode == "dhcp" {
		lines = append(lines, cmd+"-setdhcp "+quote(c.Name))
	}
	if c.Mode == "static" {
		lines = append(lines, cmd+"-setmanual "+quote(c.Name)+" "+c.IP+" "+c.Mask+" "+c.Gateway)
	}
	if c.DNS != "" {
		lines = append(lines, cmd+"-setdnsservers "+quote(c.Name)+" "+strings.ReplaceAll(c.DNS, ",", " "))
	}
	arg := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\r", "\\r").Replace(strings.Join(lines, " && "))
	return command(ctx, "/usr/bin/osascript", "-e", "do shell script \""+arg+"\" with administrator privileges").Run()
}

func runUSTC() {
	url, script := C.CString(ustcURL), C.CString(speedObserver())
	defer C.free(unsafe.Pointer(url))
	defer C.free(unsafe.Pointer(script))
	var live C.int
	if os.Args[1] == "--ustc-live" {
		live = 1
	}
	C.ustcWindow(url, script, live)
}

// Called only with one of the application's fixed university URLs.
func openSpeedSite(url string) error {
	return exec.Command("/usr/bin/open", url).Run()
}

func wireless(ctx context.Context) M {
	s := C.deskWiFi()
	defer C.free(unsafe.Pointer(s))
	var out M
	check(json.Unmarshal([]byte(C.GoString(s)), &out))
	return out
}

func changeFirewall(ctx context.Context, proto, port string, allow bool) error {
	anchor := "com.apple/netdesk-" + proto + "-" + port
	shell := "/sbin/pfctl -a " + anchor + " -F rules"
	if allow {
		shell = "/sbin/pfctl -s info | /usr/bin/grep -q 'Status: Enabled' && /sbin/pfctl -sr | /usr/bin/grep -Fq 'com.apple/*' && /bin/echo 'pass in inet proto " + strings.ToLower(proto) + " from { 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 } to self port " + port + " keep state' | /sbin/pfctl -a " + anchor + " -f -"
	}
	if err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", "do shell script \""+shell+"\" with administrator privileges").Run(); err != nil {
		return fmt.Errorf("规则未应用，请检查授权、PF 是否开启以及系统锚点是否可用")
	}
	return nil
}

func systemServiceRule(ctx context.Context, r serviceRule, add bool) (bool, error) {
	script := strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(r.pfScript(add))
	data, err := command(ctx, "/usr/bin/osascript", "-e", "do shell script \""+script+"\" with administrator privileges").Output()
	if err != nil {
		return ctx.Err() != nil, err
	}
	return add && strings.TrimSpace(string(data)) != "off", nil
}

func pickShare(ctx context.Context, dir bool) (string, error) {
	picker := "choose file"
	if dir {
		picker = "choose folder"
	}
	b, e := command(ctx, "/usr/bin/osascript", "-e", "try\nreturn POSIX path of ("+picker+")\non error number -128\nreturn \"\"\nend try").Output()
	return strings.TrimRight(string(b), "\r\n"), e
}
