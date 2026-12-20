package diag

import (
	"encoding/binary"
	"net"
	"os/exec"
	"strings"
	"unsafe"

	"golang.org/x/net/route"
	"golang.org/x/sys/unix"
)

func localDevice(name string) bool {
	_, err := net.InterfaceByName(name)
	return err == nil
}
func counters(_ []net.Interface) map[int][2]uint64 {
	rows := make(map[int][2]uint64)
	rib, err := route.FetchRIB(unix.AF_UNSPEC, unix.NET_RT_IFLIST2, 0)
	if err != nil {
		return rows
	}
	for len(rib) >= 4 {
		n := int(binary.NativeEndian.Uint16(rib))
		if n < 4 || n > len(rib) {
			break
		}
		if n >= unix.SizeofIfMsghdr2 && rib[3] == unix.RTM_IFINFO2 {
			var m unix.IfMsghdr2
			copy(unsafe.Slice((*byte)(unsafe.Pointer(&m)), unix.SizeofIfMsghdr2), rib[:n])
			rows[int(m.Index)] = [2]uint64{m.Data.Ibytes, m.Data.Obytes}
		}
		rib = rib[n:]
	}
	return rows
}

var commands = []command{
	{"config", "网卡配置", "ifconfig -a"},
	{"dns", "DNS 配置", "scutil --dns"},
	{"route", "路由表", "netstat -rn"},
	{"arp", "ARP 缓存", "arp -an"},
	{"connections", "进程连接", "lsof -nP +c 0 -i"},
	{"stats", "协议统计", "netstat -s"},
}

func systemPath(tool string) string {
	if tool == "ifconfig" {
		return "/sbin/" + tool
	}
	return "/usr/sbin/" + tool
}
func prepare(*exec.Cmd)            {}
func decodeOutput(b []byte) string { return string(b) }

func parseConnections(s string) []connection {
	rows := []connection{}
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 9 || (f[7] != "TCP" && f[7] != "UDP") {
			continue
		}
		local, remote, _ := strings.Cut(f[8], "->")
		var state string
		if len(f) > 9 {
			state = strings.Trim(f[9], "()")
		}
		rows = append(rows, connection{f[7], local, remote, state, f[1], strings.ReplaceAll(f[0], `\x20`, " ")})
	}
	return rows
}
