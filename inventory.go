package main

import (
	"bytes"
	"fmt"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
	"io"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Device struct {
	Name, IP     string
	Port         int
	Proto, Group string
}
type Preview struct {
	Rows               []Device
	Bad                []string
	Errors, Duplicates int
}

func ip4(s string) bool {
	a, e := netip.ParseAddr(s)
	return e == nil && a.Is4() && !a.IsUnspecified() && !a.IsMulticast() && s != "255.255.255.255"
}
func parseFile(data []byte, xlsx bool) Preview {
	p := Preview{Rows: []Device{}, Bad: []string{}}
	seen := map[Device]bool{}
	idx := [5]int{0, 1, 2, 3, 4}
	header := false
	add := func(i int, a []string, compact bool) {
		if i > 200001 {
			panic("单次最多处理 20 万行，请拆分文件")
		}
		for j := range a {
			a[j] = strings.TrimSpace(a[j])
		}
		if strings.Join(a, "") == "" {
			return
		}
		if len(p.Rows) == 0 && !header {
			has := false
			var ids = [5]int{-1, -1, -1, -1, -1}
			for j, s := range a {
				switch strings.ToLower(s) {
				case "设备名称", "名称", "name":
					ids[0] = j
				case "ip", "ip 地址", "ip地址", "地址", "域名", "domain", "host", "hostname", "目标", "ip / 域名", "ip/域名", "ip 或域名", "ip或域名", "ip地址或域名":
					ids[1] = j
					has = true
				case "port", "端口":
					ids[2] = j
				case "协议", "protocol", "proto":
					ids[3] = j
				case "分组", "group":
					ids[4] = j
				}
			}
			if has {
				idx = ids
				header = true
				return
			}
		}
		val := func(j int) string {
			if j < 0 || j >= len(a) {
				return ""
			}
			return a[j]
		}
		ix := idx
		if (!header || compact) && monitorHost(a[0]) != "" && (len(a) == 1 || monitorHost(val(1)) == "") {
			ix = [5]int{-1, 0, 1, 2, 3}
		} else if compact {
			ix = [5]int{0, 1, 2, 3, 4}
		}
		bad := func(s string) {
			p.Errors++
			if len(p.Bad) < 50 {
				p.Bad = append(p.Bad, fmt.Sprintf("第 %d 行 · %s", i, s))
			}
		}
		d := Device{val(ix[0]), val(ix[1]), 0, strings.ToUpper(val(ix[3])), val(ix[4])}
		d.IP = monitorHost(d.IP)
		if d.IP == "" {
			bad("请输入有效的 IPv4 单播地址或域名")
			return
		}
		if s := val(ix[2]); s != "" {
			port, e := strconv.Atoi(s)
			if e != nil || port < 1 || port > 65535 {
				bad("端口应为 1 – 65535")
				return
			}
			d.Port = port
		}
		if d.Proto != "" && (d.Port == 0 || d.Proto != "UDP" && d.Proto != "TCP") {
			bad("请核对端口和协议")
			return
		}
		if len(d.Group) > 256 || len(d.Name) > 512 {
			bad("名称或分组过长")
			return
		}
		if d.Group == "" {
			d.Group = "未分组"
		}
		if seen[d] {
			p.Duplicates++
			return
		}
		seen[d] = true
		p.Rows = append(p.Rows, d)
	}
	if xlsx {
		f, e := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 128 << 20, UnzipXMLSizeLimit: 8 << 20})
		if e != nil {
			panic("请使用未加密的 .xlsx 工作簿")
		}
		defer f.Close()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			panic("未找到工作表")
		}
		rs, e := f.Rows(sheets[0])
		check(e)
		defer rs.Close()
		for i := 1; rs.Next(); i++ {
			a, e := rs.Columns()
			check(e)
			add(i, a, false)
		}
		check(rs.Error())
	} else {
		if len(data) > 16<<20 {
			panic("文本文件不能超过 16 MB")
		}
		if bytes.HasPrefix(data, []byte{255, 254}) || bytes.HasPrefix(data, []byte{254, 255}) {
			data, _ = unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder().Bytes(data)
		} else if !utf8.Valid(data) {
			data, _ = simplifiedchinese.GB18030.NewDecoder().Bytes(data)
		}
		for i, l := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
			l = strings.TrimSuffix(l, "\r")
			if strings.HasPrefix(l, "#") {
				continue
			}
			if strings.Contains(l, "\t") {
				add(i+1, strings.Split(l, "\t"), false)
			} else if strings.Contains(l, ",") {
				add(i+1, strings.Split(l, ","), false)
			} else {
				add(i+1, strings.Fields(l), true)
			}
		}
	}
	return p
}
func excel(w io.Writer, rows [][]string) {
	f := excelize.NewFile()
	defer f.Close()
	s := f.GetSheetName(0)
	f.SetSheetName(s, "NetDesk")
	s = "NetDesk"
	style, e := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"087F74"}, Pattern: 1}})
	check(e)
	sw, e := f.NewStreamWriter(s)
	check(e)
	check(sw.SetColWidth(1, 20, 21))
	check(sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}))
	for i, row := range rows {
		if len(row) > 30 {
			panic("列数过多")
		}
		v := make([]any, len(row))
		for j, s := range row {
			if i == 0 {
				v[j] = excelize.Cell{StyleID: style, Value: s}
			} else {
				v[j] = s
			}
		}
		check(sw.SetRow("A"+strconv.Itoa(i+1), v))
	}
	check(sw.Flush())
	check(f.Write(w))
}
func inventory(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("op") {
	case "parse":
		jsonOut(w, parseFile(read(r), r.URL.Query().Get("xlsx") == "1"))
	case "export":
		var rows [][]string
		decode(r, &rows)
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		excel(w, rows)
	case "save":
		var ds []Device
		decode(r, &ds)
		for i := range ds {
			d := &ds[i]
			d.IP = monitorHost(d.IP)
			if d.IP == "" || d.Port < 0 || d.Port > 65535 || !(d.Proto == "" || d.Proto == "TCP" || d.Proto == "UDP") {
				panic("设备数据无效")
			}
		}
		saveJSON("devices", ds)
		jsonOut(w, true)
	default:
		ds := []Device{}
		loadJSON("devices", &ds)
		jsonOut(w, ds)
	}
}
