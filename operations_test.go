package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2869"
	"net"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPlanning(t *testing.T) {
	r := aggregate("10.0.0.64/26 10.0.0.0/26 10.0.0.0/27 10.0.0.128/25 10.0.2.0/24 2001:db8::/65 2001:db8:0:0:8000::/65")
	if fmt.Sprint(r) != "[10.0.0.0/24 10.0.2.0/24 2001:db8::/64]" {
		t.Fatal(r)
	}
	for k, v := range map[string]string{"0.0.0.0": "255.255.255.255", "/24": "0.0.0.255", "32": "0.0.0.0"} {
		if calcMask(k)["反掩码"] != v {
			t.Fatal(k)
		}
	}
	rows := vlan("192.168.10.23/24", "小区 12\n访客 28\n办公 100\n生产 60", 10, true)
	if rows[0][1] != 12 || rows[0][3] != "192.168.10.0/25" || rows[2][3] != "192.168.10.192/27" || rows[3][9] != uint64(1) {
		t.Fatal(rows)
	}
	if vlan("10.0.0.0/30", "A 2", 1, false)[0][6] != "10.0.0.1" {
		t.Fatal("no gateway")
	}
	for _, bad := range []func(){func() { vlan("10.0.0.0/30", "A 2", 1, true) }, func() { calcMask("255.0.255.0") }, func() { aggregate("10.0.0.0/35") }} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("invalid input accepted")
				}
			}()
			bad()
		}()
	}
	for ip, typ := range map[string]string{"127.0.0.1": "本地 · 回环", "10.1.2.3": "私网", "fd00::1": "私网", "::1": "本地 · 回环", "fe80::1": "本地 · 链路", "100.64.0.1": "运营商共享", "8.8.8.8": "公网", "2001:db8::1": "保留 / 特殊用途"} {
		if ipKind(netip.MustParseAddr(ip)) != typ {
			t.Error(ip)
		}
	}
}
func TestScopedErase(t *testing.T) {
	testDB(t)
	handler := serve("127.0.0.1", "session")
	call := func(path string, q any) int {
		b, _ := json.Marshal(q)
		req := httptest.NewRequest("POST", path, bytes.NewReader(b))
		req.Host = "127.0.0.1"
		req.Header.Set("X-NetDesk", "session")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}
	for _, q := range []M{{"Scope": "all"}, {"Scope": "x", "Confirm": true}} {
		if call("/erase", q) != 400 {
			t.Fatal("unsafe clear")
		}
	}
	if call("/inspect", M{"Op": "hosts", "Authorized": true, "Host": "127.0.0.1/8"}) != 400 || call("/inspect", M{"Op": "ports", "Authorized": true, "Host": "203.0.113.1", "Ports": "80"}) != 400 || call("/inspect", M{"Op": "ports", "Host": "127.0.0.1", "Ports": "80"}) != 400 {
		t.Fatal("invalid inspection")
	}
	for _, rule := range []M{{"Rule": "TCP/443", "Op": "allow"}, {"Rule": "TCP/21;foo", "Op": "allow", "Confirm": true}} {
		if call("/firewall", rule) != 400 {
			t.Fatal("invalid firewall input")
		}
	}
	saveJSON("devices", []Device{{IP: "127.0.0.1"}})
	check(record([]point{{time.Now().Unix(), "test", "ok", 1, true, true}}))
	_, e := db.Exec("INSERT INTO speed VALUES(0,'a','b',0)")
	check(e)
	for _, scope := range []string{"speed", "all"} {
		if call("/erase", M{"Scope": scope, "Confirm": true}) != 200 {
			t.Fatal(scope)
		}
		for _, tab := range []string{"kv", "speed", "hourly", "daily", "event", "detail"} {
			var n int
			check(db.QueryRow("SELECT count(*) FROM " + tab).Scan(&n))
			if (n == 0) != (scope == "all" || tab == "speed") {
				t.Fatal(scope, tab, n)
			}
		}
	}
}
func TestDHCPReservation(t *testing.T) {
	s := localService{serviceConfig: serviceConfig{MAC: "02:00:00:00:00:01", Lease: "192.168.5.40", Bind: "192.168.5.1", Port: 67, Isolated: true}}
	s.configurePool(netip.MustParsePrefix("192.168.5.1/24"), nil)
	b := make([]byte, 240)
	b[0] = 1
	b[1] = 1
	b[2] = 6
	b[28] = 2
	b[33] = 1
	binary.BigEndian.PutUint32(b[236:], 0x63825363)
	discover := append(b, 53, 1, 1, 255)
	offer, dst := s.leaseReply(discover, net.IPv4zero, time.Now())
	if len(offer) != 300 || offer[242] != 2 || net.IP(offer[16:20]).String() != s.Lease || dst.String() != "192.168.5.255" {
		t.Fatal("offer", dst)
	}
	req := append(b, 53, 1, 3, 50, 4, 192, 168, 5, 40, 255)
	if ack, _ := s.leaseReply(req, net.IPv4zero, time.Now()); len(ack) != 300 || ack[242] != 5 {
		t.Fatal("ack")
	}
	req[248]++
	if x, _ := s.leaseReply(req, net.IPv4zero, time.Now()); x != nil {
		t.Error("unexpected IP")
	}
	discover[33]++
	if x, _ := s.leaseReply(discover, net.IPv4zero, time.Now()); x != nil {
		t.Error("unexpected MAC")
	}
}
func TestRadiusLoopback(t *testing.T) {
	for _, peer := range []string{"127.0.0.1", "192.0.2.1，127.0.0.1", "*", "192.0.2.1,192.0.2.2"} {
		t.Run(peer, func(t *testing.T) { testRadiusScope(t, peer) })
	}
}
func testRadiusScope(t *testing.T, peer string) {
	sock, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	check(e)
	defer sock.Close()
	s := &localService{serviceConfig: serviceConfig{Kind: "RADIUS", Peer: peer, Secret: "only-for-test-secret", User: "test", Password: "test-password"}, hub: &serviceHub{}}
	s.clients, s.Peer, e = parseClients(peer)
	check(e)
	s.hub.active = map[string]*localService{"RADIUS": s}
	done := make(chan struct{})
	go func() { defer close(done); s.listenUDP(sock) }()
	defer func() {
		sock.Close()
		<-done
		if peer == "192.0.2.1,192.0.2.2" {
			if len(s.hub.logs) != 0 {
				t.Error("unlisted client logged")
			}
		} else if len(s.hub.logs) != 2 || !strings.HasPrefix(s.hub.logs[0][2], "127.0.0.1 · ") {
			t.Error("incorrect source in RADIUS logs", s.hub.logs)
		}
	}()
	client, e := net.DialUDP("udp4", nil, sock.LocalAddr().(*net.UDPAddr))
	check(e)
	defer client.Close()
	for _, allowed := range []bool{true, false} {
		p := radius.New(radius.CodeAccessRequest, []byte(s.Secret))
		check(rfc2865.UserName_SetString(p, s.User))
		pass := s.Password
		if !allowed {
			pass = "different"
		}
		check(rfc2865.UserPassword_SetString(p, pass))
		b, e := p.Encode()
		check(e)
		if reply, _ := s.radiusReply(b); reply != nil {
			t.Fatal("unsigned request")
		}
		check(rfc2869.MessageAuthenticator_Set(p, radiusMAC(p)))
		b, e = p.Encode()
		check(e)
		client.SetDeadline(time.Now().Add(time.Second))
		_, e = client.Write(b)
		check(e)
		var resp [4096]byte
		if peer == "192.0.2.1,192.0.2.2" {
			client.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
			if _, err := client.Read(resp[:]); !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("unexpected response to unlisted client: %v", err)
			}
			return
		}
		n, e := client.Read(resp[:])
		check(e)
		if !radius.IsAuthenticResponse(resp[:n], b, p.Secret) || (resp[0] == 2) != allowed {
			t.Fatal("unexpected response", resp[0])
		}
	}
}
func TestNetshOutput(t *testing.T) {
	d := parseWLAN("", "SSID 1 : test\n BSSID 1 : 00:00:00:00:00:01\n 信号 : 80%\n 信道 : 36\n BSSID 2 : 00:00:00:00:00:02\n Signal : 60%\n Channel : 6\n")
	if rows := d["Rows"].([][]string); len(rows) != 2 || rows[0][3] != "36" || !strings.Contains(rows[1][4], "60%") {
		t.Fatal(d)
	}
}

func TestWorkbench(t *testing.T) {
	testDB(t)
	mux := serve("127.0.0.1", "session")
	request := func(path string, q any, key string) *httptest.ResponseRecorder {
		b, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", path, bytes.NewReader(b))
		req.Host = "127.0.0.1"
		req.Header.Set("X-NetDesk", key)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if key != "" && w.Code != 200 {
			t.Fatalf("%s returned %d: %s", path, w.Code, w.Body.String())
		}
		return w
	}
	if request("/workbench", M{}, "").Code != 403 {
		t.Fatal("missing session accepted")
	}
	active := func() []M {
		var d struct{ Active []M }
		w := request("/workbench", M{}, "session")
		if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		return d.Active
	}
	if len(active()) != 0 {
		t.Fatal("unexpected initial activity")
	}
	l, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	check(e)
	port := l.LocalAddr().(*net.UDPAddr).Port
	l.Close()
	request("/services", serviceConfig{Kind: "RADIUS", Op: "start", Confirm: true, Bind: "127.0.0.1", Port: port, Peer: "127.0.0.1", User: "demo", Password: "test-only-password", Secret: "test-only-secret-value"}, "session")
	stop := func() {
		request("/services", M{"Op": "stop", "Kind": "RADIUS"}, "session")
		request("/link", M{"Op": "stop"}, "session")
	}
	defer stop()
	request("/link", M{"Op": "start", "Host": "127.0.0.1", "Interval": 5}, "session")
	rows := active()
	if len(rows) != 2 || rows[0]["Page"] != "link" || rows[1]["Kind"] != "RADIUS" || rows[1]["Target"] != fmt.Sprintf("127.0.0.1:%d", port) {
		t.Fatal("incorrect workbench targets")
	}
	for _, r := range rows {
		for field := range r {
			switch field {
			case "Page", "Kind", "Target", "Detail":
			default:
				t.Fatalf("unexpected field %s", field)
			}
		}
	}
	stop()
	if len(active()) != 0 {
		t.Fatal("stopped activities still displayed")
	}
}
