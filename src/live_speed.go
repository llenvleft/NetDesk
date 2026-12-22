package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

type liveReading struct {
	measurements
	Stage, Node, Host, Note string
	NodeIP, NodeID          string
	Progress                float64
	Exit                    exitInfo
	Delays                  map[string]float64 `json:",omitempty"`
}

func recordSpeed(ctx context.Context, label string, m measurements) error {
	summary := fmt.Sprintf("↓ %.2f · ↑ %.2f Mbps · 抖动 %.2f ms", m.Down, m.Up, m.Jitter)
	_, e := db.ExecContext(ctx, "INSERT INTO speed VALUES(?,?,?,?)", time.Now().Unix(), label, summary, m.RTT)
	return e
}

func liveSpeed(w http.ResponseWriter, r *http.Request) {
	var q struct {
		ID, IP, Key string
		Size        int
	}
	decode(r, &q)
	auto := q.ID == "auto"
	var options []speedNode
	var candidates []speedNode
	if q.ID == "lan" {
		ip := net.ParseIP(q.IP)
		if ip == nil || ip.To4() == nil || !(ip.IsPrivate() || ip.IsLoopback()) || len(q.Key) != 12 || !slices.Contains([]int{4, 16, 64}, q.Size) {
			panic("请核对内网 IPv4、配对码和测试流量")
		}
		options = []speedNode{{ID: "lan", Name: "内网互测", Base: "http://" + ip.String() + ":49771", Kind: "lan", pair: q.Key, size: q.Size << 20}}
	} else if auto {
		candidates = readNodes().group(false)
	} else {
		options = []speedNode{readNodes().find(q.ID)}
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	ctx, cancel := context.WithTimeout(r.Context(), 190*time.Second)
	defer cancel()
	enc := json.NewEncoder(w)
	v := liveReading{}
	send := func() {
		if enc.Encode(v) != nil {
			cancel()
			return
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	c := speedClient(auto || (!options[0].Custom && q.ID != "lan"))
	defer c.CloseIdleConnections()
	if auto {
		v.Stage = "智能选点"
		send()
		found := make(chan exitInfo, 1)
		go func() { found <- detectExit(ctx, c) }()
		results := probeSpeedNodes(ctx, c, candidates, false, nil)
		v.Exit = <-found
		v.Delays = map[string]float64{}
		for _, result := range results {
			v.Delays[result.Node.ID] = result.MS
		}
		send()
		v.Delays = nil
		options = rankNodes(results, v.Exit)
		if len(options) > 3 {
			// Leave a slot for an independent service if the first two are
			// from the same directory, as some ISPs filter dedicated ports.
			if options[0].Kind == options[1].Kind {
				for _, n := range options[2:] {
					if n.Kind != options[0].Kind {
						options[2] = n
						break
					}
				}
			}
			options = options[:3]
		}
	} else if options[0].Custom || q.ID == "lan" {
		v.Exit.Provider = "本机直连"
	} else {
		v.Stage = "识别出口"
		send()
		v.Exit = detectExit(ctx, c)
	}
	v.Stage = "未完成"
	v.Note = "没有可连接的公网节点，请检查网络或更换测速节点。"
	for i, n := range options {
		if ctx.Err() != nil {
			break
		}
		v = liveReading{Exit: v.Exit, Node: n.label(), NodeID: n.ID, Host: strings.SplitN(n.Base, "://", 2)[1], Stage: "连接节点"}
		if i > 0 {
			v.Note = "上一个节点未完成双向测试，已重新选点"
		}
		send()
		var e error
		if n.Kind == "ustc" {
			e = liveUSTC(ctx, &v, send)
		} else {
			task, stop := context.WithTimeout(ctx, 60*time.Second)
			e = liveNode(task, c, n, &v, send)
			stop()
		}
		if ctx.Err() != nil {
			break
		}
		if e == nil && v.Down > 0 && v.Up > 0 {
			v.Stage = "测速完成"
			v.Progress = 1
			v.Note = ""
			prefix := "公网 · " + v.Exit.Provider
			if n.Custom {
				prefix = "自定义"
			} else if n.Kind == "lan" {
				prefix = "内网"
			}
			if recordSpeed(ctx, prefix+" → "+v.Node+" · "+v.Host, v.measurements) != nil {
				v.Note = "历史写入失败"
			}
			send()
			return
		}
		detail := "没有收到完整的双向数据"
		if e != nil {
			detail = e.Error()
		}
		if strings.Contains(detail, "deadline exceeded") || strings.Contains(detail, "timeout") || len(detail) > 300 {
			detail = "连接超时或服务未响应"
		}
		v.Note = v.Stage + "失败，" + detail + "。请检查节点或更换测速节点。"
		v.Stage = "未完成"
		if i+1 < len(options) {
			v.Delays = map[string]float64{n.ID: 0}
			send()
		}
		v.measurements = measurements{}
		v.Progress = 0
	}
	if r.Context().Err() == nil {
		if ctx.Err() != nil {
			v = liveReading{Stage: "未完成", Node: v.Node, Host: v.Host, Exit: v.Exit, Note: "测速超时，请重试或更换测速节点。"}
		}
		send()
	}
}

type byteCounter struct {
	reader io.Reader
	n      *atomic.Int64
}

func (b byteCounter) Read(p []byte) (int, error) {
	n, e := b.reader.Read(p)
	b.n.Add(int64(n))
	return n, e
}

func transferBlock(ctx context.Context, c *http.Client, n speedNode, size int, payload []byte, total *atomic.Int64) error {
	up := payload != nil
	n.size = size
	_, down, upload := n.endpoints()
	method, url := "GET", n.Base+down
	if up {
		method, url = "POST", n.Base+upload
	}

	var wrote atomic.Bool
	req, e := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) { wrote.Store(info.Err == nil) }}), method, url, nil)
	if e != nil {
		return e
	}
	req.Header.Set("User-Agent", "NetDesk/1.8 (Network Diagnostics)")
	req.Header.Set("Cache-Control", "no-store")
	if n.Kind == "libre" && !up {
		req.URL.RawQuery += fmt.Sprintf("&r=%d", time.Now().UnixNano())
	}
	if up {
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Body = io.NopCloser(byteCounter{bytes.NewReader(payload[:size]), total})
		req.ContentLength = int64(size)
		req.GetBody = nil
	}
	if n.pair != "" {
		req.Header.Set("X-Pair", n.pair)
	}
	resp, e := c.Do(req)
	if e != nil {
		return e
	}
	content := strings.ToLower(resp.Header.Get("Content-Type"))
	if resp.StatusCode/100 != 2 || (strings.Contains(content, "html") && !(up && n.Kind == "libre")) || (!up && strings.Contains(content, "json")) {
		resp.Body.Close()
		return fmt.Errorf("无效测速响应")
	}
	if up {
		var size int64
		size, e = io.Copy(io.Discard, io.LimitReader(resp.Body, 65537))
		if size > 65536 || (size != 0 && strings.Contains(content, "html")) || !wrote.Load() {
			e = fmt.Errorf("上传未确认")
		}
	} else {
		var count int64
		// Some Speedtest servers always send a fixed 10 MiB binary stream.
		// Count only the bytes read and close at the requested sample boundary.
		limit := int64(size) + 1
		// A LibreSpeed probe also reads just the first 16 KiB of its 1 MiB minimum block.
		prefixOK := n.Kind == "speedtest" || (n.Kind == "libre" && size < 1<<20)
		if prefixOK && strings.HasPrefix(content, "application/octet-stream") && (resp.ContentLength > int64(size) || resp.ContentLength < 0) {
			limit = int64(size)
		}
		count, e = io.Copy(io.Discard, io.LimitReader(byteCounter{resp.Body, total}, limit))
		if e == nil && count != int64(size) {
			e = fmt.Errorf("下载数据长度不符，收到 %d 字节", count)
		}
	}
	resp.Body.Close()
	if e != nil {
		return e
	}
	return nil
}

func liveTransfer(ctx context.Context, c *http.Client, n speedNode, payload []byte, total *atomic.Int64) error {
	up := payload != nil
	// Smaller first samples allow narrow links to finish. Limit each
	// direction to 32 MiB, unless the user selected a LAN transfer size.
	size := 64 << 10
	if n.Kind == "libre" {
		if n.Custom {
			size = sampleBytes
		} else if !up {
			size = 1 << 20
		}
	}
	if n.Kind == "lan" {
		size = n.size
	}
	start := time.Now()
	for i := 0; i < 16 && time.Since(start) < 3*time.Second; i++ {
		if n.Kind != "lan" && total.Load()+int64(size) > 8*sampleBytes {
			break
		}
		tick := time.Now()
		if err := transferBlock(ctx, c, n, size, payload, total); err != nil {
			return err
		}
		if n.Kind == "lan" {
			break
		}
		if n.Kind != "libre" || !n.Custom {
			// Target around 600 ms per sample while scaling up by at most 8x.
			size = max(64<<10, min(sampleBytes, size*8, int(float64(size)*.6/time.Since(tick).Seconds())))
			if n.Kind == "libre" && !up {
				size = max(1, size>>20) << 20
			}
		}

	}
	return nil
}
func liveNode(ctx context.Context, c *http.Client, n speedNode, v *liveReading, send func()) error {
	v.NodeIP = nodeReportedIP(ctx, c, n)
	v.Stage = "测量延迟"
	send()
	var last float64
	for i := 0; i < 5; i++ {
		timeout := 4 * time.Second
		if n.Extra {
			timeout = 9 * time.Second
		}
		ping, stop := context.WithTimeout(ctx, timeout)
		d, e := nodeDelay(ping, c, n)
		stop()
		if e != nil {
			return e
		}
		if i > 0 {
			v.RTT += d / 4
		}
		if i > 1 {
			v.Jitter += math.Abs(last-d) / 3
		}
		last = d
	}
	for _, up := range []bool{false, true} {
		var data []byte
		v.Stage = "下载测速"
		if up {
			v.Stage = "上传测速"
			data = make([]byte, max(sampleBytes, n.size))
			if _, e := rand.Read(data); e != nil {
				return e
			}
		}
		v.Progress = 0
		send()
		start := time.Now()
		var total atomic.Int64
		ended := make(chan error, 1)
		go func() { ended <- liveTransfer(ctx, c, n, data, &total) }()
		timer := time.NewTicker(120 * time.Millisecond)
		for {
			var done bool
			select {
			case <-timer.C:
			case err := <-ended:
				timer.Stop()
				if err != nil {
					return err
				}
				done = true
			}
			sec := time.Since(start).Seconds()
			rate := float64(total.Load()) * 8 / 1e6 / sec
			if up {
				v.Up = rate
			} else {
				v.Down = rate
			}
			v.Progress = min(.99, max(sec/3, float64(total.Load())/(8*sampleBytes)))
			if n.size > 0 {
				v.Progress = min(.99, float64(total.Load())/float64(n.size))
			}
			if done {
				v.Progress = 1
			}
			send()
			if done {
				break
			}
		}
	}
	return nil
}

// The official page performs the entire test in its own browser context.
// Accept only bounded numeric samples and validated client addresses.
func liveUSTC(parent context.Context, v *liveReading, send func()) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--ustc-live")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return fmt.Errorf("无法启动测速组件")
	}
	// Do not leave smart selection waiting for an unresponsive web view.
	first := time.AfterFunc(25*time.Second, cancel)
	defer first.Stop()
	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 1024), 1024)
	var final []byte
	for scan.Scan() {
		raw := scan.Bytes()
		if len(raw) == 0 {
			continue
		}
		if raw[0] != '~' {
			final = bytes.Clone(raw)
			continue
		}
		if bytes.HasPrefix(raw, []byte("~ip ")) {
			if ip := publicAddress(string(raw[4:])); ip != "" {
				v.NodeIP = ip
				send()
			}
			continue
		}
		if applyLiveSample(v, raw[1:]) {
			first.Stop()
			send()
		}
	}
	if scan.Err() != nil {
		cancel()
	}
	if err = cmd.Wait(); err != nil || ctx.Err() != nil {
		return fmt.Errorf("测速中断或超时，请检查网络后重试")
	}
	m, e := parseUSTC(final)
	if e != nil {
		return e
	}
	v.measurements = m
	return nil
}
func applyLiveSample(v *liveReading, b []byte) bool {
	var xs []float64
	if json.Unmarshal(b, &xs) != nil || len(xs) != 7 {
		return false
	}
	for _, x := range xs {
		if x < 0 || x > 1e7 {
			return false
		}
	}
	switch xs[0] {
	case 1:
		v.Stage = "下载测速"
		v.Progress = min(1, xs[5])
	case 2:
		v.Stage = "测量延迟"
		v.Progress = 0
	case 3:
		v.Stage = "上传测速"
		v.Progress = min(1, xs[6])
	default:
		return false
	}
	v.measurements = measurements{xs[1], xs[2], xs[3], xs[4]}
	return true
}
