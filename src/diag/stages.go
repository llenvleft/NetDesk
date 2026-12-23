package diag

import "fmt"

// Views belong to one snapshot. Never annotate the immutable capture headers
// or mix display-only fields into evidence sent to a model.
type packetView struct {
	packet
	Flow   int    `json:",omitempty"`
	Stage  string `json:",omitempty"`
	Repeat int    `json:",omitempty"`
	Zero   bool   `json:",omitempty"`
	Extra  string `json:",omitempty"`
}

type stream struct {
	id                                 int
	request, reply, established        *packet
	first, firstAck, second, secondAck *packet
	reset                              bool
}

func nextSeq(p *packet) uint32 {
	n := p.Seq + uint32(p.DataLen)
	if p.flags&syn != 0 {
		n++
	}
	if p.flags&fin != 0 {
		n++
	}
	return n
}

func confirms(p, prev *packet) bool {
	return prev != nil && p.flags&ack != 0 && pair(*p) == reverse(pair(*prev)) && p.Ack == nextSeq(prev)
}

func (s *stream) closing(v *packetView) {
	p := &v.packet
	if s.first == nil {
		if p.flags&fin != 0 {
			s.first = p
			v.Stage = "fin1"
		}
		return
	}
	// An ACK of FIN covers its data bytes and the FIN itself. A peer
	// may send its own FIN in that same segment or before acknowledging.
	if pair(*p) == pair(*s.first) {
		if p.flags&fin != 0 {
			if nextSeq(p) == nextSeq(s.first) {
				v.Stage, v.Repeat = "fin1", s.first.ID
			} else {
				v.Stage = "finOther"
			}
		}
		if confirms(p, s.second) && s.secondAck == nil && (p.Seq == nextSeq(s.first) || v.Repeat != 0) {
			s.secondAck = p
			if s.firstAck == nil || s.firstAck.ID > s.second.ID {
				v.Stage = "crossAck"
			} else {
				v.Stage = "fin4"
			}
		}
		return
	}
	if p.flags&fin != 0 {
		if s.second != nil {
			if nextSeq(p) == nextSeq(s.second) {
				v.Stage, v.Repeat = "fin3", s.second.ID
			} else {
				v.Stage = "finOther"
			}
		} else {
			s.second = p
			v.Stage = "fin3"
			if s.firstAck == nil {
				v.Stage = "crossFin"
			}
		}
	}
	if s.firstAck == nil && confirms(p, s.first) {
		s.firstAck = p
		switch {
		case p.flags&fin != 0:
			v.Stage = "fin23"
		case s.second != nil:
			v.Stage = "crossAck"
		default:
			v.Stage = "fin2"
		}
	}
}

func (s *stream) classify(v *packetView) {
	p := &v.packet
	switch {
	case p.flags&rst != 0:
		v.Stage = "reset"
		if s.established == nil && confirms(p, s.request) {
			v.Stage = "refused"
		}
		s.reset = true
	case p.flags&(syn|fin) == syn|fin:
		v.Stage = "invalid"
	case p.flags&(syn|ack) == syn:
		v.Stage = "syn"
		if s.request == nil {
			s.request = p
		} else {
			v.Repeat = s.request.ID
		}
	case p.flags&syn != 0:
		switch {
		case s.request == nil:
			v.Stage = "orphan"
		case !confirms(p, s.request):
			v.Stage = "mismatch"
		case s.reply == nil:
			s.reply = p
			v.Stage = "synack"
		case p.Seq == s.reply.Seq:
			v.Stage, v.Repeat = "synack", s.reply.ID
		default:
			v.Stage = "mismatch"
		}
	default:
		if s.established == nil && s.first == nil && confirms(p, s.reply) && p.Seq == nextSeq(s.request) {
			s.established = p
			v.Stage = "connected"
		}
		s.closing(v)
		if s.established == p && s.first == p {
			v.Stage = "connectedFin"
		}
		v.Zero = p.Window == 0 && p.flags&(ack|fin) == ack
	}
}

type seenSegment struct {
	segment
	flow int
}

func describeRows(rows []packet) ([]packetView, []string) {
	view := make([]packetView, len(rows))
	streams := map[endpoint]*stream{}
	var flows []*stream
	segments := map[seenSegment]*packet{}
	var complete, pending, rejected, resets, synRetries, repeats, failures, notFound, closed, partial, merged int
	for i, p := range rows {
		v := &view[i]
		v.packet = p
		switch p.Proto {
		case "DNS":
			v.Extra = fmt.Sprintf("ID 0x%04X", p.id)
			if p.dnsError != 0 {
				failures++
				if p.dnsError == 3 {
					notFound++
				}
			}
		case "ICMP", "ICMPv6":
			if p.echoReply || p.echoRequest {
				label := "回显请求"
				if p.echoReply {
					label = "回显应答"
				}
				v.Extra = fmt.Sprintf("%s · ID %d · Seq %d", label, p.id, p.echoSeq)
			} else if p.unreachable {
				v.Extra = "目的不可达"
			}
		case "TCP":
			k := pair(p)
			s := streams[k]
			fresh := p.flags&(syn|ack|rst|fin) == syn
			if s == nil || s.reset || (fresh && (s.request == nil || s.established != nil || s.first != nil || pair(*s.request) != k || s.request.Seq != p.Seq)) {
				s = &stream{id: p.ID}
				streams[k], streams[reverse(k)] = s, s
				flows = append(flows, s)
			}
			v.Flow = s.id
			s.classify(v)
			if v.Stage == "syn" && v.Repeat != 0 {
				synRetries++
			}
			if p.flags&rst != 0 {
				resets++
			}
			if p.DataLen > 0 && p.flags&(syn|rst|fin) == 0 {
				key := seenSegment{segment{k, p.Seq, p.DataLen}, s.id}
				if last := segments[key]; last != nil && p.Micros >= last.Micros && p.Micros-last.Micros <= 60000000 {
					v.Repeat = last.ID
					repeats++
				}
				segments[key] = &v.packet
			}
		}
	}
	for _, s := range flows {
		if s.request != nil {
			switch {
			case s.established != nil:
				complete++
			case s.reset:
				rejected++
			default:
				pending++
			}
		}
		if s.first != nil {
			if s.firstAck != nil && s.secondAck != nil {
				closed++
				if s.firstAck == s.second {
					merged++
				}
			} else {
				partial++
			}
		}
	}
	var notes []string
	if complete+pending+rejected > 0 {
		notes = append(notes, fmt.Sprintf("TCP 握手完整 %d 次，未见完整握手 %d 次，期间出现复位 %d 次。", complete, pending, rejected))
	}
	if closed+partial > 0 {
		notes = append(notes, fmt.Sprintf("TCP 双向关闭完整 %d 次（含合并挥手 %d 次），仅见部分关闭过程 %d 次。", closed, merged, partial))
	}
	if pending+partial > 0 {
		notes = append(notes, "缓存边界、抓包条件或单向采集可能使步骤不全，不能据此判定丢包。")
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
		notes = append(notes, "当前缓存中未见完整握手、挥手、复位、疑似重传或 DNS 错误应答。")
	}
	return view, notes
}
