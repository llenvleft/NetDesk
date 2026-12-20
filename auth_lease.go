package main

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/subtle"
	"encoding/binary"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2869"
	"net"
	"net/netip"
	"time"
)

// RFC 2869 Message-Authenticator is mandatory here, including for PAP.
func radiusMAC(p *radius.Packet) []byte {
	if rfc2869.MessageAuthenticator_Set(p, make([]byte, 16)) != nil {
		return nil
	}
	wire, e := p.MarshalBinary()
	if e != nil {
		return nil
	}
	mac := hmac.New(md5.New, p.Secret)
	mac.Write(wire)
	return mac.Sum(nil)
}
func (s *localService) radiusReply(data []byte) ([]byte, string) {
	if len(data) < 20 || len(data) > 4096 || int(binary.BigEndian.Uint16(data[2:4])) != len(data) {
		return nil, ""
	}
	p, e := radius.Parse(data, []byte(s.Secret))
	if e != nil || p.Code != radius.CodeAccessRequest {
		return nil, ""
	}
	auth, e := rfc2869.MessageAuthenticator_Gets(p)
	if e != nil || len(auth) != 1 || len(auth[0]) != 16 || !hmac.Equal(auth[0], radiusMAC(p)) {
		return nil, ""
	}
	user, e := rfc2865.UserName_LookupString(p)
	pass, err := rfc2865.UserPassword_Lookup(p)
	code := radius.CodeAccessReject
	if e == nil && err == nil && user == s.User && subtle.ConstantTimeCompare(pass, []byte(s.Password)) == 1 {
		code = radius.CodeAccessAccept
	}
	resp := p.Response(code)
	tag := radiusMAC(resp)
	if tag == nil || rfc2869.MessageAuthenticator_Set(resp, tag) != nil {
		return nil, ""
	}
	wire, e := resp.Encode()
	if e != nil {
		return nil, ""
	}
	return wire, code.String()
}

// DHCP clients without a lease send from 0.0.0.0. Match the requested
// lease or reservation, and verify the source address on renewals.
func (s *localService) leaseReply(b []byte, source net.IP, now time.Time) ([]byte, net.IP) {
	if s.leases == nil || len(b) < 244 || b[0] != 1 || b[1] != 1 || b[2] != 6 || b[3] != 0 || !net.IP(b[24:28]).IsUnspecified() || binary.BigEndian.Uint32(b[236:]) != 0x63825363 {
		return nil, nil
	}
	mac := net.HardwareAddr(b[28:34])
	ci := net.IP(b[12:16])
	if mac[0]&1 != 0 || mac.String() == "00:00:00:00:00:00" || !source.Equal(ci) {
		return nil, nil
	}
	var kind byte
	var requested net.IP
	server := net.ParseIP(s.Bind).To4()
	for pos := 240; pos < len(b); {
		id := b[pos]
		pos++
		if id == 255 {
			break
		}
		if id == 0 {
			continue
		}
		if pos >= len(b) {
			return nil, nil
		}
		n := int(b[pos])
		pos++
		if pos+n > len(b) {
			return nil, nil
		}
		v := b[pos : pos+n]
		pos += n
		switch id {
		case 53:
			if n != 1 || kind != 0 {
				return nil, nil
			}
			kind = v[0]
		case 54:
			if n != 4 || !server.Equal(net.IP(v)) {
				return nil, nil
			}
		case 50:
			if n != 4 || requested != nil {
				return nil, nil
			}
			requested = v
		}
	}
	reply := byte(2)
	if kind == 3 {
		if requested == nil {
			requested = ci
		}
		if requested.IsUnspecified() || (!ci.IsUnspecified() && !ci.Equal(requested)) {
			return nil, nil
		}
		reply = 5
	} else if kind != 1 || !ci.IsUnspecified() {
		return nil, nil
	}
	want, _ := netip.AddrFromSlice(requested)
	selected := s.leases.assign(mac.String(), want, kind == 3, now)
	if !selected.IsValid() {
		return nil, nil
	}
	lease := net.IP(selected.AsSlice())
	mask := net.CIDRMask(s.leases.network.Bits(), 32)
	out := make([]byte, 240, 300)
	copy(out[:12], b[:12])
	out[0] = 2
	copy(out[16:20], lease)
	copy(out[28:34], b[28:34])
	copy(out[236:], b[236:240])
	out = append(out, 53, 1, reply, 54, 4)
	out = append(out, server...)
	out = append(out, 51, 4)
	out = binary.BigEndian.AppendUint32(out, leaseSeconds)
	out = append(out, 1, 4)
	out = append(out, mask...)
	out = append(out, 255)
	dst := net.IP(make([]byte, 4))
	for i := range dst {
		dst[i] = server[i] | ^mask[i]
	}
	if ci.Equal(lease) && kind == 3 {
		dst = lease
	}
	return out[:300], dst
}
