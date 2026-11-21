package policy

import (
	"math"
	"sort"
	"strconv"
	"sync"

	"llumnix/pkg/metrics"
)

// Calibrated first-token test (--fluidserve-ttft-epsilon, EXP-172 candidate 4).
//
// The first-token deadline test asks whether waited + predicted prefill fits the
// class's first-token budget. The prediction is pessimistic where the test binds:
// on the 8B fleet, observed minus predicted first-token time had p10/p50/p90 of
// -3.65/-1.19/+0.07 s (run 261120_1324_exp172hr1_fsxc1_shift62), so the test
// refused requests that would have met the budget. Rather than model that error,
// the test measures it, in the manner of measurement-based admission control
// (Jamin et al., SIGCOMM 1997) and split conformal prediction: keep the signed
// error of the scheduler's own forecasts for the last N placements whose first
// token was seen, and admit on
//
//	waited + predicted prefill + q_{1-eps}(observed - predicted) <= budget,
//
// which, if the error is exchangeable over the window, misses the budget with
// probability at most eps. The quantile replaces the fixed 300 ms margin and the
// z-based placement-delay bound; it is not added to them.
//
// Kept per tier (class) because the classes differ in prompt size and in where
// they sit in the engine queue, with a fleet-wide window used while a tier has
// fewer than fsTtftCalMinSamples. N is an estimator window, not a gain.

const (
	// fsTtftCalWindow is how many matured errors each window keeps.
	fsTtftCalWindow = 512
	// fsTtftCalMinSamples is how many a tier needs before its own window is
	// used instead of the fleet's; with fewer than this in the fleet window
	// too, the v0.6 margins apply unchanged (cold start).
	fsTtftCalMinSamples = 200
)

// residualRing is a fixed-size sliding window of the most recent samples, with
// the quantile cached until the next sample arrives.
type residualRing struct {
	buf  []float64
	next int
	n    int

	cachedEps float64
	cachedQ   float64
	dirty     bool
}

func newResidualRing(size int) *residualRing {
	return &residualRing{buf: make([]float64, size), dirty: true}
}

func (w *residualRing) add(v float64) {
	w.buf[w.next] = v
	w.next = (w.next + 1) % len(w.buf)
	if w.n < len(w.buf) {
		w.n++
	}
	w.dirty = true
}

// quantile is the nearest-rank (1 - eps) quantile: the smallest sample with at
// least a (1 - eps) share of the window at or below it. Conservative by up to
// one rank, which is the direction split conformal prediction takes.
func (w *residualRing) quantile(eps float64) float64 {
	if w.n == 0 {
		return 0
	}
	if !w.dirty && w.cachedEps == eps {
		return w.cachedQ
	}
	s := make([]float64, w.n)
	copy(s, w.buf[:w.n])
	sort.Float64s(s)
	k := int(math.Ceil((1-eps)*float64(w.n))) - 1
	if k < 0 {
		k = 0
	}
	if k >= w.n {
		k = w.n - 1
	}
	w.cachedQ, w.cachedEps, w.dirty = s[k], eps, false
	return w.cachedQ
}

// ttftResidualTracker holds one window per tier and one for the fleet.
type ttftResidualTracker struct {
	mu     sync.Mutex
	size   int
	byTier map[int]*residualRing
	fleet  *residualRing
}

func newTtftResidualTracker(size int) *ttftResidualTracker {
	return &ttftResidualTracker{
		size:   size,
		byTier: map[int]*residualRing{},
		fleet:  newResidualRing(size),
	}
}

// note folds one matured error, observed minus predicted first-token time in
// milliseconds, into the tier's window and the fleet's.
func (t *ttftResidualTracker) note(tier int, residualMs float64) {
	if math.IsNaN(residualMs) || math.IsInf(residualMs, 0) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	w := t.byTier[tier]
	if w == nil {
		w = newResidualRing(t.size)
		t.byTier[tier] = w
	}
	w.add(residualMs)
	t.fleet.add(residualMs)
}

// quantile returns the (1 - eps) quantile the deadline test should add for this
// tier, how many samples it rests on, and whether there are enough to use it:
// the tier's own window once it has fsTtftCalMinSamples, else the fleet's once
// that does, else ok = false.
func (t *ttftResidualTracker) quantile(tier int, eps float64) (q float64, n int, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if w := t.byTier[tier]; w != nil && w.n >= fsTtftCalMinSamples {
		return w.quantile(eps), w.n, true
	}
	if t.fleet.n >= fsTtftCalMinSamples {
		return t.fleet.quantile(eps), t.fleet.n, true
	}
	return 0, t.fleet.n, false
}

// tierCounts reports each tier's sample count, for telemetry.
func (t *ttftResidualTracker) tierCounts() map[int]int {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[int]int, len(t.byTier))
	for k, w := range t.byTier {
		out[k] = w.n
	}
	return out
}

// ttftCalibration is the margin the first-token tests add for a request of this
// tier when --fluidserve-ttft-epsilon is on and the windows hold enough samples.
// ok = false means "use the v0.6 margins": the flag is off, or it is cold start.
func (p *fluidserveDispatchPolicy) ttftCalibration(tier int) (float64, bool) {
	if p.cfg.ttftEpsilon <= 0 || p.registry == nil || p.registry.ttftCal == nil {
		return 0, false
	}
	q, _, ok := p.registry.ttftCal.quantile(tier, p.cfg.ttftEpsilon)
	return q, ok
}

// publishTtftCalibration exports, per tier, the quantile the test is using and
// the sample count of that tier's own window. tier="fleet" is the fallback
// window. Nothing is published with the flag off.
func (p *fluidserveDispatchPolicy) publishTtftCalibration() {
	if p.cfg.ttftEpsilon <= 0 || p.registry == nil || p.registry.ttftCal == nil {
		return
	}
	tc := p.registry.ttftCal
	for tier, n := range tc.tierCounts() {
		lbl := metrics.Labels{{Name: "tier", Value: strconv.Itoa(tier)}}
		// The value the test adds for this tier, which is the fleet's while
		// the tier's own window is short of fsTtftCalMinSamples.
		q, _, _ := tc.quantile(tier, p.cfg.ttftEpsilon)
		metrics.Gauge("scheduler_fluidserve_ttft_resid_q", lbl).Set(q)
		metrics.Gauge("scheduler_fluidserve_ttft_resid_samples", lbl).Set(float64(n))
	}
	tc.mu.Lock()
	fq, fn := tc.fleet.quantile(p.cfg.ttftEpsilon), tc.fleet.n
	tc.mu.Unlock()
	lbl := metrics.Labels{{Name: "tier", Value: "fleet"}}
	metrics.Gauge("scheduler_fluidserve_ttft_resid_q", lbl).Set(fq)
	metrics.Gauge("scheduler_fluidserve_ttft_resid_samples", lbl).Set(float64(fn))
}
