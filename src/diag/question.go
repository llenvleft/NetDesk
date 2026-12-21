package diag

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type question struct {
	Revision uint64
	Turns    []string
	Model    string
}
type focus struct {
	start, end      int
	period          string
	ips             []string
	ports           []uint16
	protocol, topic string
	proxy, ha       bool
	anchor          int
}
type finding struct {
	Title, Fact, Next, Level string
	Evidence                 []packet
}
type incomplete struct {
	First  packet
	Count  int
	Reason string
}
type answer struct {
	Incomplete                          []incomplete
	Missing                             int
	Summary, Scope, Limit               string
	Matched, Analyzed, Total, Truncated int
	Findings                            []finding
}

func contains(s string, terms ...string) bool {
	for _, t := range terms {
		if strings.Contains(s, t) {
			return true
		}
	}
	return false
}

var dotted = regexp.MustCompile(`^[0-9]+[.][0-9]+[.][0-9]+[.][0-9]+$`)
var addressToken = regexp.MustCompile("[0-9a-fA-F:.]+")
var portToken = regexp.MustCompile("(?i)(?:端口(?:号)?|port|tcp|udp|[:：])(?:为|是|号|的|为：)?[ ：:/-]*([0-9]{1,10})|(?:^|[^0-9.])([0-9]{1,10}) *(?:的|这个|号|这条)? *(?:源|目的|目标|服务)?端口")
var byNumber = regexp.MustCompile("(?:#|第|包号)[ ]*([0-9]{1,9})[ ]*(?:号包|个包|帧|包)?")
var clockText = regexp.MustCompile("[0-9]{1,2}:[0-9]{2}:[0-9]{2}(?:[.][0-9]+)?")
var barePort = regexp.MustCompile("^[ ]*([1-9][0-9]{1,4})[ ]*(?:呢|怎么样|为什么|不通|连不上|如何|[?？]|$)")

func parseFocus(turns []string) (focus, error) {
	var f focus
	for _, turn := range turns {
		s := strings.ToLower(strings.TrimSpace(turn))
		if contains(s, "全部流量", "全局", "全部端口", "清除筛选", "不限制", "重新分析", "所有连接", "整个抓包") {
			f = focus{}
		}
		if contains(s, "网闸", "代理", "proxy") {
			f.proxy = true
		}
		if contains(s, "主备", "双机", "切换", "高可用") {
			f.ha = true
		}
		var ips []string
		var ports []uint16
		// Parse addresses before numeric ports so octets cannot become filters.
		badAddress := false
		// Resolve addresses first, keeping clock values out of IPv6 tokens.
		s = addressToken.ReplaceAllStringFunc(s, func(v string) string {
			raw := strings.Trim(v, ".")
			if strings.Count(raw, ":") == 1 {
				raw, _, _ = strings.Cut(raw, ":")
			}
			if ip, err := netip.ParseAddr(raw); err == nil {
				if !slices.Contains(ips, ip.String()) {
					ips = append(ips, ip.String())
				}
				return strings.Replace(v, raw, " ", 1)
			}
			if dotted.MatchString(raw) {
				badAddress = true
			}
			return v
		})
		times := clockText.FindAllString(s, -1)
		if len(times) > 2 {
			return f, errors.New("一次最多指定一个时间段")
		}
		if len(times) > 0 {
			f.period = strings.Join(times, " 至 ")
			for i, txt := range times {
				at, err := time.Parse("15:04:05", txt)
				if err != nil {
					return f, errors.New("时间请使用时:分:秒，如 19:59:40")
				}
				seconds := at.Hour()*3600 + at.Minute()*60 + at.Second()
				if i == 0 {
					f.start = seconds
				}
				f.end = seconds
			}
			s = clockText.ReplaceAllString(s, " ")
		}
		if badAddress {
			return f, errors.New("请核对问题中的 IPv4 地址")
		}
		if len(ips) > 2 {
			return f, errors.New("一次可指定一个或两个 IP 地址")
		}
		if len(ips) > 0 {
			f.ips = ips
			f.anchor = 0
		}
		if m := byNumber.FindStringSubmatch(s); len(m) > 0 && (contains(s, "#", "包号", "帧", "个包", "号包") || strings.Contains(s, m[1]+"包")) {
			f.period = ""
			f.anchor, _ = strconv.Atoi(m[1])
			if f.anchor == 0 {
				return f, errors.New("包号从 1 开始")
			}
			f.ips = nil
			f.ports = nil
			f.protocol = ""
		}
		matches := portToken.FindAllStringSubmatch(s, -1)
		if m := barePort.FindStringSubmatch(s); len(m) > 0 {
			matches = append(matches, []string{"", m[1], ""})
		}
		for _, m := range matches {
			x, e := strconv.ParseUint(m[1]+m[2], 10, 16)
			if e != nil || x == 0 {
				return f, errors.New("端口需要在 1 到 65535 之间")
			}
			if !slices.Contains(ports, uint16(x)) {
				ports = append(ports, uint16(x))
			}
		}
		if len(ports) > 16 {
			return f, errors.New("一次最多指定 16 个端口")
		}
		if len(ports) > 0 {
			f.ports = ports
			f.anchor = 0
		}
		switch {
		case contains(s, "dns", "解析", "域名", "nxdomain"):
			f.topic = "dns"
		case contains(s, "ping", "icmp", "回显"):
			f.topic = "icmp"
		case contains(s, "rst", "复位", "谁断", "断开", "掉线", "断线", "重置", "断连", "中断", "fin包"):
			f.topic = "reset"
		case contains(s, "慢", "延时", "延迟", "卡顿", "卡住", "窗口", "耗时", "rtt", "性能", "卡死"):
			f.topic = "slow"
		case contains(s, "重传", "丢包", "丢了", "丢失", "重试", "丢弃", "掉包", "loss"):
			f.topic = "loss"
		case contains(s, "连接", "握手", "不通", "超时", "建连", "不上", "syn", "拒绝", "打不开", "访问不了"):
			f.topic = "connect"
		case contains(s, "哪些异常", "总览", "所有问题", "总体"):
			f.topic = ""
		}
		proto := ""
		switch {
		case contains(s, "dns", "解析", "域名", "nxdomain"):
			proto = "DNS"
		case contains(s, "ping", "icmp", "回显"):
			proto = "ICMP"
		case contains(s, "tcp", "syn", "rst", "握手", "零窗口", "复位", "断开", "重置"):
			proto = "TCP"
		case contains(s, "udp"):
			proto = "UDP"
		case contains(s, "arp"):
			proto = "ARP"
		}
		if proto != "" {
			if proto != f.protocol && len(ports) == 0 && ((proto == "DNS" || proto == "ICMP" || proto == "ARP") || f.protocol == "DNS" || f.protocol == "ICMP" || f.protocol == "ARP") {
				f.ports = nil
			}
			if f.protocol != "" && proto != f.protocol {
				f.anchor = 0
			}
			f.protocol = proto
		}
	}
	return f, nil
}

func (f focus) includes(p packet) bool {
	if f.period != "" {
		h, m, sec := time.UnixMilli(p.Time).Local().Clock()
		n := h*3600 + m*60 + sec
		if (f.start <= f.end && (n < f.start || n > f.end)) || (f.start > f.end && n < f.start && n > f.end) {
			return false
		}
	}
	for _, ip := range f.ips {
		if p.Src != ip && p.Dst != ip {
			return false
		}
	}
	if len(f.ports) > 0 && !slices.Contains(f.ports, p.SP) && !slices.Contains(f.ports, p.DP) {
		return false
	}
	return f.protocol == "" || p.Proto == f.protocol || f.protocol == "UDP" && p.Proto == "DNS" || f.protocol == "ICMP" && p.Proto == "ICMPv6"
}
func (f focus) label() string {
	parts := slices.Clone(f.ips)
	if f.period != "" {
		parts = append(parts, "本地时间 "+f.period+"（按秒）")
	}
	if f.protocol != "" {
		parts = append(parts, f.protocol)
	}
	if len(f.ports) > 0 {
		parts = append(parts, "端口 "+strings.Trim(fmt.Sprint(f.ports), "[]"))
	}
	if f.anchor > 0 {
		parts = append(parts, fmt.Sprintf("#%d 所在双向流", f.anchor))
	}
	if len(parts) == 0 {
		return "全部包头"
	}
	return strings.Join(parts, " · ")
}

func (c *capture) answerFor(r *http.Request) (question, answer, error) {
	var q question
	var a answer
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&q) != nil || len(q.Turns) == 0 || len(q.Turns) > 10 {
		return q, a, errors.New("请描述要排查的现象")
	}
	for _, s := range q.Turns {
		if strings.TrimSpace(s) == "" || len([]rune(s)) > 1000 {
			return q, a, errors.New("问题需为 1 到 1000 字")
		}
	}
	c.mu.Lock()
	b, rev, running := c.cache, c.revision, c.cancel != nil
	c.mu.Unlock()
	if running {
		return q, a, errors.New("请先停止抓包，固定本次分析范围")
	}
	if len(b.headers) == 0 || rev != q.Revision {
		return q, a, errors.New("抓包已变化，请重新选择数据再提问")
	}
	f, e := parseFocus(q.Turns)
	if e != nil {
		return q, a, e
	}
	a, e = investigate(r.Context(), b.headers, b.total, f)
	return q, a, e
}
func (c *capture) ask(r *http.Request) (any, error) {
	_, a, e := c.answerFor(r)
	return a, e
}

func investigate(ctx context.Context, rows []packet, total int, f focus) (answer, error) {
	a := answer{Scope: f.label(), Total: total, Analyzed: len(rows), Findings: []finding{}}
	var target packet
	if len(rows) == 0 {
		return a, errors.New("请先采集或导入抓包")
	}
	if f.anchor > 0 {
		i := f.anchor - rows[0].ID
		if i < 0 || i >= len(rows) {
			return a, errors.New("分析范围内没有该包号")
		}
		target = rows[i]
		if target.Src == "" {
			return a, errors.New("这一包没有可关联的源和目的地址")
		}
	}
	d := newSurvey()
	for i := range rows {
		if i%4096 == 0 && ctx.Err() != nil {
			return a, ctx.Err()
		}
		p := &rows[i]
		if target.ID != 0 && (target.Proto != p.Proto || pair(*p) != pair(target) && pair(*p) != reverse(pair(target))) {
			continue
		}
		if !f.includes(*p) {
			continue
		}
		a.Matched++
		if p.Saved < p.Length {
			a.Truncated++
		}
		d.see(p)
	}
	if a.Matched == 0 {
		a.Summary = "当前范围没有匹配的数据包，不能据此判断业务是否可达。"
		a.Limit = "请核对抓包位置、地址转换和端口。输入「全局」可取消之前的范围。"
		return a, nil
	}
	d.conclude(&a, f)
	if f.period != "" {
		a.Limit = "时间筛选可能切断握手和应答，请结合前后时段核对。" + a.Limit
	}
	if a.Analyzed < a.Total {
		a.Limit = fmt.Sprintf("只分析最后 %d 个包头，前 %d 个未覆盖。", a.Analyzed, a.Total-a.Analyzed) + a.Limit
	}
	if a.Truncated > 0 {
		a.Limit += fmt.Sprintf("匹配范围有 %d 个截断包。", a.Truncated)
	}
	return a, nil
}
