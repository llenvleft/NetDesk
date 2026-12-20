package main

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"strings"
)

func ipKind(ip netip.Addr) string {
	ip = ip.Unmap().WithZone("")
	switch {
	case ip.IsLoopback():
		return "本地 · 回环"
	case ip.IsLinkLocalUnicast():
		return "本地 · 链路"
	case ip.IsUnspecified():
		return "未指定"
	case ip.IsMulticast():
		return "组播"
	case ip.IsPrivate():
		return "私网"
	case netip.MustParsePrefix("100.64.0.0/10").Contains(ip):
		return "运营商共享"
	case ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip):
		return "特殊用途"
	case publicAddress(ip.String()) != "":
		return "公网"
	}
	return "保留 / 特殊用途"
}

func aggregate(lines string) []netip.Prefix {
	fields := strings.Fields(strings.NewReplacer(",", " ", "，", " ").Replace(lines))
	if len(fields) == 0 || len(fields) > 20000 {
		panic("请填写 1–20000 条 CIDR 路由")
	}
	routes := make([]netip.Prefix, len(fields))
	for i, s := range fields {
		p, e := netip.ParsePrefix(s)
		if e != nil {
			panic(fmt.Sprintf("第 %d 条路由格式无效，请带前缀长度", i+1))
		}
		routes[i] = p.Masked()
	}
	sort.Slice(routes, func(i, j int) bool {
		a, b := routes[i], routes[j]
		if a.Addr() == b.Addr() {
			return a.Bits() < b.Bits()
		}
		return a.Addr().Less(b.Addr())
	})
	var out []netip.Prefix
	for _, p := range routes {
		for len(out) > 0 {
			last := out[len(out)-1]
			if last.Contains(p.Addr()) {
				p = netip.Prefix{}
				break
			}
			if last.Bits() != p.Bits() || p.Bits() == 0 {
				break
			}
			parent := netip.PrefixFrom(p.Addr(), p.Bits()-1).Masked()
			if !parent.Contains(last.Addr()) {
				break
			}
			out = out[:len(out)-1]
			p = parent
		}
		if p.IsValid() {
			out = append(out, p)
		}
	}
	return out
}

func decimalIP(a netip.Addr) uint64 { v := a.As4(); return uint64(binary.BigEndian.Uint32(v[:])) }
func dotted(n uint64) string {
	var a [4]byte
	binary.BigEndian.PutUint32(a[:], uint32(n))
	return netip.AddrFrom4(a).String()
}
func masks(b int) (string, string) {
	m := net.CIDRMask(b, 32)
	return net.IP(m).String(), dotted((uint64(1) << (32 - b)) - 1)
}
func calcMask(s string) M {
	s = strings.TrimSpace(s)
	b, e := strconv.Atoi(strings.TrimPrefix(s, "/"))
	if e != nil {
		a, err := netip.ParseAddr(s)
		if err != nil || !a.Is4() {
			panic("请输入 /0–/32 或点分十进制掩码")
		}
		b, _ = net.IPMask(a.AsSlice()).Size()
		if b == 0 && a.String() != "0.0.0.0" {
			panic("子网掩码必须连续")
		}
	}
	if b < 0 || b > 32 {
		panic("前缀必须在 0–32 之间")
	}
	m, w := masks(b)
	return M{"前缀": fmt.Sprintf("/%d", b), "子网掩码": m, "反掩码": w, "地址总数": uint64(1) << (32 - b)}
}
func vlan(cidr, lines string, first int, gateway bool) [][]any {
	p, e := netip.ParsePrefix(strings.TrimSpace(cidr))
	if e != nil || !p.Addr().Is4() {
		panic("母网段需要 IPv4 CIDR")
	}
	type zone struct {
		name        string
		count, size uint64
		id          int
	}
	var zones []zone
	var reserve uint64
	if gateway {
		reserve = 1
	}
	names := map[string]bool{}
	for i, s := range strings.Split(lines, "\n") {
		f := strings.Fields(strings.NewReplacer(",", " ", "，", " ").Replace(s))
		if len(f) == 0 {
			continue
		}
		count, err := strconv.ParseUint(f[len(f)-1], 10, 32)
		name := strings.Join(f[:len(f)-1], " ")
		if err != nil || name == "" || names[name] || count == 0 || len(name) > 180 {
			panic(fmt.Sprintf("第 %d 行应填写唯一的区域名及正整数需求量", i+1))
		}
		names[name] = true
		zones = append(zones, zone{name, count, 1 << bits.Len64(count+1+reserve), first + len(zones)})
	}
	if len(zones) == 0 || first < 1 || first > 4094 || first+len(zones) > 4095 {
		panic("请填写区域，并确保全部 VLAN ID 在 1–4094 之间")
	}
	sort.SliceStable(zones, func(i, j int) bool { return zones[i].size > zones[j].size })
	start := decimalIP(p.Masked().Addr())
	limit := start + uint64(1)<<(32-p.Bits())
	var rows [][]any
	for _, z := range zones {
		end := start + z.size - 1
		if end >= limit {
			panic(fmt.Sprintf("母网段容量不足，无法分配 %s（需要 %d 个地址，剩余 %d）", z.name, z.size, limit-start))
		}
		gw := "—"
		if gateway {
			gw = dotted(start + 1)
		}
		b := 32 - bits.TrailingZeros64(z.size)
		mask, _ := masks(b)
		rows = append(rows, []any{z.name, z.id, z.count, fmt.Sprintf("%s/%d", dotted(start), b), mask, gw, dotted(start + 1 + reserve), dotted(end - 1), dotted(end), z.size - 2 - reserve - z.count})
		start = end + 1
	}
	return rows
}

func planNet(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Op, Text, Base string
		First          int
		Gateway        bool
	}
	decode(r, &q)
	if len(q.Text) > 2<<20 {
		panic("输入超过 2 MiB")
	}
	switch q.Op {
	case "ip":
		a, e := netip.ParseAddr(strings.TrimSpace(q.Text))
		if e != nil {
			panic("请输入有效的 IPv4 或 IPv6 地址")
		}
		jsonOut(w, M{"地址": a.String(), "地址类型": ipKind(a), "位数": a.BitLen(), "展开格式": a.StringExpanded()})
	case "mask":
		jsonOut(w, calcMask(q.Text))
	case "routes":
		jsonOut(w, aggregate(q.Text))
	case "vlan":
		jsonOut(w, vlan(q.Base, q.Text, q.First, q.Gateway))
	default:
		panic("未知计算类型")
	}
}
