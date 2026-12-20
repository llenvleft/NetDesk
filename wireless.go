package main

import "strings"

func parseWLAN(current, raw string) M {
	var rows [][]string
	var row []string
	var name string
	for _, s := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(s, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.Join(strings.Fields(k), ""))
		v = strings.TrimSpace(v)
		switch {
		case strings.HasPrefix(k, "ssid"):
			name = v
			if name == "" {
				name = "隐藏"
			}
			row = nil
		case strings.HasPrefix(k, "bssid"):
			row = []string{name, v, "—", "—", "—", "—"}
			rows = append(rows, row)
		case row == nil:
			continue
		case k == "signal" || k == "信号":
			row[4] = v
		case k == "band" || k == "频带" || k == "波段" || k == "频段":
			row[2] = v
		case k == "channel" || k == "频道" || k == "通道" || k == "信道":
			row[3] = v
		}
	}
	return M{"Rows": rows, "Current": current, "Raw": raw, "Note": "显示系统 WLAN 扫描缓存，信号为百分比。无结果时检查 WLAN 服务和位置访问权限。"}
}
