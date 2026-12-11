package main

import (
	"bufio"
	"encoding/json"
	"os"
	"sync"

	"llumnix/pkg/scheduler/policy"
)

// SIMHOST_PROGRESS_DEBUG=<path> writes one JSON line per progress-record event
// (policy.ProgressDebug; research ticket B8, 2026-12-11). The "unstarted_*"
// reads repeat at every trajectory build, so only the first read per request
// and per event name is written. Diagnosis only: it changes no decision.
func installProgressDebug() func() {
	path := os.Getenv("SIMHOST_PROGRESS_DEBUG")
	if path == "" {
		return func() {}
	}
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	w := bufio.NewWriterSize(f, 1<<20)
	enc := json.NewEncoder(w)
	var mu sync.Mutex
	seen := map[string]bool{}
	policy.ProgressDebug = func(event, id string, nowMs, a, b int64) {
		mu.Lock()
		defer mu.Unlock()
		if len(event) > 9 && event[:9] == "unstarted" {
			k := event + "|" + id
			if seen[k] {
				return
			}
			seen[k] = true
		}
		_ = enc.Encode(map[string]any{"ev": event, "id": id, "t": nowMs, "a": a, "b": b})
	}
	return func() {
		mu.Lock()
		defer mu.Unlock()
		_ = w.Flush()
		_ = f.Close()
	}
}
