package diag

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/pcap"
)

func tcpPacket(flags byte, seq, ackNum uint32, reverse bool, body string) []byte {
	b := make([]byte, 54+len(body))
	be.PutUint16(b[12:], 0x800)
	b[14], b[22], b[23] = 0x45, 64, 6
	be.PutUint16(b[16:], uint16(len(b)-14))
	copy(b[26:], []byte{192, 0, 2, 1, 192, 0, 2, 2})
	be.PutUint16(b[34:], 49152)
	be.PutUint16(b[36:], 443)
	if reverse {
		b[29], b[33] = 2, 1
		be.PutUint16(b[34:], 443)
		be.PutUint16(b[36:], 49152)
	}
	be.PutUint32(b[38:], seq)
	be.PutUint32(b[42:], ackNum)
	b[46], b[47] = 80, flags
	copy(b[54:], body)
	return b
}

func sample(t *testing.T) []byte {
	t.Helper()
	dns := tcpPacket(0, 0, 0, true, "")
	dns[23] = 17
	be.PutUint16(dns[34:], 53)
	be.PutUint16(dns[38:], 20)
	dns[44], dns[45] = 0x81, 0x83
	input := [][]byte{
		tcpPacket(syn, 50, 0, false, ""),
		tcpPacket(syn, 50, 0, false, ""),
		tcpPacket(syn|ack, 100, 51, true, ""),
		tcpPacket(ack, 51, 101, false, ""),
		tcpPacket(ack, 51, 101, false, "test-secret-string"),
		tcpPacket(ack, 51, 101, false, "test-secret-string"),
		dns,
	}
	b := buffer{link: 1}
	for i, d := range input {
		b.add(frame{d, gopacket.CaptureInfo{Timestamp: time.Unix(1700000000+int64(i), 345678901), Length: len(d), CaptureLength: len(d)}})
	}
	var out bytes.Buffer
	if err := b.writePCAP(&out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestOfflineAPI(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux)
	request := func(path string, body []byte, status int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/diag/"+path, bytes.NewReader(body)))
		if w.Code != status {
			t.Fatalf("%s status %d want %d", path, w.Code, status)
		}
		return w.Body.Bytes()
	}
	data := sample(t)
	request("import", data, 200)
	request("import", data[:len(data)-1], 400)
	got := request("state", nil, 200)
	var result struct {
		Rows   []packet
		Advice []string
	}
	if err := json.Unmarshal(got, &result); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(got, []byte("test-secret-string")) || len(result.Rows) != 7 {
		t.Fatal("bad metadata")
	}
	if p := result.Rows[0]; p.Src != "192.0.2.1" || p.Dst != "192.0.2.2" || p.SP != 49152 || p.DP != 443 || p.Proto != "TCP" || p.Info != "SYN" {
		t.Errorf("bad packet %+v", p)
	}
	text := strings.Join(result.Advice, " ")
	for _, want := range []string{"握手完整 1 次", "重复 SYN 1 次", "数据段重复 1 次", "域名不存在 1 次"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s in %s", want, text)
		}
	}
	if !bytes.Equal(request("export", nil, 200), data) {
		t.Error("PCAP round trip changed data")
	}
	request("clear", nil, 200)
	request("export", nil, 400)
	request("run", []byte(`{"id":"arp;whoami"}`), 400)
}

func TestPCAPBounds(t *testing.T) {
	data := sample(t)
	for _, n := range []int{0, 3, 23, 24, 25, 39, 40, 41, len(data) - 1} {
		if _, err := readPCAP(bytes.NewReader(data[:n])); err == nil {
			t.Errorf("accepted invalid length %d", n)
		}
	}
	for _, offset := range []int{0, 4, 20, 28, 32} {
		d := bytes.Clone(data)
		binary.LittleEndian.PutUint32(d[offset:], 0xffffffff)
		if _, err := readPCAP(bytes.NewReader(d)); err == nil {
			t.Errorf("accepted malformed PCAP at offset %d", offset)
		}
	}
	var q buffer
	for i := 0; i < maxRows+100; i++ {
		q.add(frame{data: []byte{byte(i)}})
	}
	if len(q.frames) != maxRows || q.total != maxRows+100 || q.frames[0].data[0] != 100 {
		t.Error("row bound")
	}
	for i := 0; i < 100; i++ {
		q.add(frame{data: make([]byte, maxSnap)})
	}
	if q.bytes != maxBytes || len(q.frames) != maxBytes/maxSnap {
		t.Error("byte bound")
	}
}

func TestBigEndian(t *testing.T) {
	b := make([]byte, 44)
	be.PutUint32(b, 0xa1b2c3d4)
	be.PutUint16(b[4:], 2)
	be.PutUint16(b[6:], 4)
	be.PutUint32(b[16:], 65535)
	be.PutUint32(b[20:], 1)
	be.PutUint32(b[28:], 987654)
	be.PutUint32(b[32:], 4)
	be.PutUint32(b[36:], 42)
	q, err := readPCAP(bytes.NewReader(b))
	if err != nil || q.frames[0].ci.Timestamp.Nanosecond() != 987654000 || q.frames[0].ci.Length != 42 {
		t.Fatalf("timestamp or wire length, error %v", err)
	}
}

func TestShortHeadersAndIPv6(t *testing.T) {
	b := make([]byte, 48)
	b[0], b[5], b[6], b[7], b[23], b[39], b[45] = 0x60, 8, 17, 64, 1, 2, 8
	be.PutUint16(b[40:], 5353)
	be.PutUint16(b[42:], 60000)
	var p packet
	p.decode(101, b)
	if p.Proto != "UDP" || p.Src != "::1" || p.Dst != "::2" || p.DP != 60000 {
		t.Fatalf("%+v", p)
	}
	for _, link := range []uint32{0, 1, 12, 101, 108, 113, 228, 229, 276} {
		for _, d := range [][]byte{b, tcpPacket(syn, 0, 0, false, ""), bytes.Repeat([]byte{0x81, 0, 0, 0}, 30)} {
			for i := range d {
				var pkt packet
				pkt.decode(link, d[:i])
			}
		}
	}
}

func TestBadHandshake(t *testing.T) {
	var rows []packet
	for _, b := range [][]byte{tcpPacket(syn, 10, 0, false, ""), tcpPacket(syn|ack, 42, 99, true, ""), tcpPacket(ack, 11, 43, false, "")} {
		var p packet
		p.decode(1, b)
		rows = append(rows, p)
	}
	if !strings.Contains(advise(rows)[0], "未见完整握手 1 次") {
		t.Error("wrong ACK treated as successful handshake")
	}
}

type idleHandle struct {
	started, closed chan struct{}
	once            sync.Once
}

func (h *idleHandle) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	h.once.Do(func() { close(h.started) })
	time.Sleep(10 * time.Millisecond)
	return nil, gopacket.CaptureInfo{}, pcap.NextErrorTimeoutExpired
}
func (h *idleHandle) Close() { close(h.closed) }

func TestIdleStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := &idleHandle{started: make(chan struct{}), closed: make(chan struct{})}
	c := capture{cancel: cancel, done: make(chan struct{})}
	go c.collect(ctx, h)
	<-h.started
	if err := c.replace(nil); err == nil {
		t.Error("replaced active session")
	}
	if err := c.stop(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.closed:
	default:
		t.Fatal("handle not closed")
	}
	if _, active, _ := c.snapshot(); active {
		t.Fatal("still active")
	}
}

func TestLoopbackIdleOptIn(t *testing.T) {
	if os.Getenv("NETDESK_TEST_LOOPBACK") != "1" {
		t.Skip("requires opt-in and BPF permission")
	}
	var c capture
	r := httptest.NewRequest("POST", "/diag/start", nil)
	if err := c.start(r, "lo0"); err != nil {
		t.Skipf("loopback capture unavailable: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := c.stop(); err != nil {
		t.Fatal(err)
	}
}

func FuzzPacketHeaders(f *testing.F) {
	f.Add(uint32(1), tcpPacket(syn, 1, 0, false, ""))
	f.Add(uint32(101), make([]byte, 50))
	f.Fuzz(func(t *testing.T, link uint32, d []byte) {
		var p packet
		p.decode(link, d)
		_ = advise([]packet{p})
		if len(d) < 10 && p.Proto == "TCP" {
			t.Fatalf("unexpected TCP link %d", link)
		}
	})
}

func TestOutputCap(t *testing.T) {
	var output limitedOutput
	payload := strings.Repeat("x", (4<<20)+20)
	n, err := io.Copy(&output, io.LimitReader(strings.NewReader(payload), int64(len(payload))))
	if err != nil || n != int64(len(payload)) || !output.truncated || output.buf.Len() != 4<<20 {
		t.Fatal("command output limit not enforced")
	}
}
