package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"
)

const sampleBytes = 4 << 20

type exitInfo struct{ Provider, Region, Source, Operator, Note, IP, IPSource string }

// GlobalUnicast also accepts shared, documentation and reserved space.
var nonPublicRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("3fff::/20"),
}

// Never fill in a masked octet or expose a private address as a public IP.
func publicAddress(s string) string {
	ip, e := netip.ParseAddr(strings.TrimSpace(s))
	if e != nil || ip.Zone() != "" {
		return ""
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return ""
	}
	for _, prefix := range nonPublicRanges {
		if prefix.Contains(ip) {
			return ""
		}
	}
	return ip.String()
}

func carrierName(s string) string {
	s = strings.ToLower(s)
	for _, p := range []struct {
		name   string
		labels []string
	}{
		{"电信", []string{"电信", "china telecom", "chinanet"}},
		{"联通", []string{"联通", "china unicom", "chinaunicom", "china netcom"}},
		{"移动", []string{"移动", "china mobile", "chinamobile", "cmcc"}},
	} {
		for _, label := range p.labels {
			if strings.Contains(s, label) {
				return p.name
			}
		}
	}
	return ""
}
func publicSpeedConnection() *http.Client {
	return speedClient(true)
}
func speedConnection() *http.Client { return speedClient(false) }
func speedClient(publicOnly bool) *http.Client {
	dialer := net.Dialer{Timeout: 6 * time.Second}
	// Check the resolved destination immediately before connect. Never send
	// catalog-driven requests to loopback, link-local or private addresses.
	if publicOnly {
		dialer.Control = func(_, addr string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(addr)
			if err != nil || publicAddress(host) == "" {
				return fmt.Errorf("公网节点解析到了非公网地址")
			}
			return nil
		}
	}
	tr := &http.Transport{DisableCompression: true, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 7 * time.Second,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			// Keep the reference ISP lookups on IPv4. Let dual-stack speed
			// services use the operating system's preferred reachable family.
			network := "tcp"
			host, _, _ := net.SplitHostPort(addr)
			if host == "api-v3.speedtest.cn" || host == "myip.ipip.net" || host == "localhost" {
				network = "tcp4"
			}
			return dialer.DialContext(ctx, network, addr)
		}}
	return &http.Client{Transport: tr, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func carrierRequest(ctx context.Context, c *http.Client, method, url string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "NetDesk/1.8 (Network Diagnostics)")
	req.Header.Set("Cache-Control", "no-cache, no-store")
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if (res.StatusCode < 200 || res.StatusCode >= 300) || strings.Contains(strings.ToLower(res.Header.Get("Content-Type")), "text/html") {
		res.Body.Close()
		return nil, fmt.Errorf("节点响应异常 (HTTP %d)", res.StatusCode)
	}
	return res, nil
}
func detectExit(ctx context.Context, c *http.Client) exitInfo {
	ctx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
	defer cancel()
	type lookup struct{ source, url string }
	sources := []lookup{{"测速网", "https://api-v3.speedtest.cn/ip"}, {"IPIP", "https://myip.ipip.net/"}}
	results := make(chan exitInfo, len(sources))
	for _, q := range sources {
		go func() {
			x := exitInfo{Source: q.source}
			defer func() {
				// These lookups are made over the transfer client's IPv4 transport.
				if strings.Contains(x.IP, ":") {
					x.IP = ""
				}
				if x.IP != "" {
					x.IPSource = q.source
				}
				results <- x
			}()
			res, err := carrierRequest(ctx, c, "GET", q.url, nil)
			if err != nil {
				return
			}
			defer res.Body.Close()
			raw, err := io.ReadAll(io.LimitReader(res.Body, 8192))
			if err != nil {
				return
			}
			if q.source == "测速网" {
				var d struct {
					Code int
					Data struct{ IP, ISP, Operator, Province, City string }
				}
				if json.Unmarshal(raw, &d) != nil || d.Code != 0 {
					return
				}
				x.IP = publicAddress(d.Data.IP)
				x.Provider = d.Data.Operator
				if x.Provider == "" {
					x.Provider = d.Data.ISP
				}
				x.Region = d.Data.Province
				if x.Region != d.Data.City {
					x.Region += d.Data.City
				}
			} else {
				prefix, s, found := strings.Cut(strings.ReplaceAll(string(raw), "：", ":"), "来自于:")
				_, ip, ok := strings.Cut(prefix, ":")
				if ok {
					x.IP = publicAddress(ip)
				}
				fields := strings.Fields(s)
				if !found || len(fields) < 2 {
					return
				}
				x.Provider = fields[len(fields)-1]
				x.Region = fields[1]
				if len(fields) > 3 && fields[2] != fields[1] {
					x.Region += fields[2]
				}
			}
			x.Operator = carrierName(x.Provider)
		}()
	}
	a, b := <-results, <-results
	if b.Source == "测速网" {
		a, b = b, a
	}
	if a.Provider == "" || (a.Operator == "" && b.Operator != "") {
		a, b = b, a
	}
	if a.IP == "" {
		a.IP, a.IPSource = b.IP, b.IPSource
	}
	if a.IP != "" && b.IP != "" && a.IP != b.IP {
		return exitInfo{Provider: "出口不一致", IP: a.IP, IPSource: a.IPSource, Note: "查询服务返回不同公网 IP，可能存在代理或分流。"}
	}
	if a.Provider == "" {
		a.Provider = "未识别"
		a.Note = "出口查询暂不可用，将按节点响应时间选择。"
		return a
	}
	if a.Operator != "" && b.Operator != "" {
		if a.Operator != b.Operator {
			return exitInfo{IP: a.IP, IPSource: a.IPSource, Provider: "出口不一致", Source: a.Source + " · " + a.Provider + " / " + b.Source + " · " + b.Provider, Note: "可能存在代理或分流，未指定同网线路。"}
		}
		a.Source += " + " + b.Source
	}
	if a.Operator != "" {
		a.Provider = "中国" + a.Operator
	}
	return a
}
