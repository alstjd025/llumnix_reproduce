package policy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const kvRiskBudgets = "25:decode:75,50:decode,100:decode"

// The default (kvEpsilon = 0) must leave v0.6 untouched: capMem is still
// 0.95 of the pool over the sharing ratio and none of the new state is built.
func TestKvEpsilonZeroKeepsV06MemoryTest(t *testing.T) {
	for _, eps := range []float64{0, 0.05} {
		p := fsPolicy(t, kvRiskBudgets, func(c *fluidserveConfig) { c.kvEpsilon = eps })
		fill(p, "a", 100, 4000, 40, 4000, 0)
		views := map[string]*instanceViewScheduling{
			"a": fsView(fsViewOpts{id: "a", decodeReqs: 40, decodeTokens: 300000,
				pendingPre: 50000, usedGpu: 300000, stepID: 5000}),
		}
		p.calculateMetrics("neutral", fsRequest("probe", 50, 5000, 600), views)
		f := views["a"].schedulingCtx.fluidserveFlux
		require.NotNil(t, f)
		if eps == 0 {
			assert.InDelta(t, 600000*0.95, f.capMem, 1e-6)
			assert.Zero(t, f.pool)
			assert.Zero(t, f.commitPeak)
			_, matured := p.kvRiskMarginOf("a")
			assert.Zero(t, matured)
		} else {
			assert.InDelta(t, 600000, f.pool, 1e-6)
			// No error measured yet: margin 0, so capMem is the whole pool.
			assert.InDelta(t, 600000, f.capMem, 1e-6)
			// The committed level includes the queued prefill.
			assert.GreaterOrEqual(t, f.commitPeak, 350000.0)
		}
	}
}

// The committed trajectory starts at resident KV + queued prefill and its
// peak is never below that level nor below its own end point.
func TestCommittedTrajectoryPeakIncludesQueueAndIsAMaximum(t *testing.T) {
	p := fsPolicy(t, kvRiskBudgets, func(c *fluidserveConfig) { c.kvEpsilon = 0.05 })
	f := &instanceFlux{id: "x", kvLogical: 200000, pendingPrefill: 30000, nDecode: 50,
		live: []liveRequest{
			{tier: 50, j: 300, kvTokens: 1000},
			{tier: 50, j: 10, kvTokens: 700},
			{tier: 100, j: 2000, kvTokens: 9000},
		}}
	peak, tau := p.committedTrajectory(f)
	assert.InDelta(t, 230000, f.commitTraj[0], 1e-6)
	assert.GreaterOrEqual(t, peak, f.commitTraj[0])
	assert.GreaterOrEqual(t, peak, f.commitTraj[len(kvRiskGrid)-1])
	found := false
	for k, v := range f.commitTraj {
		if v == peak {
			found = true
			assert.Equal(t, kvRiskGrid[k], tau)
		}
	}
	assert.True(t, found)
}

// The case v0.6 misses: resident KV well inside 0.95 of the pool, but a
// queued prefill that the engine must still allocate takes committed demand
// past the pool. v0.6's memory test passes; the committed-work test refuses.
func TestQueuedPrefillPastThePoolRefusesOnlyWithTheCommittedTest(t *testing.T) {
	for _, eps := range []float64{0, 0.05} {
		p := fsPolicy(t, kvRiskBudgets, func(c *fluidserveConfig) { c.kvEpsilon = eps })
		fill(p, "q", 100, 4000, 40, 4000, 0)
		views := map[string]*instanceViewScheduling{
			"q": fsView(fsViewOpts{id: "q", decodeReqs: 40, decodeTokens: 450000,
				pendingPre: 200000, usedGpu: 450000, stepID: 5000}),
		}
		p.calculateMetrics("neutral", fsRequest("probe", 100, 10000, 600), views)
		f := views["q"].schedulingCtx.fluidserveFlux
		req := views["q"].schedulingCtx.fluidserveRequest
		if eps == 0 {
			assert.Less(t, f.proj+p.costOf(req), f.capMem, "v0.6 memory test passes")
		} else {
			assert.Greater(t, kvRiskNeed(f, req), f.capMem, "committed test refuses")
			c := p.evaluate(f, views["q"], req)
			assert.False(t, c.feasible)
		}
	}
}

// The margin converges to the (1 - eps) quantile of the measured errors.
func TestKvRiskMarginIsTheUpperQuantileOfMeasuredError(t *testing.T) {
	p := fsPolicy(t, kvRiskBudgets, func(c *fluidserveConfig) { c.kvEpsilon = 0.25 })
	const pool = 1e6
	const peak = 500000.0
	// errors cycle through 0.00, 0.01, ..., 0.07 of the pool (8 values, 64
	// of each in the 512-sample window); the 75 % upper quantile is the
	// 384th smallest = 0.05.
	ms := int64(0)
	step := int64(1)
	for i := 0; i < 1025; i++ {
		e := float64(i%8) / 100
		// This status: the forecast recorded at the previous call comes due
		// (commitPeakTau = 0 -> due at the next fresh status), and a new one
		// is recorded with the same peak.
		f := &instanceFlux{id: "m", kvLogical: peak + e*pool, stepID: step,
			pool: pool, commitPeak: peak, commitPeakTau: 0, horizonPaceMs: 40}
		p.kvRiskObserve(f, ms)
		ms += 300
		step++
	}
	m, matured := p.kvRiskMarginOf("m")
	assert.Greater(t, matured, int64(500))
	assert.InDelta(t, 0.05, m, 1e-9)
}

// Requests dispatched after a forecast was made are later admissions, tested
// on their own, so their footprint is not part of that forecast's error.
func TestKvRiskErrorExcludesLaterDispatches(t *testing.T) {
	p := fsPolicy(t, kvRiskBudgets, func(c *fluidserveConfig) { c.kvEpsilon = 0.05 })
	f0 := &instanceFlux{id: "d", kvLogical: 400000, stepID: 1, pool: 1e6,
		commitPeak: 400000, horizonPaceMs: 40}
	p.kvRiskObserve(f0, 1000)
	// Next status: the level rose by exactly the footprint of a request
	// dispatched at 1100 ms.
	f1 := &instanceFlux{id: "d", kvLogical: 450000, stepID: 2, pool: 1e6,
		commitPeak: 450000, horizonPaceMs: 40,
		live: []liveRequest{{kvTokens: 50000, dispatchedMs: 1100}, {kvTokens: 400000, dispatchedMs: 10}}}
	p.kvRiskObserve(f1, 1500)
	m, matured := p.kvRiskMarginOf("d")
	assert.Equal(t, int64(1), matured)
	assert.InDelta(t, 0, m, 1e-9)
	// Same rise without a later dispatch is forecast error (5 % of pool).
	q := fsPolicy(t, kvRiskBudgets, func(c *fluidserveConfig) { c.kvEpsilon = 0.05 })
	q.kvRiskObserve(&instanceFlux{id: "d", kvLogical: 400000, stepID: 1, pool: 1e6,
		commitPeak: 400000, horizonPaceMs: 40}, 1000)
	q.kvRiskObserve(&instanceFlux{id: "d", kvLogical: 450000, stepID: 2, pool: 1e6,
		commitPeak: 450000, horizonPaceMs: 40,
		live: []liveRequest{{kvTokens: 450000, dispatchedMs: 10}}}, 1500)
	m, _ = q.kvRiskMarginOf("d")
	assert.InDelta(t, 0.05, m, 1e-9)
}

// A forecast is not scored against the status it was made from.
func TestKvRiskWaitsForAFreshStatus(t *testing.T) {
	p := fsPolicy(t, kvRiskBudgets, func(c *fluidserveConfig) { c.kvEpsilon = 0.05 })
	f := &instanceFlux{id: "s", kvLogical: 400000, stepID: 7, pool: 1e6,
		commitPeak: 400000, horizonPaceMs: 40}
	p.kvRiskObserve(f, 1000)
	p.kvRiskObserve(f, 1400) // dispatch-triggered rebuild, same status
	_, matured := p.kvRiskMarginOf("s")
	assert.Zero(t, matured)
}

func TestQuantileUpper(t *testing.T) {
	assert.Zero(t, quantileUpper(nil, 0.95))
	assert.InDelta(t, 0.03, quantileUpper([]float64{0.03}, 0.95), 1e-12)
	assert.Zero(t, quantileUpper([]float64{-0.2, -0.1}, 0.95)) // clamped at 0
	xs := make([]float64, 100)
	for i := range xs {
		xs[i] = float64(i) / 1000
	}
	assert.InDelta(t, 0.094, quantileUpper(xs, 0.95), 1e-12)
}

// A preempted request leaves the engine's KV and is not counted in its queued
// prefill, but it is still committed: the registry sum keeps it in the level.
func TestCommittedLevelKeepsPreemptedRequests(t *testing.T) {
	f := &instanceFlux{kvLogical: 300000, pendingPrefill: 0,
		live: []liveRequest{{kvTokens: 300000}, {kvTokens: 80000, waiting: true}}}
	assert.InDelta(t, 380000, committedLevel(f), 1e-9)
	g := &instanceFlux{kvLogical: 300000, pendingPrefill: 50000,
		live: []liveRequest{{kvTokens: 300000}}}
	assert.InDelta(t, 350000, committedLevel(g), 1e-9)
}
