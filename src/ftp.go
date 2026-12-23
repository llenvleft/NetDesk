package main

import (
	"bufio"
	"context"
	"crypto/subtle"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

// Keep a small number of data listeners reserved for this service only.
// An unleased port rejects connections. Only the control peer can use its lease.
type passiveSlot struct {
	l        *net.TCPListener
	mu       sync.Mutex
	owner    string
	incoming chan *net.TCPConn
}

func (p *passiveSlot) serve() {
	for {
		c, e := p.l.AcceptTCP()
		if e != nil {
			return
		}
		p.mu.Lock()
		if c.RemoteAddr().(*net.TCPAddr).IP.String() == p.owner {
			select {
			case p.incoming <- c:
				c = nil
			default:
			}
		}
		p.mu.Unlock()
		if c != nil {
			c.Close()
		}
	}
}
func (s *localService) prepareFTP() {
	for i := 0; i < cap(s.slots); i++ {
		l, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(s.Bind)})
		check(e)
		p := &passiveSlot{l: l, incoming: make(chan *net.TCPConn, 1)}
		s.pool = append(s.pool, p)
		s.ports = append(s.ports, l.Addr().(*net.TCPAddr).Port)
	}
}
func (s *localService) reserve(peer string) *passiveSlot {
	for _, p := range s.pool {
		p.mu.Lock()
		if p.owner == "" {
			p.owner = peer
			p.mu.Unlock()
			return p
		}
		p.mu.Unlock()
	}
	return nil
}
func (p *passiveSlot) release() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.owner = ""
	select {
	case c := <-p.incoming:
		c.Close()
	default:
	}
	p.mu.Unlock()
}

func (s *localService) ftpListener(l net.Listener) {
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		ip, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		if !s.allowed(ip) {
			c.Close()
			continue
		}
		select {
		case s.slots <- struct{}{}:
			go func() { defer func() { <-s.slots }(); s.ftp(c, ip) }()
		default:
			c.Close()
		}
	}
}
func (s *localService) ftp(c net.Conn, ip string) {
	peer := c.RemoteAddr().String()
	s.observe(peer, "等待登录", 0)
	defer s.tracker.disconnect(peer)
	defer c.Close()
	stop := context.AfterFunc(s.ctx, func() { c.Close() })
	defer stop()
	var passive *passiveSlot
	closeData := func() { passive.release(); passive = nil }
	defer closeData()
	send := func(msg string) { fmt.Fprint(c, msg+"\r\n") }
	c.SetDeadline(time.Now().Add(10 * time.Minute))
	send("220 NetDesk FTP")
	input := bufio.NewScanner(c)
	input.Buffer(make([]byte, 1024), 4096)
	user, login := false, false
	cwd := ""
	for input.Scan() {
		cmd, arg, _ := strings.Cut(input.Text(), " ")
		cmd = strings.ToUpper(cmd)
		action := "控制请求"
		switch cmd {
		case "LIST", "NLST", "RETR", "STOR", "PWD", "CWD", "QUIT", "NOOP", "TYPE", "PASV", "EPSV":
			action = cmd
		case "USER", "PASS":
			action = "登录请求"
		}
		s.observe(peer, action, 1)
		switch cmd {
		case "QUIT":
			send("221 Bye")
			return
		case "USER":
			closeData()
			cwd = ""
			user = arg == s.User
			login = false
			send("331 Password required")
			continue
		case "PASS":
			login = user && subtle.ConstantTimeCompare([]byte(arg), []byte(s.Password)) == 1
			if !login {
				s.observe(peer, "登录失败", 0)
				send("530 Login failed")
				return
			}
			s.observe(peer, "已登录", 0)
			send("230 Logged in")
			continue
		case "FEAT":
			send("211-Features\r\n UTF8\r\n EPSV\r\n SIZE\r\n MLST type*;size*;modify*;\r\n211 End")
			continue
		case "OPTS":
			send("200 OK")
			continue
		}
		if !login {
			send("530 Login required")
			continue
		}
		if cmd == "CDUP" {
			arg = ".."
		}
		if (cmd == "LIST" || cmd == "NLST") && strings.HasPrefix(arg, "-") {
			_, arg, _ = strings.Cut(arg, " ")
		}
		rel, valid := sharePath(cwd, arg, cmd == "CWD" || cmd == "CDUP")
		switch cmd {
		case "RETR", "LIST", "NLST", "MLSD", "SIZE", "MLST":
			if !s.canRead() {
				closeData()
				send("550 Read access denied")
				continue
			}
		case "STOR":
			if !s.canWrite() || arg == "" || strings.HasSuffix(arg, "/") {
				closeData()
				send("550 Write access denied")
				continue
			}
		}
		switch cmd {
		case "SYST":
			send("215 UNIX Type: L8")
		case "PWD", "XPWD":
			send("257 \"/" + strings.ReplaceAll(cwd, "\"", "\"\"") + "\"")
		case "TYPE", "NOOP":
			send("200 OK")
		case "CDUP", "CWD":
			if valid && s.isDir(rel) {
				cwd = rel
				send("250 OK")
			} else {
				send("550 Not found")
			}
		case "SIZE", "MLST":
			fi, e := s.entry(rel)
			if !valid || e != nil {
				send("550 Not found")
				continue
			}
			if cmd == "MLST" {
				kind := "file"
				if fi.IsDir() {
					kind = "dir"
				}
				send(fmt.Sprintf("250-Listing\r\n type=%s;size=%d;modify=%s; /%s\r\n250 End", kind, fi.Size(), fi.ModTime().UTC().Format("20060102150405"), rel))
			} else if fi.Mode().IsRegular() {
				send(fmt.Sprintf("213 %d", fi.Size()))
			} else {
				send("550 Not a file")
			}
		case "PASV", "EPSV":
			closeData()
			passive = s.reserve(ip)
			if passive == nil {
				send("425 Cannot listen")
				continue
			}
			port := passive.l.Addr().(*net.TCPAddr).Port
			if cmd == "EPSV" {
				send(fmt.Sprintf("229 Entering Extended Passive Mode (|||%d|)", port))
			} else {
				send(fmt.Sprintf("227 Entering Passive Mode (%s,%d,%d)", strings.ReplaceAll(s.Bind, ".", ","), port/256, port%256))
			}
		case "RETR", "NLST", "LIST", "MLSD", "STOR":
			if passive == nil {
				send("425 Use passive mode")
				continue
			}
			if !valid {
				closeData()
				send("550 Not found")
				continue
			}
			s.transfer(passive, cmd, rel, ip, peer, send)
			closeData()
		default:
			send("502 Unsupported")
		}
	}
}
func (s *localService) transfer(p *passiveSlot, cmd, rel, ip, peer string, send func(string)) {
	var src io.Reader
	var upload *shareUpload
	if cmd == "STOR" {
		var err error
		upload, err = s.beginUpload(rel)
		if err != nil {
			send("550 Cannot write file or file already exists")
			return
		}
		defer upload.close()
	} else if cmd == "RETR" {
		f, e := s.readShared(rel)
		if e != nil {
			send("550 Not found")
			return
		}
		defer f.Close()
		src = f
	} else {
		list, e := s.list(rel)
		if e != nil {
			send("550 Not found")
			return
		}
		var text strings.Builder
		mode, overwrite := s.permission()
		for _, fi := range list {
			kind, perm := "file", "-r--r--r--"
			if fi.IsDir() {
				kind = "dir"
				perm = "dr-xr-xr-x"
				if mode == "both" {
					perm = "drwxrwxrwx"
				}
			} else if overwrite {
				perm = "-rw-rw-rw-"
			}
			switch cmd {
			case "NLST":
				fmt.Fprint(&text, fi.Name()+"\r\n")
			case "LIST":
				fmt.Fprintf(&text, "%s 1 netdesk netdesk %d %s %s\r\n", perm, fi.Size(), fi.ModTime().Format("Jan 02 15:04"), fi.Name())
			case "MLSD":
				fmt.Fprintf(&text, "type=%s;size=%d;modify=%s; %s\r\n", kind, fi.Size(), fi.ModTime().UTC().Format("20060102150405"), fi.Name())
			}
		}
		src = strings.NewReader(text.String())
	}
	send("150 Opening data connection")
	var d *net.TCPConn
	select {
	case d = <-p.incoming:
	case <-s.ctx.Done():
		return
	case <-time.After(20 * time.Second):
		send("425 Data timeout")
		return
	}
	cancel := context.AfterFunc(s.ctx, func() { d.Close() })
	d.SetDeadline(time.Now().Add(5 * time.Minute))
	var err error
	if upload != nil {
		err = upload.receive(d)
		if err == nil {
			err = upload.commit()
		}
		status := "已上传"
		if err != nil {
			status = "上传失败"
		}
		s.observe(peer, status, 0)
	} else {
		_, err = io.Copy(d, src)
	}
	cancel()
	d.Close()
	if err != nil {
		send("426 Transfer error")
	} else {
		send("226 Complete")
		s.log(ip + " · " + cmd + " /" + rel)
	}
}
