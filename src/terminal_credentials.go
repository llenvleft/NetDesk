package main

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"
)

// Only the backend sees the encrypted values. A single SQLite row keeps the
// profiles and password changes atomic, including deletion and erase-all.
type terminalStore struct {
	terminalLibrary
	Sealed map[string][]byte `json:",omitempty"`
}

type terminalChange struct {
	ID, Password string
	Remove       bool
}

func loadTerminalStore() terminalStore {
	b := terminalStore{terminalLibrary: terminalLibrary{Groups: []terminalFolder{}, Profiles: []terminalProfile{}}}
	loadJSON(libraryKey, &b)
	return b
}

func (p terminalProfile) endpoint() string {
	if p.Kind == "serial" {
		return serialName(p.Device)
	}
	return remoteRequest{Host: p.Host, Port: p.Port}.address()
}
func (p terminalProfile) binding() string {
	b, err := json.Marshal([]string{"netdesk-login-v1", p.ID, p.Kind, p.endpoint(), p.User, p.Auth})
	check(err)
	return string(b)
}

// Renaming and moving are safe. A copied profile, a new account or a changed
// destination must never inherit the old password, even from a stale tab.
func (b terminalStore) save(next terminalLibrary, change *terminalChange) {
	prev := make(map[string]terminalProfile, len(b.Sealed))
	for _, p := range b.Profiles {
		if len(b.Sealed[p.ID]) != 0 {
			prev[p.ID] = p
		}
	}
	sealed := make(map[string][]byte, len(b.Sealed))
	found := false
	for i := range next.Profiles {
		p := &next.Profiles[i]
		if old, ok := prev[p.ID]; ok && old.binding() == p.binding() {
			sealed[p.ID] = b.Sealed[p.ID]
		}
		if change != nil && change.ID == p.ID {
			found = true
			if change.Remove {
				delete(sealed, p.ID)
			} else {
				if p.Kind == "ssh" && (p.Auth != "password" || p.User == "") {
					panic("请填写 SSH 用户名并选择密码登录")
				}
				if p.Kind == "serial" && p.Device == "" {
					panic("保存密码前请先选择串口设备")
				}
				if len(change.Password) == 0 || len(change.Password) > 8192 || strings.IndexFunc(change.Password, unicode.IsControl) >= 0 {
					panic("密码不能为空，不能包含换行或控制字符，最多 8192 字节")
				}
				secret := []byte(change.Password)
				defer clear(secret)
				encrypted, err := protectTerminal(secret, []byte(p.binding()))
				check(err)
				sealed[p.ID] = encrypted
			}
		}
		p.Saved = len(sealed[p.ID]) != 0
	}
	if change != nil && !found {
		panic("请先保存此终端")
	}
	saveJSON(libraryKey, terminalStore{terminalLibrary: next, Sealed: sealed})
}

var errCredential = errors.New("无法读取已保存密码，请检查系统凭据权限或重新设置密码")

func loginValue(id, kind, target, user string, password bool) string {
	if !libraryID.MatchString(id) {
		panic("请先保存此终端")
	}
	b := loadTerminalStore()
	for _, p := range b.Profiles {
		if p.ID != id {
			continue
		}
		if p.Kind != kind || p.endpoint() != target || p.User != user || (p.Kind == "ssh" && p.Auth != "password") {
			panic("连接目标或账号已更改，请重新保存终端")
		}
		if !password {
			if p.User == "" {
				panic("此终端未保存账号")
			}
			return p.User
		}
		if !p.Saved || len(b.Sealed[id]) == 0 {
			panic("此终端未保存密码")
		}
		raw, err := unprotectTerminal(b.Sealed[id], []byte(p.binding()))
		check(err)
		defer clear(raw)
		if len(raw) == 0 {
			panic(errCredential)
		}
		return string(raw)
	}
	panic("终端已删除，请重新保存")
}

func (s *consoleSession) loginInput(q remoteRequest) []byte {
	if s.kind != "telnet" && s.kind != "serial" {
		panic("当前会话不支持发送登录信息")
	}
	target := s.target
	if s.kind == "serial" {
		target = s.device
	}
	ending := map[string]string{"CR": "\r", "LF": "\n", "CRLF": "\r\n"}[q.EOL]
	if ending == "" {
		panic("请选择回车方式")
	}
	value := loginValue(q.ProfileID, s.kind, target, q.User, q.Op == "send-password")
	data, err := terminalBytes(q.Charset, value+ending)
	check(err)
	return data
}
