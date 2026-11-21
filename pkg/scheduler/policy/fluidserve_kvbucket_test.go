package policy

import (
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// The bucket itself
// ---------------------------------------------------------------------------

func TestKvBucketStartsFullAndRefillsAtTheRateUpToOneInterval(t *testing.T) {
	var b kvBucket
	// r = 10 tokens/ms, status interval 500 ms: depth 5,000.
	b.setRate(0, 10, 500)
	assert.InDelta(t, 5000, b.levelAt(0), 1e-9, "first plan starts the bucket full")
	b.draw(0, 8000) // a prompt larger than the bucket is admitted and leaves debt
	assert.InDelta(t, -3000, b.levelAt(0), 1e-9)
	assert.InDelta(t, 300, kvBucketRefillMs(b.levelAt(0), b.rate), 1e-9)
	assert.InDelta(t, -1000, b.levelAt(200), 1e-9)
	assert.InDelta(t, 2000, b.levelAt(500), 1e-9)
	// It never holds more than one interval's worth however long it idles.
	assert.InDelta(t, 5000, b.levelAt(100000), 1e-9)
	// levelAt does not change state; advance does.
	assert.InDelta(t, -3000, b.level, 1e-9)
	b.advance(100000)
	assert.InDelta(t, 5000, b.level, 1e-9)
}

func TestKvBucketDropsCreditButKeepsDebtWhenTheRateIsNotPositive(t *testing.T) {
	var b kvBucket
	b.setRate(0, 10, 500)
	// Over target: the depth is zero, stored credit is gone, nothing refills.
	b.setRate(100, -5, 500)
	assert.InDelta(t, 0, b.levelAt(100), 1e-9)
	assert.InDelta(t, 0, b.levelAt(10000), 1e-9)
	assert.True(t, math.IsInf(kvBucketRefillMs(b.levelAt(10000), b.rate), 1))
	// Debt from an admission made before the rate turned is neither forgiven
	// nor deepened by the negative rate.
	var d kvBucket
	d.setRate(0, 10, 500)
	d.draw(0, 9000) // level -4,000
	d.setRate(10, -5, 500)
	assert.InDelta(t, -3900, d.levelAt(5000), 1e-9, "100 ms at the old rate, then flat")
	// When the rate turns positive again, it is paid back at the new rate.
	d.setRate(5000, 2, 500)
	assert.InDelta(t, -3900+2*1000, d.levelAt(6000), 1e-9)
}

func TestKvBucketReplanBringsTheLevelForwardAtTheOldRate(t *testing.T) {
	var b kvBucket
	b.setRate(0, 10, 1000)
	b.draw(0, 10000)         // level 0
	b.setRate(300, 1, 10000) // depth 10,000
	// 300 ms at 10/ms, then 200 ms at 1/ms.
	assert.InDelta(t, 3000+200, b.levelAt(500), 1e-9)
	// A smaller depth trims what is held.
	b.setRate(500, 1, 100)
	assert.InDelta(t, 100, b.levelAt(500), 1e-9)
}

func TestKvBucketRateIsTheHeadroomSpreadOverTheHorizon(t *testing.T) {
	// K* 1,000,000, projection 940,000, horizon 100 x 40 ms: 60,000 tokens over
	// 4 s is 15 tokens per ms.
	assert.InDelta(t, 15, kvBucketRate(1e6, 940000, 4000), 1e-9)
	assert.InDelta(t, -2.5, kvBucketRate(1e6, 1.01e6, 4000), 1e-9)
	assert.Equal(t, 0.0, kvBucketRate(math.Inf(1), 0, 4000))
	assert.Equal(t, 0.0, kvBucketRate(1e6, 0, 0))
}

func TestKvBucketStatusIntervalIsMeasured(t *testing.T) {
	var b kvBucket
	b.noteStatus(1000)
	assert.Equal(t, 0.0, b.intervalMs)
	b.noteStatus(1000) // same status again: nothing
	b.noteStatus(1500)
	assert.InDelta(t, 500, b.intervalMs, 1e-9)
	b.noteStatus(2500) // one 1,000 ms gap moves the average by the gain
	assert.InDelta(t, 500+fsForecastDevGain*500, b.intervalMs, 1e-9)
	b.noteStatus(100000) // a restart-sized gap is not a cadence
	assert.InDelta(t, 500+fsForecastDevGain*500, b.intervalMs, 1e-9)
}

func TestKvBucketForecastErrorCountsTheAdmissionsMadeInBetween(t *testing.T) {
	var b kvBucket
	// At t=0 the projection one horizon (5 s) ahead is 100,000.
	b.score(0, 90000, 100000, 5000)
	require.Len(t, b.pending, 1)
	// 20,000 prompt tokens are admitted in between.
	b.setRate(0, 100, 500)
	b.draw(1000, 20000)
	// Not yet due, and no second forecast while one is outstanding.
	b.score(4000, 110000, 1, 5000)
	require.Len(t, b.pending, 1)
	assert.Equal(t, int64(0), b.matured)
	// Due: the instance holds 125,000; forecast plus admissions was 120,000.
	b.score(6000, 125000, 0, 0)
	assert.Equal(t, int64(1), b.matured)
	assert.InDelta(t, 5000, b.dev, 1e-9)
	assert.InDelta(t, 5000, b.bias, 1e-9)
	// The next error moves it by the RFC 6298 gain.
	b.score(6300, 0, 130000, 5000)
	b.score(12000, 120000, 0, 0) // pred 130,000 + 0 drawn: error -10,000
	assert.InDelta(t, 5000+fsForecastDevGain*(10000-5000), b.dev, 1e-9)
	assert.InDelta(t, 5000+fsForecastDevGain*(-10000-5000), b.bias, 1e-9)
}

// The design claim, on a fluid plant: with an exact release forecast the
// bucket holds K at K*, while a level test on the same end-point projection
// (what v0.6 does, with K* in place of capMem) holds K at K* + (release -
// growth) x T_h. Requests of 500 tokens arrive faster than anything admits.
func TestKvBucketHoldsTheTargetWhereTheEndPointTestHoldsTheTargetPlusTheCredit(t *testing.T) {
	const (
		target  = 1.0e6
		horizon = 4000.0 // ms
		release = 60.0   // tokens per ms leaving, forecast exactly
		growth  = 10.0   // tokens per ms added by residents
		prompt  = 500.0
		dt      = 1.0
		simMs   = 120000
	)
	run := func(bucket bool) float64 {
		k := 0.0
		var b kvBucket
		sum, n := 0.0, 0
		for ms := 0; ms < simMs; ms++ {
			now := int64(ms)
			proj := k + (growth-release)*horizon
			if bucket {
				b.setRate(now, kvBucketRate(target, proj, horizon), 500)
				for b.levelAt(now) > 0 {
					b.draw(now, prompt)
					k += prompt
					proj += prompt
					b.setRate(now, kvBucketRate(target, proj, horizon), 500)
				}
			} else {
				for proj+prompt <= target {
					k += prompt
					proj += prompt
				}
			}
			k += (growth - release) * dt
			if k < 0 {
				k = 0
			}
			if ms > simMs/2 {
				sum += k
				n++
			}
		}
		return sum / float64(n)
	}
	bucketK := run(true)
	levelK := run(false)
	credit := (release - growth) * horizon // 200,000
	assert.InDelta(t, target, bucketK, 0.01*target, "bucket holds K at K*")
	assert.InDelta(t, target+credit, levelK, 0.01*target, "end-point test holds K at K* + credit")
}

// A burst after a lull: the end-point test admits the whole headroom in one
// instant; the bucket admits one interval's worth and the rest at r.
func TestKvBucketSpreadsABurstThatTheEndPointTestAdmitsAtOnce(t *testing.T) {
	var b kvBucket
	// Instance at 400,000 of a 1,000,000 target, no flows: headroom 600,000,
	// horizon 4 s, status interval 500 ms.
	proj := 400000.0
	b.setRate(0, kvBucketRate(1e6, proj, 4000), 500)
	admitted := 0.0
	for b.levelAt(0) > 0 {
		b.draw(0, 1000)
		admitted += 1000
		proj += 1000
		b.setRate(0, kvBucketRate(1e6, proj, 4000), 500)
	}
	// The instant's admission is bounded by about one interval of r (75,000 at
	// the initial r) and is far below the 600,000 the end-point test grants.
	assert.Less(t, admitted, 80000.0)
	assert.Greater(t, admitted, 50000.0)
}

// ---------------------------------------------------------------------------
// In the policy
// ---------------------------------------------------------------------------

// fsBucketScenario builds one instance with the given load and returns the
// policy and the decision for a probe request.
func fsBucketDecide(t *testing.T, mode string, decodeReqs, decodeTokens, usedGpu int32,
	probePrompt int) (*fluidserveDispatchPolicy, map[string]*instanceViewScheduling) {
	t.Helper()
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
		c.memoryUsesPaceCap = true
		c.kvBucket = mode
	})
	views := map[string]*instanceViewScheduling{
		"a": fsView(fsViewOpts{id: "a", decodeReqs: decodeReqs, decodeTokens: decodeTokens,
			usedGpu: usedGpu, stepID: 10}),
	}
	return p, views
}

func TestKvBucketOffIsV06(t *testing.T) {
	// The default (empty) and "off" take no bucket state, publish no bucket
	// field on the flux or candidate, and decide what shadow decides -- shadow
	// runs the whole valve and only counts -- on states where the valve, if on,
	// would refuse.
	type state struct {
		n, kv, used int32
		prompt      int
	}
	var states []state
	for _, n := range []int32{0, 5, 40} {
		for _, kv := range []int32{0, 100000, 400000, 560000, 640000} {
			for _, prompt := range []int{300, 5000, 30000} {
				states = append(states, state{n, kv, kv * 9 / 10, prompt})
			}
		}
	}
	for _, mode := range []string{"", kvBucketOff} {
		for i, s := range states {
			ref, refViews := fsBucketDecide(t, kvBucketShadow, s.n, s.kv, s.used, s.prompt)
			got, gotViews := fsBucketDecide(t, mode, s.n, s.kv, s.used, s.prompt)
			if s.n > 0 {
				fill(ref, "a", 50, 600, int(s.n), 10, 0)
				fill(got, "a", 50, 600, int(s.n), 10, 0)
			}
			// Put the shadow bucket in debt so it WOULD refuse.
			ref.calculateMetrics("neutral", fsRequest("warm", 50, 5000, s.prompt), refViews)
			ref.kvBuckets.mu.Lock()
			ref.kvBucketOf("a").level = -1e9
			ref.kvBuckets.mu.Unlock()

			req := fsRequest(fmt.Sprintf("probe-%d", i), 50, 5000, s.prompt)
			r1 := decide(ref, req, refViews)
			r2 := decide(got, fsRequest(fmt.Sprintf("probe-%d", i), 50, 5000, s.prompt), gotViews)
			assert.Equal(t, r1 == nil, r2 == nil, "mode %q state %+v", mode, s)
			assert.Empty(t, got.kvBuckets.inst, "off keeps no bucket state")
			f := gotViews["a"].schedulingCtx.fluidserveFlux
			require.NotNil(t, f)
			assert.Zero(t, f.kvbRate)
			assert.Zero(t, f.kvbTarget)
			c := got.evaluate(f, gotViews["a"], gotViews["a"].schedulingCtx.fluidserveRequest)
			assert.False(t, c.kvbRefuses)
			// And the memory condition is v0.6's: proj + cost against min(capKv, capMem).
			v06Over := f.proj+got.costOf(gotViews["a"].schedulingCtx.fluidserveRequest) >
				math.Min(f.capKv, f.capMem)
			if v06Over {
				assert.False(t, c.feasible, "v0.6 memory refusal kept, state %+v", s)
			}
		}
	}
}

func TestKvBucketOnRefusesWhileTheBucketIsNotPositive(t *testing.T) {
	p, views := fsBucketDecide(t, kvBucketOn, 5, 100000, 90000, 600)
	fill(p, "a", 50, 600, 5, 10, 0)
	// Lightly loaded: the bucket starts full and the request routes.
	got := decide(p, fsRequest("first", 50, 5000, 600), views)
	require.NotNil(t, got)
	f := views["a"].schedulingCtx.fluidserveFlux
	require.NotNil(t, f)
	assert.Greater(t, f.kvbRate, 0.0)
	assert.Greater(t, f.kvbTarget, f.kvbStock)

	// Debt on the bucket: the same state is now refused on the bucket alone.
	p.kvBuckets.mu.Lock()
	b := p.kvBucketOf("a")
	b.level = -1e9
	b.lastMs = nowMillis() + 60000 // no refill during the test
	p.kvBuckets.mu.Unlock()
	p.calculateMetrics("neutral", fsRequest("second", 50, 5000, 600), views)
	f = views["a"].schedulingCtx.fluidserveFlux
	c := p.evaluate(f, views["a"], views["a"].schedulingCtx.fluidserveRequest)
	assert.True(t, c.kvbRefuses)
	assert.False(t, c.feasible)
	assert.Greater(t, c.kvbRefillMs, 0.0)

	// Shadow on the same state decides as off.
	ps, vs := fsBucketDecide(t, kvBucketShadow, 5, 100000, 90000, 600)
	fill(ps, "a", 50, 600, 5, 10, 0)
	ps.calculateMetrics("neutral", fsRequest("w", 50, 5000, 600), vs)
	ps.kvBuckets.mu.Lock()
	ps.kvBucketOf("a").level = -1e9
	ps.kvBucketOf("a").lastMs = nowMillis() + 60000
	ps.kvBuckets.mu.Unlock()
	ps.calculateMetrics("neutral", fsRequest("second", 50, 5000, 600), vs)
	cs := ps.evaluate(vs["a"].schedulingCtx.fluidserveFlux, vs["a"], vs["a"].schedulingCtx.fluidserveRequest)
	assert.True(t, cs.kvbRefuses)
	assert.True(t, cs.feasible)
}

func TestKvBucketOnEmptyInstanceUsesTheWarmUpTargetAndRoutes(t *testing.T) {
	// Before any forecast has come due, K* is the v0.6 ceiling capMem; an empty
	// instance then has a positive rate and a full bucket.
	p, views := fsBucketDecide(t, kvBucketOn, 0, 0, 0, 600)
	p.calculateMetrics("neutral", fsRequest("w", 50, 5000, 600), views)
	f := views["a"].schedulingCtx.fluidserveFlux
	require.NotNil(t, f)
	// Empty instance: the target is the warm-up ceiling and the rate positive.
	assert.InDelta(t, f.capMem, f.kvbTarget, 1e-6)
	assert.Greater(t, f.kvbRate, 0.0)
	c := p.evaluate(f, views["a"], views["a"].schedulingCtx.fluidserveRequest)
	assert.False(t, c.kvbRefuses)
	assert.True(t, c.feasible)
}

func TestKvBucketDrawsTheAdmittedPrompt(t *testing.T) {
	p, views := fsBucketDecide(t, kvBucketOn, 0, 0, 0, 7000)
	got := decide(p, fsRequest("x", 50, 5000, 7000), views)
	require.NotNil(t, got)
	p.kvBuckets.mu.Lock()
	b := p.kvBucketOf("a")
	drawn := b.drawn
	p.kvBuckets.mu.Unlock()
	assert.InDelta(t, 7000, drawn, 1e-9)
}
