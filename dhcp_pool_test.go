package main

import (
	"encoding/binary"
	"net"
	"net/netip"
	"testing"
	"time"
)

func testPool(mode, ips, end, macs string) *localService {
	s := &localService{serviceConfig: serviceConfig{
		Kind: "DHCP", Access: mode, Bind: "192.168.5.1", Port: 67, Isolated: true,
		Lease: ips, LeaseEnd: end, MAC: macs,
	}}
	s.configurePool(netip.MustParsePrefix("192.168.5.1/24"), []string{"192.168.5.2"})
	return s
}

func TestLeasePoolValidation(t *testing.T) {
	for _, c := range [][4]string{
		{"one", "192.168.5.40 192.168.5.41", "", ""},
		{"many", "192.168.5.40 192.168.5.40", "", ""},
		{"many", "192.168.5.40,192.168.5.41", "", "02:00:00:00:00:01"},
		{"many", "192.168.5.40,192.168.5.41", "", "02:00:00:00:00:01 02:00:00:00:00:01"},
		{"one", "192.168.5.40", "", "01:00:00:00:00:01"},
		{"one", "192.168.5.2", "", ""},
		{"many", "192.168.5.0", "", ""},
		{"all", "192.168.5.30", "192.168.5.29", ""},
		{"all", "192.168.5.30", "192.168.5.255", ""},
		{"all", "192.168.5.30", "", ""},
		{"all", "192.168.6.2", "192.168.6.4", ""},
		{"all", "192.168.5.1", "192.168.5.5", ""},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("accepted %v", c)
				}
			}()
			testPool(c[0], c[1], c[2], c[3])
		}()
	}
}

func TestDHCPClientScopes(t *testing.T) {
	now := time.Unix(1000, 0)
	var s *localService
	send := func(mac, kind, want, ci, source, expected byte) {
		t.Helper()
		ip := func(n byte) net.IP {
			if n == 0 {
				return net.IPv4zero.To4()
			}
			return net.IPv4(192, 168, 5, n).To4()
		}
		b := make([]byte, 240)
		b[0], b[1], b[2], b[28], b[33] = 1, 1, 6, 2, mac
		copy(b[12:], ip(ci))
		binary.BigEndian.PutUint32(b[236:], 0x63825363)
		b = append(b, 53, 1, kind)
		if want > 0 {
			b = append(b, 50, 4, 192, 168, 5, want)
		}
		reply, dst := s.leaseReply(append(b, 255), ip(source), now)
		if expected == 0 {
			if reply != nil {
				t.Fatalf("unexpected reply to MAC %d for %d", mac, want)
			}
			return
		}
		if len(reply) != 300 || reply[33] != mac || !net.IP(reply[16:20]).Equal(ip(expected)) || (ci != 0 && !dst.Equal(ip(ci))) {
			t.Fatalf("MAC %d expected lease %d, got %v", mac, expected, reply)
		}
	}
	s = testPool("one", "192.168.5.40", "", "")
	send(1, 1, 0, 0, 0, 40)
	send(2, 1, 0, 0, 0, 0)
	s = testPool("many", "192.168.5.40，192.168.5.45", "", "02:00:00:00:00:01\n02:00:00:00:00:02")
	send(2, 1, 0, 0, 0, 45)
	send(2, 3, 40, 0, 0, 0)
	send(2, 3, 45, 0, 0, 45)
	send(3, 1, 0, 0, 0, 0)
	send(1, 1, 0, 0, 0, 40)
	for _, svc := range []*localService{testPool("many", "192.168.5.40, 192.168.5.41", "", ""), testPool("all", "192.168.5.40", "192.168.5.41", "")} {
		s = svc
		send(1, 1, 41, 0, 0, 41)
		send(1, 1, 0, 0, 0, 41)
		send(2, 1, 0, 0, 0, 40)
		send(3, 1, 0, 0, 0, 0)
		send(1, 3, 41, 0, 0, 41)
		send(1, 3, 0, 41, 40, 0)
		send(3, 3, 0, 41, 41, 0)
		send(1, 3, 0, 41, 41, 41)
		now = now.Add(61 * time.Second)
		send(3, 3, 42, 0, 0, 0)
		send(3, 3, 41, 0, 0, 0)
		send(3, 1, 0, 0, 0, 40)
		now = now.Add(10 * time.Minute)
		send(4, 1, 41, 0, 0, 41)
	}
}
