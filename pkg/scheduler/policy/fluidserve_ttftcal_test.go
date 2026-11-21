package policy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// --fluidserve-ttft-epsilon (EXP-172 candidate 4).

// The window keeps the last N samples and the quantile is nearest-rank.
func TestTtftResidualTracker_SlidingNearestRankQuantile(t *testing.T) {
	tr := newTtftResidualTracker(512)
	for i := 1; i <= 1000; i++ {
		tr.note(50, float64(i))
	}
	q, n, ok := tr.quantile(50, 0.05)
	require.True(t, ok)
	assert.Equal(t, 512, n)
	// Window holds 489..1000; rank ceil(0.95*512) = 487 -> 489 + 486.
	assert.Equal(t, 975.0, q)
	// The cache is invalidated by a new sample: 489 leaves, 1001 enters.
	tr.note(50, 1001)
	q, _, _ = tr.quantile(50, 0.05)
	assert.Equal(t, 976.0, q)
	// A different epsilon is recomputed, not served from the cache.
	q, _, _ = tr.quantile(50, 0.5)
	assert.Equal(t, 745.0, q) // rank 256 of 490..1001
}

// The quantile is signed: a pessimistic forecast gives a negative margin.
func TestTtftResidualTracker_NegativeWhenPessimistic(t *testing.T) {
	tr := newTtftResidualTracker(512)
	for i := 0; i < 300; i++ {
		tr.note(100, -3000+float64(i)) // -3000 .. -2701
	}
	q, _, ok := tr.quantile(100, 0.05)
	require.True(t, ok)
	assert.Equal(t, -2716.0, q) // rank 285 of 300
}

// A tier short of fsTtftCalMinSamples reads the fleet window; with too few in
// the fleet too, the caller is told to keep the v0.6 margins.
func TestTtftResidualTracker_TierFallsBackToFleetThenToV06(t *testing.T) {
	tr := newTtftResidualTracker(512)
	for i := 0; i < fsTtftCalMinSamples-1; i++ {
		tr.note(50, 100)
	}
	_, _, ok := tr.quantile(50, 0.05)
	assert.False(t, ok, "199 samples in the fleet: cold start")
	tr.note(25, 900)
	q, n, ok := tr.quantile(25, 0.05)
	require.True(t, ok)
	assert.Equal(t, fsTtftCalMinSamples, n, "tier 25 has one sample, so the fleet's 200 are used")
	assert.Equal(t, 100.0, q)
	q, n, ok = tr.quantile(50, 0.05)
	require.True(t, ok)
	assert.Equal(t, fsTtftCalMinSamples, n)
	assert.Equal(t, 100.0, q)
}

// The registry pairs the decision's prediction (waited + prefillEstMs) with the
// first token it later sees, both measured from arrival, and keeps the sign.
func TestRegistryRecordsSignedFirstTokenError(t *testing.T) {
	r := testRegistry(t)
	r.ttftCal = newTtftResidualTracker(512)
	r.noteArrival("a", 0, 400)
	// Placed at 1,000 ms (waited 600) with 2,000 ms of predicted prefill:
	// predicted first token 2,600 ms after arrival.
	r.onDispatch("e0", "a", 50, 100, 8192, 10, 1000, 2000, 100, 0)
	r.reconcile("e0", 1, 11, 1500) // still inside its one prefill step
	r.reconcile("e0", 1, 12, 1800) // j = 12 - 10 - 1 = 1: first token seen
	r.ttftCal.mu.Lock()
	w := r.ttftCal.byTier[50]
	r.ttftCal.mu.Unlock()
	require.NotNil(t, w)
	require.Equal(t, 1, w.n)
	// Observed 1,800 - 400 = 1,400; predicted 2,600.
	assert.Equal(t, -1200.0, w.buf[0])
}

// With epsilon = 0 both first-token tests are bit-for-bit v0.6, even when a
// tracker full of samples is present.
func TestTtftEpsilonZeroReproducesV06(t *testing.T) {
	full := newTtftResidualTracker(512)
	for i := 0; i < 600; i++ {
		full.note(50, -5000)
		full.note(100, 4000)
	}
	for _, deadlineDelay := range []bool{false, true} {
		base := &fluidserveDispatchPolicy{registry: testRegistry(t)}
		base.cfg.ttftSafetyMs = 300
		base.cfg.zSafety = 1.64
		base.cfg.deadlineUsesDelay = deadlineDelay
		withTracker := &fluidserveDispatchPolicy{registry: testRegistry(t)}
		withTracker.cfg = base.cfg
		withTracker.registry.ttftCal = full
		for _, tier := range []int{50, 100} {
			for _, waited := range []float64{0, 500, 3300, 4800, 9000} {
				for _, prefill := range []float64{0, 100, 1500, 6000, 11000} {
					for _, ttft := range []float64{5000, 10000} {
						for _, recheck := range []float64{0, 500} {
							r := ttftReq(waited, ttft)
							r.tier = tier
							r.recheckMs = recheck
							c := cand(prefill, 40)
							c.flux = &instanceFlux{id: "e0"}
							assert.Equal(t, base.missesTtftDeadline(r, c),
								withTracker.missesTtftDeadline(r, c))
							assert.Equal(t, base.canWait(c, r), withTracker.canWait(c, r))
						}
					}
				}
			}
		}
	}
}

// With epsilon > 0 and a pessimistic forecast the margin is negative: a request
// whose predicted first token is over budget is admitted, the fixed margin and
// the z bound are gone from both tests, and holding and placing agree.
func TestTtftEpsilonUsesQuantileOnBothPaths(t *testing.T) {
	p := &fluidserveDispatchPolicy{registry: testRegistry(t)}
	p.cfg.ttftSafetyMs = 300
	p.cfg.deadlineUsesDelay = true
	p.cfg.ttftEpsilon = 0.05
	p.registry.ttftCal = newTtftResidualTracker(512)
	for i := 0; i < 400; i++ {
		p.registry.ttftCal.note(50, -1000)
	}
	c := cand(5200, 40) // waited 0 + 5,200 > 5,000 budget
	c.flux = &instanceFlux{id: "e0"}
	r := ttftReq(0, 5000)
	r.tier = 50
	assert.False(t, p.missesTtftDeadline(r, c), "5,200 - 1,000 fits 5,000")
	assert.True(t, p.canWait(c, r), "the hold test uses the same 4,200 ms")
	// Same grid, recheck 0: the two tests split at the same point.
	for _, waited := range []float64{0, 500, 799, 801, 2000} {
		r := ttftReq(waited, 5000)
		r.tier = 50
		assert.Equal(t, !p.missesTtftDeadline(r, c) && waited != 800, p.canWait(c, r),
			"waited=%v", waited)
	}
	// Cold start (no samples): v0.6 behaviour, including the 300 ms margin.
	cold := &fluidserveDispatchPolicy{registry: testRegistry(t)}
	cold.cfg = p.cfg
	cold.registry.ttftCal = newTtftResidualTracker(512)
	assert.True(t, cold.missesTtftDeadline(r, c))
}
