package diag

import (
	"cmp"
	"fmt"
	"net"
	"slices"
	"strconv"
)

func pair(p packet) endpoint      { return endpoint{p.Src, p.Dst, p.SP, p.DP} }
func reverse(k endpoint) endpoint { return endpoint{k.dst, k.src, k.dp, k.sp} }
func addr(host string, port uint16) string {
	if port == 0 {
		return host
	}
	return net.JoinHostPort(host, strconv.Itoa(int(port)))
}
func path(p *packet) string        { return addr(p.Src, p.SP) + " → " + addr(p.Dst, p.DP) }
func elapsed(a, b *packet) float64 { return float64(b.Micros-a.Micros) / 1000 }

type attempt struct {
	first, last, reply, final, reject *packet
	count                             int
}
type transaction struct {
	endpoint
	id, seq uint16
}
type observation struct {
	n       int
	example *packet
}

func (o *observation) add(p *packet) {
	o.n++
	if o.example == nil {
		o.example = p
	}
}

type timing struct {
	count         int
	first, second *packet
	max           float64
}

func (t *timing) sample(a, b *packet) {
	ms := elapsed(a, b)
	if ms < 0 {
		return
	}
	if t.count == 0 || ms > t.max {
		t.max = ms
		t.first = a
		t.second = b
	}
	t.count++
}

type survey struct {
	attempts                                                        []*attempt
	open                                                            map[endpoint]*attempt
	segments                                                        map[segment]*packet
	queries, echoes                                                 map[transaction]*packet
	tcp, udp, dns, icmp, arp                                        int
	retries, complete, reject, pending, half                        int
	repeat, reset, zero, fin, dnsError, nx, unreachable, arpRequest observation
	prior                                                           *packet
	handshake, dnsTime, pingTime                                    timing
	dnsQueries, pings                                               int
	silent, partial, success, denied, retried                       *attempt
}

func newSurvey() *survey {
	return &survey{open: map[endpoint]*attempt{}, segments: map[segment]*packet{}, queries: map[transaction]*packet{}, echoes: map[transaction]*packet{}}
}
func (d *survey) see(p *packet) {
	k := pair(*p)
	rev := reverse(k)
	switch p.Proto {
	case "TCP":
		d.tcp++
		switch {
		case p.flags&rst != 0:
			d.reset.add(p)
			if a := d.open[rev]; a != nil && p.flags&ack != 0 && p.Ack == a.first.Seq+1 {
				a.reject = p
				delete(d.open, rev)
			}
			if a := d.open[k]; a != nil && a.reply != nil && p.Seq == a.first.Seq+1 {
				a.reject = p
				delete(d.open, k)
			}
			return
		case p.flags&(syn|ack) == syn:
			a := d.open[k]
			if a != nil && a.first.Seq == p.Seq {
				d.retries++
				a.count++
				a.last = p
			} else {
				a = &attempt{first: p, last: p, count: 1}
				d.attempts = append(d.attempts, a)
				d.open[k] = a
			}
		case p.flags&(syn|ack) == syn|ack:
			if a := d.open[rev]; a != nil && p.Ack == a.first.Seq+1 && a.reply == nil {
				a.reply = p
			}
		case p.flags&ack != 0:
			if a := d.open[k]; a != nil && a.reply != nil && p.Seq == a.first.Seq+1 && p.Ack == a.reply.Seq+1 {
				a.final = p
				delete(d.open, k)
			}
			if p.Window == 0 && p.flags&1 == 0 {
				d.zero.add(p)
			}
		}
		if p.flags&1 != 0 {
			d.fin.add(p)
		}
		if p.DataLen > 0 && p.flags&syn == 0 {
			key := segment{k, p.Seq, p.DataLen}
			if old := d.segments[key]; old != nil && p.Micros >= old.Micros && p.Micros-old.Micros <= 60000000 {
				if d.repeat.n == 0 {
					d.prior = old
				}
				d.repeat.add(p)
			}
			d.segments[key] = p
		}
	case "DNS":
		d.dns++
		if p.Info == "查询" {
			d.dnsQueries++
			key := transaction{k, p.id, 0}
			if d.queries[key] == nil {
				d.queries[key] = p
			}
		} else {
			key := transaction{rev, p.id, 0}
			if q := d.queries[key]; q != nil {
				d.dnsTime.sample(q, p)
				delete(d.queries, key)
			}
			if p.dnsError != 0 {
				d.dnsError.add(p)
			}
			if p.dnsError == 3 {
				d.nx.add(p)
			}
		}
	case "UDP":
		d.udp++
	case "ICMP", "ICMPv6":
		d.icmp++
		if p.unreachable {
			d.unreachable.add(p)
		}
		if p.echoRequest {
			d.pings++
			d.echoes[transaction{k, p.id, p.echoSeq}] = p
		} else if p.echoReply {
			key := transaction{rev, p.id, p.echoSeq}
			if q := d.echoes[key]; q != nil {
				d.pingTime.sample(q, p)
				delete(d.echoes, key)
			}
		}
	case "ARP":
		d.arp++
		if p.Info == "请求" {
			d.arpRequest.add(p)
		}
	}
}
func (d *survey) classify() {
	for _, v := range d.attempts {
		if v.count > 1 && (d.retried == nil || d.retried.count < v.count) {
			d.retried = v
		}
		switch {
		case v.final != nil:
			d.complete++
			if d.success == nil {
				d.success = v
			}
			d.handshake.sample(v.first, v.final)
		case v.reject != nil:
			d.reject++
			if d.denied == nil {
				d.denied = v
			}
		case v.reply != nil:
			d.half++
			if d.partial == nil {
				d.partial = v
			}
		default:
			d.pending++
			if d.silent == nil || d.silent.count < v.count {
				d.silent = v
			}
		}
	}
}
func (a *answer) add(level, title, fact, next string, packets ...*packet) {
	item := finding{Level: level, Title: title, Fact: fact, Next: next}
	for _, p := range packets {
		if p != nil && !slices.ContainsFunc(item.Evidence, func(x packet) bool { return x.ID == p.ID }) {
			item.Evidence = append(item.Evidence, *p)
		}
	}
	a.Findings = append(a.Findings, item)
}

func (d *survey) connections(a *answer, f focus) {
	n := len(d.attempts)
	if n == 0 {
		return
	}
	detail := fmt.Sprintf("共 %d 次建连尝试，完整握手 %d 次，重复 SYN %d 次。", n, d.complete, d.retries)
	if d.half > 0 {
		detail += fmt.Sprintf("另有 %d 次收到 SYN-ACK 后未匹配到第三次 ACK。", d.half)
	}
	if d.reject > 0 {
		detail += fmt.Sprintf("握手阶段关联复位 %d 次。", d.reject)
	}
	title, level := "可见 TCP 三次握手", "info"
	next := "建连成功只说明传输层已建立。若业务仍慢，按相同时间和连接核对请求处理日志。"
	var evidence []*packet
	switch {
	case d.pending > 0:
		title, level = fmt.Sprintf("%d/%d 次 TCP 建连未见匹配的 SYN-ACK 或复位", d.pending, n), "warn"
		v := d.silent
		detail += fmt.Sprintf("未见匹配应答的尝试占 %.1f%%，不能换算为线路丢包率。%s 可见 %d 个同序号 SYN", 100*float64(d.pending)/float64(n), path(v.first), v.count)
		if v.count > 1 && elapsed(v.first, v.last) >= 0 {
			detail += fmt.Sprintf("，首末间隔 %.3f 秒", elapsed(v.first, v.last)/1000)
		}
		detail += fmt.Sprintf("。对应 SYN-ACK 的确认号应为 %d。", v.first.Seq+1)
		evidence = append(evidence, v.first, v.last)
		next = "在客户端和目标侧同步抓取双向流量，按端口、序号和时间核对 SYN 到达、SYN-ACK 发出及返回的位置。检查监听队列、策略丢弃计数和回程路径。"
		// Compare like-for-like at the closest observed time. Never compare
		// successes on unrelated services to infer intermittent reachability.
		successes := map[endpoint]*attempt{}
		var good, bad *attempt
		var gap int64
		for _, v := range d.attempts {
			p := v.first
			k := endpoint{p.Src, p.Dst, 0, p.DP}
			if v.final != nil {
				successes[k] = v
				continue
			}
			g := successes[k]
			if g != nil && v.reply == nil && v.reject == nil {
				dt := p.Micros - g.first.Micros
				if dt >= 0 && (good == nil || dt < gap) {
					good, bad, gap = g, v, dt
				}
			}
		}
		if good != nil && gap < 1000000 {
			detail += fmt.Sprintf(" 同一客户端到 %s 的两次尝试相隔 %.3f ms，源端口 %d 握手成功，%d 未见应答。问题集中在部分新连接的应答阶段，不支持服务持续离线的判断。", addr(good.first.Dst, good.first.DP), float64(gap)/1000, good.first.SP, bad.first.SP)
			evidence = append(evidence, good.first, good.reply, good.final, bad.first)
		}
	case d.reject > 0:
		title, level = "握手阶段观察到 TCP 复位", "warn"
		evidence = append(evidence, d.denied.first, d.denied.reject)
		next = "先确认复位报文方向和 ACK，再对照监听端口、策略日志与中间设备的代答记录。"
	case d.half > 0:
		title, level = "已见 SYN-ACK，缺少完成握手的 ACK", "warn"
		evidence = append(evidence, d.partial.first, d.partial.reply)
		next = "从客户端确认是否收到 SYN-ACK、是否发回最终 ACK，并检查非对称路由和抓包结束时间。"
	default:
		evidence = append(evidence, d.success.first, d.success.reply, d.success.final)
	}
	if d.pending > 0 && d.complete == 0 && d.half == 0 && d.reject == 0 {
		detail += " 没有成功建连作对照，优先确认是否采集了回程流量。"
	}
	if f.proxy && (d.pending+d.reject+d.half) > 0 {
		next = "若抓包点是网闸外端，请先查外端代理任务命中、单源新建速率、半连接限制和监听队列的同期计数。分开核对代理前后两段 TCP，确认是否等待后端就绪再应答。"
	}
	if f.ha && d.complete < n {
		next += " 对齐主备时钟，对照切换记录、业务 IP 归属、邻居表和两侧交换机镜像，确认应答是否从另一端口发出。"
	}
	a.add(level, title, detail, next, evidence...)
}
func (d *survey) conclude(a *answer, f focus) {
	d.classify()
	d.connections(a, f)
	a.Missing = len(d.attempts) - d.complete
	for _, v := range d.attempts {
		if v.final != nil {
			continue
		}
		reason := "未见匹配应答"
		if v.reject != nil {
			reason = "收到复位"
		} else if v.reply != nil {
			reason = "缺少第三次 ACK"
		}
		a.Incomplete = append(a.Incomplete, incomplete{*v.first, v.count, reason})
		if len(a.Incomplete) == 100 {
			break
		}
	}
	if d.reset.n > 0 {
		p := d.reset.example
		a.add("warn", fmt.Sprintf("观察到 %d 个 TCP 复位包", d.reset.n), fmt.Sprintf("首个可见 RST 方向为 %s，其中握手阶段可关联的复位共 %d 次。仅凭源地址不能断定由该主机应用发起。", path(p), d.reject), "将复位时间与应用退出、空闲超时、代理回收及防火墙会话日志比对。", p)
	} else if f.topic == "reset" && d.tcp > 0 {
		fact := fmt.Sprintf("未见 RST，观察到 %d 个 FIN。", d.fin.n)
		if p := d.fin.example; p != nil {
			fact += "首个可见 FIN 方向为 " + path(p) + "，表示该方向请求结束发送，不等于异常中断。"
		}
		a.add("info", "匹配范围未见 TCP 复位", fact, "核对双方 FIN/ACK、最后一次业务请求及超时日志。中途开始或提前结束的抓包可能看不到断开。", d.fin.example)
	}
	if d.retries > 0 || d.repeat.n > 0 || f.topic == "loss" && d.tcp > 0 {
		fact := fmt.Sprintf("重复 SYN %d 次，60 秒内同方向、同序号且等长的数据段重复 %d 次。", d.retries, d.repeat.n)
		var evidence []*packet
		if v := d.retried; v != nil {
			evidence = append(evidence, v.first, v.last)
			fact += fmt.Sprintf("重试最多的一组来自 %s，共 %d 次发送。", addr(v.first.Src, v.first.SP), v.count)
		}
		level := "info"
		if d.retries+d.repeat.n > 0 {
			level = "warn"
		}
		a.add(level, "TCP 重试与重复数据段", fact+"重传、镜像重复采集和确认包在反向路径丢失均可能产生类似现象。", "比对两端同一序号的数据与 ACK 到达时间，同时查看抓包丢弃计数和接口错误。不要将重复次数直接当作丢包数。", append(evidence, d.prior, d.repeat.example)...)
	}
	if d.zero.n > 0 {
		p := d.zero.example
		a.add("warn", "接收方通告 TCP 零窗口", fmt.Sprintf("共 %d 个零窗口 ACK，首个由 %s 发出。对向发送可能暂停。", d.zero.n, addr(p.Src, p.SP)), "排查该端应用读取速度、缓冲区、CPU 与代理转发阻塞，核对窗口重新打开的时间。", p)
	}
	if t := d.handshake; t.count > 0 {
		a.add("info", "TCP 建连耗时", fmt.Sprintf("按首个 SYN 到第三次握手 ACK 统计 %d 组，最长 %.3f ms，方向为 %s。", t.count, t.max, path(t.first)), "耗时可能包含 SYN 重试和客户端调度。对照同一业务的正常时段，区分建连耗时与应用响应时间。", t.first, t.second)
	}
	if d.dns > 0 {
		fact := fmt.Sprintf("观察到 %d 个 UDP DNS 查询、%d 个错误响应，其中 NXDOMAIN（域名不存在）%d 个，%d 组查询在范围内未匹配响应。", d.dnsQueries, d.dnsError.n, d.nx.n, len(d.queries))
		if t := d.dnsTime; t.count > 0 {
			fact += fmt.Sprintf("按事务 ID 和双向地址端口配对，最长响应 %.3f ms。", t.max)
		}
		level, title := "info", "DNS 查询与应答"
		if d.dnsError.n > 0 || len(d.queries) > 0 {
			level, title = "warn", "DNS 有错误或未匹配应答"
		}
		a.add(level, title, fact, "核对客户端 DNS 服务器与分区解析。RCODE 3 优先核对名称和记录，RCODE 2 核查递归与上游可达性。未配对也可能是抓包结束过早。", d.dnsError.example, d.nx.example, d.dnsTime.first, d.dnsTime.second)
	}
	if d.icmp > 0 {
		fact := fmt.Sprintf("回显请求 %d 个，按地址、标识和序号匹配到 %d 个回复，另见 %d 个目标不可达报文。", d.pings, d.pingTime.count, d.unreachable.n)
		if d.pingTime.count > 0 {
			fact += fmt.Sprintf("最长往返 %.3f ms。", d.pingTime.max)
		}
		level := "info"
		if d.unreachable.n > 0 || d.pingTime.count < d.pings {
			level = "warn"
		}
		a.add(level, "ICMP 回显与不可达", fact, "核对不可达代码、回程路由及 ICMP 限速。未匹配的回复可能在采集范围之外，不能代表业务丢包。", d.unreachable.example, d.pingTime.first, d.pingTime.second)
	}
	if d.udp > 0 && (len(a.Findings) == 0 || f.protocol == "UDP") {
		a.add("info", "UDP 需要结合应用协议判断", fmt.Sprintf("采集到 %d 个非 DNS 的 UDP 包。UDP 无通用握手，静默不能证明端口关闭。", d.udp), "核对应用事务号、超时日志和两端同一时段的请求及响应。")
	}
	if d.arp > 0 && (len(a.Findings) == 0 || f.protocol == "ARP") {
		a.add("info", "ARP 请求与应答", fmt.Sprintf("共 %d 个 ARP 包，其中 %d 个请求。", d.arp, d.arpRequest.n), "请结合业务 IP 的邻居表、交换机 MAC 表和主备切换时间判断地址归属。", d.arpRequest.example)
	}
	rank := func(x finding) int {
		switch f.topic {
		case "reset":
			if contains(x.Title, "个 TCP 复位包", "未见 TCP 复位") {
				return 0
			}
		case "slow":
			if contains(x.Title, "零窗口") || x.Level == "warn" && contains(x.Title, "DNS") {
				return 0
			}
			if contains(x.Title, "耗时", "DNS", "ICMP") {
				return 2
			}
		case "loss":
			if contains(x.Title, "建连未见", "ICMP") {
				return 0
			}
			if contains(x.Title, "重试") {
				return 1
			}
		case "connect":
			if contains(x.Title, "握手", "建连未见", "SYN") {
				return 0
			}
		}
		if x.Level == "warn" {
			return 3
		}
		return 4
	}
	slices.SortStableFunc(a.Findings, func(x, y finding) int { return cmp.Compare(rank(x), rank(y)) })
	a.Summary = "现有包头不足以定位故障"
	if len(a.Findings) > 0 {
		a.Summary = a.Findings[0].Title
	}
	if d.tcp > 0 && len(d.attempts) == 0 {
		a.Limit += "未见初始 SYN，无法还原完整建连过程。"
	}
	if len(a.Findings) == 0 {
		a.Limit += "请提供业务端口、故障时段和抓包位置，尽量覆盖完整的请求与响应。"
	}
	if f.topic == "slow" && d.zero.n == 0 && d.handshake.count == 0 && d.dnsTime.count == 0 && d.pingTime.count == 0 {
		a.Limit += "缺少可配对的计时样本，请核对请求的开始时间、首字节时间和服务端耗时。"
	}
	a.Limit += "单点抓包可能只看到单向流量，无法独立确定丢包位置或线路丢包率。"
}
