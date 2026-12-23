package diag

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"unicode"

	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcap"
)

func captureParams(r *http.Request) (string, string, error) {
	var q struct{ ID, Filter string }
	if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&q) != nil {
		return "", "", errors.New("请检查网卡与抓包条件")
	}
	filter := strings.TrimSpace(q.Filter)
	if len(filter) > 1024 || strings.IndexFunc(filter, unicode.IsControl) >= 0 || strings.ContainsAny(filter, "#\\") {
		return "", "", errors.New("抓包条件应为单行 BPF 表达式，最长 1024 字节，不含注释或转义符")
	}
	depth := 0
	for _, v := range filter {
		if v == '(' {
			depth++
		} else if v == ')' {
			depth--
		}
		if depth < 0 || depth > 32 {
			return "", "", errors.New("请检查抓包条件的括号，最多嵌套 32 层")
		}
	}
	if depth != 0 {
		return "", "", errors.New("抓包条件的括号不匹配")
	}
	return q.ID, filter, nil
}

func captureExpression(filter string, port int) string {
	// Keep the exclusion before link-offset-changing predicates such as vlan.
	guard := fmt.Sprintf("not (host 127.0.0.1 and tcp port %d)", port)
	if filter == "" {
		return guard
	}
	return guard + " and (" + filter + ")"
}
func checkFilter(r *http.Request) (any, error) {
	_, filter, e := captureParams(r)
	if e != nil {
		return nil, e
	}
	if filter == "" {
		return nil, nil
	}
	driverMu.Lock()
	defer driverMu.Unlock()
	// Syntax preview only. Always compile again on the real handle at start.
	if _, e = pcap.CompileBPFFilter(layers.LinkTypeEthernet, snap, filter); e != nil {
		return nil, fmt.Errorf("无法在以太网上编译该条件，请检查 BPF 语法或抓包驱动 · %v", e)
	}
	return nil, nil
}
func applyFilter(h *pcap.Handle, r *http.Request, filter string) error {
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok || addr.Port <= 0 {
		return errors.New("无法确定本程序的本地通信端口，已停止抓包")
	}
	if e := h.SetBPFFilter(captureExpression(filter, addr.Port)); e != nil {
		return fmt.Errorf("抓包条件未生效，请检查 BPF 语法和网卡类型 · %v", e)
	}
	return nil
}
