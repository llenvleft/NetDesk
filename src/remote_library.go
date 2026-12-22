package main

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Persist only connection parameters. Never marshal remoteRequest, which
// also carries authentication material, terminal input and session tokens.
type terminalProfile struct {
	Clipboard             bool `json:",omitempty"`
	ID, Name, Group, Kind string
	Host                  string `json:",omitempty"`
	Port                  int    `json:",omitempty"`
	User                  string `json:",omitempty"`
	Auth                  string `json:",omitempty"`
	Charset               string `json:",omitempty"`
	Display               string `json:",omitempty"`
	Device                string `json:",omitempty"`
	Baud                  int    `json:",omitempty"`
	Bits                  int    `json:",omitempty"`
	Stops                 int    `json:",omitempty"`
	Parity                string `json:",omitempty"`
	EOL                   string `json:",omitempty"`
	Saved                 bool   `json:",omitempty"`
	Echo                  bool   `json:",omitempty"`
}
type terminalFolder struct{ ID, Name, Parent string }
type terminalLibrary struct {
	Revision int64
	Groups   []terminalFolder
	Profiles []terminalProfile
}

const libraryKey = "remote-library-v1"

var libraryMu sync.Mutex
var libraryID = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

func validLabel(name string, max int) bool {
	return strings.TrimSpace(name) != "" && utf8.RuneCountInString(name) <= max && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (p terminalProfile) validate() {
	if p.Clipboard && p.Kind != "rdp" {
		panic("仅 RDP 支持配置剪贴板重定向")
	}
	if !validLabel(p.Name, 256) {
		panic("终端名称不能为空，最多 256 个字符")
	}
	if p.User != "" && (!validLabel(p.User, 128) || p.User != strings.TrimSpace(p.User)) {
		panic("请核对登录账号，最多 128 个字符")
	}
	if p.Kind != "serial" {
		remoteRequest{Host: p.Host, Port: p.Port}.address()
	}
	switch p.Kind {
	case "rdp", "vnc":
		if p.Kind == "rdp" {
			(remoteRequest{Display: p.Display}).desktopSize()
		}
		return
	case "serial":
		if len(p.Device) > 512 || strings.IndexFunc(p.Device, unicode.IsControl) >= 0 || p.Baud < 50 || p.Baud > 4000000 || p.Bits < 5 || p.Bits > 8 || (p.Stops != 1 && p.Stops != 2) || !slices.Contains([]string{"none", "odd", "even"}, p.Parity) {
			panic("串口配置无效")
		}
	case "ssh":
		if !slices.Contains([]string{"password", "key"}, p.Auth) {
			panic("请核对 SSH 用户名和登录方式")
		}
	case "telnet":
	default:
		panic("不支持的远程连接类型")
	}
	if p.Kind != "ssh" && !slices.Contains([]string{"CR", "LF", "CRLF"}, p.EOL) {
		panic("回车设置无效")
	}
	if !slices.Contains([]string{"default", "utf-8", "gbk", "gb18030", "big5", "windows-1252", "shift_jis", "euc-kr"}, p.Charset) {
		panic("编码无效")
	}
}

func (b terminalLibrary) validate() {
	ids := map[string]bool{}
	unique := func(id string) {
		if !libraryID.MatchString(id) || ids[id] {
			panic("分组或终端标识无效或重复")
		}
		ids[id] = true
	}
	parents := map[string]string{}
	names := map[[2]string]bool{}
	for _, g := range b.Groups {
		unique(g.ID)
		if !validLabel(g.Name, 128) {
			panic("分组名称不能为空，最多 128 个字符")
		}
		pair := [2]string{g.Parent, strings.TrimSpace(g.Name)}
		if names[pair] {
			panic("同一层级已有同名分组，请调整名称")
		}
		names[pair] = true
		parents[g.ID] = g.Parent
	}
	for _, g := range b.Groups {
		for id, depth := g.ID, 0; id != ""; depth++ {
			if depth >= 32 {
				panic("分组不可循环嵌套，层级最多为 32 层")
			}
			parent, ok := parents[id]
			if !ok {
				panic("上级分组不存在")
			}
			id = parent
		}
	}
	for _, p := range b.Profiles {
		unique(p.ID)
		if _, ok := parents[p.Group]; p.Group != "" && !ok {
			panic("终端分组不存在")
		}
		p.validate()
	}
}
func remoteLibrary(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Op         string
		Library    terminalLibrary
		Credential *terminalChange
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&q); err != nil || d.Decode(new(any)) != io.EOF {
		panic("终端库格式错误或数据过大")
	}
	libraryMu.Lock()
	defer libraryMu.Unlock()
	b := loadTerminalStore()
	switch q.Op {
	case "list":
		jsonOut(w, b.terminalLibrary)
	case "save":
		if q.Library.Revision != b.Revision {
			panic("终端库已变更，请重新打开后操作")
		}
		q.Library.validate()
		q.Library.Revision++
		b.save(q.Library, q.Credential)
		jsonOut(w, q.Library.Revision)
	default:
		panic("未知的终端库操作")
	}
}
