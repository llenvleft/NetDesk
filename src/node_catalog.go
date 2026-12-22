package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	projectFeed     = "https://raw.githubusercontent.com/llenvleft/NetDesk/main/src/nodes.json"
	projectBackup   = "https://api.github.com/repos/llenvleft/NetDesk/contents/src/nodes.json?ref=main"
	libreFeed       = "https://librespeed.org/backend-servers/servers.php"
	catalogLimit    = 256 << 10
	catalogInterval = 24 * time.Hour
)

type nodeCatalog struct {
	Nodes   []speedNode
	Updated int64
}

var catalogID = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,62}$")

// Remote directories supply data only. LAN, custom and browser-based services
// remain under local control. DNS results are checked at dial time as well.
func validPublicNode(n speedNode) bool {
	if !catalogID.MatchString(n.ID) || strings.HasPrefix(n.ID, "local-") || n.Custom ||
		slices.Contains([]string{"auto", "lan", "nju", "ustc", "cloudflare"}, n.ID) {
		return false
	}
	v, err := validateNode(n)
	if err != nil || v.Base != n.Base || v.Name != n.Name || strings.ContainsFunc(n.Name+n.Region+n.Operator, func(r rune) bool { return unicode.Is(unicode.Cf, r) }) {
		return false
	}
	u, err := url.Parse(n.Base)
	if err != nil || u.Scheme != "https" || !slices.Contains([]string{"", "443", "8080", "8088", "51090"}, u.Port()) {
		return false
	}
	host := u.Hostname()
	if host != monitorHost(host) || !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || ip4(host) {
		return false
	}
	if strings.HasPrefix(n.ID, "libre-") && (!n.Extra || n.Kind != "libre") {
		return false
	}
	return true
}

func validCatalog(nodes []speedNode) bool {
	if len(nodes) == 0 || len(nodes) > 198 {
		return false
	}
	ids, urls := map[string]bool{}, map[string]bool{}
	for _, n := range fixedNodes() {
		urls[n.Base] = true
	}
	primary := 0
	for _, n := range nodes {
		if !validPublicNode(n) || ids[n.ID] || urls[n.Base] {
			return false
		}
		ids[n.ID], urls[n.Base] = true, true
		if !n.Extra {
			primary++
		}
	}
	return primary > 0 && primary <= 98 && len(nodes)-primary <= 100
}

func getFeed(ctx context.Context, c *http.Client, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if endpoint == projectBackup {
		req.Header.Set("Accept", "application/vnd.github.raw+json")
	}
	req.Header.Set("Cache-Control", "no-cache")
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, catalogLimit+1))
	if err != nil || len(data) > catalogLimit {
		return nil, fmt.Errorf("目录读取失败或过大")
	}
	return data, nil
}

// Only accept the two standard, same-origin LibreSpeed endpoint layouts.
// This source can update manual-only entries, never the smart selection pool.
func mergeLibre(base []speedNode, data []byte) ([]speedNode, bool) {
	var rows []struct {
		ID                                                         int
		Name, Server, SponsorName, DLURL, ULURL, PingURL, GetIPURL string
	}
	if json.Unmarshal(data, &rows) != nil || len(rows) == 0 || len(rows) > 500 {
		return nil, false
	}
	labels := map[string]speedNode{}
	used := map[string]bool{}
	var merged []speedNode
	for _, n := range base {
		if strings.HasPrefix(n.ID, "libre-") {
			labels[n.ID] = n
			continue
		}
		merged = append(merged, n)
		used[n.Base] = true
	}
	start := len(merged)
	for _, r := range rows {
		prefix, ok := strings.CutSuffix(r.DLURL, "garbage.php")
		if !ok || (prefix != "" && prefix != "backend/") || r.ULURL != prefix+"empty.php" || r.PingURL != r.ULURL || r.GetIPURL != prefix+"getIP.php" || r.ID <= 0 {
			continue
		}
		n := speedNode{ID: "libre-" + strconv.Itoa(r.ID), Kind: "libre", Extra: true, Operator: "其他", Name: strings.TrimSpace(r.SponsorName), Region: strings.TrimSpace(strings.SplitN(r.Name, " (", 2)[0]), Base: strings.TrimRight(strings.TrimRight(r.Server, "/")+"/"+prefix, "/")}
		if prev, ok := labels[n.ID]; ok && prev.Base == n.Base {
			n = prev
		}
		if n.Name == "" {
			n.Name = n.Region
			n.Region = ""
		}
		if !used[n.Base] && validPublicNode(n) {
			merged = append(merged, n)
			used[n.Base] = true
		}
	}
	if len(merged) == start || !validCatalog(merged) {
		return nil, false
	}
	return merged, true
}

func (s nodeSettings) directory() []speedNode {
	if s.Catalog != nil {
		return slices.Clone(s.Catalog.Nodes)
	}
	var nodes []speedNode
	check(json.Unmarshal(nodeDirectory, &nodes))
	return nodes
}

func (s *nodeSettings) normalizeSelection() bool {
	if s.Selected == "auto" || slices.ContainsFunc(s.all(), func(n speedNode) bool { return n.ID == s.Selected }) {
		return false
	}
	s.Selected = "auto"
	return true
}

func (s nodeSettings) due(now time.Time) bool {
	elapsed := now.Sub(time.Unix(s.LastAttempt, 0))
	return s.Daily && (s.LastAttempt == 0 || elapsed < 0 || elapsed >= catalogInterval)
}

// GitHub's contents API is a fallback for networks where the raw host is unavailable.
func fetchProject(ctx context.Context, c *http.Client) []speedNode {
	for _, endpoint := range []string{projectFeed, projectBackup} {
		attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
		data, err := getFeed(attempt, c, endpoint)
		cancel()
		var nodes []speedNode
		if err == nil && json.Unmarshal(data, &nodes) == nil && validCatalog(nodes) {
			return nodes
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil
}

func (s *nodeSettings) refresh(ctx context.Context, c *http.Client) (string, error) {
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	project := make(chan []speedNode, 1)
	go func() { project <- fetchProject(ctx, c) }()
	libre, err := getFeed(ctx, c, libreFeed)
	nodes := <-project
	if err := ctx.Err(); err == context.Canceled {
		return "", err
	}
	old := s.directory()
	projectOK := nodes != nil
	if !projectOK {
		nodes = old
	}
	var libreOK bool
	if err == nil {
		if merged, ok := mergeLibre(nodes, libre); ok {
			nodes = merged
			libreOK = true
		}
	}
	if !projectOK && !libreOK {
		return "", fmt.Errorf("未能获取有效的节点目录，请检查网络后重试。已保留原列表。")
	}
	if !libreOK && s.Catalog != nil {
		// A partial refresh must not undo an earlier successful LibreSpeed sync.
		primary := slices.DeleteFunc(slices.Clone(nodes), func(n speedNode) bool { return strings.HasPrefix(n.ID, "libre-") })
		for _, n := range old {
			if strings.HasPrefix(n.ID, "libre-") {
				primary = append(primary, n)
			}
		}
		if !validCatalog(primary) {
			return "", fmt.Errorf("目录合并失败，已保留原列表。")
		}
		nodes = primary
	}
	prev := map[string]speedNode{}
	for _, n := range old {
		prev[n.ID] = n
	}
	added, changed := 0, 0
	for _, n := range nodes {
		if v, exists := prev[n.ID]; !exists {
			added++
		} else if v != n {
			changed++
		}
		delete(prev, n.ID)
	}
	msg := "节点已是最新"
	if added+changed+len(prev) > 0 {
		msg = fmt.Sprintf("新增 %d · 变更 %d · 移除 %d", added, changed, len(prev))
	}
	if !projectOK {
		msg = "NetDesk 源不可用，仅同步 LibreSpeed · " + msg
	}
	if !libreOK {
		msg = "LibreSpeed 源不可用，仅同步 NetDesk · " + msg
	}
	s.Catalog = &nodeCatalog{Nodes: nodes, Updated: time.Now().Unix()}
	return msg, nil
}
