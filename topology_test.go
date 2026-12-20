package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTopologyWorkspace(t *testing.T) {
	testDB(t)
	mux := serve("127.0.0.1", "key")
	call := func(op, body, key string, want int) string {
		t.Helper()
		req := httptest.NewRequest("POST", "/topology?op="+op, strings.NewReader(body))
		req.Host = "127.0.0.1"
		req.Header.Set("X-NetDesk", key)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s: %d %s", op, rec.Code, rec.Body.String())
		}
		return strings.TrimSpace(rec.Body.String())
	}
	if call("load", "", "key", 200) != "null" {
		t.Fatal("expected initial empty state")
	}
	const doc = `{"version":1,"icons":[],"maps":[{"name":"办公室","nodes":[{"x":0,"y":0,"name":"核心","ip":"","icon":"switch"},{"x":220,"y":0,"name":"出口","ip":"","icon":"router"}],"links":[{"a":0,"b":1,"label":"WAN","color":"blue","dashed":false,"elbow":true,"purpose":"上联","portA":"GE0/1","ipA":"192.0.2.1/30","portB":"GE0/2","ipB":"192.0.2.2/30","bandwidth":"10G","vlan":"100","notes":"专线","display":"ips","aliasA":"网络侧","aliasB":"出口侧","centerText":"主用","useCenter":true,"endTextA":"现场","endTextB":"主机房","showEnds":true,"offsetB":{"x":45,"y":-50}}]}],"current":0}`
	call("save", doc, "wrong", 403)
	call("save", doc, "key", 200)
	call("load", "", "", 403)
	call("save", strings.Replace(doc, `"current":0`, `"current":1`, 1), "key", 400)
	call("save", `{"version":2}`, "key", 400)
	eraseRecords("speed")
	if call("load", "", "key", 200) != doc {
		t.Fatal("workspace overwritten by invalid data or history cleanup")
	}
	eraseRecords("all")
	if call("load", "", "key", 200) != "null" {
		t.Fatal("workspace remains after erase all")
	}
}
