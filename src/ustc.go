package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
)

// The official page runs its own browser checks and starts the test.
// Use a separate process with no access to the dashboard session or its API.
const ustcURL = "https://test.ustc.edu.cn/"

//go:embed ustc.js
var ustcObserver string

type measurements struct{ Down, Up, RTT, Jitter float64 }

func parseUSTC(b []byte) (measurements, error) {
	var result measurements
	var fields []*float64
	if len(b) > 512 || json.Unmarshal(b, &fields) != nil || len(fields) != 4 {
		return result, fmt.Errorf("未取得中科大测速结果，请检查网络或稍后重试")
	}
	for i, v := range fields {
		if v == nil || *v < 0 || *v > 1e7 || (i < 2 && *v == 0) {
			return result, fmt.Errorf("中科大节点未返回完整的双向测速结果，请稍后重试")
		}
	}
	return measurements{*fields[0], *fields[1], *fields[2], *fields[3]}, nil
}

func speedObserver() string {
	if os.Args[1] == "--ustc-live" {
		return "(function(netdeskLive){" + ustcObserver + "})(true);"
	}
	return ustcObserver
}
