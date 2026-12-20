package main

import (
	"encoding/json"
	"net/http"
)

// Keep the whole workspace (including the shared icon library) in a single
// atomic SQLite entry. The normal "erase all" path also clears this entry.
func topologyStore(w http.ResponseWriter, r *http.Request) {
	const key = "topology-v1"
	switch r.URL.Query().Get("op") {
	case "powerpoint":
		topologyPowerPoint(w, r)
	case "load":
		var workspace json.RawMessage
		loadJSON(key, &workspace)
		jsonOut(w, workspace)
	case "save":
		r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
		raw := read(r)
		var doc struct {
			Version int
			Maps    []json.RawMessage
			Current int
			Icons   []json.RawMessage
		}
		if json.Unmarshal(raw, &doc) != nil || doc.Version != 1 || len(doc.Maps) < 1 || len(doc.Maps) > 100 || doc.Current < 0 || doc.Current >= len(doc.Maps) || doc.Icons == nil || len(doc.Icons) > 100 {
			panic("拓扑文件结构或数量不正确")
		}
		saveJSON(key, json.RawMessage(raw))
		jsonOut(w, true)
	default:
		panic("未知拓扑操作")
	}
}
