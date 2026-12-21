package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/richardlehane/mscfb"
)

// Read only the slide drawings and embedded picture streams. No temp files,
// external relations, macros, linked documents or Office processes are needed.
const (
	deckLimit    = 32 << 20
	pictureLimit = 4 << 20
	maxPictures  = 300
)

type iconSlide struct {
	Number int
	XML    string
	Refs   map[string]string
}
type iconDeck struct {
	Slides  []iconSlide
	Media   map[string][]byte
	Skipped int
}

func topologyPowerPoint(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, deckLimit)
	buf, e := io.ReadAll(r.Body)
	if e != nil {
		panic("演示文稿不能超过 32 MB")
	}
	d := extractDeck(buf)
	jsonOut(w, d)
}

func extractDeck(buf []byte) *iconDeck {
	d := &iconDeck{Media: map[string][]byte{}, Slides: []iconSlide{}}
	switch {
	case bytes.HasPrefix(buf, []byte("PK\x03\x04")):
		d.readPPTX(buf)
	case bytes.HasPrefix(buf, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")):
		d.readPPT(buf)
	default:
		panic("文件格式无法识别，请使用未加密的 PPT 或 PPTX")
	}
	return d
}

var slideXML = regexp.MustCompile(`^ppt/slides/slide([0-9]{1,6})\.xml$`)
var mediaExt = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|bmp|webp|ico|svg)$`)

func (d *iconDeck) readPPTX(buf []byte) {
	z, err := zip.NewReader(bytes.NewReader(buf), int64(len(buf)))
	if err != nil || len(z.File) > 12000 {
		panic("演示文稿已损坏或包含过多文件")
	}
	entries := map[string]*zip.File{}
	var slides []int
	for _, f := range z.File {
		if !strings.HasPrefix(f.Name, "ppt/") {
			continue
		}
		entries[f.Name] = f
		if match := slideXML.FindStringSubmatch(f.Name); match != nil {
			n, _ := strconv.Atoi(match[1])
			slides = append(slides, n)
		}
	}
	if len(slides) == 0 || len(slides) > 500 {
		panic("未找到 PPTX 幻灯片或超过 500 页")
	}
	sort.Ints(slides)
	// Bound both declared and actual inflation, including malformed archives.
	budget := 64 << 20
	readPart := func(name string, max int) []byte {
		f := entries[name]
		if f == nil {
			return nil
		}
		if budget <= 0 || f.UncompressedSize64 > uint64(max) || f.UncompressedSize64 > uint64(budget) {
			d.Skipped++
			return nil
		}
		r, err := f.Open()
		if err != nil {
			d.Skipped++
			return nil
		}
		defer r.Close()
		b, err := io.ReadAll(io.LimitReader(r, int64(max+1)))
		budget -= len(b)
		if err != nil || len(b) > max || budget < 0 {
			d.Skipped++
			return nil
		}
		return b
	}
	seen := map[string]bool{}
	for _, n := range slides {
		file := "slide" + strconv.Itoa(n) + ".xml"
		data := readPart("ppt/slides/"+file, 4<<20)
		if len(data) == 0 || bytes.Contains(data, []byte("<!DOCTYPE")) {
			d.Skipped++
			continue
		}
		s := iconSlide{Number: n, XML: string(data), Refs: map[string]string{}}
		var rel struct {
			Links []struct {
				ID     string `xml:"Id,attr"`
				Type   string `xml:"Type,attr"`
				Target string `xml:"Target,attr"`
				Mode   string `xml:"TargetMode,attr"`
			} `xml:"Relationship"`
		}
		b := readPart("ppt/slides/_rels/"+file+".rels", 1<<20)
		if len(b) > 0 && xml.Unmarshal(b, &rel) != nil {
			d.Skipped++
			rel.Links = nil
		}
		for _, link := range rel.Links {
			if !strings.HasSuffix(link.Type, "/image") || link.Mode == "External" || link.ID == "" {
				continue
			}
			u, e := url.Parse(link.Target)
			if e != nil || u.Host != "" || u.IsAbs() {
				continue
			}
			target := path.Join("ppt/slides", u.Path)
			if strings.HasPrefix(u.Path, "/") {
				target = path.Clean(u.Path)[1:]
			}
			if !strings.HasPrefix(target, "ppt/media/") {
				continue
			}
			if !seen[target] {
				seen[target] = true
				if len(d.Media) >= maxPictures || !mediaExt.MatchString(target) {
					d.Skipped++
					continue
				}
				if img := readPart(target, pictureLimit); len(img) > 0 {
					d.Media[target] = img
				}
			}
			if d.Media[target] != nil {
				s.Refs[link.ID] = target
			}
		}
		d.Slides = append(d.Slides, s)
	}
}

func (d *iconDeck) readPPT(buf []byte) {
	// Check allocation counts in the compound header before opening a stream.
	if len(buf) < 512 || binary.LittleEndian.Uint32(buf[72:]) > 64 || binary.LittleEndian.Uint32(buf[64:]) > uint32(len(buf)/512) {
		panic("PPT 文件头无效")
	}
	c, err := mscfb.New(bytes.NewReader(buf))
	if err != nil {
		panic("无法读取 PPT，请检查文件是否损坏")
	}
	var pictures *mscfb.File
	valid := false
	for _, f := range c.File {
		if len(f.Path) > 0 {
			continue
		}
		switch f.Name {
		case "PowerPoint Document":
			valid = true
		case "Pictures":
			pictures = f
		case "EncryptedPackage", "EncryptionInfo", "EncryptedSummary":
			panic("暂不支持加密的演示文稿，请先另存为未加密文件")
		}
	}
	if !valid {
		panic("未找到 PowerPoint 文档流")
	}
	if pictures == nil {
		return
	}
	if pictures.Size < 0 || pictures.Size > int64(len(buf)) {
		panic("PPT 图片流长度错误")
	}
	b, e := io.ReadAll(io.LimitReader(pictures, deckLimit+1))
	if e != nil || len(b) > deckLimit {
		panic("无法读取 PPT 嵌入图片")
	}
	d.readBlips(b)
}

// MS-ODRAW bitmap BLIPs have one or two 16-byte UIDs and a tag byte.
func (d *iconDeck) readBlips(data []byte) {
	le := binary.LittleEndian
	for len(data) >= 8 {
		kind := le.Uint16(data[2:])
		instance := le.Uint16(data) >> 4
		n := int(le.Uint32(data[4:]))
		if n > len(data)-8 {
			d.Skipped++
			break
		}
		body := data[8 : 8+n]
		data = data[8+n:]
		start := 17
		if instance&1 == 1 {
			start += 16
		}
		if len(body) <= start || len(body)-start > pictureLimit || len(d.Media) >= maxPictures {
			d.Skipped++
			continue
		}
		raw := body[start:]
		ext := ""
		switch kind {
		case 0xf01d, 0xf02a:
			ext = "jpg"
		case 0xf01e:
			ext = "png"
			if bytes.HasPrefix(raw, []byte("GIF8")) {
				ext = "gif"
			}
		case 0xf01f:
			// PowerPoint stores a DIB without the 14-byte BMP file header.
			if len(raw) < 40 || le.Uint32(raw) != 40 {
				d.Skipped++
				continue
			}
			bits := le.Uint16(raw[14:])
			count := le.Uint32(raw[32:])
			if bits <= 8 && count == 0 {
				count = 1 << bits
			}
			if count > 256 {
				d.Skipped++
				continue
			}
			head := make([]byte, 14)
			copy(head, "BM")
			le.PutUint32(head[2:], uint32(len(raw)+14))
			off := 54 + 4*count
			if le.Uint32(raw[16:]) == 3 {
				off += 12
			}
			le.PutUint32(head[10:], off)
			raw = append(head, raw...)
			ext = "bmp"
		default:
			d.Skipped++
			continue
		}
		d.Media[fmt.Sprintf("图片 %03d.%s", len(d.Media)+1, ext)] = raw
	}
}
