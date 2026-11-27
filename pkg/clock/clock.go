// Package clock is the one source of "now" for every time read that can change
// a scheduling decision.
//
// In production it is time.Now and nothing else. A discrete-event simulator
// (cmd/simhost) replaces it with the simulated time of the event being handled,
// so that the real scheduling code -- FluidServe, PolyServe and Llumnix's own
// policies -- runs unchanged under simulated time. The policy package and the
// CMS client both read it, which is why it is a package of its own: the policy
// package imports pkg/cms, so a clock defined in the policy package could not be
// read from the CMS client's local-account bookkeeping without an import cycle.
//
// Only time reads that feed a decision go through here. Reads that only time a
// call for a latency histogram or a log line stay on time.Now, because in a
// simulation they should measure the real cost of the code, not simulated time.
package clock

import (
	"sync/atomic"
	"time"
)

var current atomic.Pointer[func() time.Time]

// Now returns the current time: time.Now unless a different clock was set.
func Now() time.Time {
	if f := current.Load(); f != nil {
		return (*f)()
	}
	return time.Now()
}

// NowMillis is Now().UnixMilli(), the form almost every caller uses.
func NowMillis() int64 { return Now().UnixMilli() }

// Set replaces the clock. Passing nil restores time.Now. Intended for the
// simulator host and for tests; production code never calls it.
func Set(f func() time.Time) {
	if f == nil {
		current.Store(nil)
		return
	}
	current.Store(&f)
}
