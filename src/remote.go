package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"go.bug.st/serial"
	"golang.org/x/crypto/ssh"
	"golang.org/x/net/idna"
	"golang.org/x/net/websocket"
	"golang.org/x/text/encoding/htmlindex"
)

// A session belongs to this desktop instance. Its random ID is sent only in
// authenticated POST bodies. No keystrokes or terminal output go to SQLite.
type remoteHub struct {
	mu       sync.Mutex
	active   map[string]*consoleSession
	opening  map[string]bool
	sequence uint64
}
type consoleSession struct {
	id, kind, target, device, label string
	number                          uint64
	in                              io.Writer
	out                             io.Reader
	resize                          func(int, int) error
	shutdown                        func()
	write                           sync.Mutex
	attached                        bool
}
type remoteRequest struct {
	Clipboard                                                  bool
	Op, Kind, ID, Host, User, Auth, Password, Key, Fingerprint string
	Port, Rows, Cols                                           int
	Device, Parity                                             string
	Baud, Bits, Stops                                          int
	Charset, Text, Display, Label, ProfileID, EOL              string
}

var singleHost = regexp.MustCompile("^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$")

func (q remoteRequest) address() string {
	h := strings.TrimSpace(q.Host)
	if ip, err := netip.ParseAddr(h); err == nil {
		ip = ip.Unmap()
		if ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() {
			panic("请输入单台主机的地址")
		}
		h = ip.String()
	} else if singleHost.MatchString(h) && strings.Trim(h, "0123456789") != "" {
		h = strings.ToLower(h)
	} else {
		h = monitorHost(h)
		if h != "" {
			ascii, err := idna.Lookup.ToASCII(h)
			check(err)
			h = ascii
		}
	}
	if h == "" || q.Port < 1 || q.Port > 65535 {
		panic("请填写有效的 IP 或完整域名，端口范围为 1–65535")
	}
	return net.JoinHostPort(h, strconv.Itoa(q.Port))
}
func (q remoteRequest) window() (int, int) {
	return min(max(q.Rows, 2), 500), min(max(q.Cols, 10), 1000)
}
func hostPin(addr string) string {
	var fp string
	loadJSON("ssh-pin:"+addr, &fp)
	return fp
}

func sshAuth(q *remoteRequest) (ssh.AuthMethod, error) {
	switch q.Auth {
	case "password":
		if q.Password == "" {
			return nil, fmt.Errorf("请填写登录密码")
		}
		return ssh.Password(q.Password), nil
	case "key":
		if len(q.Key) == 0 || len(q.Key) > 128<<10 {
			return nil, fmt.Errorf("请选择不超过 128 KiB 的 SSH 私钥")
		}
		data := []byte(q.Key)
		defer clear(data)
		var signer ssh.Signer
		var err error
		if q.Password != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(q.Password))
		} else {
			signer, err = ssh.ParsePrivateKey(data)
		}
		if err != nil {
			return nil, fmt.Errorf("无法读取私钥，请检查 OpenSSH / PEM 格式和密钥口令")
		}
		return ssh.PublicKeys(signer), nil
	default:
		return nil, fmt.Errorf("请选择登录方式")
	}
}

type hostKeyChallenge struct{ info M }

func (*hostKeyChallenge) Error() string { return "需要核对主机指纹" }

// Unknown keys stop the handshake before user authentication. The next
// attempt must present precisely the fingerprint the operator confirmed.
func openSSH(ctx context.Context, q *remoteRequest) (*consoleSession, M, error) {
	addr := q.address()
	user := strings.TrimSpace(q.User)
	if user == "" || len(user) > 256 || strings.IndexFunc(user, unicode.IsControl) >= 0 {
		return nil, nil, fmt.Errorf("请填写 SSH 用户名")
	}
	pin := hostPin(addr)
	confirmed := q.Fingerprint
	if q.ProfileID != "" {
		if q.Auth != "password" || q.Password != "" {
			panic("请选择一种登录凭据")
		}
		q.Password = loginValue(q.ProfileID, "ssh", addr, user, true)
		defer func() { q.Password = "" }()
	}
	auth, err := sshAuth(q)
	if err != nil {
		return nil, nil, err
	}

	cfg := &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{auth},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			actual := ssh.FingerprintSHA256(key)
			if pin == actual || pin == "" && confirmed == actual {
				return nil
			}
			return &hostKeyChallenge{info: M{"Fingerprint": actual, "Address": addr, "Algorithm": key.Type(), "Previous": pin}}
		}}
	conn, err := (&net.Dialer{Timeout: 8 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, fmt.Errorf("无法连接 %s，请检查地址、端口和网络", addr)
	}
	keep := false
	defer func() {
		if !keep {
			conn.Close()
		}
	}()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	wire, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		var challenge *hostKeyChallenge
		if errors.As(err, &challenge) {
			return nil, challenge.info, nil
		}
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, nil, fmt.Errorf("SSH 认证失败，请检查用户名、凭据和服务端认证方式")
		}
		return nil, nil, fmt.Errorf("SSH 握手失败，请确认使用 SSH2、现代算法及正确端口")
	}
	client := ssh.NewClient(wire, chans, reqs)
	shell, err := client.NewSession()
	if err != nil {
		return nil, nil, fmt.Errorf("服务端拒绝创建会话")
	}
	input, err := shell.StdinPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("无法打开 SSH 输入")
	}
	rows, cols := q.window()
	if err = shell.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{ssh.ECHO: 1}); err != nil {
		return nil, nil, fmt.Errorf("服务端不允许交互式终端")
	}
	reader, writer := io.Pipe()
	shell.Stdout = writer
	shell.Stderr = writer
	if err = shell.Shell(); err != nil {
		reader.Close()
		return nil, nil, fmt.Errorf("服务端拒绝打开 Shell")
	}
	if !stop() || ctx.Err() != nil {
		reader.Close()
		return nil, nil, context.Canceled
	}
	conn.SetDeadline(time.Time{})
	if pin == "" {
		// A concurrent first login must never replace another confirmed pin.
		_, err = db.Exec("INSERT OR IGNORE INTO kv(k,v) VALUES(?,?)", "ssh-pin:"+addr, []byte(strconv.Quote(confirmed)))
		if err != nil || hostPin(addr) != confirmed {
			reader.Close()
			return nil, nil, fmt.Errorf("无法确认主机指纹，请重新连接并核对")
		}
	}
	go func() { shell.Wait(); writer.Close() }()
	keep = true
	return &consoleSession{kind: "ssh", target: addr, in: input, out: reader, resize: shell.WindowChange, shutdown: func() { reader.Close(); client.Close() }}, nil, nil
}

func openConsole(q remoteRequest, available []string) (*consoleSession, error) {
	if !slices.Contains(available, q.Device) {
		return nil, fmt.Errorf("串口不存在，请插入 Console 线并刷新列表")
	}
	parity, ok := map[string]serial.Parity{"none": serial.NoParity, "odd": serial.OddParity, "even": serial.EvenParity}[q.Parity]
	if !ok || q.Baud < 50 || q.Baud > 4000000 || q.Bits < 5 || q.Bits > 8 || (q.Stops != 1 && q.Stops != 2) {
		return nil, fmt.Errorf("请检查波特率、数据位、校验位和停止位")
	}
	mode := &serial.Mode{BaudRate: q.Baud, DataBits: q.Bits, Parity: parity, StopBits: serial.OneStopBit}
	if q.Stops == 2 {
		mode.StopBits = serial.TwoStopBits
	}
	p, err := serial.Open(q.Device, mode)
	if err != nil {
		return nil, fmt.Errorf("无法打开串口，请检查驱动、权限、参数或占用情况。%v", err)
	}
	return &consoleSession{kind: "serial", device: serialName(q.Device), target: fmt.Sprintf("%s · %d", q.Device, q.Baud), in: p, out: p, shutdown: func() { p.Close() }}, nil
}

// Keep the write codec aligned with the browser's streaming TextDecoder.
func terminalBytes(charset, text string) ([]byte, error) {
	if len(text) > 64<<10 {
		return nil, fmt.Errorf("一次输入过长，请分段粘贴")
	}
	if charset == "default" {
		charset = defaultCharset()
	}
	if charset == "utf-8" {
		return []byte(text), nil
	}
	switch charset {
	case "gbk", "gb18030", "big5", "shift_jis", "euc-kr", "windows-874", "windows-1250", "windows-1251", "windows-1252", "windows-1253", "windows-1254", "windows-1255", "windows-1256", "windows-1257", "windows-1258":
		enc, e := htmlindex.Get(charset)
		if e == nil {
			b, err := enc.NewEncoder().Bytes([]byte(text))
			if err != nil {
				return nil, fmt.Errorf("当前编码无法表示输入的字符，请切换编码")
			}
			return b, nil
		}
	}
	return nil, fmt.Errorf("不支持的终端编码")
}
func serialName(dev string) string {
	// The two macOS device names can refer to the same physical adapter.
	return strings.Replace(dev, "/dev/tty.", "/dev/cu.", 1)
}
func (s *consoleSession) focus() string { return fmt.Sprintf("console-%d", s.number) }
func (h *remoteHub) board() []M {
	h.mu.Lock()
	defer h.mu.Unlock()
	sessions := make([]*consoleSession, 0, len(h.active))
	for _, s := range h.active {
		sessions = append(sessions, s)
	}
	slices.SortFunc(sessions, func(a, b *consoleSession) int { return int(a.number) - int(b.number) })
	var rows []M
	for _, s := range sessions {
		title := map[string]string{"ssh": "SSH 终端", "serial": "串口 Console", "telnet": "Telnet 终端"}[s.kind]
		if s.label != "" {
			title += " · " + s.label
		} else {
			title = fmt.Sprintf("%s · %d", title, s.number)
		}
		rows = append(rows, M{"Page": "remote", "Focus": s.focus(), "Title": title, "Target": s.target, "Detail": "已连接 · 点击返回终端"})
	}
	return rows
}
func (h *remoteHub) end(s *consoleSession) {
	h.mu.Lock()
	if h.active[s.id] != s {
		h.mu.Unlock()
		return
	}
	delete(h.active, s.id)
	h.mu.Unlock()
	s.shutdown()
}
func (h *remoteHub) stopAll() {
	h.mu.Lock()
	sessions := h.active
	h.active = nil
	h.mu.Unlock()
	for _, s := range sessions {
		s.shutdown()
	}
}

// Reserve only the specific serial adapter while connecting. Never hold
// the hub lock during network I/O, authentication or a driver call.
func (h *remoteHub) reserve(q *remoteRequest) string {
	if q.Kind != "ssh" && q.Kind != "serial" && q.Kind != "telnet" {
		panic("未知连接类型")
	}
	key := q.Kind + ":" + token()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.opening == nil {
		h.opening = map[string]bool{}
	}
	if len(h.active)+len(h.opening) >= 32 {
		panic("最多同时连接 32 个终端，请先断开不使用的会话")
	}
	if q.Kind == "serial" {
		device := serialName(q.Device)
		key = "serial:" + device
		if h.opening[key] {
			panic("此串口正在连接")
		}
		for _, s := range h.active {
			if s.kind == "serial" && s.device == device {
				panic("此串口已在另一会话中打开，请选择其他串口")
			}
		}
	}
	h.opening[key] = true
	return key
}
func (h *remoteHub) connect(w http.ResponseWriter, r *http.Request, q *remoteRequest) {
	if q.Label != "" && !validLabel(q.Label, 256) {
		panic("终端名称无效")
	}
	key := h.reserve(q)
	defer func() { h.mu.Lock(); delete(h.opening, key); h.mu.Unlock() }()
	var s *consoleSession
	var err error
	if q.Kind == "ssh" {
		var ask M
		s, ask, err = openSSH(r.Context(), q)
		if ask != nil {
			jsonOut(w, ask)
			return
		}
	} else if q.Kind == "telnet" {
		s, err = openTelnet(r.Context(), *q)
	} else {
		ports, e := serial.GetPortsList()
		check(e)
		s, err = openConsole(*q, ports)
	}
	check(err)
	if r.Context().Err() != nil {
		s.shutdown()
		return
	}
	s.label = q.Label
	s.id = token()
	h.mu.Lock()
	if h.active == nil {
		h.active = make(map[string]*consoleSession)
	}
	h.sequence++
	s.number = h.sequence
	h.active[s.id] = s
	h.mu.Unlock()
	time.AfterFunc(15*time.Second, func() {
		h.mu.Lock()
		if s.attached || h.active[s.id] != s {
			h.mu.Unlock()
			return
		}
		delete(h.active, s.id)
		h.mu.Unlock()
		s.shutdown()
	})
	jsonOut(w, M{"ID": s.id, "Target": s.target, "Focus": s.focus(), "Number": s.number})
}
func (h *remoteHub) handle(w http.ResponseWriter, r *http.Request) {
	var q remoteRequest
	r.Body = http.MaxBytesReader(w, r.Body, 512<<10)
	decode(r, &q)
	switch q.Op {
	case "options":
		ports, e := serial.GetPortsList()
		note := ""
		if e != nil {
			note = "无法读取串口列表，请检查设备驱动与权限"
		}
		jsonOut(w, M{"Ports": ports, "Charset": defaultCharset(), "Note": note})
		return
	case "open":
		h.connect(w, r, &q)
		return
	case "forget":
		addr := q.address()
		h.mu.Lock()
		defer h.mu.Unlock()
		for key := range h.opening {
			if strings.HasPrefix(key, "ssh:") {
				panic("请等待 SSH 连接完成后再移除指纹")
			}
		}
		if q.Fingerprint == "" || q.Fingerprint != hostPin(addr) {
			panic("主机指纹已变更，请重新检查")
		}
		_, err := db.Exec("DELETE FROM kv WHERE k=?", "ssh-pin:"+addr)
		check(err)
	case "export":
		jsonOut(w, exportDesktop(q))
		return
	case "desktop":
		check(launchDesktop(q))
	case "copy-user", "copy-password":
		if q.Kind != "rdp" && q.Kind != "vnc" {
			panic("仅远程桌面允许复制登录信息")
		}
		value := loginValue(q.ProfileID, q.Kind, q.address(), q.User, q.Op == "copy-password")
		check(copyDesktopLogin(value))
	case "client":
		check(openDesktopStore())
	default:
		h.mu.Lock()
		s := h.active[q.ID]
		h.mu.Unlock()
		if s == nil {
			panic("会话已结束")
		}
		switch q.Op {
		case "label":
			if q.Label != "" && !validLabel(q.Label, 256) {
				panic("终端名称无效")
			}
			h.mu.Lock()
			s.label = q.Label
			h.mu.Unlock()
		case "close":
			h.end(s)
		case "write", "send-user", "send-password":
			var data []byte
			var err error
			if q.Op == "write" {
				data, err = terminalBytes(q.Charset, q.Text)
				check(err)
			} else {
				data = s.loginInput(q)
				defer clear(data)
			}
			s.write.Lock()
			for len(data) > 0 {
				var n int
				n, err = s.in.Write(data)
				if err != nil || n <= 0 {
					if err == nil {
						err = io.ErrShortWrite
					}
					break
				}
				data = data[n:]
			}
			s.write.Unlock()
			if err != nil {
				h.end(s)
				panic("写入失败，连接已关闭")
			}
		case "resize":
			if s.resize != nil {
				rows, cols := q.window()
				check(s.resize(rows, cols))
			}
		default:
			panic("未知会话操作")
		}
	}
	jsonOut(w, true)
}

// One local WebSocket per terminal avoids consuming the WebView's HTTP/1
// connection pool. Authenticate the first frame, never put secrets in URLs.
func (h *remoteHub) stream(ws *websocket.Conn, key string) {
	ws.MaxPayloadBytes = 256
	ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var auth struct{ ID, Key string }
	if websocket.JSON.Receive(ws, &auth) != nil || auth.Key != key {
		return
	}
	ws.SetReadDeadline(time.Time{})
	h.mu.Lock()
	s := h.active[auth.ID]
	if s == nil || s.attached {
		h.mu.Unlock()
		return
	}
	s.attached = true
	h.mu.Unlock()
	defer h.end(s)
	if websocket.Message.Send(ws, "ready") != nil {
		return
	}
	// Limit queued output if xterm is slower than the remote device.
	pending := make(chan struct{}, 16)
	done := make(chan struct{})
	go func() {
		defer h.end(s)
		defer close(done)
		for {
			var ack string
			if websocket.Message.Receive(ws, &ack) != nil || ack != "ack" {
				return
			}
			select {
			case <-pending:
			default:
				return
			}
		}
	}()
	buf := make([]byte, 16384)
	for {
		n, err := s.out.Read(buf)
		if n > 0 {
			select {
			case pending <- struct{}{}:
			case <-done:
				return
			}
			ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if websocket.Message.Send(ws, buf[:n]) != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
