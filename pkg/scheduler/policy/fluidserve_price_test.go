package policy

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"llumnix/pkg/consts"
	"llumnix/pkg/types"
)

// --fluidserve-kv-price (fluidserve_price.go). The first test is the update
// rule; the decision tests check that off and shadow leave v0.6's decision
// unchanged and that on refuses by cost, not by class or arrival order.

func TestKvPriceUpdateRule(t *testing.T) {
	const entry = 1e6 // largest remaining resident cost, KV-token-steps
	floor := 1 / entry

	// No shortage, no price.
	assert.Equal(t, 0.0, nextKvPrice(0, 0.99, 1, 4, entry))
	assert.Equal(t, 0.0, nextKvPrice(0, 1.0, 1, 4, entry))

	// Shortage: the price enters at the level where only an arrival costlier
	// than every resident's remaining use is refused.
	assert.InDelta(t, floor, nextKvPrice(0, 1.1, 0, 4, entry), 1e-15)

	// Self-normalising step: over one planning horizon the price grows by the
	// relative shortage, exp(u-1).
	l := nextKvPrice(2*floor, 1.1, 4, 4, entry)
	assert.InDelta(t, 2*floor*math.Exp(0.1), l, 1e-15)

	// A gap in status reports applies at most one horizon of change.
	assert.InDelta(t, l, nextKvPrice(2*floor, 1.1, 60, 4, entry), 1e-15)

	// No shortage: the price decays and returns to zero below the entry level.
	d := nextKvPrice(2*floor, 0.8, 4, 4, entry)
	assert.InDelta(t, 2*floor*math.Exp(-0.2), d, 1e-15)
	assert.Equal(t, 0.0, nextKvPrice(1.05*floor, 0.5, 4, 4, entry))

	// Nothing decoding: the instance is not short, the threshold is off (a kept
	// value would lock an emptied instance out, EXP-180).
	assert.Equal(t, 0.0, nextKvPrice(3*floor, 1.5, 1, 4, 0))
	assert.Equal(t, 0.0, nextKvPrice(0, 1.5, 1, 0, entry))
}

func TestLifetimeKvCostUsesTheClassSecondMoment(t *testing.T) {
	// Uniform length on [0, 400]: E[L] = 200, E[L^2]/2 = 400^2/6 = 26,667.
	short := testLengths().forTier(50)
	require.NotNil(t, short)
	assert.InDelta(t, 400.0*400/6, short.halfSecondMoment(), 400.0*400/6*0.06)

	p := &fluidserveDispatchPolicy{lengths: testLengths()}
	req := &fluidserveRequest{tier: 50, expectedToks: 200}
	got := p.lifetimeKvCost(req, 1000)
	assert.InDelta(t, 1000*200+short.halfSecondMoment(), got, 1e-6)
	// Prefix hits on an instance lower the cost there and nowhere else.
	assert.Less(t, p.lifetimeKvCost(req, 100), got)
}

// Two instances: `busy` holds deep research (tier 100) and its engine reports
// more work than its pool (u = (580k used + 40k queued prefill) / 600k = 1.03);
// `calm` is empty. Every other condition admits a deep research request on
// either, and affinity prefers `busy`.
func priceViews() map[string]*instanceViewScheduling {
	return map[string]*instanceViewScheduling{
		"busy": fsView(fsViewOpts{id: "busy", decodeReqs: 10, decodeTokens: 300_000,
			usedGpu: 580_000, pendingPre: 40_000, stepID: 5000}),
		"calm": fsView(fsViewOpts{id: "calm", stepID: 5000}),
	}
}

func priceDecide(t *testing.T, mode string, tier, prompt int) string {
	t.Helper()
	p := fsPolicy(t, "25:decode,50:decode,100:decode", func(c *fluidserveConfig) {
		c.kvPrice = mode
		c.gateUtil = 1.0
	})
	now := nowMillis()
	fill(p, "busy", 100, 1000, 10, 4990, now)
	got := decide(p, fsRequest("arrival", tier, 10000, prompt), priceViews())
	require.NotNil(t, got, "mode %s tier %d prompt %d was not placed", mode, tier, prompt)
	return got.GetInstanceId()
}

func TestKvPriceOffAndShadowKeepTheV06Decision(t *testing.T) {
	// The expensive request goes where its class already is, as in v0.6.
	assert.Equal(t, "busy", priceDecide(t, kvPriceOff, 100, 5000))
	assert.Equal(t, "busy", priceDecide(t, "", 100, 5000))
	assert.Equal(t, "busy", priceDecide(t, kvPriceShadow, 100, 5000))
}

func TestKvPriceMovesTheExpensiveRequestAndKeepsTheCheapOne(t *testing.T) {
	// Residents: prompt 1,000, E[R] = 400 (uniform [0, 800] fallback), so the
	// entry level is 1 / (1,000 x 400 + 400^2/2) = 1 / 480,000.
	// A 5,000-token prompt costs 5,000 x 400 + 800^2/6 = 2.1M: refused on busy,
	// placed on calm.
	assert.Equal(t, "calm", priceDecide(t, kvPriceOn, 100, 5000))
	// The same class with a 100-token prompt costs 147k: still admitted where
	// its class is. The price refuses by cost, not by class.
	assert.Equal(t, "busy", priceDecide(t, kvPriceOn, 100, 100))
}

// EXP-177: in limit mode the shortage is measured against memory safety x
// pool, so an instance at 96 % of the pool is short (u > 1) although it has
// not reached the pool.
func TestKvPriceLimitShortage(t *testing.T) {
	cfg := fluidserveConfig{memorySafety: 0.95}
	limit := 1000.0 * effectiveMemorySafety(cfg)
	if u := kvShortage(960, 0, limit); !(u > 1) {
		t.Fatalf("u against the 0.95 limit = %.3f, want > 1", u)
	}
	if u := kvShortage(960, 0, 1000); !(u < 1) {
		t.Fatalf("u against the pool = %.3f, want < 1", u)
	}
	if !kvPriceDecides(kvPriceLimit) || !kvPriceDecides(kvPriceOn) || kvPriceDecides(kvPriceShadow) || kvPriceDecides(kvPriceOff) {
		t.Fatal("kvPriceDecides: on and limit decide, shadow and off do not")
	}
}

// EXP-177 candidate A: unmet demand recorded for an instance raises the next
// shortage and is cleared after it is read.
func TestKvPriceStockUnmet(t *testing.T) {
	p := &fluidserveDispatchPolicy{}
	p.noteUnmetKv("i1", "r1", 300)
	p.noteUnmetKv("i1", "r1", 300) // same request twice in one interval counts once
	p.noteUnmetKv("i1", "r2", 200)
	st := p.kvPrices["i1"]
	sum := 0.0
	for _, v := range st.unmet {
		sum += v
	}
	if sum != 500 {
		t.Fatalf("unmet sum = %.0f, want 500", sum)
	}
	if !kvPriceDecides(kvPriceStock) {
		t.Fatal("stock mode must decide")
	}
}

// EXP-177 candidate D3: a request tighter than every resident pays the fixed
// cost it imposes on every iteration of its lifetime; a looser one does not.
func TestPaceUseTightening(t *testing.T) {
	if !kvPriceDecides(kvPriceDual) || !kvPriceStockLike(kvPriceDual) || kvPriceStockLike(kvPriceOn) {
		t.Fatal("dual decides and is stock-like; on is not stock-like")
	}
	if v := residentPaceEntry([]liveRequest{{kvTokens: 1000, remaining: 100}}, 1e-5, 0.03, 1); v <= 0 {
		t.Fatalf("resident pace entry = %v, want > 0", v)
	}
}

// EXP-177 candidate T: time mode is stock-like, decides, and prices GPU time.
func TestKvPriceTimeMode(t *testing.T) {
	if !kvPriceStockLike(kvPriceTime) || !kvPriceDecides(kvPriceTime) || !kvPricePaced(kvPriceTime) || kvPricePaced(kvPriceStock) {
		t.Fatal("time: stock-like, deciding, paced; stock is not paced")
	}
}

// SIM-09: stockonly is dual without the usage-threshold test (decision 5).
// The state: `busy` holds ten deep research requests with 500k of its 600k
// pool in use, so the physical-stock memory test admits a 5,000-token prompt
// there, and 200k tokens of demand it refused for memory alone in the last
// status interval push its shortage to u = (500k + 200k) / 600k = 1.17, so the
// threshold enters at 1 / (largest resident cost) and refuses the expensive
// arrival under dual. `calm` is empty (threshold off).
func stockOnlyState(t *testing.T, mode string) (*fluidserveDispatchPolicy, *types.SchedulingRequest,
	map[string]*instanceViewScheduling) {
	t.Helper()
	p := fsPolicy(t, "25:decode,50:decode,100:decode", func(c *fluidserveConfig) {
		c.kvPrice = mode
		c.gateUtil = 1.0
	})
	fill(p, "busy", 100, 1000, 10, 4990, nowMillis())
	p.noteUnmetKv("busy", "refused-earlier", 200_000)
	views := map[string]*instanceViewScheduling{
		"busy": fsView(fsViewOpts{id: "busy", decodeReqs: 10, decodeTokens: 300_000,
			usedGpu: 500_000, stepID: 5000}),
		"calm": fsView(fsViewOpts{id: "calm", stepID: 5000}),
	}
	return p, fsRequest("arrival", 100, 10000, 5000), views
}

// (1) In the same state, a candidate is feasible under stockonly exactly when
// it is feasible under dual once the threshold test is taken out, i.e. when
// dual found it feasible or refused it by the threshold alone (pricedOut).
func TestKvPriceStockOnlyIsDualWithoutTheThreshold(t *testing.T) {
	if !kvPriceStockLike(kvPriceStockOnly) || kvPriceDecides(kvPriceStockOnly) || kvPricePaced(kvPriceStockOnly) {
		t.Fatal("stockonly: stock-like memory test, no deciding price, no GPU-time price")
	}
	evalAll := func(mode string) (*fluidserveDispatchPolicy, map[string]candidate) {
		p, req, views := stockOnlyState(t, mode)
		p.calculateMetrics(consts.InferTypeNeutral, req, views)
		out := map[string]candidate{}
		for _, v := range viewsInOrder(views) {
			out[v.schedulingCtx.fluidserveFlux.id] = p.evaluate(v.schedulingCtx.fluidserveFlux, v,
				v.schedulingCtx.fluidserveRequest)
		}
		return p, out
	}
	pd, dual := evalAll(kvPriceDual)
	ps, only := evalAll(kvPriceStockOnly)
	require.Len(t, dual, 2)
	require.Len(t, only, 2)
	// The state exercises the difference: the threshold is up on busy in both
	// modes (stockonly still follows the unmet demand) and refuses there under dual.
	require.Greater(t, pd.kvPrices["busy"].lambda, 0.0)
	assert.Equal(t, pd.kvPrices["busy"].lambda, ps.kvPrices["busy"].lambda)
	require.True(t, dual["busy"].pricedOut, "dual must refuse busy by the threshold alone")
	for id := range dual {
		assert.Equal(t, dual[id].feasible || dual[id].pricedOut, only[id].feasible, "instance %s", id)
		assert.Equal(t, dual[id].memStockSole, only[id].memStockSole, "instance %s", id)
		assert.Equal(t, 0.0, only[id].priceCharge, "stockonly must not order by the charge (%s)", id)
	}
}

// (2) A positive threshold does not refuse anything under stockonly: the
// expensive request goes where its class already is, as without a threshold,
// while dual moves it to the empty instance.
func TestKvPriceStockOnlyNeverRefusesByThreshold(t *testing.T) {
	for _, tc := range []struct{ mode, want string }{{kvPriceDual, "calm"}, {kvPriceStockOnly, "busy"}} {
		p, req, views := stockOnlyState(t, tc.mode)
		got := decide(p, req, views)
		require.NotNil(t, got, "mode %s did not place the request", tc.mode)
		assert.Equal(t, tc.want, got.GetInstanceId(), "mode %s", tc.mode)
		require.Greater(t, p.kvPrices["busy"].lambda, 0.0, "mode %s: threshold should be up on busy", tc.mode)
	}
	// With busy alone, dual holds the request (nothing passes the threshold);
	// stockonly places it.
	for _, tc := range []struct {
		mode   string
		placed bool
	}{{kvPriceDual, false}, {kvPriceStockOnly, true}} {
		p, req, views := stockOnlyState(t, tc.mode)
		delete(views, "calm")
		got := decide(p, req, views)
		assert.Equal(t, tc.placed, got != nil, "mode %s with busy alone", tc.mode)
	}
}
