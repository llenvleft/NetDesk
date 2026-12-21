package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type serviceRule struct {
	ID, Address, Protocol, Clients string
	Ports                          []int
}
type ruleChange func(context.Context, serviceRule, bool) (bool, error)

var managedName = regexp.MustCompile("^[0-9a-f]{20}$")

func (r serviceRule) validate(add bool) error {
	invalid := fmt.Errorf("临时规则参数无效")
	if !managedName.MatchString(r.ID) {
		return invalid
	}
	if !add {
		return nil
	}
	addr, e := netip.ParseAddr(r.Address)
	if e != nil || !addr.Is4() || !addr.IsPrivate() || r.Protocol != "UDP" && r.Protocol != "TCP" || len(r.Ports) == 0 || len(r.Ports) > 9 {
		return invalid
	}
	for _, p := range r.Ports {
		if p < 1 || p > 65535 {
			return invalid
		}
	}
	_, clients, e := parseClients(r.Clients)
	if e != nil || clients != r.Clients {
		return invalid
	}
	return nil
}
func (r serviceRule) portList() string {
	var ports []string
	for _, p := range r.Ports {
		ports = append(ports, strconv.Itoa(p))
	}
	return strings.Join(ports, ", ")
}
func (r serviceRule) windowsScript(add bool, exe string) string {
	name := "NetDesk-Share-" + r.ID
	start := "$ErrorActionPreference='Stop';"
	if !add {
		return start + "Get-NetFirewallRule -PolicyStore PersistentStore | Where-Object {$_.Group -eq 'NetDesk-Share' -and $_.Name -eq '" + name + "'} | Remove-NetFirewallRule"
	}
	remote := "Any"
	if r.Clients != "*" {
		remote = "'" + strings.ReplaceAll(r.Clients, ", ", "','") + "'"
	}
	program := base64.StdEncoding.EncodeToString([]byte(exe))
	return start + "$exe=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" + program + "')); New-NetFirewallRule -Name '" + name + "' -DisplayName '" + name + "' -Group 'NetDesk-Share' -Direction Inbound -Action Allow -Enabled True -Profile Any -Program $exe -LocalAddress '" + r.Address + "' -RemoteAddress " + remote + " -Protocol " + r.Protocol + " -LocalPort " + r.portList()
}
func (r serviceRule) pfScript(add bool) string {
	anchor := "com.apple/netdesk-share-" + r.ID
	if !add {
		return "/sbin/pfctl -a " + anchor + " -F rules"
	}
	remote := "any"
	if r.Clients != "*" {
		remote = "{ " + r.Clients + " }"
	}
	rule := "pass in inet proto " + strings.ToLower(r.Protocol) + " from " + remote + " to " + r.Address + " port { " + r.portList() + " } keep state"
	return "set -e; status=$(/sbin/pfctl -s info); if /bin/echo \"$status\" | /usr/bin/grep -q 'Status: Disabled'; then /bin/echo off; exit 0; fi; /bin/echo \"$status\" | /usr/bin/grep -q 'Status: Enabled'; /sbin/pfctl -sr | /usr/bin/grep -Fq 'com.apple/*'; /bin/echo '" + rule + "' | /sbin/pfctl -a " + anchor + " -f -; /bin/echo installed"
}
func (h *serviceHub) change(r serviceRule, add bool) (bool, error) {
	if err := r.validate(add); err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if h.manage != nil {
		return h.manage(ctx, r, add)
	}
	return systemServiceRule(ctx, r, add)
}

// Persist only identifiers for rules that may need removal after a forced exit.
// They must survive erasing application history, even if the user denies UAC.
func (h *serviceHub) recoverRules() {
	_, e := db.Exec("CREATE TABLE IF NOT EXISTS managed_rules (id TEXT PRIMARY KEY)")
	check(e)
	rows, e := db.Query("SELECT id FROM managed_rules")
	check(e)
	defer rows.Close()
	h.pending = make(map[string]bool)
	for rows.Next() {
		var id string
		check(rows.Scan(&id))
		if managedName.MatchString(id) {
			h.pending[id] = true
		}
	}
	check(rows.Err())
}
func (h *serviceHub) forget(id string) error {
	_, e := db.Exec("DELETE FROM managed_rules WHERE id=?", id)
	if e == nil {
		delete(h.pending, id)
	}
	return e
}
func (h *serviceHub) withdraw(id string) {
	if id == "" {
		return
	}
	h.pending[id] = true
	if _, e := h.change(serviceRule{ID: id}, false); e == nil {
		_ = h.forget(id)
	}
}
func (s *localService) enableSharing() {
	if !fileService(s.Kind) {
		return
	}
	s.firewall = "仅本机访问，无需开放防火墙"
	if netip.MustParseAddr(s.Bind).IsLoopback() {
		return
	}
	if s.ManualFirewall {
		s.firewall = "手动管理防火墙"
		return
	}
	r := serviceRule{ID: token()[:20], Protocol: "TCP", Address: s.Bind, Clients: s.Peer, Ports: s.ports}
	if s.Kind == "TFTP" {
		r.Protocol = "UDP"
	}
	h := s.hub
	_, e := db.Exec("INSERT INTO managed_rules(id) VALUES(?)", r.ID)
	check(e)
	installed, e := h.change(r, true)
	if e != nil {
		if installed {
			h.pending[r.ID] = true
		} else {
			_ = h.forget(r.ID)
		}
		panic("未能自动添加防火墙规则，服务未启动。请检查系统授权或选择手动管理。")
	}
	if !installed {
		_ = h.forget(r.ID)
		s.firewall = "系统 PF 未开启，无需添加 PF 规则"
		return
	}
	s.ruleID = r.ID
	s.firewall = "已自动放行 " + r.Protocol + " " + r.portList()
}
func (h *serviceHub) shutdownAll() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.active {
		s.shutdown()
	}
	clear(h.active)
	h.logs = nil
	return len(h.pending)
}
