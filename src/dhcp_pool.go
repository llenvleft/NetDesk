package main

import (
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const leaseSeconds = 600

// Only the service's UDP receive loop accesses the active leases.
type leasePool struct {
	network   netip.Prefix
	addresses []netip.Addr
	reserved  map[string]netip.Addr
	active    map[netip.Addr]leaseOwner
}
type leaseOwner struct {
	mac   string
	until time.Time
}

func (s *localService) validateLease() {
	a, err := netip.ParseAddr(s.Bind)
	check(err)
	addrs, err := net.InterfaceAddrs()
	check(err)
	for _, addr := range addrs {
		if p, err := netip.ParsePrefix(addr.String()); err == nil && p.Addr() == a {
			s.configurePool(p, localIPs())
			return
		}
	}
	panic("请选择直连网卡的私网 IPv4 地址")
}

func leaseFields(raw string) []string {
	return strings.Fields(strings.NewReplacer(",", " ", "，", " ", ";", " ", "；", " ").Replace(raw))
}

func (s *localService) configurePool(p netip.Prefix, local []string) {
	if !s.Isolated || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Addr().String() != s.Bind || p.Bits() < 8 || p.Bits() > 30 || s.Port != 67 {
		panic("请确认隔离网络、本机私网地址和 UDP 67")
	}
	pool := &leasePool{network: p.Masked(), reserved: map[string]netip.Addr{}, active: map[netip.Addr]leaseOwner{}}
	seen := map[netip.Addr]bool{}
	add := func(ip netip.Addr) {
		if !ip.Is4() || !ip.IsPrivate() || !p.Contains(ip) || ip == p.Masked().Addr() || !p.Contains(ip.Next()) {
			panic("租约须是同一私网内的可用 IPv4，不能包含网络或广播地址")
		}
		if ip == p.Addr() || slices.Contains(local, ip.String()) || seen[ip] {
			panic("租约重复或与本机地址冲突 · " + ip.String())
		}
		if len(pool.addresses) >= 256 {
			panic("最多可配置 256 个租约 IP")
		}
		seen[ip] = true
		pool.addresses = append(pool.addresses, ip)
	}
	// Accept previous single reservation requests.
	if s.Access == "" && s.MAC != "" {
		s.Access = "one"
	}
	switch s.Access {
	case "all":
		first, e1 := netip.ParseAddr(s.Lease)
		last, e2 := netip.ParseAddr(s.LeaseEnd)
		if s.MAC != "" || e1 != nil || e2 != nil || !first.Is4() || !last.Is4() || last.Less(first) {
			panic("请按从小到大填写空闲地址池的起始和结束 IPv4")
		}
		for ip := first; ; ip = ip.Next() {
			add(ip)
			if ip == last {
				break
			}
		}
		s.Peer = "*"
	case "one", "many":
		ips, macs := leaseFields(s.Lease), leaseFields(s.MAC)
		if len(ips) == 0 || len(ips) > 256 || s.Access == "one" && len(ips) != 1 || s.LeaseEnd != "" {
			panic("请按所选范围填写租约 IP，最多 256 个")
		}
		if s.MAC != "" && len(macs) != len(ips) {
			panic("绑定时请按 IP 顺序填写相同数量的 MAC")
		}
		for i, raw := range ips {
			ip, err := netip.ParseAddr(raw)
			if err != nil {
				panic("请填写有效的租约 IPv4")
			}
			add(ip)
			if len(macs) > 0 {
				mac, err := net.ParseMAC(macs[i])
				if err != nil || len(mac) != 6 || mac[0]&1 != 0 || mac.String() == "00:00:00:00:00:00" || pool.reserved[mac.String()].IsValid() {
					panic("请填写有效且不重复的单播 MAC 地址")
				}
				macs[i] = mac.String()
				pool.reserved[macs[i]] = ip
			}
		}
		s.Lease, s.MAC = strings.Join(ips, ", "), strings.Join(macs, ", ")
		s.Peer = s.Lease
	default:
		panic("请选择 DHCP 允许范围")
	}
	s.leases = pool
}

// A DISCOVER can only reserve a free slot temporarily. A REQUEST cannot
// displace an active lease or claim an address outside the configured pool.
func (p *leasePool) assign(mac string, requested netip.Addr, ack bool, now time.Time) netip.Addr {
	var none netip.Addr
	if len(p.reserved) > 0 {
		ip, ok := p.reserved[mac]
		if !ok || ack && ip != requested {
			return none
		}
		return ip
	}
	var choice netip.Addr
	for _, ip := range p.addresses {
		owner := p.active[ip]
		if owner.until.After(now) {
			if owner.mac != mac {
				continue
			}
			if ack && ip != requested {
				return none
			}
			choice = ip
			break
		}
		if ip == requested || !choice.IsValid() {
			choice = ip
		}
	}
	if !choice.IsValid() || ack && choice != requested {
		return none
	}
	ttl := time.Minute
	if ack {
		ttl = leaseSeconds * time.Second
	}
	if until := now.Add(ttl); until.After(p.active[choice].until) {
		p.active[choice] = leaseOwner{mac, until}
	}
	return choice
}
