package policy

import (
	"math"
	"strconv"

	"llumnix/pkg/metrics"
)

// KV price (EXP-172 candidate 3, --fluidserve-kv-price).
//
// What it is. Each instance keeps a price lambda for its physical KV pool, in
// value per KV-token-step. A request is admitted to an instance only if its
// value (1 per request: the scored metric counts requests) is at least the price
// times its expected lifetime KV use on that instance,
//
//	lambda_k * c_r(k) <= 1,
//	c_r(k) = P_r(k) * E[L_c] + E[L_c^2] / 2              (KV-token-steps)
//	       = sum over its decode steps j of (P_r(k) + j) * P(L_c > j),
//
// where P_r(k) is the prompt the instance must newly hold (prompt minus this
// instance's prefix hits) and L_c is the class output length from the profile
// (paper eq. (1): class distributions, not per-request prediction). With prices
// at zero the test admits everything, so the policy is v0.6 exactly.
//
// How the price moves. It is the dual variable of the constraint "KV the
// engine has been asked to hold <= its physical pool", updated by multiplicative
// dual ascent on the engine's own measurement, once per new engine status:
//
//	u_k     = (physical KV in use + uncomputed tokens of queued, running and
//	           dispatched-but-unreported prefills) / physical pool
//	lambda <- lambda * exp((u_k - 1) * dt / H_k),   H_k = h steps at the
//	                                                 instance's measured pace
//
// u_k > 1 is the condition under which vLLM preempts or leaves prompts queued
// for want of blocks: on the recorded 8B v0.6 runs 92-93 % of preemptions fall
// in seconds with u > 1 and 99 % within 5 s of one (EXP-172 cand3,
// price_offline.py). The step is self-normalising: the relative change of the
// price per planning horizon equals the relative shortage, so there is no gain
// to tune, and the horizon h is the one the policy already plans over (dt is
// capped at H so a gap in status reports cannot apply more than one horizon of
// change at once).
//
// A multiplicative update cannot leave zero, so the price enters at
// 1 / (largest remaining lifetime KV cost among the instance's residents) the
// first time u exceeds 1 -- the price at which an arrival costing more than any
// current resident still holds is the first thing refused -- and returns to zero
// when it falls below that level again (complementary slackness: a price on a
// constraint that is not tight is zero).
//
// What it replaces and what it does not. It is the rationing step that the
// memory test (proj + cost <= 0.95 x pool) and the class-instance cap do with
// fixed constants: the memory test refuses whichever request arrives when the
// projection is full, which on the 8B fleet is chat in proportion to its
// arrivals (EXP-114 section 13.42), and the cap rations instances by arrival
// demand. The price refuses by cost per unit of value, so the requests it
// refuses first are the ones that hold the most KV per request served. It adds
// no tuned parameter: h exists already, the entry level is read from the
// residents, the target (u = 1) is the physical pool itself.
//
// Modes: off (default; v0.6 exactly), shadow (price computed and published, and
// the candidates and decisions it would change counted; decisions unchanged),
// on (the test is part of feasibility and lower lambda*c breaks affinity ties).

const (
	kvPriceOff    = "off"
	kvPriceShadow = "shadow"
	kvPriceOn     = "on"
	// kvPriceLimit is "on" with the shortage measured against the limit the
	// memory test admits up to (memory safety x pool) instead of the whole pool
	// (EXP-177). The price then enters when occupancy reaches the admission
	// limit, before the engine has to preempt, so the selection by cost does
	// not depend on the instance first overflowing. The memory safety factor is
	// the existing --fluidserve-memory-safety; no constant is added.
	kvPriceLimit = "limit"
	// kvPriceStock (EXP-177 candidate A) makes the memory test and the price
	// read the same physical stock: an instance may take a request only if
	// physical KV in use + uncomputed prefill + this request's prompt after
	// prefix hits <= the pool (no safety factor, no h-step departure credit),
	// and the price's shortage is (that stock + the prompts of requests this
	// instance refused for memory alone and that were then held or shed, each
	// counted once per engine status) / pool. The price therefore rises on
	// unmet demand rather than on overflow, which the memory test now
	// prevents. No constant is added; 0.95, z and h leave the memory test.
	kvPriceStock = "stock"
	// kvPriceDual (EXP-177 candidate D3) is stock plus a second price, on GPU
	// time. A request uses, over its lifetime on an instance, a = prefill work
	// (chunks x (t_pre - c0)) + corr x (c_n x E[L] + c_kv x c) + the fixed cost
	// it makes every iteration pay by tightening the instance's per-token
	// budget, corr x c0 x E[L] x (1 - B_q / B_min)+ (ms). The instance's
	// per-iteration capacity for request work is gate - corr x c0; the
	// shortage is (mean step - corr x c0 + the per-iteration use a/E[L] of
	// requests refused by the pace conditions alone and then held or shed) /
	// that capacity. The price follows the same update and entry rule as the
	// KV price and an instance admits only if lambda x c + mu x a <= 1. Same
	// constants as the KV price (h through H); none added.
	kvPriceDual = "dual"
	// kvPriceTime (EXP-177 candidate T) is dual without the KV price: the
	// stock memory test keeps KV within the pool and the only price is on GPU
	// time, because on the 8B fleet every policy processed about the same
	// KV-token-steps per second whatever KV it held (holding more KV only
	// lengthened the step), i.e. engine time is the binding resource and KV
	// occupancy follows from it (EXP-177 offline analysis).
	kvPriceTime = "time"
	// kvPriceStockOnly (SIM-09, simulation only) is dual without the usage
	// threshold test (decision 5 of v0.62): the physical-stock memory test is
	// kept (stock-like), the unmet demand is still recorded and lambda still
	// follows it, but no price is part of feasibility (not deciding), the
	// GPU-time price is not computed (not paced), and priceCharge is zeroed so
	// it does not order the candidates either. Everything else is v0.62.
	kvPriceStockOnly = "stockonly"
)

// kvPricePaced reports whether the GPU-time price is on (dual and time).
func kvPricePaced(mode string) bool { return mode == kvPriceDual || mode == kvPriceTime }

// kvPriceStockLike reports whether the mode uses the physical-stock memory
// test and the unmet-demand KV shortage (stock, dual, time and stockonly).
func kvPriceStockLike(mode string) bool {
	return mode == kvPriceStock || mode == kvPriceDual || mode == kvPriceTime || mode == kvPriceStockOnly
}

// kvPriceDecides reports whether the price is part of feasibility (on or
// limit); shadow only counts.
func kvPriceDecides(mode string) bool {
	return mode == kvPriceOn || mode == kvPriceLimit || mode == kvPriceStock || mode == kvPriceDual ||
		mode == kvPriceTime
}

type kvPriceState struct {
	lambda float64
	// statusKey identifies the engine status the price was last updated
	// from; atMs is that status's time.
	statusKey int64
	atMs      int64
	// unmet holds, per request id, the physical prompt of requests this
	// instance refused for memory alone since the last engine status
	// (kvPriceStock only); summed into the shortage and cleared each status.
	unmet map[string]float64
	// mu is the GPU-time price and unmetPace the per-iteration use of requests
	// refused by the pace conditions alone since the last status (dual only).
	mu        float64
	unmetPace map[string]float64
}

// noteUnmetPace records a request refused by the pace conditions alone at
// instance id and then held or shed (dual mode), as its per-iteration use.
func (p *fluidserveDispatchPolicy) noteUnmetPace(id, reqID string, perIterMs float64) {
	p.priceMu.Lock()
	defer p.priceMu.Unlock()
	if p.kvPrices == nil {
		p.kvPrices = map[string]*kvPriceState{}
	}
	st := p.kvPrices[id]
	if st == nil {
		st = &kvPriceState{}
		p.kvPrices[id] = st
	}
	if st.unmetPace == nil {
		st.unmetPace = map[string]float64{}
	}
	st.unmetPace[reqID] = math.Max(0, perIterMs)
}

// paceCoefficients reads the decode law and the instance's correction.
func (p *fluidserveDispatchPolicy) paceCoefficients(id string) (c0, cKv, cN, corr float64) {
	m := p.capacity
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.c0, m.cKv, m.cN, m.corrLocked(id)
}

// paceUse is a: the GPU time (ms) a request adds over its lifetime on instance f.
func (p *fluidserveDispatchPolicy) paceUse(f *instanceFlux, req *fluidserveRequest,
	newPrompt, kvCost float64) float64 {
	c0, cKv, cN, corr := p.paceCoefficients(f.id)
	el := math.Max(1, req.expectedToks)
	work := 0.0
	if newPrompt > 0 && f.chunk > 0 {
		if tp := p.capacity.prefillStepMs(math.Min(newPrompt, f.chunk)); !math.IsInf(tp, 0) {
			work = prefillSteps(newPrompt, f.chunk) * math.Max(0, tp-c0)
		}
	}
	use := work + corr*(cN*el+cKv*kvCost)
	if b := req.nominalMs; b > 0 && !math.IsInf(f.gateAllowance, 0) && b < f.gateAllowance {
		use += corr * c0 * el * (1 - b/f.gateAllowance)
	}
	return use
}

// residentPaceEntry is the largest remaining GPU-time use among the decoding
// residents, corr x (c_n x R + c_kv x (kv x R + R^2/2)); it sets the level at
// which the GPU-time price enters and leaves zero.
func residentPaceEntry(live []liveRequest, cKv, cN, corr float64) float64 {
	best := 0.0
	for i := range live {
		r := &live[i]
		if r.waiting {
			continue
		}
		v := corr * (cN*r.remaining + cKv*(r.kvTokens*r.remaining+r.remaining*r.remaining/2))
		if v > best {
			best = v
		}
	}
	return best
}

// noteUnmetKv records a request refused by the stock memory test alone at
// instance id and then held or shed (kvPriceStock).
func (p *fluidserveDispatchPolicy) noteUnmetKv(id, reqID string, tokens float64) {
	p.priceMu.Lock()
	defer p.priceMu.Unlock()
	if p.kvPrices == nil {
		p.kvPrices = map[string]*kvPriceState{}
	}
	st := p.kvPrices[id]
	if st == nil {
		st = &kvPriceState{}
		p.kvPrices[id] = st
	}
	if st.unmet == nil {
		st.unmet = map[string]float64{}
	}
	st.unmet[reqID] = math.Max(0, tokens)
}

// nextKvPrice is the update rule on its own, so it can be tested.
//
// lambda is the current price (0 = no shortage), u the measured demand over
// the pool, dtS the time since the previous status, horizonS the planning
// horizon at the instance's pace, and entryCost the largest remaining lifetime
// KV cost among the residents, which sets the level at which the price enters
// and leaves zero.
func nextKvPrice(lambda, u, dtS, horizonS, entryCost float64) float64 {
	if !(entryCost > 0) {
		// Nothing decoding on the instance: it is not short of anything, so the
		// threshold is off. Keeping the old value here (v0.61) locked an emptied
		// instance out: the kept threshold refused every arrival, so nothing
		// became resident and the threshold was never updated again (EXP-180
		// chat-only r1: one of four engines produced 40,276 tokens in the hour).
		return 0
	}
	if !(horizonS > 0) || math.IsNaN(u) {
		// No pace measured yet: the price cannot be expressed. Keep it.
		return lambda
	}
	floor := 1 / entryCost
	if lambda <= 0 {
		if u <= 1 {
			return 0
		}
		lambda = floor
	}
	if dtS < 0 {
		dtS = 0
	}
	if dtS > horizonS {
		dtS = horizonS
	}
	lambda *= math.Exp((u - 1) * dtS / horizonS)
	if lambda < floor {
		return 0
	}
	return lambda
}

// kvShortage is u: what the engine has been asked to hold over what it can.
func kvShortage(kvPhysical, pendingPrefill, kvCapacity float64) float64 {
	if kvCapacity <= 0 {
		return math.NaN()
	}
	return (kvPhysical + math.Max(0, pendingPrefill)) / kvCapacity
}

// halfSecondMoment is E[L^2]/2 = integral of x S(x) dx over the class's
// length distribution, on the same grid and with the same right-endpoint rule
// expectedRemaining uses for E[L].
func (c *classProfile) halfSecondMoment() float64 {
	if c == nil || len(c.Grid) == 0 {
		return 0
	}
	if c.halfSecondMomentCache > 0 {
		return c.halfSecondMomentCache
	}
	return c.computeHalfSecondMoment()
}

func (c *classProfile) computeHalfSecondMoment() float64 {
	if len(c.Grid) == 0 || c.Survival[0] <= 1e-9 {
		return 0
	}
	s0 := c.Survival[0]
	acc := 0.0
	for x := 1; x < len(c.Grid); x++ {
		width := float64(c.Grid[x] - c.Grid[x-1])
		mid := 0.5 * float64(c.Grid[x]+c.Grid[x-1])
		acc += c.Survival[x] / s0 * width * mid
	}
	return acc
}

// lifetimeKvCost is c_r(k): the KV-token-steps the request is expected to hold
// on an instance where it must newly store newPromptTokens.
func (p *fluidserveDispatchPolicy) lifetimeKvCost(req *fluidserveRequest, newPromptTokens float64) float64 {
	el := req.expectedToks
	half := el * el / 2
	if prof := p.lengths.forTier(req.tier); prof != nil {
		if h := prof.halfSecondMoment(); h > 0 {
			half = h
		}
	}
	return math.Max(0, newPromptTokens)*el + half
}

// residentEntryCost is the largest remaining lifetime KV cost among the
// requests decoding on the instance: kv_r * R_r + R_r^2 / 2, R_r the expected
// remaining length.
func residentEntryCost(live []liveRequest) float64 {
	best := 0.0
	for i := range live {
		r := &live[i]
		if r.waiting {
			continue
		}
		c := r.kvTokens*r.remaining + r.remaining*r.remaining/2
		if c > best {
			best = c
		}
	}
	return best
}

// updateKvPrice advances the instance's price if its engine status is new and
// stores price and shortage on the flux. Called from buildFlux after the
// residents, the pending prefill and the pace are known.
func (p *fluidserveDispatchPolicy) updateKvPrice(f *instanceFlux, statusKey, statusMs int64) {
	if p.cfg.kvPrice == "" || p.cfg.kvPrice == kvPriceOff {
		return
	}
	limit := f.kvCapacity
	if p.cfg.kvPrice == kvPriceLimit {
		limit = f.kvCapacity * effectiveMemorySafety(p.cfg)
	}
	u := kvShortage(f.kvPhysical, f.pendingPrefill, limit)
	pace := f.horizonPaceMs
	if !(pace > 0) {
		pace = f.meanStep
	}
	horizonS := float64(p.cfg.horizonSteps) * pace / 1000

	p.priceMu.Lock()
	if p.kvPrices == nil {
		p.kvPrices = map[string]*kvPriceState{}
	}
	st := p.kvPrices[f.id]
	if st == nil {
		st = &kvPriceState{}
		p.kvPrices[f.id] = st
	}
	if st.statusKey != statusKey || st.atMs == 0 {
		dtS := 0.0
		if st.atMs > 0 {
			dtS = float64(statusMs-st.atMs) / 1000
		}
		if kvPriceStockLike(p.cfg.kvPrice) && f.kvCapacity > 0 {
			extra := 0.0
			for _, k := range keysInOrder(st.unmet) {
				extra += st.unmet[k]
			}
			st.unmet = nil
			u += extra / f.kvCapacity
		}
		st.lambda = nextKvPrice(st.lambda, u, dtS, horizonS, residentEntryCost(f.live))
		if p.cfg.kvPrice == kvPriceTime {
			st.lambda = 0
		}
		if kvPricePaced(p.cfg.kvPrice) {
			c0, cKv, cN, corr := p.paceCoefficients(f.id)
			capPer := f.gateAllowance*p.gateUtil() - corr*c0
			extra := 0.0
			for _, k := range keysInOrder(st.unmetPace) {
				extra += st.unmetPace[k]
			}
			st.unmetPace = nil
			s := 0.0
			if capPer > 0 && !math.IsInf(capPer, 0) {
				s = (f.meanStep - corr*c0 + extra) / capPer
			}
			st.mu = nextKvPrice(st.mu, s, dtS, horizonS, residentPaceEntry(f.live, cKv, cN, corr))
			metrics.Gauge("scheduler_fluidserve_pace_shortage",
				metrics.Labels{{Name: "instance", Value: f.id}}).Set(finiteOrMinusOne(s))
		}
		st.statusKey, st.atMs = statusKey, statusMs
		lbl := metrics.Labels{{Name: "instance", Value: f.id}}
		metrics.Gauge("scheduler_fluidserve_kv_shortage", lbl).Set(finiteOrMinusOne(u))
		thr := 0.0
		if st.lambda > 0 {
			thr = 1 / st.lambda
		}
		// The price as the largest lifetime cost (KV-token-steps) still admitted;
		// 0 = no price.
		metrics.Gauge("scheduler_fluidserve_kv_price_threshold", lbl).Set(thr)
	}
	f.kvPrice = st.lambda
	f.paceMu = st.mu
	f.kvShortage = u
	p.priceMu.Unlock()
}

// priceCandidate sets the candidate's price fields. Returns true when the price
// refuses the candidate (in either mode; the caller decides whether it counts).
func (p *fluidserveDispatchPolicy) priceCandidate(f *instanceFlux, req *fluidserveRequest,
	c *candidate) bool {
	if p.cfg.kvPrice == "" || p.cfg.kvPrice == kvPriceOff {
		return false
	}
	c.priceCost = p.lifetimeKvCost(req, c.prefillRaw)
	c.priceCharge = f.kvPrice * c.priceCost
	if kvPricePaced(p.cfg.kvPrice) {
		c.paceUse = p.paceUse(f, req, c.prefillRaw, c.priceCost)
		c.priceCharge += f.paceMu * c.paceUse
		return (f.kvPrice > 0 || f.paceMu > 0) && c.priceCharge > 1
	}
	return f.kvPrice > 0 && c.priceCharge > 1
}

// countPriceDecision records, once per decision with at least one candidate
// feasible on every other condition, whether the price refused all of them
// (`sole_block`: the request is held or shed because of the price) or left at
// least one (`admits`). In shadow mode the same outcomes are counted as what
// the price WOULD have done; decisions are unchanged.
func (p *fluidserveDispatchPolicy) countPriceDecision(cands []candidate, req *fluidserveRequest) {
	if p.cfg.kvPrice == "" || p.cfg.kvPrice == kvPriceOff {
		return
	}
	anyEx, anyAfter := false, false
	for i := range cands {
		ex := cands[i].feasible || cands[i].pricedOut
		if p.cfg.kvPrice == kvPriceShadow {
			ex = cands[i].feasible
		}
		anyEx = anyEx || ex
		anyAfter = anyAfter || (ex && !cands[i].pricedOut)
	}
	lbl := func(outcome string) metrics.Labels {
		return metrics.Labels{
			{Name: "mode", Value: p.cfg.kvPrice},
			{Name: "outcome", Value: outcome},
			{Name: "tier", Value: strconv.Itoa(req.tier)},
		}
	}
	switch {
	case anyEx && !anyAfter:
		metrics.Counter("scheduler_fluidserve_kv_price_decisions_total", lbl("sole_block")).Inc()
	case anyEx:
		metrics.Counter("scheduler_fluidserve_kv_price_decisions_total", lbl("admits")).Inc()
	}
}
