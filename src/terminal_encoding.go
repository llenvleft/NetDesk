package main

import (
	"fmt"
	"strings"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// The selector, profile validation, keyboard and stored login all use this
// catalogue. Only ASCII-compatible encodings preserve terminal control bytes.
type terminalEncoding struct {
	ID, Label, Group string
	Upper            string `json:",omitempty"`
	codec            encoding.Encoding
}

var terminalEncodings = func() []terminalEncoding {
	var all []terminalEncoding
	add := func(group, id, label string, enc encoding.Encoding) {
		entry := terminalEncoding{ID: id, Label: label, Group: group, codec: enc}
		// Browsers alias Latin-1 and ASCII to Windows-1252 and lack several
		// DOS pages. Supply the actual upper half of each single-byte table.
		if m, ok := enc.(*charmap.Charmap); ok {
			var upper strings.Builder
			for i := 128; i < 256; i++ {
				upper.WriteRune(m.DecodeByte(byte(i)))
			}
			entry.Upper = upper.String()
		} else if id == "ascii" {
			entry.Upper = strings.Repeat("\uFFFD", 128)
		}
		all = append(all, entry)
	}
	add("通用与中文", "utf-8", "UTF-8", nil)
	add("通用与中文", "ascii", "US-ASCII（7 位）", nil)
	add("通用与中文", "gbk", "GBK / CP936（简体中文）", simplifiedchinese.GBK)
	add("通用与中文", "gb18030", "GB18030", simplifiedchinese.GB18030)
	add("通用与中文", "big5", "Big5 / CP950（繁体中文）", traditionalchinese.Big5)
	add("日文与韩文", "shift_jis", "Shift JIS（日文）", japanese.ShiftJIS)
	add("日文与韩文", "euc-jp", "EUC-JP（日文）", japanese.EUCJP)
	add("日文与韩文", "euc-kr", "EUC-KR（韩文）", korean.EUCKR)
	add("Windows", "windows-874", "Windows-874（泰文）", charmap.Windows874)
	add("Windows", "windows-1250", "Windows-1250（中欧）", charmap.Windows1250)
	add("Windows", "windows-1251", "Windows-1251（西里尔）", charmap.Windows1251)
	add("Windows", "windows-1252", "Windows-1252（西欧）", charmap.Windows1252)
	add("Windows", "windows-1253", "Windows-1253（希腊文）", charmap.Windows1253)
	add("Windows", "windows-1254", "Windows-1254（土耳其文）", charmap.Windows1254)
	add("Windows", "windows-1255", "Windows-1255（希伯来文）", charmap.Windows1255)
	add("Windows", "windows-1256", "Windows-1256（阿拉伯文）", charmap.Windows1256)
	add("Windows", "windows-1257", "Windows-1257（波罗的海）", charmap.Windows1257)
	add("Windows", "windows-1258", "Windows-1258（越南文）", charmap.Windows1258)
	add("ISO 8859", "iso-8859-1", "ISO-8859-1（Latin-1）", charmap.ISO8859_1)
	add("ISO 8859", "iso-8859-2", "ISO-8859-2（中欧）", charmap.ISO8859_2)
	add("ISO 8859", "iso-8859-5", "ISO-8859-5（西里尔）", charmap.ISO8859_5)
	add("ISO 8859", "iso-8859-6", "ISO-8859-6（阿拉伯文）", charmap.ISO8859_6)
	add("ISO 8859", "iso-8859-7", "ISO-8859-7（希腊文）", charmap.ISO8859_7)
	add("ISO 8859", "iso-8859-8", "ISO-8859-8（希伯来文）", charmap.ISO8859_8)
	add("ISO 8859", "iso-8859-9", "ISO-8859-9（土耳其文）", charmap.ISO8859_9)
	add("ISO 8859", "iso-8859-15", "ISO-8859-15（Latin-9）", charmap.ISO8859_15)
	add("DOS 与 KOI8", "cp437", "CP437（美式 DOS）", charmap.CodePage437)
	add("DOS 与 KOI8", "cp850", "CP850（西欧 DOS）", charmap.CodePage850)
	add("DOS 与 KOI8", "cp852", "CP852（中欧 DOS）", charmap.CodePage852)
	add("DOS 与 KOI8", "cp866", "CP866（俄文 DOS）", charmap.CodePage866)
	add("DOS 与 KOI8", "koi8-r", "KOI8-R（俄文）", charmap.KOI8R)
	add("DOS 与 KOI8", "koi8-u", "KOI8-U（乌克兰文）", charmap.KOI8U)
	return all
}()

var terminalCodecs = func() map[string]encoding.Encoding {
	codecs := make(map[string]encoding.Encoding, len(terminalEncodings))
	for _, entry := range terminalEncodings {
		codecs[entry.ID] = entry.codec
	}
	return codecs
}()

func terminalBytes(charset, text string) ([]byte, error) {
	if len(text) > 64<<10 {
		return nil, fmt.Errorf("一次输入过长，请分段粘贴")
	}
	if charset == "default" {
		charset = defaultCharset()
	}
	enc, ok := terminalCodecs[charset]
	if !ok {
		return nil, fmt.Errorf("不支持的终端编码")
	}
	if charset == "utf-8" {
		return []byte(text), nil
	}
	if charset == "ascii" {
		for i := 0; i < len(text); i++ {
			if text[i] >= 128 {
				return nil, fmt.Errorf("US-ASCII 仅支持 7 位字符，请切换编码")
			}
		}
		return []byte(text), nil
	}
	b, err := enc.NewEncoder().Bytes([]byte(text))
	if err != nil {
		return nil, fmt.Errorf("当前编码无法表示输入的字符，请切换编码")
	}
	return b, nil
}
