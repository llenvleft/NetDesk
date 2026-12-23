package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

// Accept one browser file per request or a raw HTTP PUT to a relative path.
// All multipart bytes are streamed. Do not publish a part of a broken request.
func (s *localService) httpUpload(w http.ResponseWriter, r *http.Request, rel, ip string) {
	if !s.canWrite() {
		http.Error(w, "当前共享为只读", http.StatusForbidden)
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		http.Error(w, "上传繁忙，请稍后重试", http.StatusServiceUnavailable)
		return
	}
	s.observe(r.RemoteAddr, "上传请求", 1)
	r.Body = http.MaxBytesReader(w, r.Body, maxShareUpload+(1<<20))
	var src io.Reader = r.Body
	var verify func() bool
	if r.Method == "POST" {
		if (s.single && rel != "") || (!s.single && !s.isDir(rel)) {
			http.NotFound(w, r)
			return
		}
		multi, err := r.MultipartReader()
		if err != nil {
			http.Error(w, "请选择上传文件", 400)
			return
		}
		part, err := multi.NextRawPart()
		if err != nil || part.FormName() != "file" {
			http.Error(w, "请选择上传文件", 400)
			return
		}
		_, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		name := params["filename"]
		if err != nil || !validName(name) {
			http.Error(w, "文件名无效", 400)
			return
		}
		rel = path.Join(rel, name)
		src = part
		verify = func() bool { _, err := multi.NextRawPart(); return err == io.EOF }
	} else if rel == "" || strings.HasSuffix(r.URL.Path, "/") {
		http.Error(w, "请指定文件名", 400)
		return
	}
	u, err := s.beginUpload(rel)
	if err == nil {
		defer u.close()
		err = u.receive(src)
		if err == nil && verify != nil && !verify() {
			err = fs.ErrInvalid
		}
		if err == nil {
			err = r.Context().Err()
		}
		if err == nil {
			err = u.commit()
		}
	}
	if err != nil {
		s.observe(r.RemoteAddr, "上传失败", 0)
		switch {
		case errors.Is(err, fs.ErrExist):
			http.Error(w, "已有同名文件，未覆盖", 409)
		case errors.Is(err, fs.ErrPermission):
			http.Error(w, "权限不足或目标文件已改变，请核对共享范围和文件名", 403)
		case errors.Is(err, errFileLimit):
			http.Error(w, "单个文件不能超过 2 GiB", 413)
		default:
			http.Error(w, "上传失败，请核对文件名、目录、文件大小和写入权限", 400)
		}
		return
	}
	s.observe(r.RemoteAddr, "已上传", 0)
	s.log(ip + " · 已上传 /" + rel)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if u.original == nil {
		w.WriteHeader(http.StatusCreated)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	fmt.Fprintln(w, "上传成功 · "+rel)
}

// The file service has no access to the desktop UI or its authenticated API.
const sharePage = `<!doctype html><html lang="zh-CN"><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>NetDesk 文件共享</title>
<style>
*{box-sizing:border-box}body{background:#f3f6fa;color:#172a40;font:14px/1.55 system-ui,sans-serif;margin:0 auto;max-width:820px;padding:20px}
header,li,form div{display:flex;align-items:center;gap:12px}header{padding:12px 0 20px;color:#48617a}
strong{color:#11283c;font-size:21px}span{margin-left:auto;color:#076a61;background:#dbf4ef;font-weight:600;padding:4px 12px;border-radius:7px}
main{background:white;border:1px solid #dae4ec;border-radius:15px;padding:clamp(14px,4vw,28px)}
h2{font:600 18px monospace;overflow-wrap:anywhere;margin:0 0 20px}h3,label{font-size:15px;font-weight:600}h3{margin:22px 0 8px}
form{padding:16px;background:#eef9f7;border:1px dashed #83c7bc;border-radius:10px}form div{flex-wrap:wrap}
p,small{color:#52677f;font-size:13px}p{margin:4px 0 15px}
input{flex:1 1 210px;min-width:0;max-width:100%}button,input::file-selector-button{color:white;background:#087f74;padding:9px 16px;cursor:pointer;border-radius:8px;border:1px solid #087f74;font:500 14px system-ui}
input::file-selector-button{background:white;color:#06685f;border-color:#bedfd9;margin-right:10px}
ul{list-style:none;padding:0;margin:0}li{border-top:1px solid #e7edf3;padding:12px 0}
a{color:#087f74;text-decoration:none;overflow-wrap:anywhere;flex:1}a:hover{text-decoration:underline}
</style>`
