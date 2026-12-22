package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"sync"
	"time"
)

const (
	tnSE     byte = 240
	tnSB     byte = 250
	tnWill   byte = 251
	tnWont   byte = 252
	tnDo     byte = 253
	tnDont   byte = 254
	tnIAC    byte = 255
	tnBinary byte = 0
	tnEcho   byte = 1
	tnSGA    byte = 3
	tnType   byte = 24
	tnSize   byte = 31
)

// Only negotiate terminal capabilities. Authentication prompts and responses
// stay in the interactive terminal. Telnet has no transport encryption.
type telnetTerminal struct {
	conn        net.Conn
	r           *bufio.Reader
	mu          sync.Mutex // serialize negotiation, size reports and user writes
	local, peer [256]bool
	rows, cols  int
	cr          bool
}

func openTelnet(ctx context.Context, q remoteRequest) (*consoleSession, error) {
	addr := q.address()
	c, err := (&net.Dialer{Timeout: 8 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("无法连接 %s，请检查 Telnet 服务和端口", addr)
	}
	rows, cols := q.window()
	t := &telnetTerminal{conn: c, r: bufio.NewReader(c), rows: rows, cols: cols}
	return &consoleSession{kind: "telnet", target: addr, in: t, out: t, resize: t.resize, shutdown: func() { c.Close() }}, nil
}
func (t *telnetTerminal) send(data []byte) error {
	t.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := t.conn.Write(data)
	return err
}
func tnEscape(b []byte) []byte { return bytes.ReplaceAll(b, []byte{tnIAC}, []byte{tnIAC, tnIAC}) }
func (t *telnetTerminal) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.send(tnEscape(b)); err != nil {
		return 0, err
	}
	return len(b), nil
}
func (t *telnetTerminal) reportSize() error {
	data := []byte{byte(t.cols >> 8), byte(t.cols), byte(t.rows >> 8), byte(t.rows)}
	pkt := append([]byte{tnIAC, tnSB, tnSize}, tnEscape(data)...)
	return t.send(append(pkt, tnIAC, tnSE))
}
func (t *telnetTerminal) resize(rows, cols int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rows, t.cols = rows, cols
	if t.local[tnSize] {
		return t.reportSize()
	}
	return nil
}
func (t *telnetTerminal) negotiate(verb, opt byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	reply := func(action byte) error { return t.send([]byte{tnIAC, action, opt}) }
	switch verb {
	case tnDo:
		if t.local[opt] {
			return nil
		}
		if opt != tnBinary && opt != tnSGA && opt != tnSize && opt != tnType {
			return reply(tnWont)
		}
		t.local[opt] = true
		if err := reply(tnWill); err != nil {
			return err
		}
		if opt == tnSize {
			return t.reportSize()
		}
	case tnDont:
		if t.local[opt] {
			t.local[opt] = false
			return reply(tnWont)
		}
	case tnWill:
		if t.peer[opt] {
			return nil
		}
		if opt != tnBinary && opt != tnEcho && opt != tnSGA {
			return reply(tnDont)
		}
		t.peer[opt] = true
		return reply(tnDo)
	case tnWont:
		if t.peer[opt] {
			t.peer[opt] = false
			return reply(tnDont)
		}
	}
	return nil
}

// Consume IAC SB ... IAC SE even when it spans several reads. Keep no
// arbitrary payload and bound the length of unterminated subnegotiations.
func (t *telnetTerminal) suboption() error {
	var first [2]byte
	for count := 0; count <= 4096; count++ {
		b, err := t.r.ReadByte()
		if err != nil {
			return err
		}
		if b == tnIAC {
			b, err = t.r.ReadByte()
			if err != nil {
				return err
			}
			if b == tnSE {
				if count == 2 && first == [2]byte{tnType, 1} && t.local[tnType] {
					t.mu.Lock()
					defer t.mu.Unlock()
					return t.send([]byte("\xff\xfa\x18\x00XTERM\xff\xf0"))
				}
				return nil
			}
		}
		if count < 2 {
			first[count] = b
		}
	}
	return fmt.Errorf("Telnet 协商数据过长")
}
func (t *telnetTerminal) Read(dst []byte) (int, error) {
	n := 0
	for n < len(dst) && (n == 0 || t.r.Buffered() > 0) {
		b, err := t.r.ReadByte()
		if err != nil {
			return n, err
		}
		if b == tnIAC {
			b, err = t.r.ReadByte()
			if err != nil {
				return n, err
			}
			switch b {
			case tnIAC:
			case tnDo, tnDont, tnWill, tnWont:
				opt, err := t.r.ReadByte()
				if err != nil {
					return n, err
				}
				if err = t.negotiate(b, opt); err != nil {
					return n, err
				}
				continue
			case tnSB:
				if err = t.suboption(); err != nil {
					return n, err
				}
				continue
			default:
				continue
			}
		}
		if t.cr && b == 0 {
			t.cr = false
			continue
		}
		t.cr = b == '\r' && !t.peer[tnBinary]
		dst[n] = b
		n++
	}
	return n, nil
}
