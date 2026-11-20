package policy

// Per-instance KV admission window (EXP-172 candidate 1).
//
// The memory test admits a request on instance i when
//
//	proj_i + cost <= min(capKv_i, capMem_i),  capMem_i = kvCapacity_i * S / ratio_i
//
// with S a fixed 0.95 in v0.6. proj subtracts the KV expected to be released by
// completions within the horizon but adds nothing for the prompts the scheduler
// itself routes to the instance in the meantime, so on the eight-instance 8B
// fleet the test passes while the engine is already past its preemption onset
// (EXP-170/171: proj/logical 0.936, capMem/logical 0.951, ~53k preemptions per
// run). The size of that bias depends on the fleet and the class mix (8B +11 %
// of the pool, 70B dr-only +6.5 %), which is why no single constant S is right
// on both fleets.
//
// This file replaces the constant S by a per-instance state W_i, updated the way
// TCP Reno/NewReno updates its congestion window, with engine preemption as the
// loss signal:
//
//   - Loss: a resident that had been running is reported back in the engine's
//     waiting queue (vLLM puts a preempted request back there). On the first
//     such event outside recovery, W_i <- beta * min(W_i, proj_i/pool_i), the
//     analogue of ssthresh = FlightSize * beta (RFC 5681 uses FlightSize, not
//     cwnd, for the same reason: the window may not have been the binding
//     quantity at the moment of loss).
//   - Recovery (NewReno, RFC 6582): after a cut, further preemptions are
//     ignored until as many requests have completed on the instance as were
//     resident at the cut, i.e. until the KV that was committed when the loss
//     happened has turned over once. Preemptions in that interval are caused by
//     admissions made before the cut and say nothing about the new window.
//   - Increase (Reno congestion avoidance): outside recovery, each completion
//     on an instance whose window bound the memory test since the previous
//     increase raises W_i by k/n, where k is the mean KV of one resident as a
//     fraction of the pool and n the number of residents. Over one turnover
//     (n completions) that is one resident's worth of KV, the analogue of one
//     segment per round trip. The "window bound" condition is RFC 7661's
//     rule that only a window in use may grow.
//   - W_i is clamped to (k, 1]: at most the whole physical pool, at least one
//     resident's KV (the analogue of a one-segment minimum window).
//
// W_i starts at the configured memory safety (0.95 unless overridden), so an
// instance that never preempts and never fills its window behaves exactly as
// v0.6. The only constant is beta; CUBIC's 0.7 is the default (Reno's 0.5 is the
// other standard value). Everything else is clocked by the instance's own
// completions and residents, so there is no time constant and no dependence on
// the planning horizon.

import (
	"math"
	"sync"

	"llumnix/pkg/metrics"
)

const (
	// fsKvWindowBetaDefault is CUBIC's multiplicative decrease factor
	// (RFC 9438, section 4.6). Used when the flag is left at zero.
	fsKvWindowBetaDefault = 0.7
	// fsKvWindowRunSeen is how many status observations a resident must have
	// been seen OUT of the waiting queue before a later appearance in it counts
	// as a preemption. One observation can be a request still in transit from
	// the gateway to the engine (absent from both queues); two consecutive ones
	// half a second apart mean it was in the running set. Not a tuning knob: it
	// filters a measurement race and 2 is the smallest value that does.
	fsKvWindowRunSeen = 2

	// The two loss signals (--fluidserve-kv-window-signal). "preempt": a
	// running resident reported back in the waiting queue. "ttftmiss": a
	// request placed on the instance whose first token was first seen after
	// its first-token budget, i.e. congestion that actually cost an SLO. On the
	// 70B mixed trace the deep-research engines preempt in 16-20 % of seconds
	// while first-token failures stay at 0.03-0.04 points of arrivals; on the
	// 8B fleet 98-100 % of first-token failures happen while preempting.
	kvWindowSignalPreempt  = "preempt"
	kvWindowSignalTtftMiss = "ttftmiss"
)

// kvWindowState is one instance's window.
type kvWindowState struct {
	w float64 // fraction of the physical pool the memory test admits up to
	// recoverLeft > 0 means a cut happened and this many completions remain
	// before further losses are acted on (NewReno recovery).
	recoverLeft int
	// limited: the window refused a candidate since the last increase.
	limited bool
}

// kvWindowController holds every instance's window.
type kvWindowController struct {
	mu     sync.Mutex
	beta   float64
	initW  float64
	states map[string]*kvWindowState
}

func newKvWindowController(beta, initW float64) *kvWindowController {
	if beta <= 0 || beta >= 1 {
		beta = fsKvWindowBetaDefault
	}
	if initW <= 0 || initW > 1 {
		initW = fsMemorySafety
	}
	return &kvWindowController{beta: beta, initW: initW, states: map[string]*kvWindowState{}}
}

func (c *kvWindowController) stateLocked(id string) *kvWindowState {
	s := c.states[id]
	if s == nil {
		s = &kvWindowState{w: c.initW}
		c.states[id] = s
	}
	return s
}

// kvWindowUpdate is what one instance reported since the previous update.
type kvWindowUpdate struct {
	preempted int     // residents newly seen back in the waiting queue
	completed int     // residents that left the registry as completed
	residents int     // residents now
	kvLogical float64 // logical KV now
	poolLog   float64 // physical pool in logical units (kvCapacity / ratio)
	proj      float64 // the projection the memory test compares
}

// update applies one instance's events and returns its window. It returns
// whether a cut happened, for the counters.
func (c *kvWindowController) update(id string, u kvWindowUpdate) (w float64, cut, grew bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.stateLocked(id)
	return s.apply(c.beta, u)
}

func (s *kvWindowState) apply(beta float64, u kvWindowUpdate) (w float64, cut, grew bool) {
	seg := 0.0 // one resident's KV as a fraction of the pool
	if u.residents > 0 && u.poolLog > 0 {
		seg = u.kvLogical / float64(u.residents) / u.poolLog
	}
	if s.recoverLeft > 0 && u.completed > 0 {
		s.recoverLeft -= u.completed
		if s.recoverLeft < 0 {
			s.recoverLeft = 0
		}
	}
	switch {
	case u.preempted > 0 && s.recoverLeft == 0:
		base := s.w
		if u.poolLog > 0 {
			if f := u.proj / u.poolLog; f > 0 && f < base {
				base = f
			}
		}
		s.w = beta * base
		s.recoverLeft = u.residents
		if s.recoverLeft < 1 {
			s.recoverLeft = 1
		}
		s.limited = false
		cut = true
	case s.recoverLeft == 0 && s.limited && u.completed > 0 && u.residents > 0:
		s.w += seg * float64(u.completed) / float64(u.residents)
		s.limited = false
		grew = true
	}
	if s.w > 1 {
		s.w = 1
	}
	if seg > 0 && s.w < seg {
		s.w = seg
	}
	if s.w <= 0 || math.IsNaN(s.w) {
		s.w = seg
	}
	return s.w, cut, grew
}

// noteLimited records that the window refused a candidate on this instance.
func (c *kvWindowController) noteLimited(id string) {
	c.mu.Lock()
	c.stateLocked(id).limited = true
	c.mu.Unlock()
}

// window returns the instance's current window without updating it.
func (c *kvWindowController) window(id string) float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stateLocked(id).w
}

// effectiveKvWindowSignal is the loss signal the window uses; empty means
// preemption.
func effectiveKvWindowSignal(cfg fluidserveConfig) string {
	if cfg.kvWindowSignal == "" {
		return kvWindowSignalPreempt
	}
	return cfg.kvWindowSignal
}

// applyKvWindow is called from buildFlux after reconcile. It feeds the events
// the registry collected since the previous status into the window and returns
// the fraction of the physical pool the memory test should admit up to.
func (p *fluidserveDispatchPolicy) applyKvWindow(f *instanceFlux, ratio float64) float64 {
	pre, late, done := p.registry.takeWindowEvents(f.id)
	loss := pre
	if effectiveKvWindowSignal(p.cfg) == kvWindowSignalTtftMiss {
		loss = late
	}
	poolLog := f.kvCapacity / ratio
	w, cut, grew := p.kvWindow.update(f.id, kvWindowUpdate{
		preempted: loss,
		completed: done,
		residents: len(f.live),
		kvLogical: f.kvLogical,
		poolLog:   poolLog,
		proj:      f.proj,
	})
	lbl := metrics.Labels{{Name: "instance", Value: f.id}}
	metrics.Gauge("scheduler_fluidserve_kv_window", lbl).Set(w)
	if pre > 0 {
		metrics.Counter("scheduler_fluidserve_preemptions_seen_total", lbl).Add(pre)
	}
	if late > 0 {
		metrics.Counter("scheduler_fluidserve_first_token_late_seen_total", lbl).Add(late)
	}
	if cut {
		metrics.Counter("scheduler_fluidserve_kv_window_cuts_total", lbl).Inc()
	}
	if grew {
		metrics.Counter("scheduler_fluidserve_kv_window_increases_total", lbl).Inc()
	}
	return w
}
