package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const maxTransfer int64 = 8 << 30

type fileRequest struct {
	ID, Op, Dir, Name string
	Size              int64
}
type fileTransfer struct {
	mu    sync.Mutex
	bytes atomic.Int64
}

func (t *fileTransfer) Write(p []byte) (int, error) {
	t.bytes.Add(int64(len(p)))
	return len(p), nil
}
func fileLabel(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 255 && utf8.ValidString(name) &&
		!strings.ContainsAny(name, "/\\") && strings.IndexFunc(name, unicode.IsControl) < 0
}

// A bounded JSON line precedes the raw file. Session IDs and filenames stay
// out of URLs, and the handler never buffers a whole transfer in memory.
func (h *remoteHub) files(w http.ResponseWriter, r *http.Request) {
	in := bufio.NewReaderSize(r.Body, 16384)
	line, err := in.ReadSlice('\n')
	var q fileRequest
	if err != nil || json.Unmarshal(line, &q) != nil || len(q.Dir) > 4096 || strings.IndexFunc(q.Dir, unicode.IsControl) >= 0 {
		panic("文件传输参数无效")
	}
	h.mu.Lock()
	s := h.active[q.ID]
	ready := s != nil && s.attached && s.sshClient != nil
	h.mu.Unlock()
	if !ready {
		panic("请先连接 SSH 终端")
	}
	t := &s.transfer
	if q.Op == "progress" {
		jsonOut(w, t.bytes.Load())
		return
	}
	if !t.mu.TryLock() {
		panic("当前终端正在传输，请稍后重试")
	}
	defer t.mu.Unlock()
	t.bytes.Store(0)
	if q.Op != "list" && ((q.Op != "download" && q.Op != "upload") || !fileLabel(q.Name) || q.Size < 0 || q.Size > maxTransfer) {
		panic("请选择有效的普通文件，单个文件最大 8 GiB")
	}
	if q.Op == "upload" && r.ContentLength >= 0 && r.ContentLength != int64(len(line))+q.Size {
		panic("上传文件长度不一致")
	}
	duration := 30 * time.Minute
	if q.Op == "list" {
		duration = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), duration)
	defer cancel()
	c, closeChannel, err := fileChannel(ctx, s.sshClient)
	check(err)
	defer closeChannel()
	if q.Dir == "" {
		q.Dir = "."
	}
	if q.Op == "list" {
		dir, e := c.RealPath(q.Dir)
		if e != nil || dir == "" || !utf8.ValidString(dir) || strings.IndexFunc(dir, unicode.IsControl) >= 0 {
			panic("无法定位远端目录，请检查路径和权限")
		}
		entries, e := c.ReadDirContext(ctx, dir)
		if e != nil {
			panic("无法列出远端目录，请检查路径和读取权限")
		}
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].IsDir() != entries[j].IsDir() {
				return entries[i].IsDir()
			}
			return entries[i].Name() < entries[j].Name()
		})
		items := []M{}
		for _, f := range entries {
			if !fileLabel(f.Name()) || (!f.IsDir() && !f.Mode().IsRegular()) {
				continue
			}
			items = append(items, M{"Name": f.Name(), "Dir": f.IsDir(), "Size": f.Size(), "Time": f.ModTime().Unix()})
		}
		jsonOut(w, M{"Dir": dir, "Parent": path.Dir(dir), "Items": items})
		return
	}
	remote := path.Join(q.Dir, q.Name)
	if q.Op == "upload" {
		check(uploadSSH(ctx, c, remote, q.Size, in, t, s.sshClient))
		jsonOut(w, remote)
	} else {
		saved, e := downloadSSH(ctx, c, remote, q.Size, t)
		check(e)
		jsonOut(w, saved)
	}
}

// Use a separate subsystem channel on the existing authenticated transport.
// Cancellation must not close the interactive shell or change its working directory.
func fileChannel(ctx context.Context, client *ssh.Client) (*sftp.Client, func(), error) {
	timeout, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	type result struct {
		c     *sftp.Client
		close func()
	}
	ready := make(chan result)
	go func() {
		session, e := client.NewSession()
		if e != nil {
			select {
			case ready <- result{}:
			case <-timeout.Done():
			}
			return
		}
		interrupt := context.AfterFunc(timeout, func() { session.Close() })
		defer interrupt()
		in, e1 := session.StdinPipe()
		out, e2 := session.StdoutPipe()
		if stderr, e := session.StderrPipe(); e == nil {
			go io.Copy(io.Discard, stderr)
		}
		if e1 == nil && e2 == nil && session.RequestSubsystem("sftp") == nil {
			if c, e := sftp.NewClientPipe(out, in); e == nil && interrupt() {
				cancel := context.AfterFunc(ctx, func() { session.Close() })
				cleanup := func() { cancel(); session.Close(); c.Close() }
				select {
				case ready <- result{c, cleanup}:
				case <-timeout.Done():
					cleanup()
				}
				return
			}
		}
		session.Close()
		select {
		case ready <- result{}:
		case <-timeout.Done():
		}
	}()
	select {
	case res := <-ready:
		if res.c == nil {
			return nil, nil, errors.New("无法打开 SFTP，请确认设备已启用 SFTP 子系统并允许额外通道。SSH 终端仍可使用。")
		}
		return res.c, res.close, nil
	case <-timeout.Done():
		return nil, nil, errors.New("SFTP 通道连接超时或已取消")
	}
}

func uploadSSH(ctx context.Context, c *sftp.Client, dst string, size int64, in io.Reader, t *fileTransfer, client *ssh.Client) error {
	if _, e := c.Lstat(dst); e == nil {
		return errors.New("远端已有同名文件，请更名后重试")
	} else if !os.IsNotExist(e) {
		return fmt.Errorf("检查远端路径失败 · %w", e)
	}
	tmp := path.Join(path.Dir(dst), ".netdesk-"+token()+".part")
	f, e := c.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if e != nil {
		return fmt.Errorf("无法写入远端目录 · %w", e)
	}
	committed := false
	defer func() {
		if !committed {
			if err := c.Remove(tmp); err != nil && ctx.Err() != nil {
				// The transfer channel was cancelled. Try once on a fresh channel
				// of the very same session, and only for our random temporary name.
				cleanup, stop := context.WithTimeout(context.Background(), 4*time.Second)
				defer stop()
				if cc, closeTemp, err := fileChannel(cleanup, client); err == nil {
					defer closeTemp()
					cc.Remove(tmp)
				}
			}
		}
	}()
	n, e := f.ReadFromWithConcurrency(io.TeeReader(io.LimitReader(in, size+1), t), 8)
	closeErr := f.Close()
	if e != nil || closeErr != nil || n != size || ctx.Err() != nil {
		return errors.New("上传未完成，请检查连接、文件大小与剩余空间")
	}
	if _, e = c.Lstat(dst); !os.IsNotExist(e) {
		return errors.New("目标已存在或无法检查，不覆盖原文件")
	}
	// SFTP v3 RENAME must fail if newpath exists. Do not use PosixRename.
	if e = c.Rename(tmp, dst); e != nil {
		return fmt.Errorf("远端文件重命名失败 · %w", e)
	}
	committed = true
	return nil
}

func downloadSSH(ctx context.Context, c *sftp.Client, src string, size int64, t *fileTransfer) (string, error) {
	name := path.Base(src)
	if !fileLabel(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, "<>:\"|?*") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return "", errors.New("此文件名无法安全地保存到本机")
	}
	info, e := c.Lstat(src)
	if e != nil || !info.Mode().IsRegular() || info.Size() != size || size < 0 || size > maxTransfer {
		return "", errors.New("文件已变化或不是普通文件，请刷新后重试")
	}
	f, e := c.Open(src)
	if e != nil {
		return "", fmt.Errorf("无法读取远端文件 · %w", e)
	}
	defer f.Close()
	home, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	dir := filepath.Join(home, "Downloads", "NetDesk", "SFTP")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	tmp, e := os.CreateTemp(dir, ".netdesk-*.part")
	if e != nil {
		return "", e
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	n, e := io.Copy(io.MultiWriter(tmp, t), io.LimitReader(f, size+1))
	ce := tmp.Close()
	if e != nil || ce != nil || n != size || ctx.Err() != nil {
		return "", errors.New("下载未完成，请检查远端文件和本机磁盘空间")
	}
	for i := 0; i < 1000; i++ {
		local := name
		if i > 0 {
			ext := path.Ext(name)
			local = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
		}
		dst := filepath.Join(dir, local)
		// Publish the completed file without replacing an existing file or symlink.
		if err := os.Link(tmp.Name(), dst); err == nil {
			return dst, nil
		} else if !os.IsExist(err) {
			return "", fmt.Errorf("无法保存到下载目录 · %w", err)
		}
	}
	return "", errors.New("下载目录中同名文件过多，请先整理")
}
