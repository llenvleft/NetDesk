package main

import (
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

func fileService(kind string) bool { return kind == "HTTP" || kind == "FTP" || kind == "TFTP" }

// "*" is an explicit choice. A blank or partially malformed list never widens access.
func parseClients(raw string) (map[string]bool, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "*" {
		return nil, "*", nil
	}
	entries := strings.Fields(strings.NewReplacer(",", " ", "，", " ", ";", " ", "；", " ").Replace(raw))
	if len(entries) == 0 || len(entries) > 256 {
		return nil, "", errors.New("请指定 1 到 256 个客户端 IPv4，或明确选择全部 IP")
	}
	set := map[string]bool{}
	var normalized []string
	for _, s := range entries {
		ip, e := netip.ParseAddr(s)
		if e != nil || !ip.Is4() || ip.IsUnspecified() || ip.IsMulticast() || s == "255.255.255.255" {
			return nil, "", errors.New("客户端列表只能填写有效的单播 IPv4 地址")
		}
		if !set[s] {
			set[s] = true
			normalized = append(normalized, s)
		}
	}
	return set, strings.Join(normalized, ", "), nil
}
func (s *localService) allowed(ip string) bool {
	return s.Peer == "*" || s.clients[ip]
}

func validName(s string) bool {
	return s != "" && !strings.HasPrefix(s, ".") && utf8.ValidString(s) && !strings.ContainsAny(s, "/\\:\x00\r\n") && filepath.IsLocal(s)
}

// The empty path is the virtual root. Only FTP navigation can ascend a level.
func sharePath(cwd, raw string, ascend bool) (string, bool) {
	if len(raw) > 4096 {
		return "", false
	}
	if strings.HasPrefix(raw, "/") {
		cwd = ""
	}
	for _, part := range strings.Split(raw, "/") {
		switch part {
		case "", ".":
			continue
		case "..":
			if !ascend || cwd == "" {
				return "", false
			}
			cwd = path.Dir(cwd)
			if cwd == "." {
				cwd = ""
			}
		default:
			if !validName(part) {
				return "", false
			}
			cwd = path.Join(cwd, part)
			if len(cwd) > 4096 {
				return "", false
			}
		}
	}
	return cwd, true
}
func (s *localService) openShare() {
	if !filepath.IsAbs(s.File) {
		panic("请填写要共享的文件或目录的绝对路径")
	}
	s.File = filepath.Clean(s.File)
	s.name = filepath.Base(s.File)
	if strings.ContainsAny(s.name, "\r\n") || strings.HasPrefix(s.name, ".") {
		panic("请选择非隐藏文件或目录")
	}
	fi, e := os.Lstat(s.File)
	check(e)
	if fi.Mode()&os.ModeSymlink != 0 {
		panic("不能共享符号链接")
	}
	if fi.IsDir() {
		if s.ShareMode == "file" {
			panic("该路径是目录，请选择目录共享")
		}
		s.root, e = os.OpenRoot(s.File)
		check(e)
		got, e := s.root.Stat(".")
		check(e)
		if !os.SameFile(fi, got) {
			panic("目录已更改，请重新选择")
		}
		return
	}
	if s.ShareMode == "directory" || !fi.Mode().IsRegular() {
		panic("请核对共享类型，只支持普通文件或目录")
	}
	s.file, e = os.Open(s.File)
	check(e)
	info, e := s.file.Stat()
	check(e)
	if !os.SameFile(fi, info) {
		panic("文件已更改，请重新选择")
	}
	s.size = info.Size()
	if s.Kind == "TFTP" && s.size >= 65535*512 {
		panic("TFTP 文件必须小于 65535 × 512 字节")
	}
}
func (s *localService) entry(rel string) (fs.FileInfo, error) {
	if s.root == nil {
		if rel != s.name {
			return nil, fs.ErrNotExist
		}
		return s.file.Stat()
	}
	if rel == "" {
		return s.root.Stat(".")
	}
	var info fs.FileInfo
	var prefix string
	for _, segment := range strings.Split(rel, "/") {
		if !validName(segment) {
			return nil, fs.ErrPermission
		}
		prefix = filepath.Join(prefix, segment)
		var e error
		info, e = s.root.Lstat(prefix)
		if e != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			return nil, fs.ErrNotExist
		}
	}
	return info, nil
}
func (s *localService) isDir(rel string) bool {
	if rel == "" {
		return true
	}
	fi, e := s.entry(rel)
	return e == nil && fi.IsDir()
}
func (s *localService) list(rel string) ([]fs.FileInfo, error) {
	if s.root == nil {
		fi, e := s.entry(s.name)
		if rel != "" {
			return nil, fs.ErrNotExist
		}
		return []fs.FileInfo{fi}, e
	}
	if !s.isDir(rel) {
		return nil, fs.ErrNotExist
	}
	dir, e := s.root.Open(filepath.FromSlash(path.Clean(rel)))
	if e != nil {
		return nil, e
	}
	defer dir.Close()
	entries, e := dir.ReadDir(-1)
	if e != nil {
		return nil, e
	}
	list := make([]fs.FileInfo, 0, len(entries))
	for _, d := range entries {
		if !validName(d.Name()) || d.Type()&os.ModeSymlink != 0 {
			continue
		}
		if fi, e := s.entry(path.Join(rel, d.Name())); e == nil {
			list = append(list, fi)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].IsDir() != list[j].IsDir() {
			return list[i].IsDir()
		}
		return list[i].Name() < list[j].Name()
	})
	return list, nil
}

type shareReader struct {
	*io.SectionReader
	file *os.File
	info fs.FileInfo
}

func (f *shareReader) Close() {
	if f.file != nil {
		f.file.Close()
	}
}
func (s *localService) readShared(rel string) (*shareReader, error) {
	fi, e := s.entry(rel)
	if e != nil || !fi.Mode().IsRegular() {
		return nil, fs.ErrNotExist
	}
	if s.root == nil {
		return &shareReader{io.NewSectionReader(s.file, 0, s.size), nil, fi}, nil
	}
	f, e := s.root.Open(filepath.FromSlash(rel))
	if e != nil {
		return nil, fs.ErrNotExist
	}
	got, e := f.Stat()
	if e != nil || !got.Mode().IsRegular() || !os.SameFile(fi, got) {
		f.Close()
		return nil, fs.ErrNotExist
	}
	return &shareReader{io.NewSectionReader(f, 0, got.Size()), f, got}, nil
}

func (s *localService) download(w http.ResponseWriter, r *http.Request) {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	rel, valid := sharePath("", r.URL.Path, false)
	if !s.allowed(ip) || !valid || r.Method != "GET" && r.Method != "HEAD" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if s.root == nil && rel == "" {
		rel = s.name
	}
	if s.root != nil && s.isDir(rel) {
		if !strings.HasSuffix(r.URL.Path, "/") {
			dest := &url.URL{Path: "/" + rel + "/"}
			http.Redirect(w, r, dest.String(), http.StatusTemporaryRedirect)
			return
		}
		items, e := s.list(rel)
		if e != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		s.log(ip + " · " + r.Method + " /" + rel)
		if r.Method == "HEAD" {
			return
		}
		fmt.Fprintf(w, "<!doctype html><html lang=zh-CN><meta charset=utf-8><meta name=viewport content='width=device-width'><title>NetDesk 文件共享</title><h2>NetDesk · /%s</h2><ul>", html.EscapeString(rel))
		if rel != "" {
			io.WriteString(w, "<li><a href=\"../\">上一级目录</a></li>")
		}
		for _, fi := range items {
			name := fi.Name()
			href := "./" + url.PathEscape(name)
			size := fmt.Sprintf("　%d B", fi.Size())
			if fi.IsDir() {
				name += "/"
				href += "/"
				size = ""
			}
			fmt.Fprintf(w, "<li><a href=\"%s\">%s</a>%s</li>", html.EscapeString(href), html.EscapeString(name), size)
		}
		io.WriteString(w, "</ul></html>")
		return
	}
	file, e := s.readShared(rel)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.info.Name()}))
	s.log(ip + " · " + r.Method + " /" + rel)
	http.ServeContent(w, r, file.info.Name(), file.info.ModTime(), file)
}
