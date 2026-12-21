package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"syscall"
	"time"
)

type Target struct {
	IP, Proto string
	Port      int
}

func (t Target) key() string {
	if t.Port == 0 {
		return t.IP + " · ICMP"
	}
	return fmt.Sprintf("%s:%d · %s", t.IP, t.Port, t.Proto)
}

type Result struct {
	Key, Status, Name, Resolved string
	DNSFailures                 int
	T                           int64
	MS, Avg                     float64
	N, OK, Fail                 int
	Seq                         int64
}
type Job struct {
	sync.Mutex
	Running, Paused, Loop bool
	Total, Done, Round    int
	Version               int64
	Err                   string
	results               map[string]Result
	recent                []Result
	cancel                context.CancelFunc
	end                   chan struct{}
}

var jobs = map[string]*Job{"ping": {}, "port": {}, "pingOne": {}, "portOne": {}}

func stopAll() {
	for _, j := range jobs {
		j.Lock()
		done := j.end
		if j.cancel != nil {
			j.cancel()
		}
		j.Unlock()
		if done != nil {
			<-done
		}
	}
}

type requestJob struct {
	Kind, Op, Default string
	IDs               []int
	IP                string
	Port              int
	Interval, Timeout int
	Loop              bool
	Since             int64
}

func jobSettings(kind string) M {
	opts := M{"interval": 30}
	loadJSON("options:"+kind, &opts)
	return opts
}
func (q requestJob) singleTarget() Target {
	ip := monitorHost(q.IP)
	if len(q.IDs) > 0 || ip == "" {
		panic("请输入有效的单播 IPv4 地址或域名，不含网址前缀、路径和端口")
	}
	if q.Kind == "pingOne" && q.Port == 0 {
		return Target{IP: ip, Proto: "ICMP"}
	}
	if q.Kind != "portOne" || q.Port < 1 || q.Port > 65535 || (q.Default != "TCP" && q.Default != "UDP") {
		panic("请填写 1–65535 的端口，并选择 TCP 或 UDP")
	}
	return Target{IP: ip, Port: q.Port, Proto: q.Default}
}

func monitor(w http.ResponseWriter, r *http.Request) {
	var q requestJob
	decode(r, &q)
	j := jobs[q.Kind]
	if j == nil {
		panic("任务不存在")
	}
	j.Lock()
	defer j.Unlock()
	switch q.Op {
	case "start":
		if j.Running {
			panic("请先停止原任务")
		}
		if !q.Loop {
			q.Interval = 30
		}
		if q.Timeout < 200 || q.Timeout > 10000 || q.Interval < 2 || q.Interval > 86400 {
			panic("超时 200–10000 ms，间隔 2–86400 秒")
		}
		list := []Target{}
		names := map[Target]string{}
		single := q.Kind == "pingOne" || q.Kind == "portOne"
		if single {
			list = append(list, q.singleTarget())
		} else {
			if q.Default != "UDP" {
				q.Default = "TCP"
			}
			var ds []Device
			loadJSON("devices", &ds)
			seen := map[Target]bool{}
			for _, i := range q.IDs {
				if i < 0 || i >= len(ds) {
					panic("设备清单已改变，请刷新")
				}
				d := ds[i]
				t := Target{IP: d.IP, Proto: "ICMP"}
				if q.Kind == "port" {
					if d.Port == 0 {
						continue
					}
					t.Port = d.Port
					t.Proto = d.Proto
					if t.Proto == "" {
						t.Proto = q.Default
					}
				}
				if !seen[t] {
					list = append(list, t)
					seen[t] = true
					names[t] = d.Name
				}
			}
		}
		if len(list) == 0 {
			panic("所选范围没有可测试的目标")
		}
		opts := jobSettings(q.Kind)
		if single {
			opts["ip"], opts["port"] = list[0].IP, list[0].Port
		}
		if q.Loop {
			opts["interval"] = q.Interval
		}
		opts["loop"], opts["timeout"], opts["proto"] = q.Loop, q.Timeout, q.Default
		saveJSON("options:"+q.Kind, opts)
		ctx, cancel := context.WithCancel(context.Background())
		j.cancel = cancel
		j.end = make(chan struct{})
		j.Running = true
		j.Loop = q.Loop
		j.Paused = false
		j.Total = len(list)
		j.Done = 0
		j.Round = 1
		j.Version = max(j.Version+1, time.Now().UnixMilli())
		j.recent = nil
		j.Err = ""
		j.results = make(map[string]Result)
		for _, t := range list {
			j.results[t.key()] = Result{Key: t.key(), Name: names[t], Status: "等待", Seq: j.Version}
		}
		go j.run(ctx, list, q)
	case "stop":
		if j.cancel != nil {
			j.cancel()
		}
	case "pause":
		if j.Running {
			j.Paused = !j.Paused
		}
	case "state":
	default:
		panic("无效操作")
	}
	rows := []Result{}
	for _, s := range j.results {
		if s.Seq > q.Since {
			rows = append(rows, s)
		}
	}
	jsonOut(w, M{"Recent": j.recent, "Running": j.Running, "Paused": j.Paused, "Loop": j.Loop, "Total": j.Total, "Done": j.Done, "Round": j.Round, "Rows": rows, "Version": j.Version, "Err": j.Err})
}
func (j *Job) run(ctx context.Context, list []Target, q requestJob) {
	defer func() {
		j.Lock()
		defer j.Unlock()
		if x := recover(); x != nil {
			j.Err = fmt.Sprint(x)
		}
		j.Running = false
		j.Paused = false
		j.cancel()
		close(j.end)
	}()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		var wg sync.WaitGroup
		in := make(chan Target)
		out := make(chan point, 16)
		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for t := range in {
					if ctx.Err() != nil {
						return
					}
					timeout := time.Duration(q.Timeout) * time.Millisecond
					resolved, status := resolveTarget(ctx, t.IP, timeout)
					ok, ms := false, 0.0
					if resolved != "" && ctx.Err() == nil {
						actual := t
						actual.IP = resolved
						start := time.Now()
						status, ok = probe(ctx, actual, timeout)
						ms = float64(time.Since(start).Microseconds()) / 1e3
					}
					if ctx.Err() != nil {
						return
					}
					if !ok {
						ms = 0
					}
					now := time.Now().Unix()
					j.Lock()
					s := j.results[t.key()]
					changed := (s.N > 0 && s.Status != status) || (s.N == 0 && !ok)
					s.N++
					s.Status = status
					s.Resolved = resolved
					if resolved == "" {
						s.DNSFailures++
					}
					s.T = now
					s.MS = ms
					if ok {
						s.OK++
						s.Fail = 0
						s.Avg += (ms - s.Avg) / float64(s.OK)
					} else {
						s.Fail++
					}
					j.Version++
					s.Seq = j.Version
					j.Done++
					j.results[s.Key] = s
					if q.Kind == "pingOne" || q.Kind == "portOne" {
						j.recent = append(j.recent, s)
						if len(j.recent) > 100 {
							j.recent = j.recent[1:]
						}
					}
					j.Unlock()
					if resolved != "" && t.IP != resolved {
						status += " · " + resolved
					}
					out <- point{now, s.Key, status, ms, ok, changed}
				}
			}()
		}
		go func() {
			defer close(in)
			for _, t := range list {
				for {
					select {
					case <-ctx.Done():
						return
					case <-ticker.C:
					}
					j.Lock()
					paused := j.Paused
					j.Unlock()
					if !paused {
						break
					}
				}
				select {
				case <-ctx.Done():
					return
				case in <- t:
				}
			}
		}()
		go func() { wg.Wait(); close(out) }()
		batch := []point{}
		flush := func() {
			if len(batch) > 0 {
				if e := record(batch); e != nil {
					j.Lock()
					j.Err = "写入历史失败：" + e.Error()
					j.cancel()
					j.Unlock()
				}
				batch = batch[:0]
			}
		}
		timer := time.NewTicker(time.Second)
	drain:
		for {
			select {
			case p, ok := <-out:
				if !ok {
					break drain
				}
				batch = append(batch, p)
			case <-timer.C:
				flush()
			}
		}
		timer.Stop()
		flush()
		if !q.Loop || ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(q.Interval) * time.Second):
		}
		j.Lock()
		j.Done = 0
		j.Round++
		j.Unlock()
	}
}
func probe(ctx context.Context, t Target, timeout time.Duration) (string, bool) {
	if t.Port == 0 {
		return ping(t.IP, timeout)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	network := "tcp4"
	if t.Proto == "UDP" {
		network = "udp4"
	}
	c, e := (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(t.IP, strconv.Itoa(t.Port)))
	if e == nil {
		defer c.Close()
		if network == "tcp4" {
			return "连接成功", true
		}
		deadline, _ := ctx.Deadline()
		c.SetDeadline(deadline)
		stop := context.AfterFunc(ctx, func() { c.Close() })
		defer stop()
		payload := []byte{0}
		if t.Port == 53 {
			payload = []byte{0x2a, 0x01, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 9, 'l', 'o', 'c', 'a', 'l', 'h', 'o', 's', 't', 0, 0, 1, 0, 1}
		}
		if _, e = c.Write(payload); e == nil {
			var b [512]byte
			_, e = c.Read(b[:])
			if e == nil {
				return "收到响应", true
			}
		}
	}
	if errors.Is(e, syscall.ECONNREFUSED) || errors.Is(e, syscall.ECONNRESET) {
		return "连接拒绝", false
	}
	if ctx.Err() != nil || isTimeout(e) {
		if t.Proto == "UDP" {
			return "无响应", false
		}
		return "超时", false
	}
	return "连接异常", false
}
func isTimeout(e error) bool { var ne net.Error; return errors.As(e, &ne) && ne.Timeout() }
