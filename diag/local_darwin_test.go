package diag

import "testing"

func TestLsof(t *testing.T) {
	input := `COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME
Sample\x20App 42 test 4u IPv6 0x1234 0t0 TCP [::1]:8080 (LISTEN)
sample 43 test 5u IPv4 0x1235 0t0 UDP 127.0.0.1:1234->127.0.0.1:9999
`
	rows := parseConnections(input)
	if len(rows) != 2 || rows[0].Process != "Sample App" || rows[0].State != "LISTEN" || rows[1].Peer != "127.0.0.1:9999" {
		t.Errorf("unexpected connection list %+v", rows)
	}
}
func TestLocalCounters(t *testing.T) {
	n, err := interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range n {
		if it.Loopback && it.Available {
			return
		}
	}
	t.Fatal("missing loopback interface counters")
}
