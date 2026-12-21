package diag

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"strings"
)

// Packet data never enters JSON. Decode only fixed headers. In particular,
// don't follow DNS names or hand untrusted content to application decoders.
type packet struct {
	ID                                  int
	Time, Micros                        int64
	Length, Saved                       int
	Src, Dst, Proto, Info               string
	SP, DP                              uint16
	TTL                                 uint8
	Seq, Ack                            uint32
	DataLen                             int
	Window                              uint16
	id, echoSeq                         uint16
	echoRequest, echoReply, unreachable bool
	flags                               uint8
	dnsError                            uint8
}

const (
	syn = 2
	rst = 4
	ack = 16
)

var be = binary.BigEndian

func (p *packet) decode(link uint32, b []byte) {
	p.Proto = "其他"
	var typ uint16
	switch link {
	case 1: // Ethernet
		if len(b) < 14 {
			return
		}
		typ, b = be.Uint16(b[12:]), b[14:]
		for (typ == 0x8100 || typ == 0x88a8) && len(b) >= 4 {
			typ, b = be.Uint16(b[2:]), b[4:]
		}
	case 113: // Linux cooked
		if len(b) < 16 {
			return
		}
		typ, b = be.Uint16(b[14:]), b[16:]
	case 276:
		if len(b) < 20 {
			return
		}
		typ, b = be.Uint16(b), b[20:]
	case 0, 108: // BSD loopback
		if len(b) < 4 {
			return
		}
		b = b[4:]
	case 12, 101, 228, 229: // raw IP
	default:
		return
	}
	if typ == 0x0806 && len(b) >= 28 && be.Uint16(b[2:]) == 0x800 && b[4] == 6 && b[5] == 4 {
		p.Proto = "ARP"
		p.Src, p.Dst = address(b[14:18]), address(b[24:28])
		p.Info = map[uint16]string{1: "请求", 2: "应答"}[be.Uint16(b[6:])]
		return
	}
	if len(b) == 0 || (typ != 0 && typ != 0x800 && typ != 0x86dd) {
		return
	}
	var proto byte
	var size int
	switch b[0] >> 4 {
	case 4:
		if len(b) < 20 || typ == 0x86dd {
			return
		}
		n := int(b[0]&15) * 4
		size = int(be.Uint16(b[2:])) - n
		if n < 20 || len(b) < n || size < 0 {
			return
		}
		p.Proto = "IPv4"
		p.Src, p.Dst = address(b[12:16]), address(b[16:20])
		p.TTL, proto = b[8], b[9]
		if be.Uint16(b[6:])&0x3fff != 0 {
			p.Info = "IP 分片"
			return
		}
		b = b[n:]
	case 6:
		if len(b) < 40 || typ == 0x800 {
			return
		}
		p.Proto = "IPv6"
		p.Src, p.Dst = address(b[8:24]), address(b[24:40])
		size = int(be.Uint16(b[4:]))
		p.TTL, proto = b[7], b[6]
		b = b[40:]
		for proto == 0 || proto == 43 || proto == 60 {
			if len(b) < 2 {
				return
			}
			n := 8 * (int(b[1]) + 1)
			if len(b) < n || n > size {
				return
			}
			size -= n
			proto, b = b[0], b[n:]
		}
		if proto == 44 {
			p.Info = "IP 分片"
			return
		}
	default:
		return
	}
	b = b[:min(len(b), size)]
	switch proto {
	case 1, 58:
		p.Proto = "ICMP"
		if proto == 58 {
			p.Proto = "ICMPv6"
		}
		if len(b) >= 2 {
			p.Info = fmt.Sprintf("类型 %d · 代码 %d", b[0], b[1])
			p.unreachable = proto == 1 && b[0] == 3 || proto == 58 && b[0] == 1
			if len(b) >= 8 && b[1] == 0 {
				p.echoRequest = proto == 1 && b[0] == 8 || proto == 58 && b[0] == 128
				p.echoReply = proto == 1 && b[0] == 0 || proto == 58 && b[0] == 129
				p.id, p.echoSeq = be.Uint16(b[4:]), be.Uint16(b[6:])
			}
		}
	case 6:
		if len(b) < 20 {
			return
		}
		n := int(b[12]>>4) * 4
		if n < 20 || n > size || n > len(b) {
			return
		}
		p.Proto = "TCP"
		p.SP, p.DP = be.Uint16(b), be.Uint16(b[2:])
		p.Seq, p.Ack = be.Uint32(b[4:]), be.Uint32(b[8:])
		p.DataLen = size - n
		p.flags = b[13]
		p.Window = be.Uint16(b[14:])
		var flags []string
		for i, name := range []string{"FIN", "SYN", "RST", "PSH", "ACK", "URG", "ECE", "CWR"} {
			if p.flags&(1<<i) != 0 {
				flags = append(flags, name)
			}
		}
		p.Info = strings.Join(flags, ", ")
	case 17:
		if len(b) < 8 || be.Uint16(b[4:]) < 8 || int(be.Uint16(b[4:])) > size {
			return
		}
		p.Proto = "UDP"
		p.SP, p.DP = be.Uint16(b), be.Uint16(b[2:])
		if (p.SP == 53 || p.DP == 53) && len(b) >= 20 && be.Uint16(b[4:]) >= 20 {
			p.Proto = "DNS"
			p.id = be.Uint16(b[8:])
			p.Info = "查询"
			if b[10]&128 != 0 {
				p.dnsError = b[11] & 15
				p.Info = fmt.Sprintf("应答 · RCODE %d", p.dnsError)
			}
		}
	}
}

func address(b []byte) string {
	a, _ := netip.AddrFromSlice(b)
	return a.String()
}

type endpoint struct {
	src, dst string
	sp, dp   uint16
}
type opening struct {
	client, server uint32
	replied        bool
}
type segment struct {
	endpoint
	seq  uint32
	size int
}

func advise(rows []packet) []string {
	var complete, pending, rejected, resets, synRetries, repeats, failures, notFound int
	handshakes := make(map[endpoint]opening)
	segments := make(map[segment]int64)
	for _, p := range rows {
		if p.dnsError != 0 {
			failures++
			if p.dnsError == 3 {
				notFound++
			}
		}
		if p.Proto != "TCP" {
			continue
		}
		key := endpoint{p.Src, p.Dst, p.SP, p.DP}
		rev := endpoint{p.Dst, p.Src, p.DP, p.SP}
		switch {
		case p.flags&rst != 0:
			resets++
			if _, ok := handshakes[rev]; ok {
				rejected++
			}
			delete(handshakes, key)
			delete(handshakes, rev)
		case p.flags&(syn|ack) == syn:
			if h, ok := handshakes[key]; ok && h.client == p.Seq {
				synRetries++
			} else {
				handshakes[key] = opening{client: p.Seq}
			}
		case p.flags&(syn|ack) == syn|ack:
			if h, ok := handshakes[rev]; ok && p.Ack == h.client+1 {
				h.server, h.replied = p.Seq, true
				handshakes[rev] = h
			}
		case p.flags&ack != 0:
			if h, ok := handshakes[key]; ok && h.replied && p.Ack == h.server+1 && p.Seq == h.client+1 {
				complete++
				delete(handshakes, key)
			}
		}
		if p.DataLen > 0 && p.flags&(syn|rst) == 0 {
			k := segment{key, p.Seq, p.DataLen}
			if last, ok := segments[k]; ok && p.Time >= last && p.Time-last <= 60000 {
				repeats++
			}
			segments[k] = p.Time
		}
	}
	pending = len(handshakes)
	var notes []string
	if complete+pending+rejected > 0 {
		notes = append(notes, fmt.Sprintf("TCP 握手完整 %d 次，未见完整握手 %d 次，收到复位 %d 次。", complete, pending, rejected))
	}
	if pending > 0 {
		notes = append(notes, "请确认抓包覆盖了整个连接过程，并核对反向路由和服务端应答。")
	}
	if resets > 0 {
		notes = append(notes, fmt.Sprintf("检测到 %d 个 RST 包，核对目标端口是否监听及防火墙策略。", resets))
	}
	if synRetries+repeats > 0 {
		notes = append(notes, fmt.Sprintf("重复 SYN %d 次，60 秒内同方向、同序号且等长的数据段重复 %d 次。可能存在重传、丢包或重复采集，建议对照两端记录。", synRetries, repeats))
	}
	if failures > 0 {
		notes = append(notes, fmt.Sprintf("UDP DNS 错误应答 %d 次，其中域名不存在 %d 次。核对域名和 DNS 服务器。", failures, notFound))
	}
	if len(notes) == 0 && len(rows) > 0 {
		notes = append(notes, "当前缓存中未见完整握手、复位、疑似重传或 DNS 错误应答。")
	}
	return notes
}
