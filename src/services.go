package main

import (
	"bytes"
	"context"

	"encoding/binary"
	"io"
	"net"
	"net/http"
	"os"

	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type serviceConfig struct {
	Op, Kind, Bind, Peer, File, User, Password, Secret, MAC, Lease string
	Port                                                           int
	Access, LeaseEnd                                               string
	ShareMode                                                      string
	ManualFirewall                                                 bool
	Confirm, Isolated                                              bool
}
type localService struct {
	serviceConfig
	hub              *serviceHub
	ctx              context.Context
	cancel           context.CancelFunc
	close            func()
	file             *os.File
	root             *os.Root
	clients          map[string]bool
	leases           *leasePool
	ruleID, firewall string
	ports            []int
	pool             []*passiveSlot
	size             int64
	name             string
	slots            chan struct{}
}
type serviceHub struct {
	remote  remoteHub
	mu      sync.Mutex
	manage  ruleChange
	pending map[string]bool
	active  map[string]*localService
	logs    [][3]string
}

func (s *localService) log(msg string) {
	h := s.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active[s.Kind] != s {
		return
	}
	msg = strings.ToValidUTF8(msg[:min(len(msg), 1024)], "�")
	h.logs = append(h.logs, [3]string{time.Now().Format("15:04:05"), s.Kind, msg})
	if len(h.logs) > 300 {
		h.logs = h.logs[1:]
	}
}
func (h *serviceHub) handle(w http.ResponseWriter, r *http.Request) {
	var q serviceConfig
	decode(r, &q)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active == nil {
		h.active = map[string]*localService{}
	}
	switch q.Op {
	case "start":
		if h.active[q.Kind] != nil {
			panic("此服务已在运行")
		}
		s := &localService{serviceConfig: q, hub: h, slots: make(chan struct{}, 8)}
		s.start()
		h.active[q.Kind] = s
	case "stop":
		if s := h.active[q.Kind]; s != nil {
			s.shutdown()
			delete(h.active, q.Kind)
		}
	case "retry":
		for id := range h.pending {
			h.withdraw(id)
		}
	case "clear":
		h.logs = nil
	case "state":
	default:
		panic("不支持的操作")
	}
	active := map[string]M{}
	for k, s := range h.active {
		active[k] = M{"IP": s.Bind, "Port": s.Port, "Peer": s.Peer, "File": s.name, "Directory": s.root != nil, "Firewall": s.firewall, "Lease": s.Lease, "MAC": s.MAC, "LeaseEnd": s.LeaseEnd, "Access": s.Access}
	}
	jsonOut(w, M{"Active": active, "Pending": len(h.pending), "Logs": h.logs, "IPs": localIPs()})
}
func (s *localService) shutdown() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.close != nil {
		s.close()
	}
	for _, p := range s.pool {
		p.l.Close()
		p.release()
	}
	if s.root != nil {
		s.root.Close()
	}
	if s.ruleID != "" {
		s.hub.withdraw(s.ruleID)
		s.ruleID = ""
	}
	if s.file != nil {
		s.file.Close()
	}
}
func (s *localService) start() {
	if !s.Confirm || !slices.Contains(localIPs(), s.Bind) || s.Port < 1 || s.Port > 65535 {
		panic("请确认本机 IPv4 和服务端口")
	}
	complete := false
	s.ctx, s.cancel = context.WithCancel(context.Background())
	defer func() {
		if !complete {
			s.shutdown()
		}
	}()
	switch s.Kind {
	case "DHCP":
		s.validateLease()
	case "HTTP", "FTP", "TFTP", "Syslog", "RADIUS":
		var e error
		s.clients, s.Peer, e = parseClients(s.Peer)
		check(e)
		if fileService(s.Kind) {
			if s.ShareMode != "" && s.ShareMode != "file" && s.ShareMode != "directory" {
				panic("请选择文件或目录")
			}
			s.openShare()
		}
	default:
		panic("未知服务")
	}
	if s.Kind == "FTP" || s.Kind == "RADIUS" {
		if len(s.User) < 1 || len(s.User) > 64 || len(s.Password) < 8 || len(s.Password) > 128 || s.Kind == "RADIUS" && (len(s.Secret) < 16 || len(s.Secret) > 128) {
			panic("请设置测试账号、8–128 字节密码以及 RADIUS 16–128 字节共享密钥")
		}
	} else {
		s.User = ""
		s.Password = ""
	}
	if s.Kind != "RADIUS" {
		s.Secret = ""
	}
	s.ports = []int{s.Port}
	addr := net.JoinHostPort(s.Bind, strconv.Itoa(s.Port))
	switch s.Kind {
	case "HTTP", "FTP":
		l, e := net.Listen("tcp4", addr)
		check(e)
		s.close = func() { l.Close() }
		if s.Kind == "FTP" {
			s.prepareFTP()
		}
		s.enableSharing()
		if s.Kind == "HTTP" {
			srv := &http.Server{Handler: http.HandlerFunc(s.download), ReadTimeout: 8 * time.Second, WriteTimeout: 5 * time.Minute, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 16384}
			s.close = func() { srv.Close(); l.Close() }
			go srv.Serve(l)
		} else {
			for _, p := range s.pool {
				go p.serve()
			}
			go s.ftpListener(l)
		}
	default:
		ip := net.ParseIP(s.Bind)
		if s.Kind == "DHCP" {
			ip = net.IPv4zero
		}
		sock, e := net.ListenUDP("udp4", &net.UDPAddr{IP: ip, Port: s.Port})
		check(e)
		s.close = func() { sock.Close() }
		s.enableSharing()
		go s.listenUDP(sock)
	}
	complete = true
}
func (s *localService) listenUDP(sock *net.UDPConn) {
	var buf [65536]byte
	for {
		n, addr, e := sock.ReadFromUDP(buf[:])
		if e != nil {
			return
		}
		if s.Kind != "DHCP" && !s.allowed(addr.IP.String()) {
			continue
		}
		data := buf[:n]
		switch s.Kind {
		case "Syslog":
			s.log(addr.IP.String() + " · " + string(data))
		case "TFTP":
			if n < 6 || n > 512 || binary.BigEndian.Uint16(data) != 1 {
				continue
			}
			parts := bytes.Split(data[2:], []byte{0})
			if len(parts) < 3 || data[n-1] != 0 || !strings.EqualFold(string(parts[1]), "octet") {
				continue
			}
			rel, valid := sharePath("", string(parts[0]), false)
			if !valid || rel == "" {
				sock.WriteToUDP([]byte("\x00\x05\x00\x01Not found\x00"), addr)
				continue
			}
			select {
			case s.slots <- struct{}{}:
				go func() { defer func() { <-s.slots }(); s.tftp(addr, rel) }()
			default:
			}
		case "RADIUS":
			if reply, result := s.radiusReply(data); reply != nil {
				sock.WriteToUDP(reply, addr)
				s.log(addr.IP.String() + " · " + result)
			}
		case "DHCP":
			if addr.Port != 68 {
				continue
			}
			if reply, dst := s.leaseReply(data, addr.IP, time.Now()); reply != nil {
				_, e := sock.WriteToUDP(reply, &net.UDPAddr{IP: dst, Port: 68})
				msg := "OFFER"
				if reply[242] == 5 {
					msg = "ACK"
				}
				if e != nil {
					msg = e.Error()
				}
				s.log(msg + " · " + net.HardwareAddr(reply[28:34]).String() + " → " + net.IP(reply[16:20]).String())
			}
		}
	}
}
func (s *localService) tftp(addr *net.UDPAddr, rel string) {
	c, e := net.DialUDP("udp4", &net.UDPAddr{IP: net.ParseIP(s.Bind)}, addr)
	if e != nil {
		return
	}
	defer c.Close()
	cancel := context.AfterFunc(s.ctx, func() { c.Close() })
	defer cancel()
	reader, e := s.readShared(rel)
	if e != nil {
		c.Write([]byte("\x00\x05\x00\x01Not found\x00"))
		return
	}
	defer reader.Close()
	if reader.Size() >= 65535*512 {
		c.Write([]byte("\x00\x05\x00\x03File too large\x00"))
		return
	}
	buf := make([]byte, 516)
	buf[1] = 3
	for block := 1; block <= 65535; block++ {
		binary.BigEndian.PutUint16(buf[2:4], uint16(block))
		n, e := io.ReadFull(reader, buf[4:])
		if e != nil && e != io.ErrUnexpectedEOF && e != io.EOF {
			return
		}
		var ack [5]byte
		ok := false
		for i := 0; i < 4; i++ {
			c.SetDeadline(time.Now().Add(2 * time.Second))
			if _, err := c.Write(buf[:4+n]); err != nil {
				return
			}
			k, err := c.Read(ack[:])
			if err == nil && k == 4 && binary.BigEndian.Uint16(ack[:]) == 4 && bytes.Equal(ack[2:4], buf[2:4]) {
				ok = true
				break
			}
		}
		if !ok {
			return
		}
		if n < 512 {
			s.log(addr.IP.String() + " · 已传输 " + rel)
			return
		}
	}
}
