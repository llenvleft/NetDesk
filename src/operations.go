package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

func registerOperations(m *http.ServeMux, local *diagnosticAPI, resetDiag func() error, services *serviceHub) {
	var link linkWatch
	services.recoverRules()
	m.HandleFunc("/share-picker", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Directory bool }
		decode(r, &q)
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		name, e := pickShare(ctx, q.Directory)
		if e != nil {
			panic("无法打开系统选择窗口，请直接填写绝对路径")
		}
		jsonOut(w, name)
	})
	var scan, wifi, fire sync.Mutex
	m.HandleFunc("/plan", planNet)
	m.HandleFunc("/link", link.handle)
	// Return only the fields needed by the dashboard. In particular no pairing
	// credentials, service logs, file paths or full sample histories leave here.
	m.HandleFunc("/workbench", func(w http.ResponseWriter, r *http.Request) {
		active := services.remote.board()
		link.mu.Lock()
		if link.cancel != nil {
			address := link.host + " · ICMP"
			if link.port > 0 {
				address = fmt.Sprintf("%s:%d · TCP", link.host, link.port)
			}
			summary := "等待采样"
			if n := len(link.points); n > 0 {
				last := link.points[n-1]
				summary = last.Status
				if last.OK {
					summary += fmt.Sprintf(" · %.2f ms", last.MS)
				}
			}
			active = append(active, M{"Page": "link", "Target": address, "Detail": summary})
		}
		link.mu.Unlock()
		station.Lock()
		if station.server != nil {
			active = append(active, M{"Page": "speed", "Target": station.host + ":49771", "Detail": station.until.Format("15:04:05") + " 到期"})
		}
		station.Unlock()
		services.mu.Lock()
		for _, kind := range []string{"HTTP", "FTP", "TFTP", "Syslog", "DHCP", "RADIUS"} {
			if svc := services.active[kind]; svc != nil {
				addr := net.JoinHostPort(svc.Bind, strconv.Itoa(svc.Port))
				if kind == "DHCP" {
					addr = "所有接口 · UDP 67"
				}
				active = append(active, M{"Page": "services", "Kind": kind, "Target": addr, "Detail": "监听中"})
			}
		}
		services.mu.Unlock()
		jsonOut(w, M{"Active": active})
	})
	m.HandleFunc("/services", services.handle)
	m.HandleFunc("/wifi", func(w http.ResponseWriter, r *http.Request) {
		if !wifi.TryLock() {
			panic("正在读取无线网卡")
		}
		defer wifi.Unlock()
		jsonOut(w, wireless(r.Context()))
	})
	m.HandleFunc("/firewall", func(w http.ResponseWriter, r *http.Request) {
		if !fire.TryLock() {
			panic("防火墙正在处理其他请求")
		}
		defer fire.Unlock()
		firewall(w, r)
	})
	m.HandleFunc("/inspect", func(w http.ResponseWriter, r *http.Request) {
		if !scan.TryLock() {
			panic("已有巡检正在进行")
		}
		defer scan.Unlock()
		inspect(w, r)
	})
	m.HandleFunc("/addresses", func(w http.ResponseWriter, r *http.Request) {
		list, e := net.Interfaces()
		check(e)
		var rows [][]string
		for _, i := range list {
			state := "未启用"
			if i.Flags&net.FlagUp != 0 {
				state = "已启用"
			}
			ips, err := i.Addrs()
			if len(ips) == 0 {
				msg := "未分配"
				if err != nil {
					msg = "读取失败"
				}
				rows = append(rows, []string{i.Name, state, "—", msg, i.HardwareAddr.String()})
			}
			for _, a := range ips {
				p, e := netip.ParsePrefix(a.String())
				if e != nil {
					continue
				}
				rows = append(rows, []string{i.Name, state, p.String(), ipKind(p.Addr()), i.HardwareAddr.String()})
			}
		}
		jsonOut(w, rows)
	})
	m.HandleFunc("/erase", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Scope   string
			Confirm bool
		}
		decode(r, &q)
		if !q.Confirm || (q.Scope != "all" && q.Scope != "speed") {
			panic("请选择并确认清除范围")
		}
		if q.Scope == "all" {
			check(resetDiag())
			services.remote.stopAll()
			stopAll()
			link.stop(true)
			for _, j := range jobs {
				j.Lock()
				j.results = nil
				j.recent = nil
				j.end = nil
				j.cancel = nil
				j.Err = ""
				j.Version = 0
				j.Running = false
				j.Loop = false
				j.Paused = false
				j.Total = 0
				j.Done = 0
				j.Round = 0
				j.Unlock()
			}
			local.mu.Lock()
			local.key = ""
			local.mu.Unlock()
			station.Lock()
			if station.server != nil {
				station.server.Close()
				station.server = nil
			}
			station.key = ""
			station.host = ""
			station.Unlock()
			services.shutdownAll()
		}
		eraseRecords(q.Scope)
		jsonOut(w, true)
	})
}

func eraseRecords(scope string) {
	clean.Lock()
	defer clean.Unlock()
	tx, e := db.Begin()
	check(e)
	defer tx.Rollback()
	tables := []string{"speed"}
	if scope == "all" {
		tables = append(tables, "kv", "event", "detail", "hourly", "daily", "clients")
	}
	for _, t := range tables {
		_, e = tx.Exec("DELETE FROM " + t)
		check(e)
	}
	check(tx.Commit())
}

type linkPoint struct {
	Time       int64
	IP, Status string
	MS         float64
	OK         bool
}
type linkWatch struct {
	mu             sync.Mutex
	host           string
	port, interval int
	cancel         context.CancelFunc
	points         []linkPoint
}

func (l *linkWatch) stop(reset bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
	if reset {
		l.points = nil
		l.host = ""
		l.port = 0
		l.interval = 0
	}
}
func (l *linkWatch) handle(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Op, Host       string
		Port, Interval int
	}
	decode(r, &q)
	if q.Op == "stop" {
		l.stop(false)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if q.Op == "start" {
		host := monitorHost(q.Host)
		if l.cancel != nil || host == "" || q.Port < 0 || q.Port > 65535 || q.Interval < 2 || q.Interval > 3600 {
			panic("请停止已有任务并检查目标、端口和间隔")
		}
		ctx, cancel := context.WithCancel(context.Background())
		l.host = host
		l.port = q.Port
		l.interval = q.Interval
		l.points = nil
		l.cancel = cancel
		go l.watch(ctx, host, q.Port, time.Duration(q.Interval)*time.Second)
	}
	jsonOut(w, M{"Running": l.cancel != nil, "Host": l.host, "Port": l.port, "Interval": l.interval, "Rows": l.points})
}
func (l *linkWatch) watch(ctx context.Context, host string, port int, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		ip, status := resolveTarget(ctx, host, time.Second)
		start := time.Now()
		ok := false
		if ip != "" {
			status, ok = probe(ctx, Target{ip, "TCP", port}, time.Second)
		}
		p := linkPoint{start.Unix(), ip, status, float64(time.Since(start).Microseconds()) / 1000, ok}
		l.mu.Lock()
		if ctx.Err() != nil {
			l.mu.Unlock()
			return
		}
		l.points = append(l.points, p)
		if len(l.points) > 600 {
			l.points = l.points[1:]
		}
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Limit maintenance checks to a locally attached network.
func attached(a netip.Addr) (netip.Prefix, bool) {
	if !a.Is4() || (!a.IsPrivate() && !a.IsLoopback()) {
		return netip.Prefix{}, false
	}
	addrs, e := net.InterfaceAddrs()
	if e != nil {
		return netip.Prefix{}, false
	}
	var best netip.Prefix
	for _, v := range addrs {
		p, e := netip.ParsePrefix(v.String())
		if e == nil && p.Addr().Is4() && p.Bits() > 0 && p.Contains(a) && (p.Addr().IsPrivate() || p.Addr().IsLoopback()) && p.Bits() > best.Bits() {
			best = p
		}
	}
	return best, best.IsValid()
}
func inspect(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Op, Host, Ports string
		Authorized      bool
	}
	decode(r, &q)
	if !q.Authorized {
		panic("请先确认网络授权")
	}
	var list []Target
	switch q.Op {
	case "ports":
		ip, e := netip.ParseAddr(q.Host)
		p, ok := attached(ip)
		if e != nil || !ok || p.Bits() < 31 && (ip == p.Masked().Addr() || decimalIP(ip) == decimalIP(p.Masked().Addr())+(uint64(1)<<(32-p.Bits()))-1) {
			panic("只支持回环或直连私网单台设备")
		}
		nums := strings.Fields(strings.NewReplacer(",", " ", "，", " ").Replace(q.Ports))
		if len(nums) < 1 || len(nums) > 32 {
			panic("请填写 1–32 个 TCP 业务端口")
		}
		for _, v := range nums {
			n, e := strconv.Atoi(v)
			if e != nil || n < 1 || n > 65535 {
				panic("端口应在 1–65535 之间")
			}
			t := Target{q.Host, "TCP", n}
			if !slices.Contains(list, t) {
				list = append(list, t)
			}
		}
	case "hosts":
		p, e := netip.ParsePrefix(q.Host)
		a, ok := attached(p.Addr())
		if e != nil || !ok || p.Bits() < 24 || p.Bits() < a.Bits() {
			panic("仅支持直连私网或回环的 /24–/32 网段")
		}
		p = p.Masked()
		for i := p.Addr(); p.Contains(i); i = i.Next() {
			if p.Bits() < 31 && (i == p.Addr() || !p.Contains(i.Next())) {
				continue
			}
			list = append(list, Target{i.String(), "ICMP", 0})
		}
	default:
		panic("未知巡检类型")
	}
	rows := make([][]any, len(list))
	var wg sync.WaitGroup
	workers := min(6, len(list))
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := i; j < len(list) && r.Context().Err() == nil; j += workers {
				t := list[j]
				start := time.Now()
				status, ok := probe(r.Context(), t, 850*time.Millisecond)
				elapsed := "—"
				if ok {
					elapsed = fmt.Sprintf("%.2f", float64(time.Since(start).Microseconds())/1000)
				}
				rows[j] = []any{t.IP, t.Proto, t.Port, status, elapsed, ok}
				time.Sleep(40 * time.Millisecond)
			}
		}()
	}
	wg.Wait()
	if r.Context().Err() == nil {
		jsonOut(w, rows)
	}
}

var standardPorts = map[string]string{"TCP/21": "FTP", "TCP/22": "SSH", "TCP/80": "HTTP", "TCP/443": "HTTPS", "TCP/3389": "远程桌面", "TCP/8080": "HTTP", "TCP/8443": "HTTPS", "UDP/69": "TFTP", "UDP/514": "Syslog", "UDP/1812": "RADIUS", "UDP/5514": "Syslog", "UDP/1069": "TFTP", "TCP/2121": "FTP", "TCP/53": "DNS", "UDP/53": "DNS"}

func firewall(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Rule, Op string
		Confirm  bool
	}
	decode(r, &q)
	if q.Op == "list" {
		jsonOut(w, standardPorts)
		return
	}
	if standardPorts[q.Rule] == "" || !q.Confirm || (q.Op != "allow" && q.Op != "remove") {
		panic("请先确认常用端口规则")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	proto, port, _ := strings.Cut(q.Rule, "/")
	check(changeFirewall(ctx, proto, port, q.Op == "allow"))
	jsonOut(w, true)
}
