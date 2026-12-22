package main

import (
	"cmp"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// The embedded directory is the offline fallback. Public endpoints are
// selected by ID. Custom servers are never probed by smart selection.
//
//go:embed nodes.json
var nodeDirectory []byte

type speedNode struct {
	ID, Name, Region, Operator, Base, Kind string
	Custom, Extra                          bool
	pair                                   string
	size                                   int
}
type nodeSettings struct {
	Selected    string
	Custom      []speedNode
	Catalog     *nodeCatalog `json:",omitempty"`
	Daily       bool
	LastAttempt int64
}

var nodeMu, refreshMu sync.Mutex

func fixedNodes() []speedNode {
	return []speedNode{
		{ID: "ustc", Name: "中国科学技术大学", Region: "安徽合肥", Operator: "教育网", Base: strings.TrimSuffix(ustcURL, "/"), Kind: "ustc"},
		{ID: "cloudflare", Name: "Cloudflare", Region: "全球就近接入", Operator: "Anycast", Base: "https://speed.cloudflare.com", Kind: "cloudflare"},
	}
}

func (s nodeSettings) publicNodes() []speedNode { return append(fixedNodes(), s.directory()...) }
func (s nodeSettings) group(extra bool) []speedNode {
	return slices.DeleteFunc(s.publicNodes(), func(n speedNode) bool { return n.Extra != extra })
}
func readNodes() nodeSettings {
	s := nodeSettings{Selected: "auto"}
	loadJSON("speed-nodes", &s)
	if s.Catalog != nil && !validCatalog(s.Catalog.Nodes) {
		s.Catalog = nil
	}
	s.normalizeSelection()
	return s
}
func (s nodeSettings) all() []speedNode { return append(slices.Clone(s.Custom), s.publicNodes()...) }
func (s nodeSettings) find(id string) speedNode {
	for _, n := range s.all() {
		if n.ID == id {
			return n
		}
	}
	panic("节点已不存在，请重新选择")
}

var servicePath = regexp.MustCompile("^(/[a-zA-Z0-9_.~-]+)*$")

func validateNode(n speedNode) (speedNode, error) {
	n.Name = strings.TrimSpace(n.Name)
	n.Operator = strings.TrimSpace(n.Operator)
	n.Region = strings.TrimSpace(n.Region)
	if n.Name == "" || (n.Kind != "libre" && n.Kind != "speedtest") {
		return n, fmt.Errorf("请填写节点名并选择服务类型")
	}
	for _, v := range []string{n.Name, n.Region, n.Operator} {
		if len([]rune(v)) > 48 || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return n, fmt.Errorf("节点信息限 48 个字符，请去掉换行等控制字符")
		}
	}
	raw := strings.TrimSpace(n.Base)
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 512 || u.User != nil || monitorHost(u.Hostname()) == "" || strings.ContainsAny(raw, "?#%\\") || strings.HasSuffix(u.Host, ":") {
		return n, fmt.Errorf("请填写服务基址，不能含账号、参数、转义符或片段")
	}
	if u.Port() != "" {
		p, e := strconv.Atoi(u.Port())
		if e != nil || p < 1 || p > 65535 {
			return n, fmt.Errorf("端口应为 1 至 65535")
		}
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && (ip.IsLoopback() || ip.IsPrivate() || u.Hostname() == "localhost")) {
		return n, fmt.Errorf("公网服务请使用 HTTPS，HTTP 仅支持内网 IPv4 或 localhost")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if !servicePath.MatchString(u.Path) || slices.Contains(strings.Split(u.Path, "/"), "..") || slices.Contains(strings.Split(u.Path, "/"), ".") {
		return n, fmt.Errorf("服务路径无效")
	}
	n.Base = u.String()
	n.Custom = true
	n.Extra = false
	return n, nil
}

func speedNodes(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Op, ID string
		Daily  bool
		Node   speedNode
	}
	decode(r, &q)
	var message string
	var updated *nodeCatalog
	var attempt int64
	var failed bool
	if q.Op == "refresh" || q.Op == "daily" {
		if !refreshMu.TryLock() {
			panic("节点正在更新，请稍后再试")
		}
		defer refreshMu.Unlock()
		snapshot := readNodes()
		if q.Op == "refresh" || snapshot.due(time.Now()) {
			c := publicSpeedConnection()
			defer c.CloseIdleConnections()
			var err error
			message, err = snapshot.refresh(r.Context(), c)
			if r.Context().Err() != nil {
				return
			}
			attempt = time.Now().Unix()
			if err != nil {
				failed = true
				message = err.Error()
			} else {
				updated = snapshot.Catalog
			}
		}
	}
	nodeMu.Lock()
	defer nodeMu.Unlock()
	s := readNodes()
	idx := slices.IndexFunc(s.Custom, func(n speedNode) bool { return n.ID == q.ID })
	switch q.Op {
	case "", "list":
	case "daily", "refresh":
		if attempt != 0 {
			s.LastAttempt = attempt
		}
		if updated != nil {
			s.Catalog = updated
		}
	case "schedule":
		s.Daily = q.Daily
	case "reset":
		if !refreshMu.TryLock() {
			panic("请等待节点更新完成")
		}
		defer refreshMu.Unlock()
		s.Catalog = nil
		s.Daily = false
		s.LastAttempt = 0
		message = "已恢复内置节点，自动更新已关闭"
	case "save":
		n, e := validateNode(q.Node)
		check(e)
		if q.ID == "" {
			if len(s.Custom) >= 100 {
				panic("最多保存 100 个自定义节点")
			}
			n.ID = "local-" + token()[:16]
			s.Custom = append(s.Custom, n)
		} else {
			if idx < 0 {
				panic("仅可编辑已保存的自定义节点")
			}
			n.ID = q.ID
			s.Custom[idx] = n
		}
		s.Selected = n.ID
	case "delete":
		if idx < 0 {
			panic("仅可删除自定义节点")
		}
		s.Custom = slices.Delete(s.Custom, idx, idx+1)
		if s.Selected == q.ID {
			s.Selected = "auto"
		}
	case "select":
		if q.ID != "auto" {
			s.find(q.ID)
		}
		s.Selected = q.ID
	default:
		panic("操作无效")
	}
	if s.normalizeSelection() {
		message += " · 原节点已移除，已切换至智能选择"
	}
	if q.Op != "" && q.Op != "list" && !(q.Op == "daily" && attempt == 0) {
		saveJSON("speed-nodes", s)
	}
	var updatedAt int64
	if s.Catalog != nil {
		updatedAt = s.Catalog.Updated
	}
	jsonOut(w, M{
		"Selected": s.Selected, "Nodes": s.all(), "Updated": updatedAt,
		"Daily": s.Daily, "Due": s.due(time.Now()), "NextCheck": s.LastAttempt + int64(catalogInterval/time.Second),
		"Message": message, "Failed": failed,
	})
}

func (n speedNode) label() string {
	fields := []string{}
	for _, v := range []string{n.Region, n.Operator, n.Name} {
		if v != "" {
			fields = append(fields, v)
		}
	}
	return strings.Join(fields, " · ")
}
func (n speedNode) endpoints() (ping, down, up string) {
	size := sampleBytes
	if n.size != 0 {
		size = n.size
	}
	switch n.Kind {
	case "lan":
		return "/__down?bytes=0", fmt.Sprintf("/__down?bytes=%d", size), "/__up"
	case "libre":
		return "/empty.php", fmt.Sprintf("/garbage.php?ckSize=%d", max(1, size>>20)), "/empty.php"
	case "cloudflare":
		return "/__down?bytes=0", fmt.Sprintf("/__down?bytes=%d", size), "/__up"
	default:
		return "/hello", fmt.Sprintf("/download?size=%d", size), "/upload"
	}
}

func nodeDelay(ctx context.Context, c *http.Client, n speedNode) (float64, error) {
	path, _, _ := n.endpoints()
	method := "GET"
	if n.Kind == "ustc" {
		method = "HEAD"
		path = "/"
	}
	req, e := http.NewRequestWithContext(ctx, method, n.Base+path, nil)
	if e != nil {
		return 0, e
	}
	req.Header.Set("Cache-Control", "no-store")
	if n.pair != "" {
		req.Header.Set("X-Pair", n.pair)
	}
	start := time.Now()
	res, e := c.Do(req)
	if e != nil {
		return 0, e
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return 0, fmt.Errorf("节点返回 HTTP %d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 4097))
	if e != nil || len(b) > 4096 || (n.Kind == "speedtest" && len(b) == 0) || (method != "HEAD" && !(n.Kind == "libre" && len(b) == 0) && strings.Contains(strings.ToLower(res.Header.Get("Content-Type")), "html")) {
		return 0, fmt.Errorf("测速接口响应无效")
	}
	return time.Since(start).Seconds() * 1000, nil
}

type probeResult struct {
	Node speedNode
	MS   float64
}

// The USTC page performs its own checks. Other built-ins must actually
// deliver a bounded binary sample and accept an upload before ranking.
func probeOne(ctx context.Context, c *http.Client, n speedNode) (float64, string) {
	ms, err := nodeDelay(ctx, c, n)
	if err != nil {
		return 0, "连接失败"
	}
	if n.Kind == "ustc" {
		return ms, "官网可达"
	}
	if n.Custom {
		return ms, "连接通过"
	}
	size := 16 << 10
	var total atomic.Int64
	if err = transferBlock(ctx, c, n, size, nil, &total); err != nil {
		return 0, "下载失败"
	}
	payload := make([]byte, 8192)
	if _, err = rand.Read(payload); err != nil {
		return 0, "准备失败"
	}
	if err = transferBlock(ctx, c, n, len(payload), payload, &total); err != nil {
		return 0, "上传失败"
	}
	return ms, "双向通过"
}

type checkState struct {
	MS     float64
	Status string
}

func probeSpeedNodes(ctx context.Context, c *http.Client, nodes []speedNode, manual bool, report func(string, checkState)) []probeResult {
	results := make([]probeResult, len(nodes))
	var wg sync.WaitGroup
	parallel := 12
	if len(nodes) > 0 && nodes[0].Extra {
		parallel = 6
	}
	slots := make(chan struct{}, parallel)
	var mu sync.Mutex
	for i, n := range nodes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			limit := 2700 * time.Millisecond
			if manual {
				limit = 7 * time.Second
			}
			if n.Extra {
				limit = 18 * time.Second
			}
			t, stop := context.WithTimeout(ctx, limit)
			defer stop()
			ms, status := probeOne(t, c, n)
			if ms == 0 && t.Err() == context.DeadlineExceeded {
				status = "检测超时"
			}
			results[i] = probeResult{n, ms}
			if report != nil && ctx.Err() == nil {
				mu.Lock()
				report(n.ID, checkState{ms, status})
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return results
}
func probeNodes(w http.ResponseWriter, r *http.Request) {
	var q struct {
		ID            string
		Extra, Stream bool
		IDs           []string
	}
	decode(r, &q)
	s := readNodes()
	nodes := s.group(q.Extra)
	if q.ID != "" {
		nodes = []speedNode{s.find(q.ID)}
	} else if q.IDs != nil {
		if len(q.IDs) > 100 {
			panic("节点列表过长")
		}
		nodes = slices.DeleteFunc(nodes, func(n speedNode) bool { return !slices.Contains(q.IDs, n.ID) })
	}
	c := speedClient(len(nodes) != 1 || !nodes[0].Custom)
	defer c.CloseIdleConnections()
	if q.Stream {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		enc := json.NewEncoder(w)
		probeSpeedNodes(ctx, c, nodes, true, func(id string, state checkState) {
			if enc.Encode(M{"ID": id, "MS": state.MS, "Status": state.Status}) != nil {
				cancel()
				return
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		})
		return
	}
	data := map[string]float64{}
	for _, p := range probeSpeedNodes(r.Context(), c, nodes, true, nil) {
		data[p.Node.ID] = p.MS
	}
	jsonOut(w, data)
}
func rankNodes(results []probeResult, exit exitInfo) []speedNode {
	score := func(p probeResult) float64 {
		// A HEAD request to the university page does not include the
		// browser startup or its checks. Prefer native transfers first.
		if p.Node.Kind == "ustc" {
			return 1e9
		}
		ms := p.MS
		if exit.Operator != "" && p.Node.Operator == exit.Operator {
			ms *= .70
		}
		if exit.Region != "" && p.Node.Region != "" && (strings.HasPrefix(exit.Region, p.Node.Region) || strings.HasPrefix(p.Node.Region, exit.Region)) {
			ms *= .85
		}
		return ms
	}
	slices.SortStableFunc(results, func(a, b probeResult) int { return cmp.Compare(score(a), score(b)) })
	var nodes []speedNode
	for _, p := range results {
		if p.MS > 0 && !p.Node.Custom && !p.Node.Extra {
			nodes = append(nodes, p.Node)
		}
	}
	return nodes
}

// Ask the selected server only, with the transfer client. This is optional:
// an unavailable address must not prevent the throughput measurement.
func nodeReportedIP(ctx context.Context, c *http.Client, n speedNode) string {
	var path string
	switch n.Kind {
	case "cloudflare":
		path = "/cdn-cgi/trace"
	case "libre":
		path = "/getIP.php"
	default:
		return ""
	}
	t, stop := context.WithTimeout(ctx, 1600*time.Millisecond)
	defer stop()
	res, err := carrierRequest(t, c, http.MethodGet, n.Base+path, nil)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	if err != nil || len(data) > 8192 {
		return ""
	}
	raw := strings.TrimSpace(string(data))
	if n.Kind == "cloudflare" {
		for _, line := range strings.Split(raw, "\n") {
			if ip, ok := strings.CutPrefix(line, "ip="); ok {
				return publicAddress(ip)
			}
		}
		return ""
	}
	var info struct{ ProcessedString string }
	if json.Unmarshal(data, &info) == nil {
		raw = info.ProcessedString
	}
	if fields := strings.Fields(raw); len(fields) > 0 {
		return publicAddress(fields[0])
	}
	return ""
}

// The NJU page requires interactive browser verification. Never treat a
// browser-only link as a healthy throughput endpoint or give it app bindings.
func speedSite(w http.ResponseWriter, r *http.Request) {
	var q struct{ ID string }
	decode(r, &q)
	url := map[string]string{"nju": "https://test.nju.edu.cn/", "ustc": ustcURL}[q.ID]
	if url == "" {
		panic("不支持的网站")
	}
	check(openSpeedSite(url))
	jsonOut(w, true)
}
