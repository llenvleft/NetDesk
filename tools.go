package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/miekg/dns"
	"golang.org/x/text/encoding/simplifiedchinese"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Name, Mode, IP, Mask, Gateway, DNS, Before string
	Apply                                      bool
}

func network(w http.ResponseWriter, r *http.Request) {
	var c Config
	decode(r, &c)
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	names := serviceNames(ctx)
	if c.Name == "" {
		jsonOut(w, names)
		return
	}
	if !slices.Contains(names, c.Name) {
		panic("网卡列表已变化")
	}
	prev := snapshot(ctx, c.Name)
	if !c.Apply {
		jsonOut(w, prev)
		return
	}
	if c.Before != prev {
		panic("配置已变化，请重新查看原配置")
	}
	switch c.Mode {
	case "dhcp", "keep":
	case "static":
		if !ip4(c.IP) || !ip4(c.Gateway) {
			panic("请填写有效地址及网关")
		}
		mask := net.ParseIP(c.Mask).To4()
		if mask == nil {
			panic("子网掩码无效")
		}
		n, b := net.IPMask(mask).Size()
		if b != 32 || n == 0 {
			panic("掩码必须连续")
		}
	default:
		panic("无效模式")
	}
	if c.DNS != "" && c.DNS != "Empty" {
		a := strings.Split(c.DNS, ",")
		if len(a) > 3 {
			panic("最多三项 DNS")
		}
		for _, v := range a {
			if !ip4(v) {
				panic("DNS 地址无效")
			}
		}
	}
	path := filepath.Join(home, "network-"+time.Now().Format("20060102-150405")+".txt")
	check(os.WriteFile(path, []byte(c.Name+"\n"+prev), 0600))
	if e := applyNetwork(ctx, c); e != nil {
		panic("未完成修改或授权被取消。请核对当前配置，原始记录：" + path)
	}
	jsonOut(w, "原始记录："+path+"\n"+snapshot(ctx, c.Name))
}

type ToolQuery struct{ ID, Target, Type, Resolvers string }

func tool(w http.ResponseWriter, r *http.Request) {
	var q ToolQuery
	decode(r, &q)
	v := strings.TrimSpace(q.Target)
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	switch q.ID {
	case "dns", "compare":
		typ := dns.StringToType[q.Type]
		if !slices.Contains([]string{"A", "AAAA", "CNAME", "MX", "TXT", "NS"}, q.Type) || v == "" || len(v) > 253 {
			panic("请核对域名与类型")
		}
		if _, ok := dns.IsDomainName(v); !ok {
			panic("域名无效")
		}
		servers := strings.FieldsFunc(q.Resolvers, func(r rune) bool { return r == ',' || r == ' ' || r == '，' })
		if len(servers) == 0 || len(servers) > 5 {
			panic("请输入 1 至 5 个 DNS 服务器地址")
		}
		out := []M{}
		for _, ip := range servers {
			if !ip4(ip) {
				panic("请使用 IPv4 地址作为 DNS 服务器")
			}
			m := new(dns.Msg)
			m.SetQuestion(dns.Fqdn(v), typ)
			client := &dns.Client{Timeout: 4 * time.Second}
			ans, delay, e := client.ExchangeContext(ctx, m, ip+":53")
			if e == nil && ans.Truncated {
				client.Net = "tcp"
				ans, delay, e = client.ExchangeContext(ctx, m, ip+":53")
			}
			if e != nil {
				out = append(out, M{"服务器": ip, "结果": e.Error()})
				continue
			}
			var results []string
			for _, a := range ans.Answer {
				results = append(results, a.String())
			}
			out = append(out, M{"服务器": ip, "延迟": delay.Round(time.Microsecond).String(), "状态": dns.RcodeToString[ans.Rcode], "结果": strings.Join(results, "\n")})
		}
		jsonOut(w, out)
	case "public":
		if v != "" && (publicAddress(v) == "" || ipKind(netip.MustParseAddr(v)) != "公网") {
			panic("仅可联网查询公网地址")
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://ipwho.is/"+publicAddress(v), nil)
		res, e := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		check(e)
		defer res.Body.Close()
		var d struct {
			IP, Country, Region, City string
			Connection                struct{ ISP string }
		}
		check(json.NewDecoder(io.LimitReader(res.Body, 128<<10)).Decode(&d))
		if d.IP == "" {
			panic("IP 查询服务暂不可用")
		}
		jsonOut(w, M{"公网 IP": d.IP, "位置参考": d.Country + " " + d.Region + " " + d.City, "运营商": d.Connection.ISP})
	case "http", "cert":
		if !strings.Contains(v, "://") {
			v = "https://" + v
		}
		u, e := url.Parse(v)
		if e != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			panic("请输入 HTTP 或 HTTPS 网址")
		}
		if q.ID == "cert" {
			u.Scheme = "https"
		}
		req, e := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
		check(e)
		start := time.Now()
		res, e := (&http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
		check(e)
		defer res.Body.Close()
		d := M{"状态": res.Status, "响应头耗时": time.Since(start).Round(time.Millisecond).String(), "内容类型": res.Header.Get("Content-Type"), "重定向": res.Header.Get("Location")}
		if res.TLS != nil && len(res.TLS.PeerCertificates) > 0 {
			cert := res.TLS.PeerCertificates[0]
			days := int(time.Until(cert.NotAfter).Hours() / 24)
			d["证书域名"] = strings.Join(cert.DNSNames, ", ")
			d["签发机构"] = cert.Issuer.CommonName
			d["生效时间"] = cert.NotBefore.Local().Format(time.DateTime)
			d["过期时间"] = cert.NotAfter.Local().Format(time.DateTime)
			d["剩余时间"] = fmt.Sprintf("%d 天", days)
			if days <= 30 {
				d["到期提醒"] = "证书将在 30 天内到期，请安排续期"
			}
		}
		jsonOut(w, d)
	case "trace", "mtr":
		ips, e := net.DefaultResolver.LookupIP(ctx, "ip4", v)
		check(e)
		if len(ips) == 0 || !ip4(ips[0].String()) {
			panic("目标地址无效")
		}
		ip := ips[0].String()
		args := []string{"-n", "-w", "1", "-q", "1", "-m", "25", ip}
		if runtime.GOOS == "windows" {
			args = []string{"-d", "-h", "25", "-w", "500", ip}
		}
		body, e := command(ctx, routeCmd(), args...).CombinedOutput()
		if len(body) == 0 {
			check(e)
		}
		if runtime.GOOS == "windows" {
			body, _ = simplifiedchinese.GB18030.NewDecoder().Bytes(body)
		}
		jsonOut(w, M{"Raw": string(body), "Hops": parseTrace(string(body))})
	default:
		panic("功能不存在")
	}
}

var hopLine = regexp.MustCompile(`^\s*(\d+)\s+(.*)$`)
var hopIP = regexp.MustCompile(`\d+\.\d+\.\d+\.\d+`)
var hopDelay = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*ms`)

func parseTrace(s string) []M {
	out := []M{}
	for _, line := range strings.Split(s, "\n") {
		m := hopLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		d := hopDelay.FindAllStringSubmatch(m[2], -1)
		sum := 0.
		for _, a := range d {
			n, _ := strconv.ParseFloat(a[1], 64)
			sum += n
		}
		out = append(out, M{"Hop": m[1], "IP": hopIP.FindString(m[2]), "OK": len(d), "Miss": strings.Count(m[2], "*"), "Sum": sum})
	}
	return out
}
