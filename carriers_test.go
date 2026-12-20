package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeCarriers func(*http.Request) (*http.Response, error)

func (f fakeCarriers) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func networkFixture(other string) *http.Client                           { return exitFixture(other, "8.8.8.*", "8.8.8.8") }
func exitFixture(other, cn, ipip string) *http.Client {
	return &http.Client{Transport: fakeCarriers(func(req *http.Request) (*http.Response, error) {
		r := &http.Response{StatusCode: 200, Header: make(http.Header)}
		var text string
		switch req.URL.Host {
		case "api-v3.speedtest.cn":
			text = fmt.Sprintf(`{"code":0,"data":{"ip":%q,"operator":"中国移动","province":"北京","city":"北京"}}`, cn)
		case "myip.ipip.net":
			text = "当前 IP：" + ipip + " 来自于：中国 北京 北京 " + other
		default:
			return nil, fmt.Errorf("unavailable")
		}
		r.Body = io.NopCloser(strings.NewReader(text))
		return r, nil
	})}
}
func TestExitSources(t *testing.T) {
	if x := detectExit(context.Background(), networkFixture("移动")); x.Operator != "移动" || x.Region != "北京" || x.IP != "8.8.8.8" || x.IPSource != "IPIP" {
		t.Fatal(x)
	}
	if x := detectExit(context.Background(), networkFixture("联通")); x.Operator != "" || x.Note == "" {
		t.Fatal(x)
	}
}

func TestCurrentPublicIP(t *testing.T) {
	for _, tc := range []struct {
		cn, ipip, want, source string
		conflict               bool
	}{
		{"8.8.8.8", "8.8.8.8", "8.8.8.8", "测速网", false},
		{"8.8.8.*", "100.64.1.2", "", "", false},
		{"8.8.8.*", "2001:4860:4860::8888", "", "", false},
		{"8.8.8.8", "1.1.1.1", "8.8.8.8", "测速网", true},
		{"8.8.8.*", "  1.1.1.1  ", "1.1.1.1", "IPIP", false},
	} {
		x := detectExit(context.Background(), exitFixture("移动", tc.cn, tc.ipip))
		if x.IP != tc.want || x.IPSource != tc.source || tc.conflict != (x.Provider == "出口不一致") {
			t.Fatal(tc, x)
		}
	}
	for _, ip := range []string{"", "8.8.8.*", "127.0.0.1", "192.168.0.1", "::1", "fe80::1", "10.1.2.3", "172.16.2.1", "100.127.0.1", "192.0.2.10", "2001:db8::1", "0.0.0.0", "::ffff:10.1.2.3", "8.8.8.8\n1.1.1.1"} {
		if publicAddress(ip) != "" {
			t.Fatal(ip)
		}
	}
	if publicAddress("2001:4860:4860::8888") == "" {
		t.Fatal("IPv6 not recognized")
	}
}
func TestNodeAddress(t *testing.T) {
	for _, tc := range []struct{ kind, body, want string }{
		{"cloudflare", "fl=123\nip=8.8.8.8\nloc=cn", "8.8.8.8"},
		{"cloudflare", "otherip=8.8.8.8\n", ""},
		{"libre", "10.1.2.3", ""},
		{"libre", "1.1.1.1", "1.1.1.1"},
		{"libre", "service unavailable", ""},
		{"lan", "", ""},
	} {
		c := &http.Client{Transport: fakeCarriers(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "local.example" || tc.kind == "lan" {
				t.Fatal(r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		if ip := nodeReportedIP(context.Background(), c, speedNode{Kind: tc.kind, Base: "https://local.example"}); ip != tc.want {
			t.Fatal(tc, ip)
		}
	}
}
