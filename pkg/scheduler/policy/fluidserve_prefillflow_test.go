package policy

import (
	"math"
	"testing"
)

// --- the estimator -------------------------------------------------------------

// A steady backlog drained at 30 tokens/ms with 5,000 tokens dispatched per
// 500 ms interval: the net drain rate converges to 30 and the recompute bound
// stays at zero.
func TestPrefillFlow_ServiceRateFromConservation(t *testing.T) {
	s := &prefillFlowState{}
	for k := 0; k < 200; k++ {
		// Q stays at 40,000: 15,000 dispatched in, 15,000 drained out per 500 ms.
		s.observe(40000, 40000, 15000, 500, 3000)
	}
	if math.Abs(s.nu-30) > 1e-6 {
		t.Fatalf("nu = %v, want 30", s.nu)
	}
	if s.r != 0 {
		t.Fatalf("r = %v, want 0 (nothing unexplained)", s.r)
	}
}

// Engine preemption prepends recompute: Q rises by more than was dispatched.
// The rise is attributed to recompute (r > 0) and the NET drain rate falls,
// which is what lengthens the predicted wait.
func TestPrefillFlow_RecomputeJumpLowersNetDrain(t *testing.T) {
	s := &prefillFlowState{}
	for k := 0; k < 50; k++ {
		s.observe(40000, 40000, 15000, 500, 3000) // 30 tokens/ms, no recompute
	}
	before := s.nu
	// C = 15,000 computed, D = 15,000 dispatched, R = 20,000 recompute.
	n, j := s.observe(40000, 60000, 15000, 500, 3000)
	if math.Abs(n-(-10)) > 1e-9 || math.Abs(j-10) > 1e-9 {
		t.Fatalf("samples n=%v j=%v, want -10 and 10", n, j)
	}
	if !(s.nu < before) || !(s.r > 0) {
		t.Fatalf("nu %v -> %v, r %v: a recompute jump must lower nu and raise r", before, s.nu, s.r)
	}
}

// An interval in which the queue emptied measures arrivals, not service: it may
// raise the estimate but never lower it (BBR's application-limited rule).
func TestPrefillFlow_AppLimitedSamplesOnlyRaise(t *testing.T) {
	s := &prefillFlowState{}
	for k := 0; k < 50; k++ {
		s.observe(40000, 40000, 15000, 500, 3000)
	}
	before := s.nu
	s.observe(1000, 0, 500, 500, 3000) // n = 3 tokens/ms, queue emptied
	if s.nu != before {
		t.Fatalf("an application-limited low sample moved nu %v -> %v", before, s.nu)
	}
	s.observe(40000, 0, 0, 500, 3000) // n = 80, queue emptied
	if !(s.nu > before) {
		t.Fatalf("an application-limited HIGH sample must raise nu (%v -> %v)", before, s.nu)
	}
}

// Recompute exceeding service drives nu to zero (unbounded wait), not negative,
// and the first positive backlogged sample restores it.
func TestPrefillFlow_NetDrainClampedAtZero(t *testing.T) {
	s := &prefillFlowState{}
	for k := 0; k < 20; k++ {
		s.observe(40000, 80000, 0, 500, 500)
	}
	if s.nu != 0 {
		t.Fatalf("nu = %v, want 0", s.nu)
	}
	s.observe(80000, 70000, 0, 500, 500)
	if !(s.nu > 0) {
		t.Fatalf("nu did not recover: %v", s.nu)
	}
}

// --- the decision paths --------------------------------------------------------

func flowFlux(id string, pending float64) *instanceFlux {
	return &instanceFlux{id: id, pendingPrefill: pending, effectivePrefill: pending, chunk: 8192}
}

// With the flag on and the rate measured, the estimate is (Q + p) / nu, split
// into own = p / nu and queued = Q / nu.
func TestPrefillFlow_WaitIsLittlesLaw(t *testing.T) {
	p := fsPolicy(t, "25:e2e:30000,50:decode", func(c *fluidserveConfig) { c.prefillFlow = true })
	p.flow.by = map[string]*prefillFlowState{"a": {seen: true, nu: 20, nuSet: true}}
	req := &fluidserveRequest{promptTokens: 1000, ttftSloMs: 5000}
	total, own, queued := p.prefillEstimateParts(req, flowFlux("a", 59000))
	if math.Abs(total-3000) > 1e-9 || math.Abs(own-50) > 1e-9 || math.Abs(queued-2950) > 1e-9 {
		t.Fatalf("got total=%v own=%v queued=%v, want 3000/50/2950", total, own, queued)
	}
	// nu = 0: the backlog grows with no admissions; no first token can be promised.
	p.flow.by["a"].nu = 0
	if total, _, _ := p.prefillEstimateParts(req, flowFlux("a", 59000)); !math.IsInf(total, 1) {
		t.Fatalf("nu=0 gave a finite wait %v", total)
	}
}

// Default (flag off) reproduces v0.6 exactly: a populated flow estimator must
// change neither the prefill estimate, nor the routing deadline, nor the hold.
func TestPrefillFlow_DefaultReproducesV06(t *testing.T) {
	for _, interleave := range []bool{false, true} {
		mut := func(c *fluidserveConfig) { c.prefillInterleaveAware = interleave }
		base := fsPolicy(t, "25:e2e:30000,50:decode", mut)
		withState := fsPolicy(t, "25:e2e:30000,50:decode", mut)
		withState.flow.by = map[string]*prefillFlowState{"a": {seen: true, nu: 1e-3, nuSet: true}}
		for _, pend := range []float64{0, 700, 9000, 60000, 300000} {
			for _, prompt := range []int{25, 900, 6000, 20000} {
				req := &fluidserveRequest{promptTokens: prompt, ttftSloMs: 5000, nowMs: 1200, recheckMs: 500, nominalMs: 50}
				a1, a2, a3 := base.prefillEstimateParts(req, flowFlux("a", pend))
				b1, b2, b3 := withState.prefillEstimateParts(req, flowFlux("a", pend))
				if a1 != b1 || a2 != b2 || a3 != b3 {
					t.Fatalf("interleave=%v pend=%v prompt=%v: estimate changed with flag off", interleave, pend, prompt)
				}
				c := candidate{prefillMs: a1, meanAfter: 40, flux: flowFlux("a", pend)}
				if base.missesTtftDeadline(req, c) != withState.missesTtftDeadline(req, c) ||
					base.canWait(c, req) != withState.canWait(c, req) {
					t.Fatalf("interleave=%v pend=%v prompt=%v: decision changed with flag off", interleave, pend, prompt)
				}
			}
		}
	}
}

// With the flag on, the routing deadline and the hold use the same quantity:
// fluid wait + measured base delay, with no 300 ms fallback below the sample
// floor and no z spread above it.
func TestPrefillFlow_RouteAndHoldAgree(t *testing.T) {
	p := fsPolicy(t, "25:e2e:30000,50:decode", func(c *fluidserveConfig) { c.prefillFlow = true })
	req := &fluidserveRequest{ttftSloMs: 5000, nowMs: 4600, arrivedMs: 0, recheckMs: 0, nominalMs: 50}
	c := candidate{prefillMs: 350, meanAfter: 40, flux: flowFlux("a", 0)}
	// No samples: base delay 0, so 4,600 + 350 < 5,000 passes both paths (v0.6
	// would add 300 ms on the hold path and refuse the hold).
	if p.missesTtftDeadline(req, c) || !p.canWait(c, req) {
		t.Fatal("without samples the base delay must be zero on both paths")
	}
	// 60 samples whose residual alternates 0 and 200 ms: mean ~100, sd ~100.
	for k := 0; k < 60; k++ {
		p.registry.mu.Lock()
		p.registry.notePlacementDelayLocked("a", float64(200*(k%2)))
		p.registry.mu.Unlock()
	}
	base := p.flowBaseDelayMs("a")
	if base <= 0 || base > 200 {
		t.Fatalf("base delay %v outside (0, 200]", base)
	}
	c.prefillMs = 5000 - 4600 - base - 1 // just inside with the mean, outside with mean + 1.65 sd
	if p.missesTtftDeadline(req, c) || !p.canWait(c, req) {
		t.Fatalf("route and hold disagree or used more than the mean (base %v)", base)
	}
	c.prefillMs = 5000 - 4600 - base + 1
	if !p.missesTtftDeadline(req, c) || p.canWait(c, req) {
		t.Fatal("just past the deadline must fail on both paths")
	}
}

// An empty backlog is priced as the prompt's own prefill whatever the drain
// estimate holds, so a drain rate stuck at zero cannot refuse every arrival
// for ever (EXP-173 C r1 locked out from minute 20).
func TestPrefillFlow_EmptyBacklogNeverLocksOut(t *testing.T) {
	p := fsPolicy(t, "25:e2e:30000,50:decode", func(c *fluidserveConfig) { c.prefillFlow = true })
	p.flow.by = map[string]*prefillFlowState{"a": {seen: true, nu: 0, nuSet: true}}
	req := &fluidserveRequest{promptTokens: 1000, ttftSloMs: 5000}
	total, own, queued := p.prefillEstimateParts(req, flowFlux("a", 0))
	if math.IsInf(total, 0) || queued != 0 || total != own {
		t.Fatalf("empty backlog with nu=0 gave total=%v own=%v queued=%v, want a finite own-only wait", total, own, queued)
	}
	// With a backlog the zero drain rate still means no first token can be promised.
	if total, _, _ := p.prefillEstimateParts(req, flowFlux("a", 59000)); !math.IsInf(total, 1) {
		t.Fatalf("nu=0 with a backlog gave a finite wait %v", total)
	}
}
