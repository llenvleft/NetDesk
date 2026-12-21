package diag

import (
	"net"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func localDevice(name string) bool {
	return strings.HasPrefix(strings.ToUpper(name), `\DEVICE\NPF_`)
}
func counters(list []net.Interface) map[int][2]uint64 {
	rows := make(map[int][2]uint64)
	for _, it := range list {
		row := windows.MibIfRow2{InterfaceIndex: uint32(it.Index)}
		if windows.GetIfEntry2Ex(0, &row) == nil {
			rows[it.Index] = [2]uint64{row.InOctets, row.OutOctets}
		}
	}
	return rows
}

var commands = []command{
	{"config", "IP 配置", "ipconfig /all"},
	{"dns", "DNS 缓存", "ipconfig /displaydns"},
	{"route", "路由表", "route print"},
	{"arp", "ARP 缓存", "arp -a"},
	{"connections", "进程连接", "netstat -ano"},
	{"stats", "协议统计", "netstat -es"},
	{"mac", "物理地址", "getmac /v"},
}

func systemPath(tool string) string {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, tool+".exe")
}
func prepare(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
func decodeOutput(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	decoded, _ := simplifiedchinese.GBK.NewDecoder().Bytes(b)
	return string(decoded)
}

func processes() map[string]string {
	names := make(map[string]string)
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return names
	}
	defer windows.CloseHandle(h)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(h, &entry); err == nil; err = windows.Process32Next(h, &entry) {
		names[strconv.FormatUint(uint64(entry.ProcessID), 10)] = windows.UTF16ToString(entry.ExeFile[:])
	}
	return names
}

func parseConnections(s string) []connection {
	rows := []connection{}
	names := processes()
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		var state string
		if f[0] == "TCP" && len(f) == 5 {
			state = f[3]
		} else if f[0] != "UDP" || len(f) != 4 {
			continue
		}
		pid := f[len(f)-1]
		rows = append(rows, connection{f[0], f[1], f[2], state, pid, names[pid]})
	}
	return rows
}
