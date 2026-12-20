package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestPowerPointImport(t *testing.T) {
	testDB(t)
	mux := serve("127.0.0.1", "key")
	call := func(key string, data []byte, want int) []byte {
		t.Helper()
		req := httptest.NewRequest("POST", "/topology?op=powerpoint", bytes.NewReader(data))
		req.Host = "127.0.0.1"
		req.Header.Set("X-NetDesk", key)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	call("other", nil, 403)
	call("key", []byte("broken"), 400)
	call("key", []byte("PK\x03\x04bad"), 400)
	call("key", []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), 400)
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	for path, content := range map[string]string{
		"ppt/slides/slide1.xml": "<slide/>",
		"ppt/slides/slide2.xml": "<!DOCTYPE x><x/>",
		"ppt/slides/_rels/slide1.xml.rels": `<Relationships>
 <Relationship Id="a" Type="rel/image" Target="../media/logo.png"/>
 <Relationship Id="b" Type="rel/image" Target="/ppt/media/logo.png"/>
 <Relationship Id="c" Type="rel/image" TargetMode="External" Target="../media/external.png"/>
 <Relationship Id="d" Type="rel/image" Target="https://example.invalid/other.png"/>
 <Relationship Id="e" Type="rel/image" Target="../../notmedia.png"/>
 <Relationship Id="f" Type="rel/image" Target="../media/oversized.png"/>
 </Relationships>`,
		"ppt/media/logo.png":      "internal",
		"ppt/media/external.png":  "external",
		"ppt/media/oversized.png": string(make([]byte, pictureLimit+1)),
		"ppt/vbaProject.bin":      "skip",
		"notmedia.png":            "skip",
	} {
		w, err := z.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	var deck iconDeck
	if err := json.Unmarshal(call("key", data.Bytes(), 200), &deck); err != nil {
		t.Fatal(err)
	}
	if len(deck.Slides) != 1 || len(deck.Media) != 1 || deck.Skipped != 2 || string(deck.Media["ppt/media/logo.png"]) != "internal" {
		t.Fatal("unexpected extracted parts")
	}
	refs := deck.Slides[0].Refs
	if len(refs) != 2 || refs["a"] != "ppt/media/logo.png" || refs["a"] != refs["b"] {
		t.Fatal(refs)
	}
}

func TestPowerPointBitmapRecords(t *testing.T) {
	var data bytes.Buffer
	le := binary.LittleEndian
	write := func(instance, kind uint16, payload []byte) {
		padding := 17 + 16*int(instance&1)
		head := make([]byte, 8+padding)
		le.PutUint16(head, instance<<4)
		le.PutUint16(head[2:], kind)
		le.PutUint32(head[4:], uint32(padding+len(payload)))
		data.Write(head)
		data.Write(payload)
	}
	write(0x6e0, 0xf01e, []byte("PNG"))
	write(0x46b, 0xf01d, []byte("JPEG"))
	dib := make([]byte, 44)
	le.PutUint32(dib, 40)
	le.PutUint16(dib[14:], 24)
	write(0x7a8, 0xf01f, dib)
	write(0, 0xf01a, []byte("unsupported"))
	data.Write([]byte{0, 0, 0, 0, 255, 255, 255, 255})
	d := iconDeck{Media: map[string][]byte{}}
	d.readBlips(data.Bytes())
	if d.Skipped != 2 || len(d.Media) != 3 || string(d.Media["图片 001.png"]) != "PNG" || string(d.Media["图片 002.jpg"]) != "JPEG" {
		t.Fatalf("bitmap extraction failed: %+v", d)
	}
	bmp := d.Media["图片 003.bmp"]
	if len(bmp) != 58 || string(bmp[:2]) != "BM" || le.Uint32(bmp[10:]) != 54 {
		t.Fatal("missing BMP header")
	}
}
