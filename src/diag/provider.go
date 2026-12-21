package diag

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Only these fields are persisted. Credentials never form part of a Profile.
type Profile struct{ ID, Name, Protocol, Base, Model string }

var validPath = regexp.MustCompile("^[a-zA-Z0-9._~/-]*$")
var validHost = regexp.MustCompile("^[a-zA-Z0-9.-]+$")

func (p *Profile) normalize(requireModel bool) error {
	p.Base = strings.TrimRight(strings.TrimSpace(p.Base), "/")
	p.Name, p.Model = strings.TrimSpace(p.Name), strings.TrimSpace(p.Model)
	if p.Protocol != "openai" && p.Protocol != "anthropic" {
		return errors.New("请选择兼容协议")
	}
	if len(p.Name) > 150 || len(p.Model) > 256 || strings.ContainsAny(p.Name+p.Model, "\r\n\t") || requireModel && p.Model == "" {
		return errors.New("请检查名称并填写模型 ID")
	}
	u, e := url.Parse(p.Base)
	if e != nil || len(p.Base) > 1024 || u.Hostname() == "" || strings.ContainsAny(p.Base, "?#%\\") || u.User != nil || u.Opaque != "" || !validPath.MatchString(u.Path) || strings.HasSuffix(u.Host, ":") || u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("请填写 API 基址，不要包含凭据、查询参数或片段")
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == ".." || part == "." {
			return errors.New("基址路径无效")
		}
	}
	if u.Port() != "" {
		if n, e := strconv.ParseUint(u.Port(), 10, 16); e != nil || n == 0 {
			return errors.New("端口无效")
		}
	}
	if strings.EqualFold(u.Hostname(), "localhost") {
		u.Host = "127.0.0.1" + strings.TrimPrefix(u.Host, u.Hostname())
	}
	ip, e := netip.ParseAddr(u.Hostname())
	if e != nil && !validHost.MatchString(u.Hostname()) {
		return errors.New("请检查主机名")
	}
	if u.Scheme == "http" && !ip.IsLoopback() && !ip.IsPrivate() {
		return errors.New("公网及域名地址须使用 HTTPS。HTTP 仅允许回环地址或私网 IP")
	}
	for _, suffix := range []string{"/chat/completions", "/messages", "/models"} {
		if strings.HasSuffix(u.Path, suffix) {
			u.Path = strings.TrimSuffix(u.Path, suffix)
			break
		}
	}
	p.Base = strings.TrimRight(u.String(), "/")
	return nil
}
func (p Profile) endpoint() string {
	if p.Protocol == "anthropic" {
		return p.Base + "/messages"
	}
	return p.Base + "/chat/completions"
}
func (p Profile) body(prompt, input string) []byte {
	messages := []map[string]string{{"role": "user", "content": input}}
	data := map[string]any{"model": p.Model, "stream": false}
	if p.Protocol == "anthropic" {
		data["system"] = prompt
		data["max_tokens"] = 2048
	} else {
		messages = append([]map[string]string{{"role": "system", "content": prompt}}, messages...)
	}
	data["messages"] = messages
	raw, _ := json.Marshal(data)
	return raw
}

var providerClient = &http.Client{
	Transport:     &http.Transport{Proxy: nil, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10, IdleConnTimeout: 30 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Timeout:       120 * time.Second,
}

func (p Profile) call(ctx context.Context, key string, body []byte, out any) error {
	method, dest := "POST", p.endpoint()
	if body == nil {
		method, dest = "GET", p.Base+"/models"
	}
	req, err := http.NewRequestWithContext(ctx, method, dest, bytes.NewReader(body))
	if err != nil {
		return errors.New("API 地址无效")
	}
	req.Header.Set("Content-Type", "application/json")
	if p.Protocol == "anthropic" {
		req.Header.Set("anthropic-version", "2023-06-01")
		if key != "" {
			req.Header.Set("x-api-key", key)
		}
	} else if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := providerClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("模型响应超时，可重试或切换模型")
		}
		return errors.New("无法连接模型服务，请检查地址、网络和 TLS 证书")
	}
	defer res.Body.Close()
	// Never reflect upstream error pages, which can contain credentials or queries.
	if res.StatusCode != 200 {
		detail := "请检查服务、模型 ID 与协议"
		switch res.StatusCode {
		case 401, 403:
			detail = "请检查 API Key 和模型权限"
		case 429:
			detail = "服务限流或额度不足"
		case 404:
			detail = "请核对基址和模型 ID，若不支持列表，可手填模型 ID"
		}
		return fmt.Errorf("模型服务 HTTP %d，%s", res.StatusCode, detail)
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if e != nil || len(raw) > 2<<20 || json.Unmarshal(raw, out) != nil {
		return errors.New("模型响应过大或格式不兼容，请检查协议")
	}
	return nil
}
func (p Profile) list(ctx context.Context, key string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var result struct{ Data []struct{ ID string } }
	if e := p.call(ctx, key, nil, &result); e != nil {
		return nil, e
	}
	ids := []string{}
	for _, v := range result.Data {
		if v.ID != "" && len(v.ID) <= 256 && !strings.ContainsAny(v.ID, "\r\n\t") && (key == "" || !strings.Contains(v.ID, key)) {
			ids = append(ids, v.ID)
		}
		if len(ids) == 1000 {
			break
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("没有获取到模型，请手填模型 ID")
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}
func (p Profile) chat(ctx context.Context, key string, body []byte) (string, error) {
	var result struct {
		Choices []struct {
			Message struct{ Content string }
			Finish  string `json:"finish_reason"`
		}
		Content []struct{ Type, Text string }
		Stop    string `json:"stop_reason"`
	}
	if err := p.call(ctx, key, body, &result); err != nil {
		return "", err
	}
	var text string
	if p.Protocol == "anthropic" {
		for _, block := range result.Content {
			if block.Type == "text" {
				text += block.Text + "\n"
			}
		}
	} else if len(result.Choices) > 0 {
		text = result.Choices[0].Message.Content
	}
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 32000 || key != "" && strings.Contains(text, key) {
		return "", errors.New("未收到可显示的文本，请选择兼容的对话模型")
	}
	if result.Stop == "max_tokens" || len(result.Choices) > 0 && result.Choices[0].Finish == "length" {
		text += "\n（模型输出被截断）"
	}
	return text, nil
}
