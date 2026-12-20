package diag

import "testing"

func TestNetstat(t *testing.T) {
	rows := parseConnections("  TCP    127.0.0.1:8080  0.0.0.0:0  LISTENING  42\n  UDP    [::1]:53     *:*  43\n")
	if len(rows) != 2 || rows[0].PID != "42" || rows[0].State != "LISTENING" || rows[1].Local != "[::1]:53" {
		t.Errorf("unexpected connection list %+v", rows)
	}
}
