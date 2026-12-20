package diag

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

type modelHub struct {
	mu       sync.Mutex
	capture  *capture
	profiles []Profile
	save     func([]Profile)
	keys     map[string]string
	pending  *modelPreview
}

type modelPreview struct {
	Ticket, Endpoint, Body string
	Aliases                []string
	revision               uint64
	profile                Profile
	until                  time.Time
}

func (h *modelHub) index(id string) int {
	return slices.IndexFunc(h.profiles, func(p Profile) bool { return p.ID == id })
}

type profileAction struct {
	Action, Key string
	Clear       bool
	Profile     Profile
}

func (h *modelHub) configure(r *http.Request) (any, error) {
	var v profileAction
	if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&v) != nil {
		return nil, errors.New("请检查模型配置")
	}
	state, err := h.apply(&v)
	if err != nil {
		return nil, err
	}
	// Run network requests outside the configuration lock.
	switch v.Action {
	case "models":
		return v.Profile.list(r.Context(), v.Key)
	case "test":
		_, err := v.Profile.chat(r.Context(), v.Key, v.Profile.body("Reply only with OK.", "Connection test"))
		return true, err
	}
	return state, nil
}

func (h *modelHub) apply(v *profileAction) (any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := v.Profile
	i := h.index(p.ID)
	if p.ID != "" && i < 0 {
		return nil, errors.New("配置已删除，请重新选择")
	}
	switch v.Action {
	case "list":
	case "delete":
		if i < 0 {
			return nil, errors.New("请选择要删除的配置")
		}
		profiles := slices.Delete(slices.Clone(h.profiles), i, i+1)
		if h.save != nil {
			h.save(profiles)
		}
		h.profiles = profiles
		delete(h.keys, p.ID)
		h.pending = nil
		p.ID = ""
	case "save", "models", "test":
		if err := p.normalize(v.Action != "models"); err != nil {
			return nil, err
		}
		if len(v.Key) > 4096 || strings.IndexFunc(v.Key, func(c rune) bool { return c < 33 || c > 126 }) >= 0 {
			return nil, errors.New("请检查 API Key，不能含空白字符")
		}
		key := v.Key
		if key == "" && i >= 0 && !v.Clear && h.profiles[i].Base == p.Base && h.profiles[i].Protocol == p.Protocol {
			key = h.keys[p.ID]
		}
		if v.Action != "save" {
			v.Profile, v.Key = p, key
			return nil, nil
		}
		if p.Name == "" {
			return nil, errors.New("请填写配置名称")
		}
		profiles := slices.Clone(h.profiles)
		if i < 0 {
			if len(profiles) >= 32 {
				return nil, errors.New("最多保存 32 组配置")
			}
			p.ID = rand.Text()
			profiles = append(profiles, p)
		} else {
			profiles[i] = p
		}
		if h.save != nil {
			h.save(profiles)
		}
		h.profiles = profiles
		h.keys[p.ID] = key
		h.pending = nil
	default:
		return nil, errors.New("无效配置操作")
	}
	configured := map[string]bool{}
	for _, item := range h.profiles {
		configured[item.ID] = h.keys[item.ID] != ""
	}
	return map[string]any{"items": slices.Clone(h.profiles), "hasKey": configured, "id": p.ID}, nil
}

// Only redact strings in the bounded evidence document. In particular, a
// numeric JSON value or timestamp must not be turned into an address alias.
var ipv6Candidate = regexp.MustCompile("[a-fA-F0-9:]*:[a-fA-F0-9:]*:[a-fA-F0-9:.]*")
var ipv4Candidate = regexp.MustCompile("(?:[0-9]{1,3}[.]){3}[0-9]{1,3}")

func modelContext(q question, a answer) (string, []string) {
	a.Incomplete = nil
	labels := map[netip.Addr]string{}
	var aliases []string
	replace := func(raw string) string {
		value := strings.TrimRight(raw, ".")
		ip, e := netip.ParseAddr(value)
		prefix := ""
		if e != nil && strings.HasPrefix(value, ":") {
			prefix = ":"
			ip, e = netip.ParseAddr(value[1:])
		}
		if e != nil {
			return raw
		}
		if labels[ip] == "" {
			label := fmt.Sprintf("主机%d", len(labels)+1)
			labels[ip] = label
			aliases = append(aliases, label+" = "+ip.String())
		}
		return prefix + labels[ip] + raw[len(value):]
	}
	mask := func(s string) string {
		return ipv4Candidate.ReplaceAllStringFunc(ipv6Candidate.ReplaceAllStringFunc(s, replace), replace)
	}
	// Scan each textual value independently, including filters and evidence.
	a.Scope = mask(a.Scope)
	a.Summary = mask(a.Summary)
	a.Limit = mask(a.Limit)
	for i := range a.Findings {
		f := &a.Findings[i]
		f.Fact, f.Title, f.Next = mask(f.Fact), mask(f.Title), mask(f.Next)
		for j := range f.Evidence {
			p := &f.Evidence[j]
			p.Src, p.Dst, p.Info = mask(p.Src), mask(p.Dst), mask(p.Info)
		}
	}
	payload, _ := json.MarshalIndent(map[string]any{"当前问题": mask(q.Turns[len(q.Turns)-1]), "包头统计及代表包": a}, "", "  ")
	return string(payload), aliases
}

func (h *modelHub) preview(r *http.Request) (any, error) {
	q, a, e := h.capture.answerFor(r)
	if e != nil {
		return nil, e
	}
	if a.Matched == 0 {
		return nil, errors.New("没有匹配包")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	i := h.index(q.Model)
	if i < 0 {
		return nil, errors.New("请先保存并选择模型配置")
	}
	p := h.profiles[i]
	if err := p.normalize(true); err != nil {
		return nil, err
	}
	input, aliases := modelContext(q, a)
	var raw bytes.Buffer
	if e := json.Indent(&raw, p.body(system, input), "", "  "); e != nil {
		return nil, e
	}
	v := &modelPreview{Ticket: rand.Text(), Endpoint: p.endpoint(), Body: raw.String(), Aliases: aliases, profile: p, revision: q.Revision, until: time.Now().Add(3 * time.Minute)}
	h.pending = v
	ticket := v.Ticket
	time.AfterFunc(3*time.Minute, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.pending != nil && h.pending.Ticket == ticket {
			h.pending = nil
		}
	})
	return v, nil
}
func (h *modelHub) interpret(r *http.Request) (any, error) {
	var v struct {
		Ticket  string
		Confirm bool
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&v) != nil {
		return nil, errors.New("预览凭证无效")
	}
	h.mu.Lock()
	pending := h.pending
	if pending == nil || pending.Ticket != v.Ticket || time.Now().After(pending.until) {
		h.mu.Unlock()
		return nil, errors.New("预览已过期，请重新提问")
	}
	h.pending = nil
	key := h.keys[pending.profile.ID]
	h.mu.Unlock()
	if !v.Confirm {
		return nil, nil
	}
	c := h.capture
	c.mu.Lock()
	valid := c.cancel == nil && c.revision == pending.revision
	c.mu.Unlock()
	if !valid {
		return nil, errors.New("抓包已变化，请重新提问")
	}
	text, e := pending.profile.chat(r.Context(), key, []byte(pending.Body))
	return map[string]string{"text": text}, e
}
