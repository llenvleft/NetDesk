package diag

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type nic struct {
	Index, MTU              int
	Name, MAC, Flags        string
	Up, Loopback, Available bool
	Addresses               []string
	In, Out                 uint64
}

func interfaces() ([]nic, error) {
	list, err := net.Interfaces()
	if err != nil {
		return nil, errors.New("读取网卡信息失败，请检查系统权限")
	}
	stats := counters(list)
	result := make([]nic, 0, len(list))
	for _, it := range list {
		addresses, _ := it.Addrs()
		n := nic{Index: it.Index, Name: it.Name, MAC: it.HardwareAddr.String(), MTU: it.MTU, Flags: it.Flags.String(), Up: it.Flags&net.FlagUp != 0, Loopback: it.Flags&net.FlagLoopback != 0}
		for _, addr := range addresses {
			n.Addresses = append(n.Addresses, addr.String())
		}
		pair, ok := stats[it.Index]
		n.In, n.Out, n.Available = pair[0], pair[1], ok
		result = append(result, n)
	}
	return result, nil
}

type command struct {
	ID, Title, Line string
}
type connection struct {
	Proto, Local, Peer, State, PID, Process string
}

type limitedOutput struct {
	buf       bytes.Buffer
	truncated bool
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	keep := min(len(p), (4<<20)-b.buf.Len())
	if keep < len(p) {
		b.truncated = true
	}
	_, _ = b.buf.Write(p[:keep])
	return len(p), nil
}

func run(ctx context.Context, id string) (string, error) {
	for _, item := range commands {
		if item.ID != id {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		args := strings.Fields(item.Line)
		path := systemPath(args[0])
		if path == "" {
			return "", errors.New("未找到系统工具")
		}
		cmd := exec.CommandContext(ctx, path, args[1:]...)
		prepare(cmd)
		var out limitedOutput
		cmd.Stdout, cmd.Stderr = &out, &out
		err := cmd.Run()
		if ctx.Err() != nil {
			return "", errors.New("读取系统信息超时或已取消")
		}
		s := decodeOutput(out.buf.Bytes())
		if err != nil {
			return "", fmt.Errorf("系统命令执行失败，请检查权限。%v %s", err, s[:min(len(s), 300)])
		}
		if out.truncated {
			s += "\n… 结果超过 4 MiB，已截断。"
		}
		return s, nil
	}
	return "", errors.New("不支持的诊断指令")
}

func parameter(r *http.Request) string {
	var q struct{ ID string }
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&q) != nil {
		return ""
	}
	return q.ID
}

// Register mounts diagnostics behind the host application's POST and token checks.
func Register(mux *http.ServeMux) { RegisterProfiles(mux, nil, nil) }

func RegisterProfiles(mux *http.ServeMux, profiles []Profile, save func([]Profile)) func() error {
	c := &capture{}
	add := func(path string, fn func(*http.Request) (any, error)) {
		mux.HandleFunc("/diag/"+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			data, err := fn(r)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if data == nil {
				data = struct{}{}
			}
			_ = json.NewEncoder(w).Encode(data)
		})
	}
	add("nic", func(*http.Request) (any, error) {
		rows, err := interfaces()
		return map[string]any{"rows": rows, "time": time.Now().UnixMilli()}, err
	})
	add("commands", func(*http.Request) (any, error) { return map[string]any{"items": commands, "os": runtime.GOOS}, nil })
	add("run", func(r *http.Request) (any, error) {
		text, err := run(r.Context(), parameter(r))
		return map[string]string{"text": text}, err
	})
	add("connections", func(r *http.Request) (any, error) {
		text, err := run(r.Context(), "connections")
		if err != nil {
			return nil, err
		}
		return map[string]any{"rows": parseConnections(text), "truncated": strings.HasSuffix(text, "已截断。")}, nil
	})
	add("devices", func(*http.Request) (any, error) { list, err := devices(); return map[string]any{"items": list}, err })
	add("filter", checkFilter)
	add("start", func(r *http.Request) (any, error) {
		name, filter, e := captureParams(r)
		if e != nil {
			return nil, e
		}
		return nil, c.start(r, name, filter)
	})
	add("stop", func(*http.Request) (any, error) { return nil, c.stop() })
	add("ask", c.ask)
	add("models", localModels)
	add("explain", c.explain)
	h := &modelHub{capture: c, profiles: profiles, save: save, keys: make(map[string]string)}
	add("providers", h.configure)
	add("preview", h.preview)
	add("interpret", h.interpret)
	add("state", func(r *http.Request) (any, error) {
		// Consume the empty JSON object before a large status response. With
		// Connection: close, unread request bytes can cause a TCP reset on close.
		n, err := io.Copy(io.Discard, io.LimitReader(r.Body, 4097))
		if err != nil || n > 4096 {
			return nil, errors.New("抓包状态请求过大或未读完")
		}
		return c.status(), nil
	})
	add("clear", func(*http.Request) (any, error) { return nil, c.replace(nil) })
	add("import", func(r *http.Request) (any, error) { return nil, c.replace(r.Body) })
	mux.HandleFunc("/diag/export", c.export)
	return func() error {
		if err := c.stop(); err != nil {
			return err
		}
		if err := c.replace(nil); err != nil {
			return err
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		h.profiles = nil
		h.pending = nil
		clear(h.keys)
		return nil
	}
}
