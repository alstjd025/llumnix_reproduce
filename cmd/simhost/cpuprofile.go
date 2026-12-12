package main

import (
	"os"
	"runtime/pprof"
	"strconv"
	"time"
)

// SIMHOST_CPUPROFILE=<path> writes a CPU profile of the policy host (Go pprof
// format) for the first SIMHOST_CPUPROFILE_SECONDS wall seconds (default 600),
// or until the host exits if that comes first. Diagnosis only (research ticket
// C13, 2026-12-13): it changes no decision.
func installCPUProfile() func() {
	path := os.Getenv("SIMHOST_CPUPROFILE")
	if path == "" {
		return func() {}
	}
	secs, err := strconv.Atoi(os.Getenv("SIMHOST_CPUPROFILE_SECONDS"))
	if err != nil || secs <= 0 {
		secs = 600
	}
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		panic(err)
	}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		select {
		case <-time.After(time.Duration(secs) * time.Second):
		case <-done:
		}
		pprof.StopCPUProfile()
		_ = f.Close()
		close(stopped)
	}()
	return func() {
		close(done)
		<-stopped
	}
}
