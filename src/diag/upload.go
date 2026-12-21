package diag

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

// DiagnoseUpload is deliberately independent of the desktop capture and model hub.
func DiagnoseUpload(r *http.Request) (any, error) {
	mr, e := r.MultipartReader()
	if e != nil {
		return nil, errors.New("请使用 multipart/form-data 上传 pcap 和 question")
	}
	var b buffer
	var question string
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("表单不完整")
		}
		switch part.FormName() {
		case "pcap":
			if b.total != 0 {
				return nil, errors.New("只能上传一个 PCAP")
			}
			b, err = readPCAP(part)
			if err != nil {
				return nil, err
			}
		case "question":
			raw, err := io.ReadAll(io.LimitReader(part, 4001))
			if err != nil || len(raw) > 4000 || !utf8.Valid(raw) || utf8.RuneCount(raw) > 1000 || question != "" || strings.TrimSpace(string(raw)) == "" {
				return nil, errors.New("请仅提交一个 1 到 1000 字的 UTF-8 问题")
			}
			question = string(raw)
		default:
			return nil, errors.New("仅支持 pcap 和 question 两个字段")
		}
	}
	if question == "" || b.total == 0 {
		return nil, errors.New("需要 pcap 和 question")
	}
	f, e := parseFocus([]string{question})
	if e != nil {
		return nil, e
	}
	return investigate(r.Context(), b.headers, b.total, f)
}
