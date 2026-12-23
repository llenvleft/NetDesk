package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
)

const maxShareUpload int64 = 2 << 30
const maxTFTPSize int64 = 65535*512 - 1

// Each running listener owns its policy. A revision prevents an upload
// started before a revocation from publishing even if writes are re-enabled.
type sharePolicy struct {
	mu         sync.RWMutex
	mode       string
	overwrite  bool
	revision   uint64
	singleInfo fs.FileInfo
}

func (s *localService) permission() (string, bool) {
	p := &s.policy
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.mode == "" {
		return "read", false
	}
	return p.mode, p.overwrite
}
func (s *localService) canRead() bool {
	mode, _ := s.permission()
	return mode == "read" || mode == "both"
}
func (s *localService) canWrite() bool {
	mode, _ := s.permission()
	return mode == "write" || mode == "both"
}
func (s *localService) setPermission(mode string, overwrite bool) {
	if !fileService(s.Kind) || mode != "read" && mode != "write" && mode != "both" {
		panic("请选择有效的文件共享权限")
	}
	if mode == "read" && overwrite {
		panic("只读共享不能覆盖文件")
	}
	if s.single && mode != "read" && !overwrite {
		panic("单文件共享只允许写回指定文件，请先确认允许覆盖")
	}
	p := &s.policy
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mode != mode || p.overwrite != overwrite {
		p.revision++
		p.mode, p.overwrite = mode, overwrite
	}
}

type shareUpload struct {
	service   *localService
	dir       *os.Root
	tmp, name string
	file      *os.File
	rev       uint64
	original  fs.FileInfo
}

var errFileLimit = errors.New("文件过大")

// Pin the actual destination directory and stage the bytes under a hidden,
// exclusive name. Incoming requests cannot access staging files.
func (s *localService) beginUpload(rel string) (*shareUpload, error) {
	p := &s.policy
	p.mu.RLock()
	defer p.mu.RUnlock()
	if (p.mode != "write" && p.mode != "both") || s.ctx.Err() != nil || rel == "" || (s.single && rel != s.name) {
		return nil, fs.ErrPermission
	}
	if clean, ok := sharePath("", rel, false); !ok || rel != clean {
		return nil, fs.ErrPermission
	}
	name := path.Base(rel)
	if len(name) > 255 || strings.ContainsAny(name, "<>\"|?*") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return nil, fs.ErrInvalid
	}
	parent := path.Dir(rel)
	var expected fs.FileInfo
	if parent != "." {
		var e error
		expected, e = s.entry(parent)
		if e != nil || !expected.IsDir() {
			return nil, fs.ErrPermission
		}
	}
	dir, err := s.root.OpenRoot(filepath.FromSlash(parent))
	if err != nil {
		return nil, err
	}
	u := &shareUpload{service: s, dir: dir, name: name, tmp: ".netdesk-" + token() + ".part", rev: p.revision}
	ok := false
	defer func() {
		if !ok {
			dir.Close()
		}
	}()
	if expected != nil {
		actual, err := dir.Stat(".")
		if err != nil || !os.SameFile(actual, expected) {
			return nil, fs.ErrPermission
		}
	}
	info, err := dir.Lstat(name)
	switch {
	case err == nil:
		if !info.Mode().IsRegular() || (s.single && !os.SameFile(info, p.singleInfo)) {
			return nil, fs.ErrPermission
		}
		if !p.overwrite {
			return nil, fs.ErrExist
		}
		u.original = info
	case !errors.Is(err, fs.ErrNotExist) || s.single:
		return nil, fs.ErrPermission
	}
	u.file, err = dir.OpenFile(u.tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	ok = true
	return u, nil
}
func (u *shareUpload) close() {
	if u.file != nil {
		u.file.Close()
	}
	if u.tmp != "" {
		u.dir.Remove(u.tmp)
	}
	u.dir.Close()
}
func (u *shareUpload) receive(r io.Reader) error {
	n, e := io.Copy(u.file, io.LimitReader(r, maxShareUpload+1))
	if e != nil {
		return e
	}
	if n > maxShareUpload {
		return errFileLimit
	}
	return nil
}

func (u *shareUpload) commit() error {
	if e := u.file.Sync(); e != nil {
		return e
	}
	saved, e := u.file.Stat()
	if e != nil {
		return e
	}
	if e = u.file.Close(); e != nil {
		return e
	}
	u.file = nil
	s := u.service
	p := &s.policy
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.revision != u.rev || s.ctx.Err() != nil {
		return fs.ErrPermission
	}
	if actual, e := u.dir.Lstat(u.tmp); e != nil || !os.SameFile(saved, actual) {
		return fs.ErrPermission
	}
	if u.original == nil {
		// Exclusive publication also protects a file created mid-transfer.
		return u.dir.Link(u.tmp, u.name)
	}
	prev, e := u.dir.Lstat(u.name)
	if e != nil || !p.overwrite || !os.SameFile(prev, u.original) || !prev.Mode().IsRegular() {
		return fs.ErrPermission
	}
	if e = u.dir.Rename(u.tmp, u.name); e != nil {
		return e
	}
	u.tmp = ""
	if s.single {
		p.singleInfo = saved
	}
	return nil
}
