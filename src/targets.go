package main

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

// Keep the inventory key stable across DNS changes. Validate IDNs in their
// ASCII form, and retain a readable normalized name for display and history.
func monitorHost(raw string) string {
	host := strings.TrimSpace(raw)
	if ip4(host) {
		return host
	}
	if len(host) > 1024 || strings.ContainsAny(host, "/:@[]\\?#") {
		return ""
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return ""
	}
	ascii = strings.TrimSuffix(strings.ToLower(ascii), ".")
	if len(ascii) > 253 || ascii == "" {
		return ""
	}
	if ascii == "localhost" {
		return ascii
	}
	labels := strings.Split(ascii, ".")
	if len(labels) < 2 || strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return ""
	}
	for _, label := range labels {
		if len(label) < 1 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return ""
			}
		}
	}
	text, err := idna.Lookup.ToUnicode(ascii)
	if err != nil {
		return ""
	}
	return text
}

func resolveTarget(ctx context.Context, name string, timeout time.Duration) (string, string) {
	if ip4(name) {
		return name, ""
	}
	host, err := idna.Lookup.ToASCII(name)
	if err != nil || monitorHost(name) == "" {
		return "", "域名无效"
	}
	lookup, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(lookup, "ip4", host)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			return "", "DNS 解析超时"
		}
		return "", "DNS 解析失败"
	}
	for _, ip := range ips {
		if ip4(ip.String()) {
			return ip.String(), ""
		}
	}
	return "", "无可用 IPv4"
}
