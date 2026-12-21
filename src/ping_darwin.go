package main

import (
	"bytes"
	"crypto/rand"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"net"
	"time"
)

func ping(ip string, d time.Duration) (string, bool) {
	c, e := icmp.ListenPacket("udp4", "0.0.0.0")
	if e != nil {
		return "ICMP 权限不足", false
	}
	defer c.Close()
	data := make([]byte, 16)
	rand.Read(data)
	msg := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: 1, Seq: 1, Data: data}}
	pkt, _ := msg.Marshal(nil)
	c.SetDeadline(time.Now().Add(d))
	if _, e = c.WriteTo(pkt, &net.UDPAddr{IP: net.ParseIP(ip)}); e != nil {
		return "不可达", false
	}
	var buf [1500]byte
	for {
		n, _, e := c.ReadFrom(buf[:])
		if e != nil {
			if isTimeout(e) {
				return "超时", false
			}
			return "不可达", false
		}
		b := buf[:n]
		if n > 20 && b[0]>>4 == 4 {
			offset := int(b[0]&15) * 4
			if offset >= n {
				continue
			}
			b = b[offset:]
		}
		m, e := icmp.ParseMessage(1, b)
		if e != nil {
			continue
		}
		if reply, ok := m.Body.(*icmp.Echo); ok && m.Type == ipv4.ICMPTypeEchoReply && bytes.Equal(reply.Data, data) {
			return "正常", true
		}
	}
}
