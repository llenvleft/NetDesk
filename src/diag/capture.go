package diag

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcap"
	"github.com/gopacket/gopacket/pcapgo"
)

const (
	snap       = 2048
	maxRows    = 2048
	maxHeaders = 500000
	maxBytes   = 8 << 20
	maxImport  = 64 << 20
	maxSnap    = 256 << 10
)

type frame struct {
	data []byte
	ci   gopacket.CaptureInfo
}
type buffer struct {
	source       string
	link         uint32
	total, bytes int
	frames       []frame
	headers      []packet
}

func (b *buffer) add(f frame) {
	b.total++
	p := packet{ID: b.total, Time: f.ci.Timestamp.UnixMilli(), Micros: f.ci.Timestamp.UnixMicro(), Length: f.ci.Length, Saved: len(f.data)}
	p.decode(b.link, f.data)
	b.headers = append(b.headers, p)
	if len(b.headers) > maxHeaders {
		b.headers = b.headers[1:]
	}
	b.bytes += len(f.data)
	b.frames = append(b.frames, f)
	for len(b.frames) > maxRows || b.bytes > maxBytes {
		b.bytes -= len(b.frames[0].data)
		b.frames[0] = frame{}
		b.frames = b.frames[1:]
	}
}

func supported(link uint32) bool {
	switch link {
	case 0, 1, 12, 101, 108, 113, 228, 229, 276:
		return true
	}
	return false
}

func readPCAP(input io.Reader) (buffer, error) {
	b := buffer{source: "离线 PCAP"}
	r := bufio.NewReader(io.LimitReader(input, maxImport+1))
	var h [24]byte
	bad := errors.New("PCAP 格式错误或文件不完整，请使用未压缩的经典 PCAP 2.4 文件")
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return buffer{}, bad
	}
	var order binary.ByteOrder = binary.LittleEndian
	if h[0] == 0xa1 {
		order = binary.BigEndian
	}
	scale := int64(1000)
	switch order.Uint32(h[:]) {
	case 0xa1b23c4d:
		scale = 1
	case 0xa1b2c3d4:
	default:
		return buffer{}, bad
	}
	if order.Uint16(h[4:]) != 2 || order.Uint16(h[6:]) != 4 {
		return buffer{}, bad
	}
	capLen := order.Uint32(h[16:])
	b.link = order.Uint32(h[20:])
	if !supported(b.link) {
		return buffer{}, errors.New("暂不支持该链路类型，请使用以太网、回环、IP 或 Linux cooked 格式")
	}
	used := len(h)
	for {
		_, err := io.ReadFull(r, h[:16])
		if err == io.EOF {
			break
		}
		if err != nil {
			return buffer{}, bad
		}
		frac := int64(order.Uint32(h[4:])) * scale
		n, wire := order.Uint32(h[8:]), order.Uint32(h[12:])
		if n == 0 || n > capLen || n > wire || n > maxSnap || frac >= 1e9 {
			return buffer{}, bad
		}
		used += 16 + int(n)
		if used > maxImport || b.total >= maxHeaders {
			return buffer{}, errors.New("PCAP 超过 64 MiB 或 50 万包，请先分割文件")
		}
		d := make([]byte, n)
		if _, err := io.ReadFull(r, d); err != nil {
			return buffer{}, bad
		}
		b.add(frame{d, gopacket.CaptureInfo{Timestamp: time.Unix(int64(order.Uint32(h[:])), frac), Length: int(wire), CaptureLength: int(n)}})
	}
	if b.total == 0 {
		return buffer{}, errors.New("文件中没有可读取的数据包")
	}
	return b, nil
}

func (b buffer) writePCAP(w io.Writer) error {
	out := pcapgo.NewWriterNanos(w)
	if err := out.WriteFileHeader(maxSnap, layers.LinkType(b.link)); err != nil {
		return err
	}
	for _, f := range b.frames {
		if err := out.WritePacket(f.ci, f.data); err != nil {
			return err
		}
	}
	return nil
}

type device struct{ Name, Label string }

var driverMu sync.Mutex

func devices() ([]device, error) {
	driverMu.Lock()
	defer driverMu.Unlock()
	all, err := pcap.FindAllDevs()
	if err != nil {
		return nil, errors.New("无法读取抓包接口，请检查抓包驱动和权限")
	}
	var result []device
	for _, d := range all {
		if !localDevice(d.Name) {
			continue
		}
		label := d.Description
		if label == "" {
			label = d.Name
		}
		for _, a := range d.Addresses {
			if a.IP.To4() != nil {
				label += " · " + a.IP.String()
				break
			}
		}
		result = append(result, device{d.Name, label})
	}
	if len(result) == 0 {
		return nil, errors.New("未找到可用的本机抓包接口")
	}
	return result, nil
}

type capture struct {
	mu       sync.Mutex
	cache    buffer
	cancel   context.CancelFunc
	done     chan struct{}
	note     string
	revision uint64
}

func (c *capture) snapshot() (buffer, bool, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.cache
	b.frames = append([]frame(nil), b.frames...)
	return b, c.cancel != nil, c.note
}

func (c *capture) status() any {
	c.mu.Lock()
	b, running, note, rev := c.cache, c.cancel != nil, c.note, c.revision
	// Packet metadata is append-only. Readers can retain immutable slices.
	rows := b.headers[len(b.headers)-len(b.frames):]
	c.mu.Unlock()
	if rows == nil {
		rows = []packet{}
	}
	return map[string]any{"revision": rev, "headers": len(b.headers), "rows": rows, "total": b.total, "source": b.source, "running": running, "note": note, "advice": advise(rows)}
}

var busy = errors.New("已有抓包任务，请先停止")

func (c *capture) start(r *http.Request, name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		return busy
	}
	devs, err := devices()
	if err != nil {
		return err
	}
	for _, d := range devs {
		if d.Name != name {
			continue
		}
		h, err := pcap.OpenLive(name, snap, false, 150*time.Millisecond)
		if err != nil {
			return fmt.Errorf("无法打开网卡，请检查权限或驱动。%v", err)
		}
		link := uint32(h.LinkType())
		// BSD DLT_RAW to LINKTYPE_RAW.
		if link == 12 {
			link = 101
		}
		if !supported(link) {
			h.Close()
			return errors.New("不支持该网卡的链路类型，请选择其他网卡")
		}
		// Keep the app's own authenticated HTTP traffic out of loopback captures.
		if addr, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
			if err := h.SetBPFFilter(fmt.Sprintf("not (host 127.0.0.1 and tcp port %d)", addr.Port)); err != nil {
				h.Close()
				return errors.New("无法排除本程序的本地通信，请选择其他网卡")
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		c.cancel, c.done, c.note = cancel, make(chan struct{}), ""
		c.revision++
		c.cache = buffer{source: d.Label, link: link}
		go c.collect(ctx, h)
		return nil
	}
	return errors.New("请选择可用的本机网卡")
}

type source interface {
	ReadPacketData() ([]byte, gopacket.CaptureInfo, error)
	Close()
}

func (c *capture) collect(ctx context.Context, h source) {
	var note string
	defer func() {
		h.Close()
		c.mu.Lock()
		defer c.mu.Unlock()
		if ctx.Err() == context.DeadlineExceeded {
			note = "已到 5 分钟上限，抓包自动停止"
		}
		c.cancel()
		c.cancel = nil
		c.note = note
		close(c.done)
	}()
	for ctx.Err() == nil {
		d, ci, err := h.ReadPacketData()
		if err == pcap.NextErrorTimeoutExpired {
			continue
		}
		if err != nil {
			note = "网卡读取中断，请检查网卡状态并重试"
			return
		}
		if len(d) == 0 || len(d) > snap || len(d) > ci.Length {
			continue
		}
		c.mu.Lock()
		c.cache.add(frame{d, ci})
		c.mu.Unlock()
	}
}

func (c *capture) stop() error {
	c.mu.Lock()
	if c.cancel == nil {
		c.mu.Unlock()
		return nil
	}
	c.cancel()
	done := c.done
	c.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-time.After(3 * time.Second):
		return errors.New("正在等待抓包驱动退出，请稍后检查状态")
	}
}

func (c *capture) replace(r io.Reader) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		return busy
	}
	var b buffer
	if r != nil {
		var err error
		b, err = readPCAP(r)
		if err != nil {
			return err
		}
	}
	c.revision++
	c.cache, c.note = b, ""
	return nil
}

func (c *capture) export(w http.ResponseWriter, _ *http.Request) {
	b, _, _ := c.snapshot()
	if len(b.frames) == 0 {
		http.Error(w, "暂无可导出的数据包", 400)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.tcpdump.pcap")
	w.Header().Set("Cache-Control", "no-store")
	_ = b.writePCAP(w)
}
