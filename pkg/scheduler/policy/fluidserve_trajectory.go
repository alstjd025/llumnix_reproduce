package policy

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"sync"

	"k8s.io/klog/v2"

	"llumnix/pkg/cms"
	"llumnix/pkg/metrics"
)

// FluidServe v0.7-alpha: trajectory judgments and capacity-loss routing
// (research ticket D3, project/issues/D3_d-trajectory-judgment.md).
//
// The property the admission decision maintains: the requests already accepted
// on an instance, assuming nothing more is accepted, each keep their SLO until
// they finish. A new request q is admitted to instance i only if that property
// still holds with q added. Future arrivals are not predicted, because each of
// them is checked by its own admission decision when it arrives. The guarantee
// is an expectation over the class output-length distributions, not a bound,
// and nothing is moved or dropped after it has been accepted.
//
// The check reads the instance's expected TRAJECTORY rather than one instant
// (llm-d) or one horizon end point (v0.62's h steps):
//
//	prefill segment  the whole prefill queue first-come first-served, then q's
//	                 uncached prompt, cut into steps of max_num_batched_tokens.
//	                 Every request in the decode batch produces one token per
//	                 step, including the prefill-carrying steps; a queued request
//	                 joins the decode batch in the step after the one that
//	                 completes its prompt.
//	decode segment   each request x is alive at its t-th decode step with the
//	                 conditional survival S_x(t) = S(j_x + t) / S(j_x) of its
//	                 class length distribution (fluidserve_profile.go), or a step
//	                 function at its oracle length when one is known. Expected
//	                 batch size n(t) = sum S_x(t), expected KV(t) = sum S_x(t) x
//	                 (prompt_x + j_x + t); the expected step time is the decode
//	                 law at those values, which is exact rather than an
//	                 approximation because the law is linear in n and KV.
//
// Step times use the same model as the rest of FluidServe
// (fluidserve_capacity.go): a decode-only step costs corr x (c0 + c_kv KV +
// c_n n); a step that also carries a prefill chunk of c tokens costs
// corr x (t_pre(c) + c0 + c_kv KV + c_n n - c0), t_pre from the measured
// prefill table. corr is the per-instance correction the v0.62 path already
// keeps.
//
// On that trajectory four judgments are made (D3 section 2), plus the v0.62
// physical-stock memory test:
//
//	step 0  late-request exclusion: a request whose accumulated slack s_x is
//	        already smaller than the prefill interference the queue WITHOUT q
//	        will cause it is excluded from the judgments. It is missing its
//	        deadlines whatever is decided, and letting it veto q would close the
//	        instance without helping it.
//	A       prefill interference: for every remaining decoding request, s_x >=
//	        D_x, where D_x is the sum, over every prefill-carrying step from the
//	        request's first decode step to the end of the prefill segment, of
//	        (prefill-carrying step time - decode-only step time). D_x is
//	        neither cut off at the request's expected end nor weighted by its
//	        survival, which is the D3 text as written: a request with a few
//	        tokens left still counts the whole remaining segment (review
//	        2026-12-07, kept pending a decision). Prefill comes first in the
//	        trajectory, so time lost there cannot be won back later and future
//	        slack is not counted.
//	B       decode pace: for q and every remaining request, the mean decode
//	        step time over its own expected life is at most its nominal
//	        per-token budget, sum_t S_x(t) f(t) <= TBT_x sum_t S_x(t). A chat
//	        request's 50 ms condition ends when that request is expected to end,
//	        which replaces v0.62's "tightest budget for everyone for h steps".
//	        Accumulated slack is not spent here: a pace slower than nominal
//	        would drain every request's slack and then judgment A would refuse
//	        every prefill (the failure of v0.6 candidate 2).
//	C       q's first token: the time to the end of the step that completes q's
//	        prompt, plus the measured batch-delay correction, within q's
//	        first-token budget. Requests behind q are behind it first-come
//	        first-served and are not counted.
//	D       memory: the peak expected PHYSICAL KV over the trajectory within
//	        the engine's physical pool (KV that admitted requests grow into,
//	        concern C1): the prefix blocks shared now, held constant, plus
//	        each request's private blocks (prompt minus prefix hit, plus the
//	        tokens it generates), counted from the step its prefill chunks are
//	        scheduled and freed with its survival (2026-12-09; before, the
//	        logical KV against the pool over the sharing ratio). Beside it the
//	        v0.62 test on the KV held now (--fluidserve-kv-price=stock).
//
// Under --fluidserve-traj-slack=merged or merged-cap, step 0, A and B are
// replaced by one per-request judgment M over the request's remaining life,
// prefill-carrying steps included (trajSlackMerged below); C, D and the stock
// test are unchanged.
//
// The usage-threshold judgment (v0.62 judgment 5, the lambda / mu prices of
// fluidserve_price.go) and its sort key take no part when this path decides.
//
// Routing (D3 section 3) picks, among the instances that pass, the one where
// q costs the least capacity, max(KV use, GPU-time use), both in
// instance-milliseconds, with no weights and no measurement window.

// Modes. The flag values are the constants' values.
const (
	// trajSlackPrefill: judgments A and B as above (D3's recommendation).
	trajSlackPrefill = "prefill"
	// trajSlackAll: one cumulative check per request over the whole trajectory,
	// prefill steps included: s_x + sum_{t<=k} S_x(t) (TBT_x - f(t)) >= 0 for
	// every k. Replaces A and B.
	trajSlackAll = "all"
	// trajSlackNone: the per-request mean rule. Judgment B over every step of
	// the request's life, prefill steps included, against min(nominal budget,
	// remaining allowance TBT_x + s_x / R_x); no judgment A.
	trajSlackNone = "none"
	// trajSlackMerged: one judgment per request over its whole remaining life
	// with prefill and decode together (research tickets C18, C19; user
	// decision 2026-12-09), replacing A and B. For q and every remaining
	// resident x, on the trajectory with q:
	//
	//	R_x = sum_{k >= entry_x} S_x(k - entry_x)              expected tokens left
	//	T_x = sum_{k >= entry_x} S_x(k - entry_x) (f(k) + extra(k))
	//	                                                     expected time to make them,
	//	                                                     prefill-carrying steps' extra included
	//	B_x = R_x TBT_x + s_x                                the budget left on the ladder
	//	p_x = B_x / R_x                                      the pace it needs from here on
	//
	// s_x is the slack at the member's first decode step under the deadline
	// rule (slackAtEntry; for q what is left of its first-token budget at its
	// entry). A member with p_x below the empty-instance step corr x c0 cannot
	// be served within its budget by any batch and is excluded (unachievable,
	// v0.62 judgment 2's test applied to the required pace); the late-request
	// exclusion is not used. Every other member must have T_x <= B_x. A
	// request that is behind (s_x < 0) is thereby held to a pace faster than
	// nominal, the pace that catches it up by its last token.
	trajSlackMerged = "merged"
	// trajSlackMergedCap: as merged with B_x = R_x TBT_x + min(s_x, 0): a
	// request that is behind is still held to its catch-up pace, but slack a
	// request has gained is not lent to others.
	trajSlackMergedCap = "merged-cap"
	// trajSlackNow ("slack-now", 2026-12-10, a comparison variant): a
	// per-request, per-token form that spends only the slack a request has
	// NOW, replacing A, B and M. Requires --fluidserve-traj-pace=now. For q
	// and every remaining resident x (decoding, queued, preempted; the
	// anonymous remainder is not judged), on the trajectory with q:
	//
	//	s_x     slack at x's first decode step (slackAtEntry, under the deadline
	//	        rule; for a decoding request its slack now)
	//	D_x(q)  the prefill extra from x's first decode step to the end of the
	//	        prefill queue on the trajectory with q, D(entry_x); D_x(base)
	//	        the same without q
	//	R_x     expected remaining tokens (sum of x's survival over its life)
	//	f_now   the decode-only step time now, with q (trajectory.fNow)
	//	p_x     = TBT_x + min(s_x - D_x(q), 0) / R_x
	//	        the pace x must average after the prefill delay to finish on
	//	        its ladder
	//
	// p_x below the empty-instance step corr x c0: unachievable, excluded (as
	// in merged). Otherwise two conditions, both required:
	//
	//	1 (prefill)  D_x(q) <= max(s_x, 0), or D_x(q) - D_x(base) <= eps:
	//	             q may add prefill delay to x only when x's current slack
	//	             covers the whole delay ahead of it; a request that is
	//	             behind, or whose slack the committed queue already
	//	             exceeds, accepts no delay from q.
	//	2 (pace)     f_now <= p_x (= TBT_x when s_x >= D_x(q)).
	//
	// q itself: condition 2 with its own slack at its first decode step and
	// D = 0 (its own prefill is judgment C's). An unmeasurable slack (+Inf) is
	// taken as zero, as in merged. Refusals are recorded as judgment "N".
	trajSlackNow = "slack-now"

	// trajDeadlineFirst: rule 2b, deadline of the i-th token after the first is
	// first-token time + i x TBT; s_x = first-token time + j_x TBT - now
	// (the registry's slackDecodeMs).
	trajDeadlineFirst = "first"
	// trajDeadlineArrival: rule 2a, deadline arrival + TTFT + i x TBT;
	// s_x = arrival + TTFT + j_x TBT - now (the registry's slackLadderMs).
	trajDeadlineArrival = "arrival"

	trajRoutingLoss = "loss"
	trajRoutingV062 = "v062"

	// --fluidserve-traj-pace (user decision 2026-12-10, a comparison variant,
	// not adopted): which decode-only step time the merged judgment M, judgment
	// C and the routing loss read at each step of the trajectory.
	//
	// trajPaceForecast: f(k), the decode law at the expected batch of step k.
	// The expected batch weights every member by its survival, so f(k) falls
	// over a request's remaining life as other members are expected to finish,
	// while no future arrival is modelled. SIM-11 measured that in intervals in
	// which new requests were dispatched, the predicted step time was 0.855 of
	// the observed one: judgment M credits each request with a speed-up from
	// departures that the next arrivals take away again.
	//
	// trajPaceNow: one step time f_now for every step, the decode law at the
	// composition at the decision instant with every member that is or will be
	// in the decode batch at full weight (decoding, queued, preempted and in
	// flight residents, the anonymous remainder, and q when the trajectory has
	// it) and each at its current logical KV (prompt + tokens produced so far,
	// which is the prompt for a request that has not started), with no growth
	// and no departures (trajectory.fNow). Neither faster (no departures) nor
	// slower (no KV growth) than now. Judgment D, the stock test and the
	// forecast metrics keep the forecast trajectory: memory is a level
	// condition re-checked from the measured KV at every decision.
	trajPaceForecast = "forecast"
	trajPaceNow      = "now"

	// --fluidserve-progress-source (research ticket C4): estimate = the
	// registry's step-counter inference of each resident's first-token time
	// and token count; report = the gateway's /progress reports (progress.go).
	progressSourceEstimate = "estimate"
	progressSourceReport   = "report"
)

// normaliseTrajConfig fills the defaults of the three enumerated flags and
// refuses anything else.
func normaliseTrajConfig(cfg *fluidserveConfig) error {
	if cfg.trajSlack == "" {
		cfg.trajSlack = trajSlackPrefill
	}
	if cfg.trajDeadline == "" {
		cfg.trajDeadline = trajDeadlineArrival
	}
	if cfg.trajRouting == "" {
		cfg.trajRouting = trajRoutingLoss
	}
	switch cfg.trajSlack {
	case trajSlackPrefill, trajSlackAll, trajSlackNone, trajSlackMerged, trajSlackMergedCap, trajSlackNow:
	default:
		return fmt.Errorf("--fluidserve-traj-slack must be prefill, all, none, merged, merged-cap or slack-now, got %q",
			cfg.trajSlack)
	}
	switch cfg.trajDeadline {
	case trajDeadlineFirst, trajDeadlineArrival:
	default:
		return fmt.Errorf("--fluidserve-traj-deadline must be first or arrival, got %q", cfg.trajDeadline)
	}
	switch cfg.trajRouting {
	case trajRoutingLoss, trajRoutingV062:
	default:
		return fmt.Errorf("--fluidserve-traj-routing must be loss or v062, got %q", cfg.trajRouting)
	}
	if cfg.trajPace == "" {
		cfg.trajPace = trajPaceForecast
	}
	switch cfg.trajPace {
	case trajPaceForecast:
	case trajPaceNow:
		// The variant is defined for the merged judgment only: under the
		// other slack modes judgments A and B would keep reading the forecast
		// step time while C and the routing loss read f_now, an arm that is
		// neither of the two being compared.
		if cfg.trajSlack != trajSlackMerged && cfg.trajSlack != trajSlackMergedCap && cfg.trajSlack != trajSlackNow {
			return fmt.Errorf("--fluidserve-traj-pace=now requires --fluidserve-traj-slack merged, merged-cap or slack-now, got %q",
				cfg.trajSlack)
		}
	default:
		return fmt.Errorf("--fluidserve-traj-pace must be forecast or now, got %q", cfg.trajPace)
	}
	// slack-now compares against the step time now by definition; under the
	// forecast pace it would be a different judgment.
	if cfg.trajSlack == trajSlackNow && cfg.trajPace != trajPaceNow {
		return fmt.Errorf("--fluidserve-traj-slack=slack-now requires --fluidserve-traj-pace now, got %q",
			cfg.trajPace)
	}
	if cfg.progressSource == "" {
		cfg.progressSource = progressSourceEstimate
	}
	switch cfg.progressSource {
	case progressSourceEstimate, progressSourceReport:
	default:
		return fmt.Errorf("--fluidserve-progress-source must be estimate or report, got %q", cfg.progressSource)
	}
	if cfg.trajFast == "" {
		cfg.trajFast = trajFastOff
	}
	switch cfg.trajFast {
	case trajFastOff, trajFastOn, trajFastVerify:
	default:
		return fmt.Errorf("--fluidserve-traj-fast must be off, on or verify, got %q", cfg.trajFast)
	}
	if cfg.trajBaseRefresh == "" {
		cfg.trajBaseRefresh = trajBaseRefreshEvent
	}
	switch cfg.trajBaseRefresh {
	case trajBaseRefreshEvent:
	case trajBaseRefreshStatus:
		// The status mode re-reads the residents' slacks at each decision
		// into a per-decision refresh that only the fast judgment reads
		// directly (the slow path is given a copy of the trajectory with the
		// refreshed members, which is the cost this mode exists to avoid), and
		// the refresh is defined for judgment N's slack rule.
		if cfg.trajFast != trajFastOn && cfg.trajFast != trajFastVerify {
			return fmt.Errorf("--fluidserve-traj-base-refresh=status requires --fluidserve-traj-fast on or verify, got %q",
				cfg.trajFast)
		}
		if cfg.trajSlack != trajSlackNow {
			return fmt.Errorf("--fluidserve-traj-base-refresh=status requires --fluidserve-traj-slack slack-now, got %q",
				cfg.trajSlack)
		}
	default:
		return fmt.Errorf("--fluidserve-traj-base-refresh must be event or status, got %q", cfg.trajBaseRefresh)
	}
	if cfg.trajectory && cfg.trajShadow {
		return fmt.Errorf("--fluidserve-trajectory and --fluidserve-traj-shadow cannot both be set: " +
			"the shadow mode records what the trajectory path would do while v0.62 decides")
	}
	return nil
}

// trajNeedsExactProgress refuses the trajectory path (deciding or shadow)
// without --exact-progress. Without it the registry never learns which requests
// the engine lists as waiting (rec.waitingNow stays false), so a preempted
// request is read as decoding, its j keeps growing, and it is counted in the
// decode batch instead of the prefill queue; nothing else would catch that
// (review 2026-12-07).
func trajNeedsExactProgress(cfg *fluidserveConfig, exactProgress bool) error {
	if (cfg.trajectory || cfg.trajShadow) && !exactProgress {
		return fmt.Errorf("--fluidserve-trajectory and --fluidserve-traj-shadow require --exact-progress=true: " +
			"the trajectory separates waiting, preempted and decoding requests by the engine's waiting list")
	}
	return nil
}

func (p *fluidserveDispatchPolicy) trajSlackMode() string {
	if p.cfg.trajSlack == "" {
		return trajSlackPrefill
	}
	return p.cfg.trajSlack
}

func (p *fluidserveDispatchPolicy) trajDeadlineMode() string {
	if p.cfg.trajDeadline == "" {
		return trajDeadlineFirst
	}
	return p.cfg.trajDeadline
}

func (p *fluidserveDispatchPolicy) trajPaceMode() string {
	if p.cfg.trajPace == "" {
		return trajPaceForecast
	}
	return p.cfg.trajPace
}

func (p *fluidserveDispatchPolicy) trajRoutingMode() string {
	if p.cfg.trajRouting == "" {
		return trajRoutingLoss
	}
	return p.cfg.trajRouting
}

// The computation grid. These are numerical-precision settings, not policy
// parameters: TestTrajectoryGridHalvingKeepsDecisions shows that halving the
// coarse spacing changes no decision on the test cases.
//
// The grid is a fixed function of the global step index counted from the
// decision instant: the first trajFineSteps steps are one cell each, and after
// that every cell covers trajGridSteps steps. A fixed layout matters for two
// reasons. The prefill segment, which judgments A and C read step by step, is
// almost always inside the fine region (256 steps carry 2.1 M prompt tokens at
// the deployed 8,192-token budget). And the trajectory with q added
// incrementally to a cached trajectory without q has exactly the cell layout of
// a trajectory rebuilt from scratch with q, which is what lets
// TestTrajectoryIncrementalEqualsRebuild compare the two at the production grid
// rather than only at one step per cell.
//
// Within a coarse cell each request's alive probability is taken at the
// midpoint of the steps it is alive for, which is the midpoint rule on the
// survival function. 16 steps is the spacing of the measured length profiles
// over their first 2,000 tokens (deploy/profiling/*/fluidserve.json), so a
// finer grid adds resolution the input does not have.
const (
	trajFineSteps = 256
	trajGridSteps = 16
	// trajMaxSteps bounds one trajectory. The measured profiles end at 8,192
	// tokens, so this is reached only with an oracle length above 65,536 or a
	// prefill queue of more than half a billion tokens.
	trajMaxSteps = 1 << 16
	// trajGateFloorMs bounds the denominator (gate - corr x c0) of the decode
	// share in the routing loss, for a gate the instance cannot meet at all.
	trajGateFloorMs = 1e-3
	// trajEps absorbs floating-point noise in the inequality tests, in ms.
	trajEps = 1e-9
)

type trajGrid struct{ fine, coarse int }

var trajDefaultGrid = trajGrid{fine: trajFineSteps, coarse: trajGridSteps}

func (g trajGrid) cellOf(k int) int {
	if k < g.fine {
		return k
	}
	return g.fine + (k-g.fine)/g.coarse
}

func (g trajGrid) bounds(idx int) (k0, w int) {
	if idx < g.fine {
		return idx, 1
	}
	return g.fine + (idx-g.fine)*g.coarse, g.coarse
}

// trajMember is one request in a trajectory: a resident read from the
// registry, the anonymous remainder of the engine's decode batch, or the
// arriving request q.
type trajMember struct {
	id        string
	tier      int
	nominalMs float64 // per-token budget; <= 0 or +Inf means not judged
	promptKv  float64 // logical prompt tokens, as the decode law counts KV
	j         int     // tokens produced before its (next) first decode step
	count     float64 // decode-batch weight: 1 for a request, n for the anonymous remainder
	constKv   float64 // anonymous KV with no request count attached
	prof      *classProfile
	oracle    int // known output length, 0 when none

	// queued: in the prefill queue at the build instant (not yet decoding, or
	// preempted and waiting to recompute). started: it had produced tokens
	// before (a preempted request). weight: its share of the queued prefill
	// tokens before scaling to the engine's figure. tokens: q's explicit
	// prefill tokens. anon: the anonymous remainder, never judged.
	queued, started, anon, arrival bool
	weight, tokens                 float64
	dispatchedMs                   int64
	// exact: a queued member whose prefill tokens are known exactly rather
	// than as a share of the engine's queued figure -- a request dispatched
	// since the last engine status, placed at the prompt minus the predicted
	// prefix hit its placement recorded (tokens), after everything the engine
	// already holds. atEngine: a queued member the engine already holds but
	// does not list as waiting (a running chunked prefill, or a request whose
	// decoding the registry has not seen yet); vLLM serves the running list
	// before the waiting queue, so these go first.
	exact, atEngine bool

	// privPrompt is the part of the prompt this request holds in KV blocks of
	// its own, not shared with any other request through the prefix cache:
	// the prompt minus the prefix hit its placement predicted
	// (dispatchRecord.chargedPrefill), valid when privKnown. Without it the
	// whole prompt is taken as private. Read only by the physical KV
	// trajectory (judgment D and the routing loss's KV term).
	privPrompt float64
	privKnown  bool
	// kvAfterStatus: the request holds KV now but did not at the engine status
	// the physical figure comes from (report mode: its first token was
	// reported after a status that had it in flight or waiting), so its
	// private blocks are not inside in.kvPhysical and are not subtracted when
	// the shared part is derived from that figure.
	kvAfterStatus bool

	// Slack at the build instant per deadline rule; +Inf when not measurable.
	slackFirstNow, slackArrivalNow float64

	// The request's own absolute quantities, copied from the registry's
	// liveRequest when trajInputFor builds the member, from which
	// --fluidserve-traj-base-refresh=status recomputes the two slacks at a
	// decision (fluidserve_traj_status.go). hasLive is false for the
	// anonymous member and for members the tests build directly.
	hasLive              bool
	lvArrivalMs          int64
	lvTtftMs, lvPerTokMs float64
	lvE2E                bool

	idx int // position in trajInput.members

	// Cached by prepare() before the member is shared: lifeSteps and S(j).
	// Members are read-only once a trajectory holds them, so concurrent
	// decisions reading the same cached trajectory do not race on these.
	prepared bool
	lifeC    int
	sjC      float64
}

// prepare caches the member's life and S(j). Called by the builders.
func (m *trajMember) prepare() {
	if m.prepared {
		return
	}
	m.lifeC = m.computeLife()
	m.sjC = 1
	if m.oracle <= 0 && m.prof != nil && len(m.prof.Grid) > 0 {
		m.sjC = m.prof.survivalAt(m.j)
	}
	m.prepared = true
}

// lifeSteps is the number of decode steps, counted from the member's first
// decode step, during which its survival is above zero. Past the last point of
// the measured distribution a request is taken to finish in one more step,
// the same convention expectedRemaining and completionProb use.
func (m *trajMember) lifeSteps() int {
	if m.prepared {
		return m.lifeC
	}
	return m.computeLife()
}

func (m *trajMember) computeLife() int {
	if m.oracle > 0 {
		r := m.oracle - m.j
		if r < 1 {
			r = 1
		}
		return r
	}
	if m.prof == nil || len(m.prof.Grid) == 0 {
		return 1
	}
	last := m.prof.Grid[len(m.prof.Grid)-1]
	if m.j >= last || m.prof.survivalAt(m.j) <= 1e-9 {
		return 1
	}
	return last - m.j
}

// cond is S_x(t): the probability the member is still generating at its t-th
// decode step (t counted from its first decode step, which has t = 0).
func (m *trajMember) cond(t float64) float64 {
	if t < 0 {
		return 0
	}
	life := m.lifeSteps()
	if t >= float64(life) {
		return 0
	}
	if m.oracle > 0 || m.prof == nil || len(m.prof.Grid) == 0 {
		return 1
	}
	last := m.prof.Grid[len(m.prof.Grid)-1]
	sj := m.sjC
	if !m.prepared {
		sj = m.prof.survivalAt(m.j)
	}
	if m.j >= last || sj <= 1e-9 {
		return 1
	}
	v := survivalAtHalf(m.prof, float64(m.j)+t) / sj
	if v > 1 {
		return 1
	}
	if v < 0 {
		return 0
	}
	return v
}

// survivalAtF is survivalAt for a fractional length: the same linear
// interpolation between grid points, which a cell midpoint needs.
func survivalAtF(c *classProfile, x float64) float64 {
	if len(c.Grid) == 0 {
		return 0
	}
	if x <= float64(c.Grid[0]) {
		return c.Survival[0]
	}
	last := len(c.Grid) - 1
	if x >= float64(c.Grid[last]) {
		return c.Survival[last]
	}
	i := sort.Search(len(c.Grid), func(i int) bool { return float64(c.Grid[i]) >= x })
	lo, hi := float64(c.Grid[i-1]), float64(c.Grid[i])
	if hi == lo {
		return c.Survival[i]
	}
	w := (x - lo) / (hi - lo)
	return c.Survival[i-1]*(1-w) + c.Survival[i]*w
}

// trajInput is everything a trajectory is built from, read once per instance
// per engine status (trajInputFor) or constructed directly by the tests.
type trajInput struct {
	c0, cKv, cN, corr float64
	// preMs is the uncorrected cost of an iteration carrying `tokens` prompt
	// tokens on an otherwise idle engine (capacityModel.prefillStepMs). +Inf
	// when the table cannot answer.
	preMs func(tokens float64) float64
	chunk float64
	// pending is the queued prefill in tokens: the engine's uncomputed tokens of
	// waiting and running prefills plus the CMS local account's prompts of
	// requests dispatched since the last status (instanceFlux.pendingPrefill).
	pending float64
	// pendingRunning is the part of pending that is the engine's running
	// chunked prefills (num_uncomputed_tokens_scheduler_running_prefills);
	// it is shared among the atEngine members, and the rest of pending among
	// the other queued members the engine holds. Zero in the tests that do
	// not separate the two.
	pendingRunning float64
	members        []*trajMember
	buildMs        int64

	kvCapacity, kvPhysical, sharing float64
	// blockSize is the engine's KV block size in tokens; <= 1 means no
	// rounding (the tests that do not test rounding).
	blockSize float64
	// hiddenRunning is the part of pendingRunning that trajHiddenPrefill added
	// for final prompt chunks already scheduled (their KV blocks are already
	// allocated) but not yet executed.
	hiddenRunning float64
}

// trajDefaultBlockSize is vLLM's default KV block size on CUDA, used when the
// instance metadata does not report one.
const trajDefaultBlockSize = 16

// blk rounds a request's private KV up to whole KV blocks, in tokens. The
// prefix cache shares only whole blocks, so a request's private region starts
// at a block boundary and its private tokens occupy ceil(tokens / block)
// blocks.
func (in *trajInput) blk(tokens float64) float64 {
	if tokens <= 0 {
		return 0
	}
	if in.blockSize <= 1 {
		return tokens
	}
	return math.Ceil(tokens/in.blockSize-1e-9) * in.blockSize
}

type trajStep struct{ tokens, extra float64 }

// trajCell aggregates the steps [k0, k0+w). n and kv are the MEAN decode batch
// over those steps; np of them carry prefill, and extra is the sum over those
// of corr x (t_pre(chunk) - c0).
type trajCell struct {
	k0, w, np int
	extra     float64
	n, kv     float64
	// phys is the mean over the cell's steps of the expected PHYSICAL KV the
	// members hold privately (blocks, in tokens), without the shared base;
	// see trajectory.sharedBase and physPrefill.
	phys float64
}

// trajSample is one member's share of one cell: sw is the expected fraction of
// the cell's steps on which it decodes (overlap fraction x survival at the
// overlap's midpoint) and tmid the decode steps since its first decode step at
// that midpoint.
type trajSample struct{ sw, tmid float64 }

type trajRow struct {
	from int
	s    []trajSample
}

// trajectory is one instance's expected future, with or without q.
type trajectory struct {
	in      *trajInput
	g       trajGrid
	members []*trajMember // shared, read-only

	baseTokens, totalTokens float64
	steps                   []trajStep
	cells                   []trajCell
	cellMs, cumMs           []float64

	entry   []int // per member: global index of its first decode step
	entryMs []float64
	rows    []trajRow // per member, shared with the trajectory it was derived from

	q        *trajMember
	qEntry   int
	qEntryMs float64
	qRow     trajRow

	// classes are the distinct nominal budgets of the judged residents in
	// ascending order, and notAlive[cell*len(classes)+c] the probability that
	// no resident of class c is on the instance in that cell (q excluded).
	// Read by the gate terms of the routing loss.
	classes  []float64
	notAlive []float64

	unpredictable bool

	// The physical KV trajectory (judgment D and the routing loss's KV term).
	// segS/segE: each member's segment of the prefill queue in queue tokens
	// (both 0 for a member that is not queued); physP: the private prompt
	// tokens per request (privatePrompt); physConst: the anonymous member's
	// private KV with no request count; physA0: the private prompt blocks a
	// queued member already holds at the build instant (non-zero only for a
	// member the engine is prefilling); physTail: the queue tokens over which
	// the rest is allocated. sharedBase: the physical KV no member holds
	// privately, constant over the trajectory. qSegS/qSegE and qPhys (per
	// cell, mean over the cell's steps) are q's.
	segS, segE, physP, physConst, physA0, physTail []float64
	sharedBase                                     float64
	qSegS, qSegE                                   float64
	qPhys                                          []float64

	// suffix holds the suffix sums of steps[].extra. It is filled by the
	// builders (finishSuffix) before a trajectory is published, never lazily:
	// the trajectory without q is cached per flux and read by every candidate
	// evaluation of every decision on that flux, and a lazy fill in D() was a
	// data race once two decisions read the same cached trajectory (review
	// 2026-12-07; latent while --allow-concurrent-scheduling is off).
	suffix []float64

	// fast is the fast judgment's precomputation on a trajectory without q
	// (fluidserve_traj_fast.go), filled by trajBaseOf before the trajectory
	// is shared when --fluidserve-traj-fast is on or verify; nil otherwise.
	fast *trajFastBase
}

// finishSuffix fills the suffix sums of the prefill extras.
func (t *trajectory) finishSuffix() {
	t.suffix = make([]float64, len(t.steps)+1)
	for i := len(t.steps) - 1; i >= 0; i-- {
		t.suffix[i] = t.suffix[i+1] + t.steps[i].extra
	}
}

func (t *trajectory) stepsFor(tokens float64) int {
	if tokens <= 0 {
		return 0
	}
	return int(math.Ceil(tokens/t.in.chunk - 1e-9))
}

// extraFor is corr x (t_pre(tokens) - c0), the time a prefill-carrying step
// costs beyond a decode-only step with the same decode batch. Floored at zero:
// a step that also carries prompt tokens cannot be cheaper than the same step
// without them, and the measured table can read below c0 for very small chunks
// (it was measured on an idle engine whose fixed overhead differs from the
// decode law's intercept).
//
// A step that carries any prompt token carries a whole number of them, at least
// one, so the count is rounded up before the table is read: a fractional
// remainder below one token would otherwise reach the table as zero tokens,
// which it reads as "cannot answer" and the candidate would be refused as
// unpredictable (review 2026-12-07).
func (t *trajectory) extraFor(tokens float64) float64 {
	ex, ok := trajExtraOf(t.in, tokens)
	if !ok {
		t.unpredictable = true
	}
	return ex
}

// trajExtraOf is extraFor without the trajectory: the extra and whether the
// prefill table could answer. The fast judgment (fluidserve_traj_fast.go)
// reads it too, so both paths evaluate the same expression.
func trajExtraOf(in *trajInput, tokens float64) (float64, bool) {
	pre := in.preMs(math.Max(1, math.Ceil(tokens-1e-9)))
	if math.IsInf(pre, 0) || math.IsNaN(pre) {
		return 0, false
	}
	return in.corr * math.Max(0, pre-in.c0), true
}

func (t *trajectory) ensureCells(endStep int) {
	if endStep <= 0 {
		return
	}
	need := t.g.cellOf(endStep-1) + 1
	for len(t.cells) < need {
		k0, w := t.g.bounds(len(t.cells))
		t.cells = append(t.cells, trajCell{k0: k0, w: w})
	}
}

// contribute adds a member's expected decode load to the cells it is alive in
// and returns its row of samples.
//
// It also adds the member's expected PHYSICAL private KV while it decodes:
// per request, physBase (its private prompt plus the tokens produced before
// its first decode step) plus the tokens produced since, rounded up to whole
// blocks, weighted by the same survival as the logical KV (a request that
// finishes frees its private blocks); physConst is the anonymous member's
// count-less part. sink, when not nil, receives the same per-cell amounts
// (q's own physical KV, read by the routing loss).
//
// Two units on purpose. The logical KV (c.kv) feeds the step-time law f(k):
// attention in each decoding request reads its whole context, prefix-shared
// tokens included, so the cost follows the logical count. The physical KV
// (c.phys) is what occupies the block pool: a prefix block shared by several
// requests is stored once, and a newly generated token is never shared (one
// logical token is one physical token).
func (t *trajectory) contribute(m *trajMember, entry, life int, physBase, physConst float64,
	sink []float64) trajRow {
	return t.contributeBuf(m, entry, life, physBase, physConst, sink, nil)
}

// rowSpan is the cell range [from, to] a member's row covers (contribute);
// ok is false when the member has no row.
func (t *trajectory) rowSpan(entry, life int) (from, to int, ok bool) {
	if life <= 0 {
		return 0, 0, false
	}
	end := entry + life
	if end > trajMaxSteps {
		end = trajMaxSteps
	}
	if end <= entry {
		return 0, 0, false
	}
	return t.g.cellOf(entry), t.g.cellOf(end - 1), true
}

// contributeBuf is contribute with the row's samples placed in buf when buf
// has room for them (buildTrajectory allocates every member's row in one
// backing slice, research ticket C13: one allocation per build instead of one
// per member); otherwise they are allocated.
func (t *trajectory) contributeBuf(m *trajMember, entry, life int, physBase, physConst float64,
	sink []float64, buf []trajSample) trajRow {
	from, to, ok := t.rowSpan(entry, life)
	if !ok {
		return trajRow{}
	}
	end := entry + life
	if end > trajMaxSteps {
		end = trajMaxSteps
	}
	n := to - from + 1
	var samples []trajSample
	if len(buf) >= n {
		samples = buf[:n:n]
	} else {
		samples = make([]trajSample, n)
	}
	row := trajRow{from: from, s: samples}
	for idx := from; idx <= to; idx++ {
		k0, w := t.g.bounds(idx)
		a, b := k0, k0+w
		if a < entry {
			a = entry
		}
		if b > end {
			b = end
		}
		if b <= a {
			continue
		}
		frac := float64(b-a) / float64(w)
		tm := float64(a+b-1)/2 - float64(entry)
		sw := frac * m.cond(tm)
		row.s[idx-from] = trajSample{sw: sw, tmid: tm}
		c := &t.cells[idx]
		c.n += m.count * sw
		c.kv += sw * (m.count*(m.promptKv+float64(m.j)+tm) + m.constKv)
		ph := sw * (m.count*t.in.blk(physBase+tm) + t.in.blk(physConst))
		c.phys += ph
		if sink != nil {
			sink[idx] += ph
		}
	}
	return row
}

// physPrefill adds a queued member's private prompt blocks over its prefill
// phase, the steps before its first decode step. The engine allocates a
// request's KV blocks when it schedules each chunk of its prompt (vLLM V1
// KVCacheManager.allocate_slots in schedule()), so the member holds
//
//	full - min(full - a0, tail x (1 - phi(k)))
//
// at step k, phi(k) being the fraction of its queue segment [segS, segE) the
// steps up to and including k process: a0 at first (zero unless the engine is
// already prefilling it), growing chunk by chunk to full when its last chunk is
// scheduled. For a member not yet started tail = full and this is full x
// phi(k). A cell is read at its last prefill step: within the prefill phase the
// allocation only grows, so that is its largest value in the cell (the
// physical judgment errs on the full side). The share of the cell's steps in
// the prefill phase weights it; from the first decode step on contribute
// carries the member. No survival weight: a request cannot finish before its
// first token.
func (t *trajectory) physPrefill(segS, segE, full, a0, tail float64, entry int, sink []float64) {
	if entry <= 0 || full <= 0 {
		return
	}
	chunk := t.in.chunk
	for idx := 0; idx < len(t.cells); idx++ {
		k0, w := t.g.bounds(idx)
		if k0 >= entry {
			break
		}
		b := k0 + w
		if b > entry {
			b = entry
		}
		phi := 1.0
		if segE > segS {
			done := math.Min(segE, float64(b)*chunk) - segS
			phi = math.Min(1, math.Max(0, done/(segE-segS)))
		}
		alloc := full - math.Min(full-a0, tail*(1-phi))
		v := float64(b-k0) / float64(w) * t.in.blk(alloc)
		t.cells[idx].phys += v
		if sink != nil {
			sink[idx] += v
		}
	}
}

// privatePrompt is the private prompt tokens of one request of member m: q's
// prefill tokens (its prompt minus this instance's predicted prefix hit, at
// least one); for a preempted member the whole prompt (vLLM V1 recompute
// preemption freed its blocks, and on recompute it re-allocates prompt plus
// the tokens produced, j, which physBase adds; the registry cannot see how
// much of the prompt another resident still shares, so none is assumed); the
// placement's prompt minus predicted hit when known; otherwise the whole
// prompt.
func privatePrompt(m *trajMember) float64 {
	switch {
	case m.arrival:
		return math.Max(0, m.tokens)
	case m.queued && m.started:
		return m.promptKv
	case m.privKnown:
		return math.Min(m.promptKv, math.Max(0, m.privPrompt))
	default:
		return m.promptKv
	}
}

// buildPhysical derives each member's physical parameters and the shared base
// once the queue segments are known (buildTrajectory). The shared base is the
// engine's physical KV now minus the private blocks of the members that held
// KV at that status, floored at zero:
//
//   - a decoding member: private prompt + j, in whole blocks;
//   - a member the engine is prefilling: what of its private prompt its
//     scheduled chunks have allocated (a0, below);
//   - the anonymous remainder: its logical KV, capped at what is left (the
//     registry knows nothing of its prefix sharing, so none is assumed);
//   - none for a member that is waiting, preempted, in flight, or whose KV
//     appeared after the status (kvAfterStatus).
//
// ASSUMPTION: the shared base (prefix blocks held by more than one request, or
// by a request that has since finished) stays resident for the whole
// trajectory: no departure frees it and no arrival adds to it. A block is
// attributed to the request whose placement computed it; a later request that
// hit on it was charged only its uncached part, so the sum of private parts
// counts each block once. Two consequences err on the empty side: a departing
// request whose prompt blocks a later request still references is taken to
// free them, and a predicted prefix hit on blocks that are cached but free
// (vLLM keeps a finished request's blocks in the free queue, reusable by a
// hit) is not counted when the hit makes them used again.
func (t *trajectory) buildPhysical() {
	in := t.in
	n := len(t.members)
	t.physP = make([]float64, n)
	t.physConst = make([]float64, n)
	t.physA0 = make([]float64, n)
	t.physTail = make([]float64, n)
	// The running-prefill share that trajHiddenPrefill added is already
	// scheduled, so already allocated.
	hiddenFrac := 0.0
	if run := math.Min(math.Max(0, in.pendingRunning), math.Max(0, in.pending)); run > 0 {
		hiddenFrac = math.Min(1, math.Max(0, in.hiddenRunning)/run)
	}
	known := 0.0
	for i, m := range t.members {
		if m.anon {
			continue
		}
		t.physP[i] = privatePrompt(m)
		full := t.physP[i] + float64(m.j)
		if m.queued {
			t.physTail[i] = full
			if m.atEngine && !m.exact {
				seg := t.segE[i] - t.segS[i]
				unalloc := math.Min(full, seg*(1-hiddenFrac))
				t.physA0[i] = full - unalloc
				t.physTail[i] = seg
			}
		}
		if m.kvAfterStatus {
			continue
		}
		switch {
		case !m.queued:
			known += m.count * in.blk(full)
		case m.atEngine && !m.exact:
			known += in.blk(t.physA0[i])
		}
	}
	rest := math.Max(0, in.kvPhysical-known)
	for i, m := range t.members {
		if !m.anon {
			continue
		}
		tot := math.Min(m.count*m.promptKv+m.constKv, rest)
		held := 0.0
		if m.count > 0 {
			t.physP[i] = tot / m.count
			held = m.count * in.blk(t.physP[i])
		} else {
			t.physConst[i] = tot
			held = in.blk(tot)
		}
		rest = math.Max(0, rest-held)
	}
	t.sharedBase = rest
}

// physPeak is the peak expected physical KV of the trajectory: the shared base
// plus the largest per-cell private KV.
func (t *trajectory) physPeak() float64 {
	peak := 0.0
	for i := range t.cells {
		if t.cells[i].phys > peak {
			peak = t.cells[i].phys
		}
	}
	return t.sharedBase + peak
}

// physAt is the expected physical KV at global step k (the forecast check).
func (t *trajectory) physAt(k int) float64 {
	idx := t.g.cellOf(k)
	if idx >= len(t.cells) {
		return t.sharedBase
	}
	return t.sharedBase + t.cells[idx].phys
}

func (t *trajectory) fdec(c *trajCell) float64 {
	in := t.in
	return in.corr * (in.c0 + in.cKv*c.kv + in.cN*c.n)
}

// fNow is the decode-only step time at the composition of the decision
// instant (--fluidserve-traj-pace=now):
//
//	f_now = corr x (c0 + c_kv x KVlog_now + c_n x n_now)
//	n_now     = sum over the members, and q when present, of count
//	KVlog_now = sum over the same of count x (prompt + j) + constKv
//
// Every member that is or will be in the decode batch counts at full weight,
// whether decoding, queued, preempted or in flight: no survival decay, so no
// speed-up from expected departures. Each counts at its logical KV at its
// first decode step on this trajectory (j is the tokens produced before it:
// for a decoding request its current context, for a request that has not
// started its prompt, for a preempted one the context it will recompute and
// decode with); the anonymous remainder at its KV. No growth over the
// trajectory. The KV is the logical count, the same unit fdec reads, because
// attention in each decoding request reads its whole context.
func (t *trajectory) fNow() float64 {
	in := t.in
	n, kv := 0.0, 0.0
	add := func(m *trajMember) {
		n += m.count
		kv += m.count*(m.promptKv+float64(m.j)) + m.constKv
	}
	for _, m := range t.members {
		add(m)
	}
	if t.q != nil {
		add(t.q)
	}
	return in.corr * (in.c0 + in.cKv*kv + in.cN*n)
}

// trajPace is the decode-only step time the merged judgment, judgment C and
// the routing loss read: the forecast f(k) of each cell when !on, f for every
// step when on (--fluidserve-traj-pace=now).
type trajPace struct {
	on bool
	f  float64
}

func paceFor(t *trajectory, mode string) trajPace {
	if mode != trajPaceNow {
		return trajPace{}
	}
	return trajPace{on: true, f: t.fNow()}
}

// cellTime is the expected time of cell idx under pace p: cellMs when !on,
// w x f_now + the cell's prefill extras when on.
func (t *trajectory) cellTime(idx int, p trajPace) float64 {
	if !p.on {
		return t.cellMs[idx]
	}
	c := &t.cells[idx]
	return float64(c.w)*p.f + c.extra
}

// timeToPace is timeTo under pace p. When on it is exact per step: k x f_now
// plus the prefill extras of the steps before k.
func (t *trajectory) timeToPace(k int, p trajPace) float64 {
	if !p.on {
		return t.timeTo(k)
	}
	if k <= 0 {
		return 0
	}
	return float64(k)*p.f + t.D(0) - t.D(k)
}

// computeTimes fills the per-cell times and every member's time to its first
// token (the end of the step that completes its prompt).
func (t *trajectory) computeTimes() {
	t.cellMs = make([]float64, len(t.cells))
	t.cumMs = make([]float64, len(t.cells))
	acc := 0.0
	for i := range t.cells {
		c := &t.cells[i]
		t.cellMs[i] = float64(c.w)*t.fdec(c) + c.extra
		acc += t.cellMs[i]
		t.cumMs[i] = acc
	}
	t.entryMs = make([]float64, len(t.members))
	for i := range t.members {
		t.entryMs[i] = t.timeTo(t.entry[i])
	}
	if t.q != nil {
		t.qEntryMs = t.timeTo(t.qEntry)
	}
}

// timeTo is the expected time from the decision instant to the end of step
// k-1, i.e. to the start of step k.
func (t *trajectory) timeTo(k int) float64 {
	if k <= 0 || len(t.cells) == 0 {
		return 0
	}
	idx := t.g.cellOf(k - 1)
	if idx >= len(t.cells) {
		return t.cumMs[len(t.cumMs)-1]
	}
	k0, w := t.g.bounds(idx)
	before := 0.0
	if idx > 0 {
		before = t.cumMs[idx-1]
	}
	return before + t.cellMs[idx]*float64(k-k0)/float64(w)
}

// D is the prefill interference from global step k onwards: the sum of the
// prefill extras of the steps at or after k.
func (t *trajectory) D(k int) float64 {
	if k < 0 {
		k = 0
	}
	if k >= len(t.steps) {
		return 0
	}
	if t.suffix == nil {
		// Not built by buildTrajectory or withArrival (which always fill it);
		// compute without storing, so that a reader never writes.
		d := 0.0
		for i := k; i < len(t.steps); i++ {
			d += t.steps[i].extra
		}
		return d
	}
	return t.suffix[k]
}

func (t *trajectory) prefillTotal() float64 { return t.D(0) }

// buildTrajectory builds the trajectory of in.members, with q appended to the
// prefill queue when q is not nil. The production path builds it without q
// once per instance per engine status and adds q with withArrival; the tests
// build it with q directly to check that the two agree.
func buildTrajectory(in *trajInput, q *trajMember, g trajGrid) *trajectory {
	if in.chunk <= 0 {
		in.chunk = 8192
	}
	t := &trajectory{in: in, g: g, members: in.members}
	t.entry = make([]int, len(in.members))
	t.segS = make([]float64, len(in.members))
	t.segE = make([]float64, len(in.members))
	for _, m := range in.members {
		m.prepare()
	}
	if q != nil {
		q.prepare()
	}

	// The queue. Members the engine already holds are placed in the order
	// given (trajInputFor sorts them), each occupying its weight scaled so that
	// they sum to the engine's figure: the engine's figure is the authority on
	// HOW MUCH is queued, the registry only says WHO is queued and in which
	// order. Members with exact token counts (dispatched since the last
	// status, which the engine's figure cannot contain) follow, in the order
	// given, at their own counts.
	exactTokens := 0.0
	for _, m := range in.members {
		if m.queued && m.exact {
			exactTokens += math.Max(0, m.tokens)
		}
	}
	pending := math.Max(0, in.pending)
	partRunning := math.Min(math.Max(0, in.pendingRunning), pending)
	place := func(from, part float64, want func(*trajMember) bool) {
		sumW := 0.0
		for _, m := range in.members {
			if want(m) {
				sumW += m.weight
			}
		}
		scale := 0.0
		if sumW > 0 && part > 0 {
			scale = part / sumW
		}
		pos := from
		for _, m := range in.members {
			if want(m) {
				t.segS[m.idx] = pos
				pos += m.weight * scale
				t.segE[m.idx] = pos
				t.entry[m.idx] = t.stepsFor(pos)
			}
		}
	}
	place(0, partRunning, func(m *trajMember) bool { return m.queued && !m.exact && m.atEngine })
	place(partRunning, pending-partRunning,
		func(m *trajMember) bool { return m.queued && !m.exact && !m.atEngine })
	pos := pending
	for _, m := range in.members {
		if m.queued && m.exact {
			t.segS[m.idx] = pos
			pos += math.Max(0, m.tokens)
			t.segE[m.idx] = pos
			t.entry[m.idx] = t.stepsFor(pos)
		}
	}
	t.baseTokens = pending + exactTokens
	t.totalTokens = t.baseTokens
	if q != nil {
		t.q = q
		t.totalTokens += q.tokens
		t.qEntry = t.stepsFor(t.totalTokens)
	}

	nSteps := t.stepsFor(t.totalTokens)
	for k := 0; k < nSteps; k++ {
		tok := math.Min(in.chunk, t.totalTokens-float64(k)*in.chunk)
		t.steps = append(t.steps, trajStep{tokens: tok, extra: t.extraFor(tok)})
	}

	end := nSteps
	for i, m := range in.members {
		if e := t.entry[i] + m.lifeSteps(); e > end {
			end = e
		}
	}
	if q != nil {
		if e := t.qEntry + q.lifeSteps(); e > end {
			end = e
		}
	}
	if end > trajMaxSteps {
		end = trajMaxSteps
	}
	t.ensureCells(end)
	for k := range t.steps {
		c := &t.cells[t.g.cellOf(k)]
		c.np++
		c.extra += t.steps[k].extra
	}
	t.buildPhysical()
	t.rows = make([]trajRow, len(in.members))
	// Every member's row in one backing slice (research ticket C13: the rows
	// were one allocation per member per build, and the garbage collector's
	// marking of them cost about as much CPU as the build itself).
	nSamples := 0
	for i, m := range in.members {
		if from, to, ok := t.rowSpan(t.entry[i], m.lifeSteps()); ok {
			nSamples += to - from + 1
		}
	}
	backing := make([]trajSample, nSamples)
	for i, m := range in.members {
		t.rows[i] = t.contributeBuf(m, t.entry[i], m.lifeSteps(),
			t.physP[i]+float64(m.j), t.physConst[i], nil, backing)
		backing = backing[len(t.rows[i].s):]
		if m.queued {
			t.physPrefill(t.segS[i], t.segE[i], t.physP[i]+float64(m.j), t.physA0[i],
				t.physTail[i], t.entry[i], nil)
		}
	}
	if q != nil {
		t.qSegS, t.qSegE = t.baseTokens, t.totalTokens
		t.addArrivalPhys()
	}
	t.buildClasses()
	t.computeTimes()
	t.finishSuffix()
	return t
}

// buildClasses fills classes and notAlive from the residents (q excluded). A
// queued resident is on the instance, and therefore alive for the gate, from
// the decision instant, not only once it decodes.
func (t *trajectory) buildClasses() {
	seen := map[float64]bool{}
	for _, m := range t.members {
		if m.anon || !(m.nominalMs > 0) || math.IsInf(m.nominalMs, 0) {
			continue
		}
		if !seen[m.nominalMs] {
			seen[m.nominalMs] = true
			t.classes = append(t.classes, m.nominalMs)
		}
	}
	sort.Float64s(t.classes)
	nc := len(t.classes)
	if nc == 0 {
		return
	}
	ci := map[float64]int{}
	for i, b := range t.classes {
		ci[b] = i
	}
	t.notAlive = make([]float64, len(t.cells)*nc)
	for i := range t.notAlive {
		t.notAlive[i] = 1
	}
	for i, m := range t.members {
		c, ok := ci[m.nominalMs]
		if m.anon || !ok {
			continue
		}
		t.mulNotAlive(i, c, nc)
	}
}

// mulNotAlive multiplies member i's probability of not being alive into
// column c of notAlive (nc columns), cell by cell over its life.
func (t *trajectory) mulNotAlive(i, c, nc int) {
	m := t.members[i]
	entry, life := t.entry[i], m.lifeSteps()
	last := entry + life - 1
	if last >= trajMaxSteps {
		last = trajMaxSteps - 1
	}
	row := t.rows[i]
	for idx := 0; idx < len(t.cells) && idx <= t.g.cellOf(last); idx++ {
		k0, w := t.g.bounds(idx)
		alive := 1.0
		if k0 >= entry {
			if r := idx - row.from; k0+w <= entry+life && r >= 0 && r < len(row.s) {
				// The whole cell is inside the member's life, so its row
				// sample is the survival at this same midpoint; reuse it
				// rather than interpolating the profile a second time.
				alive = row.s[r].sw
			} else {
				alive = m.cond(float64(k0) + float64(w-1)/2 - float64(entry))
			}
		}
		t.notAlive[idx*nc+c] *= 1 - alive
	}
}

// withArrival is the trajectory with q appended to the prefill queue, derived
// from a trajectory built without q.
//
// It is exact, not an approximation, and the reason is the step index. Every
// resident is ahead of q in the first-come first-served queue, so q changes
// neither when any resident starts decoding nor how many tokens it has
// produced by global step k; S_x as a function of k is the same with and
// without q. What q changes is (1) the prefill extra of the step its first
// tokens share with the queue's last partial chunk and of the steps after it,
// (2) its own decode load from its first decode step on, and (3) the step
// TIMES, and with them every member's time to its first token. All three are
// recomputed here; the residents' rows are reused.
func (b *trajectory) withArrival(q *trajMember) *trajectory {
	t := &trajectory{
		in: b.in, g: b.g, members: b.members, entry: b.entry, rows: b.rows,
		classes: b.classes, notAlive: b.notAlive, unpredictable: b.unpredictable,
		baseTokens: b.baseTokens, q: q,
		segS: b.segS, segE: b.segE, physP: b.physP, physConst: b.physConst,
		physA0: b.physA0, physTail: b.physTail, sharedBase: b.sharedBase,
	}
	q.prepare()
	t.cells = append([]trajCell(nil), b.cells...)
	t.steps = append([]trajStep(nil), b.steps...)
	t.totalTokens = b.totalTokens + q.tokens
	chunk := b.in.chunk
	nOld, nNew := len(b.steps), t.stepsFor(t.totalTokens)
	first := int(math.Floor(b.totalTokens/chunk + 1e-9))
	if first > nOld {
		first = nOld
	}
	for k := first; k < nNew; k++ {
		tok := math.Min(chunk, t.totalTokens-float64(k)*chunk)
		ex := t.extraFor(tok)
		if k < nOld {
			t.cells[t.g.cellOf(k)].extra += ex - t.steps[k].extra
			t.steps[k] = trajStep{tokens: tok, extra: ex}
			continue
		}
		t.steps = append(t.steps, trajStep{tokens: tok, extra: ex})
		t.ensureCells(k + 1)
		c := &t.cells[t.g.cellOf(k)]
		c.np++
		c.extra += ex
	}
	t.qEntry = nNew
	life := q.lifeSteps()
	end := t.qEntry + life
	if end > trajMaxSteps {
		end = trajMaxSteps
	}
	t.ensureCells(end)
	t.qSegS, t.qSegE = b.totalTokens, t.totalTokens
	t.addArrivalPhys()
	t.computeTimes()
	t.finishSuffix()
	return t
}

// addArrivalPhys adds q's decode load and its physical private KV: its prefill
// tokens' blocks allocated chunk by chunk over its queue segment, then its
// prompt plus the tokens it produces over its survival. qPhys keeps q's own
// per-cell amounts for the routing loss. The cells must already cover q's life.
func (t *trajectory) addArrivalPhys() {
	q := t.q
	t.qPhys = make([]float64, len(t.cells))
	full := privatePrompt(q) + float64(q.j)
	t.qRow = t.contribute(q, t.qEntry, q.lifeSteps(), full, 0, t.qPhys)
	t.physPrefill(t.qSegS, t.qSegE, full, 0, full, t.qEntry, t.qPhys)
}

// notAliveAt reads the gate table, which the trajectory with q shares with
// the one without it; a cell past its end has no resident alive.
func (t *trajectory) notAliveAt(idx, c int) float64 {
	nc := len(t.classes)
	if idx*nc+c >= len(t.notAlive) {
		return 1
	}
	return t.notAlive[idx*nc+c]
}

// gateTerms returns, for cell idx and an arriving request with budget bq that
// is alive in that cell:
//
//	invGate   E[1 / (gate - corr c0)]: the gate is the tightest budget among
//	          the alive residents and q, so it is bq unless a tighter class is
//	          alive. Classes are independent across requests: a class is alive
//	          with probability 1 - prod over its residents of (1 - S_y).
//	gateCost  the fraction of the instance's per-step capacity for request
//	          work lost because q holds the gate: the probability that no
//	          resident with a budget at or below bq is alive, times, over the
//	          looser class c that would otherwise set the gate, the relative
//	          drop from its capacity (1 - corr c0 / B_c) to q's
//	          (1 - corr c0 / bq). Zero when no other resident is alive.
func (t *trajectory) gateTerms(idx int, bq float64) (invGate, gateCost float64) {
	in := t.in
	floor := in.corr * in.c0
	inv := func(b float64) float64 { return 1 / math.Max(b-floor, trajGateFloorMs) }
	capOf := func(b float64) float64 { return 1 - floor/b }
	rem := 1.0
	for c, bc := range t.classes {
		if bc >= bq {
			break
		}
		a := 1 - t.notAliveAt(idx, c)
		invGate += rem * a * inv(bc)
		rem *= 1 - a
	}
	invGate += rem * inv(bq)

	pNone := 1.0
	for c, bc := range t.classes {
		if bc > bq {
			break
		}
		pNone *= t.notAliveAt(idx, c)
	}
	if pNone <= 0 {
		return invGate, 0
	}
	capQ := capOf(bq)
	rem2 := 1.0
	g := 0.0
	for c, bc := range t.classes {
		if bc <= bq {
			continue
		}
		a := 1 - t.notAliveAt(idx, c)
		capC := capOf(bc)
		ratio := 0.0
		if capC > 0 {
			ratio = math.Min(1, math.Max(0, (capC-capQ)/capC))
		}
		g += rem2 * a * ratio
		rem2 *= 1 - a
	}
	return invGate, pNone * g
}

// trajParams are the per-decision inputs of the judgments.
type trajParams struct {
	slack, deadline string
	waitedMs        float64
	ttftMs          float64 // q's first-token budget, 0 when none
	isE2E           bool
	delayBoundMs    float64
	// pace is --fluidserve-traj-pace (forecast or now; "" is forecast).
	pace string
	// trace: collect the trace record of the tightest and of the binding
	// judged request (--fluidserve-traj-trace-file). Read nowhere else.
	trace bool
	// prefillRaw is q's prompt minus this instance's prefix hit, before the
	// prefill-fraction calibration: the KV q newly holds and the stock memory
	// test's addend (the same quantity v0.62's stock test reads).
	prefillRaw float64
}

// trajVerdict is the outcome on one candidate.
type trajVerdict struct {
	feasible bool
	// Which judgments refused. failB is the cumulative check in "all" mode;
	// failM the merged judgment (modes merged and merged-cap).
	failA, failB, failC, failD, failStock, failM, unpredictable bool
	// failN: judgment N (mode slack-now). bindN is the first member that
	// failed it, bindNKind its kind (trajBindKind, or "q") and bindNCond the
	// condition that failed ("prefill" when condition 1 failed, whether or not
	// condition 2 did too; else "pace").
	failN                       bool
	bindN, bindNKind, bindNCond string
	// judgedResidents counts the residents (q not included) the active slack
	// mode judged; unachievableResidents those of them excluded as
	// unachievable (modes merged, merged-cap, slack-now), and qUnachievable
	// whether q was.
	judgedResidents, unachievableResidents int
	qUnachievable                          bool
	// traceMin and traceBind are filled only with trajParams.trace, in modes
	// merged, merged-cap and slack-now: the judged member with the smallest
	// margin (among those not excluded; an excluded one only when every judged
	// member was excluded), and the member that bound the refusal of M or N.
	traceMin, traceBind *trajTraceMember
	traceExcluded       *trajTraceMember // working slot of noteTrace; nil once judged
	// bBaseFail: judgment B (or M) already failed for some resident WITHOUT q,
	// so the instance is closed to every arrival until that resident finishes.
	bBaseFail    bool
	lateExcluded int
	// Modes merged / merged-cap: unachievable counts the members (q included)
	// whose required pace p_x is below the empty-instance step and that were
	// therefore excluded, and unachievableTiers their tiers. bindM is the first
	// member that failed M, bindMKind its kind (trajBindKind, or "q") and
	// bindMBehind whether its required pace was below its nominal budget
	// (p_x < TBT_x: it is behind and catching up).
	unachievable      int
	unachievableTiers []int
	bindM, bindMKind  string
	bindMBehind       bool
	firstTokenMs      float64
	// stepNowMs is f_now of the trajectory with q under
	// --fluidserve-traj-pace=now, 0 under forecast (informational).
	stepNowMs float64
	// peakKv is the peak expected LOGICAL KV (informational: the step-time
	// law's quantity). peakPhysKv is judgment D's quantity, the peak expected
	// PHYSICAL KV with q (shared base included), and poolKv the physical pool
	// it is compared against (kvCapacity; +Inf when unknown).
	peakKv     float64
	peakPhysKv float64
	poolKv     float64
	// Routing loss in instance-milliseconds and its parts.
	loss, kvUse, gpuUse, prefillUse, decodeUse, gateUse float64
	bindA, bindB                                        string
	// bindAKind says what kind of resident bindA is: "decoding",
	// "queued_unstarted" (in the prefill queue, not yet producing tokens) or
	// "preempted". Under rule 2b a queued request that has not started has
	// zero slack by definition, so the share of A refusals bound by such a
	// request is the quantity to watch in the shadow run (review 2026-12-07).
	bindAKind string
}

// trajBindKind classifies a resident for bindAKind.
func trajBindKind(m *trajMember) string {
	switch {
	case !m.queued:
		return "decoding"
	case m.started:
		return "preempted"
	default:
		return "queued_unstarted"
	}
}

func (v *trajVerdict) failed() []string {
	var out []string
	if v.unpredictable {
		out = append(out, "unpredictable")
	}
	if v.failA {
		out = append(out, "A")
	}
	if v.failB {
		out = append(out, "B")
	}
	if v.failC {
		out = append(out, "C")
	}
	if v.failM {
		out = append(out, "M")
	}
	if v.failN {
		out = append(out, "N")
	}
	if v.failD {
		out = append(out, "D")
	}
	if v.failStock {
		out = append(out, "stock")
	}
	return out
}

// slackAtEntry is a member's accumulated slack at its first decode step in
// trajectory t (at the decision instant for a request already decoding).
//
// For a request already decoding it is the registry's figure. For a queued
// request that has not started, rule 2b gives zero by definition (its first
// token is its reference), and rule 2a gives what is left of arrival + TTFT
// when its first token arrives. A preempted request keeps losing slack while
// it waits to recompute.
func slackAtEntry(t *trajectory, m *trajMember, entryMs float64, deadline string) float64 {
	return slackAtEntryS(m, m.slackFirstNow, m.slackArrivalNow, entryMs, deadline)
}

// slackAtEntryS is slackAtEntry with the member's two slacks now given
// explicitly (sFirst for rule 2b, sArrival for rule 2a): the status-refresh
// mode reads them from the decision's refresh rather than from the member.
func slackAtEntryS(m *trajMember, sFirst, sArrival, entryMs float64, deadline string) float64 {
	first := deadline != trajDeadlineArrival
	switch {
	case m.arrival:
		if first {
			return 0
		}
		return sArrival - entryMs
	case !m.queued:
		if first {
			return sFirst
		}
		return sArrival
	case !m.started:
		if first {
			return 0
		}
		return sArrival - entryMs
	default:
		if first {
			return sFirst - entryMs
		}
		return sArrival - entryMs
	}
}

// meanOK is judgment B for one member on trajectory t: the expected mean step
// time over the member's life is within cap. decodeOnly leaves out the
// prefill-carrying steps (mode prefill, where judgment A covers them);
// otherwise they are included (mode none). Returns the expected remaining
// tokens as well, which mode none needs for the allowance.
func meanOK(t *trajectory, row trajRow, capMs float64, decodeOnly bool) (bool, float64) {
	num, den, tokens := 0.0, 0.0, 0.0
	for i, s := range row.s {
		if s.sw <= 0 {
			continue
		}
		c := &t.cells[row.from+i]
		tokens += s.sw * float64(c.w)
		if decodeOnly {
			wt := s.sw * float64(c.w-c.np)
			num += wt * t.fdec(c)
			den += wt
		} else {
			num += s.sw * (float64(c.w)*t.fdec(c) + c.extra)
			den += s.sw * float64(c.w)
		}
	}
	if den <= 0 {
		return true, tokens
	}
	return num <= capMs*den+trajEps, tokens
}

func expectedTokens(row trajRow, t *trajectory) float64 {
	tok := 0.0
	for i, s := range row.s {
		tok += s.sw * float64(t.cells[row.from+i].w)
	}
	return tok
}

// cumulativeOK is mode all: s + sum_{t<=k} S(t) (TBT - f(t)) >= 0 at every
// cell boundary, prefill-carrying steps included.
func cumulativeOK(t *trajectory, row trajRow, s, tbt float64) bool {
	if math.IsInf(s, 1) {
		return true
	}
	run := s
	if run < -trajEps {
		return false
	}
	for i, smp := range row.s {
		if smp.sw <= 0 {
			continue
		}
		c := &t.cells[row.from+i]
		run += smp.sw * (float64(c.w)*tbt - (float64(c.w)*t.fdec(c) + c.extra))
		if run < -trajEps {
			return false
		}
	}
	return true
}

// mergedSums returns, for one member's row on trajectory t, its expected
// remaining tokens R = sum S_x and the expected time to produce them
// T = sum S_x (f + extra), prefill-carrying steps included: the tokens and the
// numerator of meanOK with decodeOnly = false.
func mergedSums(t *trajectory, row trajRow) (r, tm float64) {
	for i, s := range row.s {
		if s.sw <= 0 {
			continue
		}
		c := &t.cells[row.from+i]
		r += s.sw * float64(c.w)
		tm += s.sw * (float64(c.w)*t.fdec(c) + c.extra)
	}
	return r, tm
}

// mergedSumsPace is mergedSums under pace p: with p.on the decode-only step
// time of every cell is f_now, x's own survival still weighting its tokens.
func mergedSumsPace(t *trajectory, row trajRow, p trajPace) (r, tm float64) {
	if !p.on {
		return mergedSums(t, row)
	}
	for i, s := range row.s {
		if s.sw <= 0 {
			continue
		}
		c := &t.cells[row.from+i]
		r += s.sw * float64(c.w)
		tm += s.sw * (float64(c.w)*p.f + c.extra)
	}
	return r, tm
}

// Outcomes of the merged judgment for one member.
const (
	mergedPass         = iota // T <= B, or nothing left to judge
	mergedFail                // T > B
	mergedUnachievable        // p = B / R below the empty-instance step: excluded
)

// mergedJudge is the merged judgment for one member: R and T from mergedSums,
// slack s at its first decode step, nominal budget tbt, empty-instance step
// floor (corr x c0). capSlack is mode merged-cap (positive slack not usable).
// Returns the outcome and the required pace p = B / R.
//
// A slack that cannot be measured (+Inf: no first-token budget, or a request
// scored end to end) is taken as zero, i.e. the request is held to its nominal
// budget, as mode none does; letting it pass unconditionally would exempt such
// requests from every pace check.
func mergedJudge(r, tm, s, tbt, floor float64, capSlack bool) (int, float64) {
	if r <= 0 {
		return mergedPass, tbt
	}
	if math.IsInf(s, 0) || math.IsNaN(s) {
		s = 0
	}
	if capSlack {
		s = math.Min(s, 0)
	}
	b := r*tbt + s
	pace := b / r
	if pace < floor-trajEps {
		return mergedUnachievable, pace
	}
	if tm > b+trajEps {
		return mergedFail, pace
	}
	return mergedPass, pace
}

// slackNowResult is judgment N for one member (mode slack-now).
type slackNowResult struct {
	out  int    // mergedPass, mergedFail or mergedUnachievable
	cond string // on mergedFail: "prefill" (condition 1 failed) or "pace"
	// p is the required pace TBT + min(s - D(q), 0) / R. marginPrefill is
	// max(s, 0) - D(q) in ms (+Inf when q adds no delay, the condition then
	// holding whatever the slack); marginPace is R (p - f) in ms, the time
	// left on x's remaining tokens at the step time f.
	p, marginPrefill, marginPace float64
}

// slackNowJudge is judgment N for one member: r its expected remaining
// tokens, s its slack at its first decode step, dQ and dB the prefill extra
// from its first decode step to the end of the prefill queue with and without
// q, f the decode-only step time now, tbt its nominal budget and floor the
// empty-instance step (corr x c0). See trajSlackNow.
func slackNowJudge(r, s, dQ, dB, f, tbt, floor float64) slackNowResult {
	if r <= 0 {
		return slackNowResult{out: mergedPass, p: tbt, marginPrefill: math.Inf(1), marginPace: math.Inf(1)}
	}
	if math.IsInf(s, 0) || math.IsNaN(s) {
		s = 0
	}
	res := slackNowResult{p: tbt + math.Min(s-dQ, 0)/r}
	res.marginPace = r * (res.p - f)
	res.marginPrefill = math.Inf(1)
	if dQ-dB > trajEps {
		res.marginPrefill = math.Max(s, 0) - dQ
	}
	if res.p < floor-trajEps {
		res.out = mergedUnachievable
		return res
	}
	prefillOK := res.marginPrefill >= -trajEps
	paceOK := f <= res.p+trajEps
	switch {
	case !prefillOK:
		res.out, res.cond = mergedFail, "prefill"
	case !paceOK:
		res.out, res.cond = mergedFail, "pace"
	default:
		res.out = mergedPass
	}
	return res
}

func judged(m *trajMember) bool {
	return !m.anon && m.nominalMs > 0 && !math.IsInf(m.nominalMs, 0)
}

// judgeTrajectory makes judgments A-D and the stock memory test for q on one
// instance, and computes the routing loss. base is the trajectory without q,
// tq the one with it.
func judgeTrajectory(base, tq *trajectory, prm trajParams) trajVerdict {
	// --fluidserve-traj-pace: under now the merged judgment, judgment C and
	// the routing loss read f_now of each trajectory (the base composition for
	// the trajectory without q) instead of f(k); entry times follow.
	paceMode := prm.pace
	slackNow := prm.slack == trajSlackNow
	if slackNow {
		// slack-now is defined against the step time now
		// (normaliseTrajConfig refuses it with forecast); a direct caller that
		// leaves the pace unset gets the same judgment.
		paceMode = trajPaceNow
	}
	pq, pb := paceFor(tq, paceMode), paceFor(base, paceMode)
	qEntryMs := tq.timeToPace(tq.qEntry, pq)
	v := trajVerdict{firstTokenMs: qEntryMs, stepNowMs: pq.f}
	q := tq.q
	if tq.unpredictable {
		v.unpredictable = true
	}

	merged := prm.slack == trajSlackMerged || prm.slack == trajSlackMergedCap
	capSlack := prm.slack == trajSlackMergedCap
	floor := tq.in.corr * tq.in.c0

	// The residents.
	for i, m := range tq.members {
		if !judged(m) {
			continue
		}
		v.judgedResidents++
		entry := base.entry[i]
		sBase := slackAtEntry(base, m, base.entryMs[i], prm.deadline)
		if slackNow {
			sQ := slackAtEntry(tq, m, tq.timeToPace(tq.entry[i], pq), prm.deadline)
			row := tq.rows[i]
			r, _ := mergedSumsPace(tq, row, pq)
			dQ, dB := tq.D(entry), base.D(entry)
			res := slackNowJudge(r, sQ, dQ, dB, pq.f, m.nominalMs, floor)
			if prm.trace {
				v.noteTrace(res.record(m, trajBindKind(m), sQ, dQ, dB, r, pq.f), res.out == mergedFail && !v.failN)
			}
			switch res.out {
			case mergedUnachievable:
				v.unachievable++
				v.unachievableResidents++
				v.unachievableTiers = append(v.unachievableTiers, m.tier)
			case mergedFail:
				if !v.failN {
					v.bindN = m.id
					v.bindNKind = trajBindKind(m)
					v.bindNCond = res.cond
				}
				v.failN = true
				// Without q: no delay is added, so only the pace condition at
				// the base composition can fail.
				sB := slackAtEntry(base, m, base.timeToPace(entry, pb), prm.deadline)
				if rb := slackNowJudge(r, sB, dB, dB, pb.f, m.nominalMs, floor); rb.out == mergedFail {
					v.bBaseFail = true
				}
			}
			continue
		}
		if merged {
			// The merged judgment replaces the late-request exclusion with the
			// unachievable-pace exclusion inside mergedJudge.
			sQ := slackAtEntry(tq, m, tq.timeToPace(tq.entry[i], pq), prm.deadline)
			row := tq.rows[i]
			r, tm := mergedSumsPace(tq, row, pq)
			out, pace := mergedJudge(r, tm, sQ, m.nominalMs, floor, capSlack)
			if prm.trace {
				v.noteTrace(mergedRecord(m, trajBindKind(m), out, r, tm, sQ, pace, tq.D(entry), base.D(entry),
					capSlack), out == mergedFail && !v.failM)
			}
			switch out {
			case mergedUnachievable:
				v.unachievable++
				v.unachievableResidents++
				v.unachievableTiers = append(v.unachievableTiers, m.tier)
			case mergedFail:
				if !v.failM {
					v.bindM = m.id
					v.bindMKind = trajBindKind(m)
					v.bindMBehind = pace < m.nominalMs-trajEps
				}
				v.failM = true
				// The rows are shared, so R is the same without q; T is not.
				rb, tb := mergedSumsPace(base, row, pb)
				if pb.on {
					sBase = slackAtEntry(base, m, base.timeToPace(entry, pb), prm.deadline)
				}
				if ob, _ := mergedJudge(rb, tb, sBase, m.nominalMs, floor, capSlack); ob == mergedFail {
					v.bBaseFail = true
				}
			}
			continue
		}
		// Step 0: excluded if already late on the trajectory without q.
		if !math.IsInf(sBase, 1) && sBase < base.D(entry)-trajEps {
			// Already late: the queue ahead of q alone delays this request past
			// its slack, so the prefill-interference test (A, or the prefill part
			// of the cumulative and mean checks) cannot protect it any more and is
			// skipped. Its pace is still protected: judgment B holds it to its
			// nominal per-token budget over its life on the decode-only steps, in
			// every slack mode. Dropping it from B as well (the first version)
			// made admission easier the longer the queue grew, because a longer
			// queue makes more residents late (review finding 21, user decision
			// 2026-12-08).
			v.lateExcluded++
			if ok, _ := meanOK(tq, tq.rows[i], m.nominalMs, true); !ok {
				if !v.failB {
					v.bindB = m.id
				}
				v.failB = true
				if ok, _ := meanOK(base, tq.rows[i], m.nominalMs, true); !ok {
					v.bBaseFail = true
				}
			}
			continue
		}
		sQ := slackAtEntry(tq, m, tq.entryMs[i], prm.deadline)
		row := tq.rows[i]
		switch prm.slack {
		case trajSlackAll:
			if !cumulativeOK(tq, row, sQ, m.nominalMs) {
				if !v.failB {
					v.bindB = m.id
				}
				v.failB = true
				if !cumulativeOK(base, row, sBase, m.nominalMs) {
					v.bBaseFail = true
				}
			}
		case trajSlackNone:
			capMs := m.nominalMs
			if r := expectedTokens(row, tq); r > 0 && !math.IsInf(sQ, 1) {
				capMs = math.Min(m.nominalMs, m.nominalMs+sQ/r)
			}
			if ok, _ := meanOK(tq, row, capMs, false); !ok {
				if !v.failB {
					v.bindB = m.id
				}
				v.failB = true
				capB := m.nominalMs
				if r := expectedTokens(row, base); r > 0 && !math.IsInf(sBase, 1) {
					capB = math.Min(m.nominalMs, m.nominalMs+sBase/r)
				}
				if ok, _ := meanOK(base, row, capB, false); !ok {
					v.bBaseFail = true
				}
			}
		default: // trajSlackPrefill
			if !math.IsInf(sQ, 1) && sQ < tq.D(entry)-trajEps {
				if !v.failA {
					v.bindA = m.id
					v.bindAKind = trajBindKind(m)
				}
				v.failA = true
			}
			if ok, _ := meanOK(tq, row, m.nominalMs, true); !ok {
				if !v.failB {
					v.bindB = m.id
				}
				v.failB = true
				if ok, _ := meanOK(base, row, m.nominalMs, true); !ok {
					v.bBaseFail = true
				}
			}
		}
	}

	// q itself under slack-now: condition 2 only, with its own slack at its
	// entry and D = 0 (its own prefill is judgment C's).
	if slackNow && judged(q) {
		sQ := slackAtEntry(tq, q, qEntryMs, prm.deadline)
		r, _ := mergedSumsPace(tq, tq.qRow, pq)
		res := slackNowJudge(r, sQ, 0, 0, pq.f, q.nominalMs, floor)
		if prm.trace {
			v.noteTrace(res.record(q, "q", sQ, 0, 0, r, pq.f), res.out == mergedFail && !v.failN)
		}
		switch res.out {
		case mergedUnachievable:
			v.unachievable++
			v.qUnachievable = true
			v.unachievableTiers = append(v.unachievableTiers, q.tier)
		case mergedFail:
			if !v.failN {
				v.bindN = q.id
				v.bindNKind = "q"
				v.bindNCond = res.cond
			}
			v.failN = true
		}
	}

	// q itself under the merged judgment, with its own slack at its entry.
	if merged && judged(q) {
		sQ := slackAtEntry(tq, q, qEntryMs, prm.deadline)
		r, tm := mergedSumsPace(tq, tq.qRow, pq)
		out, pace := mergedJudge(r, tm, sQ, q.nominalMs, floor, capSlack)
		if prm.trace {
			v.noteTrace(mergedRecord(q, "q", out, r, tm, sQ, pace, 0, 0, capSlack), out == mergedFail && !v.failM)
		}
		switch out {
		case mergedUnachievable:
			v.unachievable++
			v.qUnachievable = true
			v.unachievableTiers = append(v.unachievableTiers, q.tier)
		case mergedFail:
			if !v.failM {
				v.bindM = q.id
				v.bindMKind = "q"
				v.bindMBehind = pace < q.nominalMs-trajEps
			}
			v.failM = true
		}
	}

	// q itself: judgment B (or its replacement), never A and never late.
	if !merged && !slackNow && judged(q) {
		sQ := slackAtEntry(tq, q, tq.qEntryMs, prm.deadline)
		ok := true
		switch prm.slack {
		case trajSlackAll:
			ok = cumulativeOK(tq, tq.qRow, sQ, q.nominalMs)
		case trajSlackNone:
			capMs := q.nominalMs
			if r := expectedTokens(tq.qRow, tq); r > 0 && !math.IsInf(sQ, 1) {
				capMs = math.Min(q.nominalMs, q.nominalMs+sQ/r)
			}
			ok, _ = meanOK(tq, tq.qRow, capMs, false)
		default:
			ok, _ = meanOK(tq, tq.qRow, q.nominalMs, true)
		}
		if !ok {
			if !v.failB {
				v.bindB = q.id
			}
			v.failB = true
		}
	}

	// C: q's first token.
	if !prm.isE2E && prm.ttftMs > 0 {
		if prm.waitedMs+qEntryMs+prm.delayBoundMs > prm.ttftMs+trajEps {
			v.failC = true
		}
	}

	// D: the peak expected PHYSICAL KV with q against the physical pool, plus
	// the v0.62 test on the KV held now.
	//
	// Until 2026-12-09 this compared the peak expected LOGICAL KV against
	// kvCapacity / sharing, sharing being physical / logical measured now. Two
	// defects (user decision 2026-12-09, "do it the exact way"): the division
	// let all future growth use headroom inflated by 1 / sharing, although a
	// newly generated token is never prefix-shared and costs one physical
	// token; and a queued request's KV counted only from its first decode
	// step, while the engine allocates its prompt blocks as its chunks are
	// scheduled. The physical trajectory (buildPhysical, physPrefill,
	// contribute) fixes both: the shared base stays as measured, each
	// request's private blocks are counted from the step its prefill chunks
	// are scheduled, grow by one token per decode step, and are freed with
	// its survival. No safety factor: the capacity is the engine's pool.
	in := tq.in
	for i := range tq.cells {
		if tq.cells[i].kv > v.peakKv {
			v.peakKv = tq.cells[i].kv
		}
	}
	v.peakPhysKv = tq.physPeak()
	v.poolKv = math.Inf(1)
	if in.kvCapacity > 0 {
		v.poolKv = in.kvCapacity
		if v.peakPhysKv > v.poolKv+trajEps {
			v.failD = true
		}
		// The queued prefill of the trajectory without q: the engine's figure
		// plus the requests dispatched since the last status at their charged
		// tokens (v0.62 reads the CMS local account's whole prompts here).
		if in.kvPhysical+base.baseTokens+prm.prefillRaw > in.kvCapacity {
			v.failStock = true
		}
	}

	v.feasible = !v.unpredictable && !v.failA && !v.failB && !v.failC && !v.failD && !v.failStock && !v.failM &&
		!v.failN
	if prm.trace && v.traceMin == nil {
		v.traceMin = v.traceExcluded
	}
	v.traceExcluded = nil
	trajLoss(base, tq, prm, pq, &v)
	return v
}

// trajLoss is the routing loss of D3 section 3, in instance-milliseconds:
//
//	KV use        sum_k phys_q(k) f(k) / kvCapacity: q's expected private
//	              PHYSICAL KV at step k (its prefill tokens' blocks from the
//	              step their chunks are scheduled, then prompt_q - hit + t
//	              over its survival S_q(t), in whole blocks; trajectory.qPhys)
//	              over the physical pool, the same units and the same pool as
//	              judgment D (research ticket C10: until 2026-12-09 this term
//	              divided by the physical pool while D compared logical KV
//	              against the pool over the sharing ratio, and it began only
//	              at q's first decode step)
//	GPU-time use  (a) the prefill time q adds (its prefill extras, which with
//	                  a shared last chunk is the difference of the two
//	                  trajectories' prefill extras)
//	            + (b) sum_t S_q(t) corr (c_n + c_kv (prompt_q - hit + t))
//	                  x E[1 / (gate(t) - corr c0)] x f(t): q's share of the
//	                  per-step time available for request work under the gate
//	            + (c) the gate cost: sum_t S_q(t) x gateCost(t) x f(t)
//
// loss = max(KV use, GPU-time use). f(t) is the step time of the trajectory
// with q (under --fluidserve-traj-pace=now, f_now plus the prefill extras:
// cellTime with pace p). The two uses are commensurable without a weight because both are the
// time for which q occupies the whole of one of the instance's two resources.
func trajLoss(base, tq *trajectory, prm trajParams, p trajPace, v *trajVerdict) {
	q := tq.q
	in := tq.in
	v.prefillUse = math.Max(0, tq.prefillTotal()-base.prefillTotal())
	bq := q.nominalMs
	gateOK := bq > 0 && !math.IsInf(bq, 0)
	newKv := math.Max(0, prm.prefillRaw)
	if in.kvCapacity > 0 {
		// qPhys is the mean over each cell's steps, cellMs the cell's whole
		// time, so their product is the cell's token-milliseconds.
		for idx, ph := range tq.qPhys {
			if ph > 0 && idx < len(tq.cellMs) {
				v.kvUse += ph * tq.cellTime(idx, p) / in.kvCapacity
			}
		}
	}
	for i, s := range tq.qRow.s {
		if s.sw <= 0 {
			continue
		}
		idx := tq.qRow.from + i
		c := &tq.cells[idx]
		fcell := tq.cellTime(idx, p) / float64(c.w)
		wsw := s.sw * float64(c.w)
		if gateOK {
			invGate, gateCost := tq.gateTerms(idx, bq)
			own := in.corr * (in.cN + in.cKv*(newKv+s.tmid))
			v.decodeUse += wsw * own * invGate * fcell
			v.gateUse += wsw * gateCost * fcell
		}
	}
	v.gpuUse = v.prefillUse + v.decodeUse + v.gateUse
	v.loss = math.Max(v.kvUse, v.gpuUse)
}

// trajEngineView reads the engine-side figures the trajectory needs from one
// status (buildFlux calls it only when the trajectory or its shadow is on, so
// the v0.62 path computes nothing more). See the instanceFlux fields for why
// each is what it is.
func (p *fluidserveDispatchPolicy) trajEngineView(f *instanceFlux, st *cms.InstanceStatus,
	view *cms.InstanceView) {
	f.kvEngine = float64(st.SchedulerRunningToDecodeTokensNum + st.NumTokensLoadingRequests)
	f.nEngine = float64(st.SchedulerRunningToDecodeRequestsNum + st.NumLoadingRequests)
	f.enginePending = math.Max(0, float64(st.NumUncomputedTokensAllWaitingPrefills+
		st.NumUncomputedTokensSchedulerRunningPrefills))
	f.engineRunningPending = math.Max(0, float64(st.NumUncomputedTokensSchedulerRunningPrefills))
	f.statusTsMs = st.TimestampMs
	if view == nil {
		return
	}
	f.localPending = math.Max(0, float64(view.NumUncomputedTokensInflightDispatchPrefillRequests))
	for id, acc := range view.RequestLocalAccount {
		if acc != nil && !acc.FoundInCMS {
			if f.inflight == nil {
				f.inflight = map[string]bool{}
			}
			f.inflight[id] = true
		}
	}
}

// trajInputFor reads one instance's state into a trajectory input.
//
// Each registry request is put in one of five places, which is where the
// scheduler's view and the engine's are reconciled (review 2026-12-07):
//
//	decoding     the registry has seen it produce tokens and the engine does
//	             not list it as waiting: in the decode batch.
//	preempted    seen producing tokens, now listed as waiting: queued, started.
//	at engine    not yet seen producing tokens, not waiting, not in flight:
//	             the engine holds it in its running list (a chunked prefill,
//	             or a request already decoding whose first token the registry
//	             has not seen yet). Queued, and also inside the engine's
//	             running decode counters, from which it is subtracted.
//	waiting      not yet seen producing tokens and listed as waiting: queued.
//	in flight    dispatched since the last status (the CMS local account has
//	             not found it in the engine): queued at exact tokens, the
//	             prompt minus the predicted prefix hit its placement recorded.
//
// Queue order is vLLM V1's: the running list is served before the waiting
// queue, and preempted requests are at the head of the waiting queue
// (scheduler.py; BLIS engines/vllm/core/sched/scheduler.go 757-866 and
// 1244-1257). Among several preempted requests vLLM serves the most recently
// preempted first; the registry cannot tell preemption order, so they are
// ordered by dispatch time.
func (p *fluidserveDispatchPolicy) trajInputFor(f *instanceFlux, nowMs int64) *trajInput {
	c0, cKv, cN, corr := p.paceCoefficients(f.id)
	in := &trajInput{
		c0: c0, cKv: cKv, cN: cN, corr: corr,
		preMs:          p.capacity.prefillStepMs,
		chunk:          f.chunk,
		pending:        f.enginePending,
		buildMs:        nowMs,
		pendingRunning: f.engineRunningPending,
		kvCapacity:     f.kvCapacity, kvPhysical: f.kvPhysical, sharing: f.sharing,
		blockSize: f.blockSize,
	}
	var decoding, queued []*trajMember
	kvReg, nReg := 0.0, 0.0
	kvAtEngine, nAtEngine := 0.0, 0.0
	// lastChunkAtEngine sums, over the members at the engine without a first
	// token, the size of their final prompt chunk at the charged prefill
	// (trajHiddenPrefill below).
	lastChunkAtEngine := 0.0
	inflightPrompt := 0.0
	// Prompt weights of members a report has moved to the decode batch since
	// the status, by where the status had them (report mode only).
	movedWaiting, movedRunning := 0.0, 0.0
	// Progress per member: the registry's estimate, or under
	// --fluidserve-progress-source=report the gateway's last report
	// (fluidserve_progress.go). The lookup is skipped entirely on a scheduler
	// that holds no report and decides on the estimate.
	//
	// Every member's progress record and completion flag are read under one
	// acquisition of each tracker's lock (research ticket C13: one acquisition
	// per member and tracker before).
	ids := make([]string, len(f.live))
	for i := range f.live {
		ids[i] = f.live[i].id
	}
	completed := make([]bool, len(ids))
	Residency().CompletedMany(ids, completed)
	recs := make([]progressRecord, len(ids))
	recOK := make([]bool, len(ids))
	haveReports := Progress().getMany(ids, recs, recOK) > 0
	// Per-member telemetry counters are summed here and published once per
	// build (research ticket C13): the same totals, one registry lookup per
	// counter instead of one per member.
	tally := &trajTally{}
	defer tally.flush()
	for i := range f.live {
		r := &f.live[i]
		if completed[i] {
			// Research ticket B8 (2026-12-11): f.live is the registry's view
			// at the last status of this instance, and a request whose
			// completion notice arrived since is still in it until the next
			// status (up to one pull interval, 0.5 s). The completion also
			// dropped its progress record, so under report mode it read as a
			// request that had not started, with the slack arrival + TTFT -
			// now: seconds below zero for a request that ran its whole life.
			// Judged, it closed the instance to every arrival until the next
			// status (in SIM-13, 24 % of the refusals of judgment N), and as a
			// queued member it also added a phantom prefill chunk
			// (trajHiddenPrefill). It is finished, so it is not a member. If
			// the status still counted it in the running batch, that share
			// stays in the anonymous remainder below until the next status,
			// as for any record the registry has already retired.
			tally.add("scheduler_fluidserve_traj_completed_skipped_total", f.id, 1)
			continue
		}
		pg := p.trajProgressWith(f.id, r, nowMs, haveReports, recs[i], recOK[i], tally)
		m := p.trajMemberOf(r, pg)
		switch {
		case pg.fromReport:
			// Under --fluidserve-progress-source=report with a first-token
			// report. The report can be newer than the engine status the other
			// facts here come from (the status is up to one pull interval old,
			// the first-token report a few ms), so the status's view of the
			// request is used only where the report does not contradict it.
			// See trajReportedPlacement.
			switch trajReportedPlacement(f, r, pg) {
			case trajReportedPreempted:
				m.queued, m.started = true, true
				m.weight = m.promptKv + float64(m.j)
				queued = append(queued, m)
			case trajReportedInFlight:
				// Not in the status at all: its prompt is in the CMS local
				// account (f.localPending), not in the engine's counters.
				decoding = append(decoding, m)
				m.kvAfterStatus = true
				inflightPrompt += m.promptKv
				trajNoteAfterStatus(tally, f.id, "in_flight")
			case trajReportedWasWaiting:
				// Waiting at the status, decoding since: its prompt is in the
				// engine's waiting-prefill figure, and it is not in the
				// running decode counters.
				decoding = append(decoding, m)
				m.kvAfterStatus = true
				movedWaiting += m.promptKv
				trajNoteAfterStatus(tally, f.id, "waiting")
			case trajReportedWasPrefilling:
				// In the running list at the status, still computing its
				// prompt: in the running counters (subtracted as before),
				// and its uncomputed prompt in the running-prefill figure.
				decoding = append(decoding, m)
				kvReg += m.promptKv + float64(m.j)
				nReg++
				movedRunning += m.promptKv
				trajNoteAfterStatus(tally, f.id, "running_prefill")
			default:
				decoding = append(decoding, m)
				kvReg += m.promptKv + float64(m.j)
				nReg++
			}
		case pg.decoding && !r.waiting:
			decoding = append(decoding, m)
			kvReg += m.promptKv + float64(m.j)
			nReg++
		case pg.decoding && r.waiting:
			// Preempted (vLLM V1 recompute preemption frees its KV and puts
			// it back at the FRONT of the waiting queue, scheduler.py
			// _preempt_request / waiting.prepend_request): it recomputes
			// prompt plus everything produced so far, less whatever of it is
			// still in the prefix cache, which the registry cannot see.
			m.queued, m.started = true, true
			m.weight = m.promptKv + float64(m.j)
			queued = append(queued, m)
		case f.inflight[r.id]:
			trajMakeInFlight(m, r)
			inflightPrompt += m.promptKv
			queued = append(queued, m)
		case r.waiting:
			m.queued = true
			m.j = 0
			m.weight = m.promptKv
			queued = append(queued, m)
		default:
			m.queued, m.atEngine = true, true
			m.j = 0
			m.weight = m.promptKv
			kvAtEngine += m.promptKv
			nAtEngine++
			if p.cfg.progressSource == progressSourceReport {
				// Without a first-token report the request has not produced
				// a token, so a prompt the engine shows as fully scheduled is
				// in a batch not yet executed (trajHiddenPrefill). The
				// estimate mode cannot tell that from a registry lagging a
				// request that already decodes, and is left as it was.
				lastChunkAtEngine += trajLastChunk(r.chargedPrefill, in.chunk)
			}
			queued = append(queued, m)
		}
	}
	rank := func(m *trajMember) int {
		switch {
		case m.atEngine:
			return 0
		case m.started:
			return 1
		case m.exact:
			return 3
		default:
			return 2
		}
	}
	sort.SliceStable(queued, func(a, b int) bool {
		if ra, rb := rank(queued[a]), rank(queued[b]); ra != rb {
			return ra < rb
		}
		if queued[a].dispatchedMs != queued[b].dispatchedMs {
			return queued[a].dispatchedMs < queued[b].dispatchedMs
		}
		return queued[a].id < queued[b].id
	})
	in.members = append(decoding, queued...)
	if movedWaiting > 0 || movedRunning > 0 {
		trajRemoveMovedPending(in, queued, movedWaiting, movedRunning)
	}
	// After the removal, which shares out the engine's own figures only.
	trajHiddenPrefill(in, lastChunkAtEngine)
	// In-flight requests this registry does not know (another scheduler's, or
	// a record already retired) stay in the queue at the local account's whole
	// prompt, since nothing better is known about them.
	if rest := f.localPending - inflightPrompt; rest > 0 {
		in.pending += rest
	}

	// The engine's running decode batch beyond what the registry can attribute
	// to a request: requests this scheduler did not place, or the registry's
	// token count running behind the engine's (its progress j is inferred from
	// the step counter). The registry requests at the engine but still queued
	// here are inside the running counters (with their whole prompt) and are
	// subtracted, since they are already queued members. Carried as one
	// anonymous member that decays with the longest-tailed class distribution
	// from j = 0, which over- rather than under-states how long it stays;
	// never judged, never a gate holder.
	nA := math.Max(0, f.nEngine-nReg-nAtEngine)
	kvA := math.Max(0, f.kvEngine-kvReg-kvAtEngine)
	if nA > 0 || kvA > 0 {
		var prof *classProfile
		if p.lengths != nil {
			prof = p.lengths.fallback
		}
		a := &trajMember{id: "(anon)", anon: true, count: nA, prof: prof,
			slackFirstNow: math.Inf(1), slackArrivalNow: math.Inf(1)}
		if nA > 0 {
			a.promptKv = kvA / nA
		} else {
			a.constKv = kvA
		}
		in.members = append(in.members, a)
	}
	for i, m := range in.members {
		m.idx = i
	}
	return in
}

// trajMemberOf is the trajectory member of one registry request before
// trajInputFor places it (decoding, queued, in flight, ...): identity, class,
// prompt, progress j and slacks from pg, and the absolute quantities the
// status-refresh mode recomputes the slacks from.
func (p *fluidserveDispatchPolicy) trajMemberOf(r *liveRequest, pg trajProgress) *trajMember {
	var prof *classProfile
	if p.lengths != nil {
		prof = p.lengths.forTier(r.tier)
	}
	return &trajMember{
		id: r.id, tier: r.tier, nominalMs: r.nominalMs,
		promptKv: float64(r.promptTokens), j: pg.j, count: 1, prof: prof,
		oracle: r.oracleTokens, dispatchedMs: r.dispatchedMs,
		slackFirstNow: pg.slackFirst, slackArrivalNow: pg.slackArrival,
		privPrompt: r.chargedPrefill, privKnown: true,
		hasLive: true, lvArrivalMs: r.arrivalMs, lvTtftMs: r.ttftMs, lvPerTokMs: r.perTokMs,
		lvE2E: r.budgetE2E,
	}
}

// trajMakeInFlight makes m an in-flight member (dispatched since the last
// engine status): queued after everything the engine holds, at exact prefill
// tokens, the prompt minus the predicted prefix hit its placement recorded.
// trajInputFor's in-flight branch and the status-refresh promotion
// (fluidserve_traj_status.go) both use it, so a promoted placement is the
// member a rebuild would have made.
func trajMakeInFlight(m *trajMember, r *liveRequest) {
	m.queued, m.exact = true, true
	m.j = 0
	m.tokens = math.Max(1, math.Ceil(r.chargedPrefill-1e-9))
}

// Where a member with a first-token report goes (trajInputFor, report mode).
const (
	trajReportedDecoding      = iota // decoding at the status too
	trajReportedPreempted            // decoding before the status, waiting at it
	trajReportedInFlight             // dispatched since the status
	trajReportedWasWaiting           // waiting at the status, first token after it
	trajReportedWasPrefilling        // running prefill at the status, first token after it
)

// trajReportedPlacement classifies a member whose first token has been
// reported (pg.fromReport) against the engine status of the flux.
//
// r.waiting is the waiting set of the status stamped f.statusTsMs; the
// first-token report is usually newer. A request listed waiting is therefore
// taken as preempted (vLLM V1 recompute preemption) only when its first token
// is older than the status: it had produced tokens and the status then showed
// it back in the waiting queue. When the first token is at or after the status
// time, the status simply predates it: the request left the waiting queue,
// was scheduled and produced its first token after the status was written
// (review state mismatch S5), and it is decoding and holds its KV.
//
// Whatever the status said, a request decoding now leaves a stale copy of its
// prompt in the queued-prefill figures of that status: in the CMS local
// account when it was in flight, in the engine's waiting prefills when it was
// waiting, in the engine's running prefills when it was in the running list
// without its first token. The caller removes those copies (inflightPrompt and
// trajRemoveMovedPending), and adds to the running-counter subtraction only the
// requests the status counted there.
//
// Both clocks are the scheduler's in the simulator (the host adds the same
// epoch to status timestamps and first-token times); in deployment the status
// timestamp is the engine pod's clock and the first-token time the gateway
// pod's, and their skew shifts this comparison by the same amount.
func trajReportedPlacement(f *instanceFlux, r *liveRequest, pg trajProgress) int {
	afterStatus := pg.firstTokenMs >= f.statusTsMs
	switch {
	case f.inflight[r.id]:
		return trajReportedInFlight
	case r.waiting && !afterStatus:
		return trajReportedPreempted
	case r.waiting:
		return trajReportedWasWaiting
	case afterStatus:
		return trajReportedWasPrefilling
	default:
		return trajReportedDecoding
	}
}

// trajNoteAfterStatus counts, per trajectory build, the members a first-token
// report moved into the decode batch against the status:
// scheduler_fluidserve_traj_progress_after_status_total{instance, at_status}.
func trajNoteAfterStatus(tally *trajTally, instance, atStatus string) {
	tally.add2("scheduler_fluidserve_traj_progress_after_status_total", instance, "at_status", atStatus, 1)
}

// trajHiddenBatches is how many scheduled batches can be in flight at an engine
// status: under vLLM V1 async scheduling the batch executing and the next one,
// already scheduled (the status is pushed after schedule()).
const trajHiddenBatches = 2

// trajLastChunk is the size of the final chunk of a prompt of `charged`
// uncomputed tokens cut into chunks of `chunk`: the part of it that can be
// scheduled but not yet executed when an engine status is taken.
func trajLastChunk(charged, chunk float64) float64 {
	if charged <= 0 || chunk <= 0 {
		return 0
	}
	return charged - chunk*math.Max(0, math.Ceil(charged/chunk-1e-9)-1)
}

// trajHiddenPrefill adds to the queued prefill the prompt tokens the engine
// status cannot show (step-forecast investigation 2026-12-08).
//
// vLLM V1 advances num_computed_tokens when it SCHEDULES a chunk, and the
// status collector counts a running request's uncomputed prompt only while
// num_computed_tokens < num_prompt_tokens (status_collector.py:266-305; BLIS
// sim/llumnixstatus/status.go updateRunning). A request whose final chunk is
// scheduled but has not executed yet therefore appears in neither
// num_uncomputed_tokens_* figure and is counted as a running decode, while the
// step carrying that chunk is the one the engine is executing (or executes
// next). Before this, such a request was an at-engine member placed at a zero
// share of a zero running-prefill figure: its chunk cost nothing, the step
// that took hundreds of milliseconds was forecast as a decode-only step, and
// the trajectory ran short by the prefill share of engine time (SIM-10 stage
// 1: 14 % on the three instances with long prompts, 3 % on the chat
// instance, with the decode law within 3 % on prefill-free intervals).
//
// The registry knows which members are at the engine without a first token
// but not which of them the figure covers (a request still mid-prompt is in
// it), so the running-prefill figure is taken as max(engine figure, the sum of
// the members' final chunks at their charged prefill), bounded by the batches
// that can be in flight. The max undercounts when hidden and visible members
// coexist, never double counts a visible member, and leaves an instance whose
// figure already covers its members unchanged.
func trajHiddenPrefill(in *trajInput, lastChunks float64) {
	if lastChunks <= 0 || in.chunk <= 0 {
		return
	}
	hidden := math.Min(lastChunks, trajHiddenBatches*in.chunk)
	if extra := hidden - in.pendingRunning; extra > 0 {
		in.pendingRunning += extra
		in.pending += extra
		in.hiddenRunning += extra
	}
}

// trajRemoveMovedPending takes out of the engine's queued-prefill figures the
// share of the members that were queued at the status and are decoding now.
// The engine reports only totals, so the share is the one buildTrajectory's
// placement would have given them: in.pendingRunning is shared among the
// at-engine members by prompt weight, the rest of in.pending among the other
// non-exact queued members by weight; a moved member's part of each pool is
// its prompt over the pool's weight with it included.
func trajRemoveMovedPending(in *trajInput, queued []*trajMember, movedWaiting, movedRunning float64) {
	wRun, wWait := movedRunning, movedWaiting
	for _, m := range queued {
		if m.exact {
			continue
		}
		if m.atEngine {
			wRun += m.weight
		} else {
			wWait += m.weight
		}
	}
	run := math.Max(0, math.Min(in.pendingRunning, in.pending))
	wait := math.Max(0, in.pending-run)
	subRun, subWait := 0.0, 0.0
	if wRun > 0 {
		subRun = run * movedRunning / wRun
	}
	if wWait > 0 {
		subWait = wait * movedWaiting / wWait
	}
	in.pendingRunning = math.Max(0, in.pendingRunning-subRun)
	in.pending = math.Max(0, in.pending-subRun-subWait)
}

// trajBaseOf returns the instance's trajectory without q, built once per flux
// (one engine status and one dispatch version), and under
// --fluidserve-progress-source=report rebuilt as well whenever a progress
// report has changed the tracker since it was built.
//
// Why the extra rebuild. The flux cache key (fluidserve.go flux) is the engine
// step and this scheduler's dispatch version; a /progress report changes
// neither, so without it a first-token report 50 ms after a status would reach
// no decision until the next status pull (500 ms) or the next placement on the
// instance, and the members' slacks, computed at the build instant, would be
// reused unchanged at every later decision, larger than the truth by the time
// since the build. Rebuilding only the trajectory (not the flux) keeps every
// v0.62 figure, which the flux carries, exactly as it was. The version is the
// tracker's, not per instance, so a report anywhere rebuilds every instance's
// trajectory at its next use; with reports every interval per active request
// the staleness of the slacks is bounded by the report interval and the time
// between decisions, not by the status interval. The estimate mode keeps the
// per-flux build (its inputs change only with the flux).
//
// scheduler_fluidserve_traj_base_age_ms_total / _base_uses_total{instance}
// record, per use, how old the trajectory is at the decision.
//
// That is --fluidserve-traj-base-refresh=event (the default). Under status the
// base is kept per instance rather than per flux, rebuilt only at a new engine
// status or instance count, with placements appended and slacks re-read at
// each decision (trajBaseStatus, fluidserve_traj_status.go); a decision there
// goes through trajDecisionBase, which also returns the slack refresh.
func (p *fluidserveDispatchPolicy) trajBaseOf(f *instanceFlux, nowMs int64) *trajectory {
	if p.cfg.trajBaseRefresh == trajBaseRefreshStatus {
		base, _ := p.trajBaseStatus(f, nowMs)
		return base
	}
	slot := trajSlotOf(f)
	slot.mu.Lock()
	defer slot.mu.Unlock()
	reportMode := p.cfg.progressSource == progressSourceReport
	var progVer uint64
	if reportMode {
		progVer = Progress().version()
		if slot.base != nil && slot.progVer != progVer {
			slot.base = nil
		}
	}
	if slot.base != nil {
		p.trajNoteBaseUse(f.id, nowMs, slot.buildMs)
	}
	if slot.base == nil {
		slot.base = p.trajBuildBase(f, nowMs, "event")
		slot.buildMs, slot.progVer = nowMs, progVer
	}
	return slot.base
}

// trajBuildBase builds the instance's trajectory without q from its current
// flux (with the fast judgment's precomputation when that is on), counts the
// build in scheduler_fluidserve_traj_base_builds_total{instance, cause}, and
// publishes the per-build gauges and the forecast record.
func (p *fluidserveDispatchPolicy) trajBuildBase(f *instanceFlux, nowMs int64, cause string) *trajectory {
	base := p.trajBuildFrom(f, p.trajInputFor(f, nowMs), cause)
	p.trajForecastNote(f, base)
	return base
}

// trajBuildFrom is trajBuildBase from a given input, without the forecast
// record (the status mode builds its core from the input without the
// in-flight members and records the forecast of the base with them).
func (p *fluidserveDispatchPolicy) trajBuildFrom(f *instanceFlux, in *trajInput, cause string) *trajectory {
	base := buildTrajectory(in, nil, trajDefaultGrid)
	if p.cfg.trajFast == trajFastOn || p.cfg.trajFast == trajFastVerify {
		base.fast = newTrajFastBase(base)
	}
	metrics.Counter("scheduler_fluidserve_traj_base_builds_total",
		metrics.Labels{{Name: "instance", Value: f.id}, {Name: "cause", Value: cause}}).Inc()
	metrics.Counter("scheduler_fluidserve_traj_base_uses_total",
		metrics.Labels{{Name: "instance", Value: f.id}}).Inc()
	trajBuildGauges(f.id, base)
	return base
}

// trajBuildGauges publishes the per-build gauges of a base trajectory.
func trajBuildGauges(id string, base *trajectory) {
	lbl := metrics.Labels{{Name: "instance", Value: id}}
	nq, anon := 0, 0.0
	for _, m := range base.members {
		if m.queued {
			nq++
		}
		if m.anon {
			anon = m.count
		}
	}
	metrics.Gauge("scheduler_fluidserve_traj_queued_members", lbl).Set(float64(nq))
	metrics.Gauge("scheduler_fluidserve_traj_anon_requests", lbl).Set(anon)
	metrics.Gauge("scheduler_fluidserve_traj_prefill_segment_ms", lbl).
		Set(base.timeTo(len(base.steps)))
	// f_now of the composition at this build (--fluidserve-traj-pace=now's
	// step time without q), recorded under either pace for comparison with
	// the forecast step times.
	metrics.Gauge("scheduler_fluidserve_traj_step_now_ms", lbl).Set(base.fNow())
}

// trajForecastRec is one instance's trajectory as of one engine status.
type trajForecastRec struct {
	stepID, statusTsMs int64
	version            uint64
	base               *trajectory
}

// trajForecastNote compares the trajectory built at the previous engine status
// with what the current status reports, which D3 section 7 item 2 asks the
// shadow phase to measure (review 2026-12-07: only the first-token residual
// was recorded). Over the Δ engine steps between the two statuses it records
// the predicted elapsed time (timeTo(Δ)) against the elapsed time between the
// two status timestamps, and the predicted expected KV at step Δ against the
// running decode KV the current status reports. The prediction has no future
// arrivals in it by design, so placements made on the instance in between are
// a known part of the residual; the label clean=true marks intervals with no
// placement on the instance, where the residual is the trajectory's own error.
// Published as sums so that a run's mean residual is sum / samples. The
// trajectory kept is the one built from the FIRST flux of a status, before any
// placement made under that status.
func (p *fluidserveDispatchPolicy) trajForecastNote(f *instanceFlux, base *trajectory) {
	version := p.registry.version(f.id)
	p.trajFcMu.Lock()
	defer p.trajFcMu.Unlock()
	if p.trajFc == nil {
		p.trajFc = map[string]trajForecastRec{}
	}
	prev, ok := p.trajFc[f.id]
	if ok && f.stepID == prev.stepID {
		return
	}
	p.trajFc[f.id] = trajForecastRec{stepID: f.stepID, statusTsMs: f.statusTsMs,
		version: version, base: base}
	if !ok || f.stepID < prev.stepID || prev.base == nil {
		return
	}
	d := int(f.stepID - prev.stepID)
	elapsed := float64(f.statusTsMs - prev.statusTsMs)
	if d <= 0 || elapsed <= 0 || len(prev.base.cells) == 0 ||
		prev.base.g.cellOf(d-1) >= len(prev.base.cells) {
		return
	}
	predMs := prev.base.timeTo(d)
	predKv := 0.0
	if idx := prev.base.g.cellOf(d); idx < len(prev.base.cells) {
		predKv = prev.base.cells[idx].kv
	}
	// The physical prediction (judgment D's quantity) against the physical KV
	// the current status reports (num_used_gpu_tokens).
	predPhys := prev.base.physAt(d)
	lbl := metrics.Labels{{Name: "instance", Value: f.id},
		{Name: "clean", Value: strconv.FormatBool(version == prev.version)}}
	metrics.Counter("scheduler_fluidserve_traj_forecast_samples_total", lbl).Inc()
	metrics.Counter("scheduler_fluidserve_traj_forecast_steps_total", lbl).Add(d)
	metrics.Counter("scheduler_fluidserve_traj_forecast_predicted_ms_total", lbl).Add(int(predMs + 0.5))
	metrics.Counter("scheduler_fluidserve_traj_forecast_observed_ms_total", lbl).Add(int(elapsed + 0.5))
	metrics.Counter("scheduler_fluidserve_traj_forecast_predicted_kv_total", lbl).Add(int(predKv + 0.5))
	metrics.Counter("scheduler_fluidserve_traj_forecast_observed_kv_total", lbl).Add(int(f.kvEngine + 0.5))
	metrics.Counter("scheduler_fluidserve_traj_forecast_predicted_physical_kv_total", lbl).Add(int(predPhys + 0.5))
	metrics.Counter("scheduler_fluidserve_traj_forecast_observed_physical_kv_total", lbl).Add(int(f.kvPhysical + 0.5))
}

// trajSlot is the per-flux cache of the trajectory without q.
type trajSlot struct {
	mu   sync.Mutex
	base *trajectory
	// buildMs is the decision instant base was built at; progVer the progress
	// tracker's version then (report mode only).
	buildMs int64
	progVer uint64
	// liveIdx maps a request id to its index in the flux's live view, built on
	// first use by --fluidserve-traj-base-refresh=status under the estimate
	// progress source (trajLiveFor).
	liveIdx map[string]int
}

var trajSlotInit sync.Mutex

// trajSlotOf returns the flux's trajectory slot, creating it for a flux built
// outside buildFlux (tests).
func trajSlotOf(f *instanceFlux) *trajSlot {
	trajSlotInit.Lock()
	defer trajSlotInit.Unlock()
	if f.traj == nil {
		f.traj = &trajSlot{}
	}
	return f.traj
}

// trajArrivalFor builds q for one candidate.
func (p *fluidserveDispatchPolicy) trajArrivalFor(req *fluidserveRequest, c *candidate) *trajMember {
	var prof *classProfile
	if p.lengths != nil {
		prof = p.lengths.forTier(req.tier)
	}
	slackArrival := math.Inf(1)
	if req.ttftSloMs > 0 && !req.isE2E {
		slackArrival = req.ttftSloMs - float64(req.nowMs-req.arrivedMs)
	}
	return &trajMember{
		id: req.id, tier: req.tier, nominalMs: req.nominalMs,
		promptKv: float64(req.promptTokens), count: 1, prof: prof,
		oracle: req.oracleTokens, queued: true, arrival: true,
		// The prompt minus the predicted prefix hit, in whole tokens: the same
		// unit as the engine's queued figure and the in-flight members ahead
		// of q. Not the v0.62 calibrated charge (prefillCharge = this x
		// prefillFractionOf(), a time-derived factor clamped to [0.25, 4]
		// that absorbs v0.62's own decode-model error): scaling only q's
		// tokens by it would make q's prefill up to four times larger or
		// smaller than the queue ahead of it in the same trajectory (review
		// 2026-12-07). Time-model error is left to corr and to judgment C's
		// residual, which is measured against this estimator.
		//
		// At least one token: vLLM recomputes the last prompt token even on a
		// complete prefix hit, so a request always passes through the prefill
		// queue and its first token always waits for the queue ahead of it
		// (B6: the v0.62 estimate returned 0 ms for a wholly resident prompt).
		tokens:          math.Max(1, math.Ceil(c.prefillRaw-1e-9)),
		slackFirstNow:   0,
		slackArrivalNow: slackArrival,
	}
}

// trajDelayBound is judgment C's batch-delay correction: the measured residual
// between the trajectory's first-token estimate and the realised time, as a
// one-sided bound, or the fixed first-token margin before enough is measured.
func (p *fluidserveDispatchPolicy) trajDelayBound(id string) float64 {
	if b, n := p.registry.TrajDelayBound(id, p.cfg.zSafety); n >= fsMinPlacementDelaySamples {
		return b
	}
	return p.cfg.ttftSafetyMs
}

// trajJudgeCandidates computes the trajectory verdict on every candidate. With
// --fluidserve-trajectory it replaces each candidate's feasibility and drops
// the usage-threshold charge from the sort; with --fluidserve-traj-shadow it
// only records the verdicts (trajShadowChoice, called after the class pin and
// the instance cap, reads them). With both off it returns at once.
func (p *fluidserveDispatchPolicy) trajJudgeCandidates(cands []candidate, req *fluidserveRequest) {
	if !p.cfg.trajectory && !p.cfg.trajShadow {
		return
	}
	prmBase := trajParams{
		slack:    p.trajSlackMode(),
		deadline: p.trajDeadlineMode(),
		pace:     p.trajPaceMode(),
		trace:    p.trajTrace != nil,
		waitedMs: float64(req.nowMs - req.arrivedMs),
		ttftMs:   req.ttftSloMs,
		isE2E:    req.isE2E,
	}
	tier := strconv.Itoa(req.tier)
	nFeasible := 0
	fastMode := p.cfg.trajFast
	useFast := (fastMode == trajFastOn || fastMode == trajFastVerify) && trajFastApplies(prmBase)
	for i := range cands {
		c := &cands[i]
		f := c.flux
		// lv is the decision's refresh of the residents' slacks and
		// completions under --fluidserve-traj-base-refresh=status, nil
		// otherwise (fluidserve_traj_status.go).
		base, lv := p.trajDecisionBase(f, req.nowMs)
		q := p.trajArrivalFor(req, c)
		prm := prmBase
		prm.delayBoundMs = p.trajDelayBound(f.id)
		prm.prefillRaw = c.prefillRaw
		// --fluidserve-traj-fast: on = the fast judgment replaces withArrival +
		// judgeTrajectory where it applies; verify = both, the slow verdict
		// used and every differing field counted.
		var tq *trajectory
		var info trajFastInfo
		judgedFast := false
		if useFast {
			fb := base.fast
			if fb == nil {
				// A base built before the flag took effect, or outside
				// trajBaseOf: precompute for this candidate only.
				fb = newTrajFastBase(base)
			}
			if vf, inf, ok := judgeFastLive(fb, q, prm, lv); ok {
				if fastMode == trajFastOn {
					c.traj, info, judgedFast = vf, inf, true
				} else {
					view := base.withLive(lv)
					tq = view.withArrival(q)
					c.traj = judgeTrajectory(view, tq, prm)
					info, judgedFast = trajInfoOf(tq), true
					trajFastCompare(&c.traj, &vf, req.id, f.id)
				}
			}
		}
		if !judgedFast {
			view := base.withLive(lv)
			tq = view.withArrival(q)
			c.traj = judgeTrajectory(view, tq, prm)
			info = trajInfoOf(tq)
		}
		trajLiveRelease(lv)
		c.trajOn = true
		if prm.trace && tq != nil {
			p.trajTraceNote(req, f.id, q, tq, prm, &c.traj)
		}
		if c.traj.feasible {
			nFeasible++
		}
		// Per-candidate series through resolved handles (trajCounter,
		// trajGauge): the same series as metrics.Counter / metrics.Gauge.
		trajGauge("scheduler_fluidserve_traj_late_residents", "instance", f.id).Set(float64(c.traj.lateExcluded))
		// Judgment D's two sides at this decision: the peak expected physical
		// KV with q and the physical pool.
		trajGauge("scheduler_fluidserve_traj_peak_physical_kv", "instance", f.id).Set(c.traj.peakPhysKv)
		if !math.IsInf(c.traj.poolKv, 0) {
			trajGauge("scheduler_fluidserve_traj_pool_physical_kv", "instance", f.id).Set(c.traj.poolKv)
		}
		trajGauge("scheduler_fluidserve_traj_shared_base_kv", "instance", f.id).Set(base.sharedBase)
		if c.traj.lateExcluded > 0 {
			trajCounter("scheduler_fluidserve_traj_late_excluded_total").Add(c.traj.lateExcluded)
		}
		failed := c.traj.failed()
		for _, r := range failed {
			trajCounter("scheduler_fluidserve_traj_refusals_total", "judgment", r, "tier", tier).Inc()
		}
		if len(failed) == 1 {
			trajCounter("scheduler_fluidserve_traj_sole_refusals_total", "judgment", failed[0], "tier", tier).Inc()
		}
		if c.traj.failA {
			trajCounter("scheduler_fluidserve_traj_a_bind_total", "kind", c.traj.bindAKind, "tier", tier).Inc()
		}
		if c.traj.failM {
			pace := "on_or_ahead"
			if c.traj.bindMBehind {
				pace = "behind"
			}
			trajCounter("scheduler_fluidserve_traj_m_bind_total", "kind", c.traj.bindMKind, "pace", pace,
				"tier", tier).Inc()
		}
		if prm.slack == trajSlackMerged || prm.slack == trajSlackMergedCap || prm.slack == trajSlackNow {
			trajGauge("scheduler_fluidserve_traj_unachievable_residents", "instance", f.id).
				Set(float64(c.traj.unachievable))
			for _, ut := range c.traj.unachievableTiers {
				trajCounter("scheduler_fluidserve_traj_unachievable_total", "tier", strconv.Itoa(ut)).Inc()
			}
		}
		if c.traj.failN {
			trajCounter("scheduler_fluidserve_traj_n_bind_total", "kind", c.traj.bindNKind, "cond", c.traj.bindNCond,
				"tier", tier).Inc()
		}
		if (c.traj.failB || c.traj.failM || c.traj.failN) && c.traj.bBaseFail {
			trajCounter("scheduler_fluidserve_traj_b_base_fail_total", "tier", tier).Inc()
		}
		if klog.V(5).Enabled() {
			klog.V(5).Infof("FluidServe traj request %s (tier %d, prompt %d, charge %.0f, waited %.0fms) on %s: "+
				"feasible=%v failed=%v late=%d first=%.1fms(+%.1f bound, ttft %.0f) D=%.1fms(base %.1f) "+
				"peakPhysKv=%.0f/%.0f (shared %.0f, logical peak %.0f) loss=%.2f (kv %.2f, gpu %.2f = pre %.2f + dec %.2f + gate %.2f) "+
				"bindA=%s(%s) bindB=%s bindM=%s(%s, behind=%v) bindN=%s(%s, %s) unachievable=%d members=%d steps=%d cells=%d mode=%s/%s",
				req.id, req.tier, req.promptTokens, q.tokens, prm.waitedMs, f.id,
				c.traj.feasible, failed, c.traj.lateExcluded, c.traj.firstTokenMs, prm.delayBoundMs,
				prm.ttftMs, info.prefillTotal, base.prefillTotal(), c.traj.peakPhysKv, c.traj.poolKv,
				base.sharedBase, c.traj.peakKv,
				c.traj.loss, c.traj.kvUse, c.traj.gpuUse, c.traj.prefillUse, c.traj.decodeUse,
				c.traj.gateUse, c.traj.bindA, c.traj.bindAKind, c.traj.bindB, c.traj.bindM, c.traj.bindMKind,
				c.traj.bindMBehind, c.traj.bindN, c.traj.bindNKind, c.traj.bindNCond, c.traj.unachievable, len(base.members), info.steps,
				info.cells, prm.slack, prm.deadline)
		}
	}
	mode := "decide"
	if p.cfg.trajShadow {
		mode = "shadow"
	}
	outcome := "some_feasible"
	if nFeasible == 0 {
		outcome = "none_feasible"
	}
	metrics.Counter("scheduler_fluidserve_traj_decisions_total",
		metrics.Labels{{Name: "mode", Value: mode}, {Name: "outcome", Value: outcome}}).Inc()
	metrics.Counter("scheduler_fluidserve_traj_feasible_instances_sum_total", metrics.Labels{}).Add(nFeasible)
	metrics.Gauge("scheduler_fluidserve_traj_feasible_instances", metrics.Labels{}).Set(float64(nFeasible))
	if m, n := p.registry.TrajDelayMean(); n > 0 {
		metrics.Gauge("scheduler_fluidserve_traj_first_token_residual_mean_ms", metrics.Labels{}).Set(m)
		metrics.Gauge("scheduler_fluidserve_traj_first_token_residual_samples", metrics.Labels{}).Set(float64(n))
	}

	if p.cfg.trajectory {
		for i := range cands {
			cands[i].feasible = cands[i].traj.feasible
			// The usage-threshold charge is a tie-break inside sortCandidates;
			// it must not order anything on this path.
			cands[i].priceCharge = 0
		}
	}
}

// trajShadowChoice returns, in shadow mode, the instance the trajectory path
// would have routed to ("" for none), from the candidates left after the class
// pin and the instance cap -- the same list the deciding mode chooses from, so
// that an instance the deciding mode could never pick is not reported as its
// choice (review 2026-12-07). Neither filter reads feasibility, so the list is
// the one the deciding mode would see. Returns "" when the shadow is off.
func (p *fluidserveDispatchPolicy) trajShadowChoice(cands []candidate) string {
	if !p.cfg.trajShadow {
		return ""
	}
	cp := make([]candidate, len(cands))
	copy(cp, cands)
	for i := range cp {
		cp[i].feasible = cp[i].traj.feasible
		cp[i].priceCharge = 0
	}
	sortCandidates(cp, p.affinityWeight(), p.cfg.affinityMetric)
	p.trajRankAlways(cp)
	if len(cp) == 0 || !cp[0].feasible {
		return ""
	}
	return cp[0].flux.id
}

// trajRank re-orders the feasible prefix of an already sorted candidate list
// by capacity loss when the trajectory path decides with loss routing.
func (p *fluidserveDispatchPolicy) trajRank(cands []candidate) {
	if !p.cfg.trajectory {
		return
	}
	p.trajRankAlways(cands)
}

func (p *fluidserveDispatchPolicy) trajRankAlways(cands []candidate) {
	if p.trajRoutingMode() != trajRoutingLoss {
		return
	}
	n := 0
	for n < len(cands) && cands[n].feasible {
		n++
	}
	// Ties: the same session's previous instance is not available -- the
	// scheduling request carries no session id (pkg/types/scheduling_request.go)
	// and nothing in this policy tracks one -- so the instance id decides. A
	// shared prefix is already inside the loss through the prefix hit.
	sort.SliceStable(cands[:n], func(a, b int) bool {
		if cands[a].traj.loss != cands[b].traj.loss {
			return cands[a].traj.loss < cands[b].traj.loss
		}
		return trajIDLess(cands[a].flux.id, cands[b].flux.id)
	})
}

// trajIDLess orders instance ids by instance number where they differ only in
// a trailing number ("inst-2" before "inst-10"), and as strings otherwise. D3
// section 3 breaks ties by instance number; a plain string comparison would put
// "inst-10" first.
func trajIDLess(a, b string) bool {
	pa, na, oka := splitTrailingNumber(a)
	pb, nb, okb := splitTrailingNumber(b)
	if oka && okb && pa == pb && na != nb {
		return na < nb
	}
	return a < b
}

func splitTrailingNumber(s string) (string, int64, bool) {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	if i == len(s) || len(s)-i > 18 {
		return s, 0, false
	}
	n, err := strconv.ParseInt(s[i:], 10, 64)
	if err != nil {
		return s, 0, false
	}
	return s[:i], n, true
}

// trajShadowNote records, in shadow mode, how the trajectory path's choice
// compares with the decision v0.62 made ("" = held or rejected).
func (p *fluidserveDispatchPolicy) trajShadowNote(req *fluidserveRequest, traj, v062 string) {
	if !p.cfg.trajShadow {
		return
	}
	outcome := ""
	switch {
	case traj == "" && v062 == "":
		outcome = "both_none"
	case traj == "":
		outcome = "v062_only"
	case v062 == "":
		outcome = "traj_only"
	case traj == v062:
		outcome = "same_instance"
	default:
		outcome = "other_instance"
	}
	metrics.Counter("scheduler_fluidserve_traj_shadow_agreement_total",
		metrics.Labels{{Name: "outcome", Value: outcome}, {Name: "tier", Value: strconv.Itoa(req.tier)}}).Inc()
	klog.V(5).Infof("FluidServe traj shadow request %s: v0.62 %q, trajectory %q (%s)",
		req.id, v062, traj, outcome)
}

// --- registry: the trajectory's own first-token residual -------------------

// noteTrajFirstEstimate records the trajectory's first-token estimate on a
// placed request's record.
func (r *requestRegistry) noteTrajFirstEstimate(instanceID, requestID string, ms float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rec := r.byInstance[instanceID][requestID]; rec != nil {
		rec.trajFirstEstMs = ms
	}
}

// noteTrajDelayLocked folds one residual (realised placement-to-first-token
// time minus the trajectory's estimate) into the fleet and per-instance
// statistics, by the same rule notePlacementDelayLocked applies to the v0.62
// estimate.
func (r *requestRegistry) noteTrajDelayLocked(instance string, ms float64) {
	if ms < 0 {
		ms = 0
	}
	if ms > fsMaxPlacementDelayMs {
		return
	}
	fold := func(d *delayStat) {
		if d.seen == 0 {
			d.mean, d.meanSq = ms, ms*ms
		} else {
			d.mean += fsPlacementDelayAlpha * (ms - d.mean)
			d.meanSq += fsPlacementDelayAlpha * (ms*ms - d.meanSq)
		}
		d.seen++
	}
	fold(&r.trajDelay)
	if instance == "" {
		return
	}
	if r.trajDelayByInst == nil {
		r.trajDelayByInst = map[string]*delayStat{}
	}
	d, ok := r.trajDelayByInst[instance]
	if !ok {
		d = &delayStat{mean: r.trajDelay.mean, meanSq: r.trajDelay.meanSq}
		r.trajDelayByInst[instance] = d
	}
	fold(d)
}

// TrajDelayBound is PlacementDelayBound for the trajectory's estimate.
func (r *requestRegistry) TrajDelayBound(instance string, z float64) (float64, int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.trajDelay
	if r.perInstanceDelay && instance != "" {
		if di, ok := r.trajDelayByInst[instance]; ok && di.seen >= fsMinPlacementDelaySamples {
			d = *di
		}
	}
	if d.seen < fsMinPlacementDelaySamples {
		return -1, d.seen
	}
	variance := d.meanSq - d.mean*d.mean
	if variance < 0 {
		variance = 0
	}
	return d.mean + z*math.Sqrt(variance), d.seen
}

// TrajDelayMean is the fleet mean of the same residual, for telemetry.
func (r *requestRegistry) TrajDelayMean() (float64, int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.trajDelay.mean, r.trajDelay.seen
}
