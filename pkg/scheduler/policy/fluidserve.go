package policy

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"k8s.io/klog/v2"

	"llumnix/cmd/scheduler/app/options"
	"llumnix/pkg/cms"
	"llumnix/pkg/consts"
	"llumnix/pkg/metrics"
	"llumnix/pkg/types"
)

// FluidServe: routing and admission decided from one quantity.
//
// An instance's headroom is how much more KV it can take over the planning
// horizon and still meet the latency budgets of everything on it. Routing picks
// the instance with the most headroom after accounting for the capacity that
// placing this request there would cost the fleet; admission is the case where
// no instance has enough, in which case the request waits at the gateway rather
// than being committed to an engine.
//
// The three quantities the decision needs, and where each comes from:
//
//	occupancy    Reported by the engine. Exact, not estimated: it is the KV the
//	             engine says it is holding.
//	growth       Deterministic over a horizon counted in iterations. Every
//	             decoding request produces one token per iteration, so a batch
//	             of n grows by n*k tokens over k iterations regardless of how
//	             long those iterations take. Counting the horizon in iterations
//	             rather than seconds also avoids a circular definition, since
//	             iteration time is itself a function of occupancy.
//	release      Probabilistic. Estimated from the measured output-length
//	             distribution of each class, conditioned on how far each request
//	             has already got, and biased low by a multiple of its own
//	             standard deviation.
//
// The bias is deliberate and one-directional. Overestimating release admits
// more than the instance can hold, which ends in preemption and a collapse that
// takes far longer to recover from than the throughput given up by
// underestimating it.

// The decision is a ladder, and each rung is settled by ONE quantity. An
// earlier version scored every instance with a weighted sum of four terms and
// picked the maximum, which needed four weights and produced a failure that no
// weight could fix: under overload every instance is over its budget, so the
// free-space term is large and negative for all of them and its differences are
// compressed, while the class-affinity term still spans its full range. Affinity
// then decided the ranking, and affinity is positive feedback -- the instance
// already holding the most of a class attracts more of it. One instance in the
// dynamic run ended up holding a queue of 5,569 requests while the other three
// engines were completely idle for 27 minutes, and because a dispatched request
// cannot be recalled, that was unrecoverable.
//
// Separating the rungs removes every weight and makes the ordering structural:
//
//	feasible instances exist        route to the one already holding the most of
//	                                this class, breaking ties by free space.
//	                                Affinity is applied INSIDE the feasible set,
//	                                so a preference can never override a capacity
//	                                limit -- that is the capacity stop the
//	                                weighted sum lacked.
//	none feasible, time to wait     hold the request at the gateway.
//	none feasible, no time left,
//	  and placing it now still
//	  misses its own budget         reject it. Rejecting a request that is
//	                                already certain to miss frees the capacity
//	                                that decides whether the requests around it
//	                                miss too.
//	otherwise                       place it where it destroys the least: the
//	                                instance whose still-achievable requests lose
//	                                the least slack. On an instance already
//	                                saturated by one class that quantity is near
//	                                zero, so overload collects where it is
//	                                already lost instead of spreading.

const (
	// Fraction of physical KV capacity treated as usable. The engine begins
	// preempting before the pool is literally full, and a request's last block
	// is partially used, so the last few percent are not available in practice.
	fsMemorySafety = 0.95
	// How much of the budget an instance is allowed to plan against. The rest is
	// left for the requests already there to absorb a burst without immediately
	// violating.
	fsAllowanceUtilisation = 0.90
	// Ceiling on how much one incumbent can contribute to the damage estimate. A
	// request whose remaining slack is nearly zero would otherwise divide by
	// almost nothing and let a single incumbent decide the ranking.
	fsHarmCap = 10.0
)

type fluidserveConfig struct {
	horizonSteps int
	// chargeHorizon is the horizon costOf uses, when the charging window has to
	// be set independently of the planning horizon. Zero means follow
	// horizonSteps, which is every configuration measured before 2026-09-14.
	chargeHorizon int
	// shadowHorizon, when positive, re-judges every candidate on the same state
	// with the horizon replaced by this value, in each of the places it enters
	// separately, and counts where the verdict would differ. Nothing it computes
	// reaches a decision. See fluidserve_shadow.go.
	shadowHorizon int
	// paceHorizon is the horizon the pace estimate uses -- the denominator of
	// the prefill-carrying share of iterations (queued chunks / h) in meanStepMs
	// and the pace ceiling, and the window over which arriving prefill is
	// anticipated -- when it has to differ from horizonSteps. Zero means follow
	// horizonSteps, which is every configuration measured before 2026-11-08.
	paceHorizon int
	// shadowLedger re-judges every candidate with individual mechanisms removed
	// or replaced and counts where the verdict would differ. Decisions are
	// unchanged. See fluidserve_ledger.go.
	shadowLedger bool
	// shadowVariants re-judges every candidate of the v0.5 path with
	// horizon-free and budget-based variants (EXP-158). Decisions are unchanged.
	// See fluidserve_variants.go.
	shadowVariants bool
	// gateUtil (EXP-159) is the share of the tightest nominal per-token budget
	// the gate admits: the gate is min(own budget, tightest resident budget) x
	// gateUtil, and the KV pace ceiling inverts the same value. 0.9 (the
	// compiled fsAllowanceUtilisation) is every configuration before EXP-159.
	// The instance cap's demand estimate keeps 0.9.
	gateUtil float64
	// chargePromptOnly charges an arriving request its prompt only, without the
	// future decode min(h, expected output) (EXP-153 ledger variant A: changed no
	// decision). latencyCorrection=false uses the latency model as fitted.
	chargePromptOnly  bool
	latencyCorrection bool
	// EXP-155 (fluidserve_forecast.go). peakForecast replaces the KV
	// projection's end point by the peak of an unbiased forecast plus z x its
	// measured error (arrivals averaged with half-life arrivalHalfLifeMs);
	// slackProtect replaces the horizon-spread pace tests by a sustained-step
	// test and a one-time-stall vs ladder-slack test.
	peakForecast      bool
	arrivalHalfLifeMs float64
	forecastZ         float64
	slackProtect      bool
	// ladderGate (EXP-157, with slackProtect) replaces the nominal gate
	// (tightest nominal budget x 0.9) by the smallest ladder allowance among
	// the residents and the arriving request: budget + ladder slack / remaining
	// tokens. EXP-156 measured that this, not the nominal gate, is where
	// requests start to miss.
	ladderGate   bool
	zSafety      float64
	ttftSafetyMs float64
	// Ablation switches. These select which mechanism is in play, they are not
	// quantities to tune.
	enablePend bool
	enableShed bool
	// shedFleetScale is set when the shed test reads the fleet mean instead of
	// the placement about to be made -- the independent-combination ablation of
	// fluidserve-design.md section 6.3. Zero means coupled, the shipped
	// behaviour; a positive value is the multiplier applied to the budget the
	// fleet test compares against, so the arm's rejection rate can be matched to
	// the control's rather than being whatever falls out.
	shedFleetScale float64
	// oracleLength makes the policy read the client's per-request output-length
	// hint in place of the class distribution. EXP-64.
	oracleLength   bool
	oracleFlux     bool
	enableAffinity bool
	// affinityWeight is the one exception to the line above: it is a quantity,
	// between 0 and 1, and it exists so that the class preference can be varied
	// in degree instead of only switched. Read it through affinityWeight(),
	// which returns 0 when enableAffinity is false.
	affinityWeight float64
	// affinityMetric is share|count; see sortCandidates.
	affinityMetric string
	// classInstanceCap caps, per class, the number of instances whose gate
	// that class sets, at a demand-derived limit. Mechanism and constants are
	// in fluidserve_instancecap.go.
	// kvPrice is off|shadow|on: the per-instance KV price of
	// fluidserve_price.go (EXP-172 candidate 3). Empty means off.
	kvPrice string

	classInstanceCap bool
	// capCostsCapacity makes the cap ask, before removing a candidate, whether
	// placing this class there would cost that instance any admissible capacity
	// at all. Off reproduces every measurement before 2026-09-08.
	capCostsCapacity bool
	// capWindowMult is how many residence times the cap's demand estimate
	// smooths over -- the definition of how long a shift must persist before
	// it earns fleet share.
	capWindowMult float64
	// enableForce keeps the last-resort branch that places a request the
	// fleet's feasibility refused everywhere, provided the request itself is
	// still predicted to meet its own budget. With it off, that case becomes
	// an explicit early rejection (shed reason "no_feasible") -- measured on
	// the mix-shift hour, the forced placements met their own budgets only
	// 56-82% of the time and their co-residents violated several times more
	// often than same-instant residents elsewhere.
	enableForce bool
	// perInstanceCorrection keeps the measured-against-predicted correction per
	// instance instead of one scalar for the fleet. See capacityModel.
	perInstanceCorrection bool
	// memoryUsesPaceCap makes the memory predicate test against
	// min(capKv, capMem) rather than capMem alone. See where overMemory is
	// computed.
	memoryUsesPaceCap bool
	// perInstanceDelay keeps the queueing delay between a dispatch and its
	// first token per instance instead of one scalar for the fleet. The
	// measured p90 of that delay spans 1,265 / 1,520 / 2,564 / 20,022 ms over
	// the four instances of the mix-shift hour, so a fleet mean describes none
	// of them and in particular understates the one instance that is
	// backlogged. See requestRegistry.
	perInstanceDelay bool
	// deadlineUsesDelay adds that queueing delay to the first-token deadline
	// test, which currently asks only `waited + prefillMs > ttftSloMs` and so
	// prices the prefill work itself but not the wait in front of it. The
	// same quantity is already added on the holding path, in canWait, so this
	// makes the two paths ask the same question. Turning the test into a
	// feasibility condition on its own changed nothing, because what it refused
	// was already refused by another condition. Whether the delay is the missing
	// term is NOT settled: on the 9-minute flat-rate trace the estimate
	// over-predicts the post-dispatch time by 4.9 times, so adding to it would
	// refuse more rather than better. The joint table published in reconcile is
	// what decides this, because what a deadline test needs is not the right
	// mean but a large estimate exactly where the wait turns out to be long.
	deadlineUsesDelay bool
	// shedIgnoresFirstToken takes the first-token branch OUT of the shed test,
	// leaving it to judge on per-token pace alone.
	//
	// This is the opposite direction from deadlineUsesDelay and exists because
	// the measurement may call for it. The shed test is
	// `best.missesOwnBudget`, which for a class judged on a per-token budget is
	// the first-token branch OR the pace branch, and for deep research the pace
	// branch never fires: over both EXP-100 repeats 0.0% of its completed
	// requests exceeded its 100 ms per-token budget. So that class's 30.0% and
	// 29.6% rejection runs entirely through an estimate that, on the 9-minute
	// flat-rate trace, over-predicts the post-dispatch time by 4.9 times. If the
	// joint table published in reconcile says the estimate flags requests that
	// turn out to be fast, this is the arm that measures what those refusals
	// cost.
	//
	// It does NOT turn shedding off: chat and the agent class keep being judged
	// on the branch that fires for them, which is what distinguishes this from
	// the shed-off ablation.
	shedIgnoresFirstToken bool
	// prefillInterleaveAware stretches the QUEUE term of the first-token
	// estimate by the engine's measured prefill duty cycle, which is the share
	// of its time it actually spends on prefill.
	//
	// The estimate prices prefill STEP time and nothing else, so it answers
	// "how much engine prefill time does this work cost" rather than "when will
	// this request's first token appear". Between those two sits the decode the
	// engine interleaves, and the gap is exactly one over the duty cycle. The
	// per-token model already accounts for the two kinds of step mixing --
	// meanStepMs is (k - s_p)*t_dec + s_p*(t_pre + t_dec - c0) over k -- so the
	// two halves of this policy were modelling the same engine differently.
	//
	// Measured on EXP-101b, for the 15,219 deep research placements of the
	// mix-shift hour: realised over predicted is 0.59 at the median and 1.99 at
	// p90, and the ratio of the two p90s is 2.06. The measured duty on an
	// instance whose prefill queue exceeds 10,000 tokens is 0.43 to 0.46, whose
	// reciprocal is 2.2 to 2.3. The shortfall appears only in the tail, which is
	// where the misses are.
	prefillInterleaveAware bool
	// classPin maps a class's per-token budget tier to the positions, in the
	// sorted list of instance ids, that the class may be placed on. Empty means
	// no pinning, which is the default and every experiment before EXP-59.
	classPin      map[int][]int
	enableFlux    bool
	classHarm     bool
	forceMargin   bool
	ownBudgetGate bool
	// incumbentBalance keeps the second pace condition: the pace after
	// admitting must also fit the tightest REMAINING budget on the instance,
	// not only the tightest nominal one. False removes that condition and
	// leaves the nominal gate, which is the form the baselines use.
	incumbentBalance bool
	// memLevelTest makes the memory predicate compare kvLogical + cost against
	// capMem instead of proj + cost. See where memKv is computed. EXP-114.
	memLevelTest bool
	// memorySafety is the fraction of the physical pool capMem admits up to.
	// Zero means the compiled default, fsMemorySafety = 0.95. The engine's
	// measured preemption onset on the eight-instance fleet is 0.973-0.998, so
	// 0.95 is 2.3-4.8 occupancy points conservative and lowering it trades
	// admissions for distance from that onset. EXP-114.
	memorySafety float64
	// prefillFullIteration prices the observed prefill queue's drain at the
	// full cost of a chunk-carrying iteration, t_pre + t_dec - c0, instead of
	// dividing the prefill-only cost by the instance's unconditional prefill
	// duty and taking the larger of that and the horizon's arriving work. The
	// derivation and the six-run measurement behind it are at queuedDrainMs.
	// Default false, which is the deployed behaviour.
	prefillFullIteration bool
	// prefillResidentQueue makes a prompt believed wholly resident in the
	// prefix index still carry the instance-level queue term. A prefix hit
	// removes this request's own prefill compute; it does not move the request
	// forward in the engine's queue. Default false, which is the deployed
	// behaviour.
	prefillResidentQueue bool
	// arrivalHorizons is how many past horizons the arrivals term averages over.
	// Zero disables the term, which is the deployed behaviour.
	//
	// The projection has no term for the prompts routed in DURING the horizon.
	// Measured per instance per horizon on the eight-instance fleet, the realised
	// change is generation +41,508 plus prompts routed in +133,565 minus released
	// -173,317 = -971, while the model says +41,508 - 129,219 = -87,735: the
	// omitted term is 1.5 times the size of the drain that is modelled. Arrivals
	// are predictable from the instance's own recent arrivals -- the per-instance
	// median correlation between one horizon's arrival mass and the next is +0.76
	// at one horizon of averaging, rising to +0.83 at ten and falling again at
	// twenty -- so this term needs no new measurement, only a window.
	arrivalHorizons int
	// deadlineFeasible makes the first-token deadline part of feasibility rather
	// than only of the shed test. Off reproduces every measurement before EXP-87.
	deadlineFeasible bool
	// kvSlopeProjection replaces the modelled inflow/outflow balance with the
	// instance's own observed rate of change of KV occupancy. Candidate H2.
	kvSlopeProjection bool
	// gateSlack is how far past the tightest promise on an instance that
	// instance may be driven in order to serve a class promised more. 1 is the
	// shipped behaviour; large enough is candidate C. See evaluate().
	gateSlack float64

	// prefixAware charges an arriving prompt only for the blocks the instance
	// under consideration is not already believed to hold, instead of for a
	// fleet-wide fraction of it. See archive/llumnix_reproduce/ms_dev/notes/fluidserve-prefix.md.
	prefixAware bool
	// prefixCalibrate multiplies that charge by the measured residual, which is
	// what keeps a prediction that claims too many cache hits from admitting
	// past the budget. Off makes the ablation arm.
	prefixCalibrate bool
	prefixBlockToks int
	prefixCapacity  int

	// v0.7-alpha (research ticket D3, fluidserve_trajectory.go). trajectory
	// replaces the feasibility test and, with trajRouting = loss, the ranking of
	// the feasible set by the trajectory judgments and the capacity-loss
	// ranking; false leaves every decision exactly as v0.62 makes it.
	// trajShadow computes the same judgments and the routing choice, records
	// them and their agreement with the v0.62 decision, and decides with v0.62.
	// trajSlack is prefill|all|none, trajDeadline first|arrival, trajRouting
	// loss|v062; see the constants in fluidserve_trajectory.go.
	trajectory   bool
	trajShadow   bool
	trajSlack    string
	trajDeadline string
	trajRouting  string
	// trajPace is forecast|now (--fluidserve-traj-pace): the decode step time
	// the merged judgment, judgment C and the routing loss read; see
	// trajPaceForecast / trajPaceNow in fluidserve_trajectory.go.
	trajPace string
	// trajTraceFile is --fluidserve-traj-trace-file: the per-candidate
	// decision trace of the trajectory path (fluidserve_traj_trace.go);
	// empty = off. Observability only.
	trajTraceFile string
	// trajFast is off|on|verify (--fluidserve-traj-fast, research ticket
	// C13): whether the slack-now judgment is computed by the fast path
	// (fluidserve_traj_fast.go), which gives the same verdict bit for bit, and
	// under verify by both paths with the slow verdict used.
	trajFast string
	// trajBaseRefresh is event|status (--fluidserve-traj-base-refresh,
	// research ticket C13): whether the trajectory without q is rebuilt on
	// every placement and progress change (event) or once per engine status
	// with placements appended and slacks re-read at each decision (status,
	// fluidserve_traj_status.go).
	trajBaseRefresh string
	// progressSource is estimate|report (--fluidserve-progress-source,
	// research ticket C4): whether the trajectory reads each resident's
	// first-token time and token count from the registry's step-counter
	// estimate or from the gateway's /progress reports (progress.go). The
	// v0.62 path does not read it.
	progressSource string
}

// fluidserveRequest is the per-request context the selector needs. Filters and
// selectors are handed an instance view and no request, so it travels on the
// scheduling context, which is rebuilt per request and therefore not shared.
type fluidserveRequest struct {
	id           string
	tier         int
	ttftSloMs    float64
	promptTokens int
	arrivedMs    int64
	nowMs        int64
	// recheckMs is how long it has been since this request was last considered,
	// which is the cadence the gateway re-asks on and therefore the granularity
	// at which the request can act on its own deadline. Zero on first sighting.
	recheckMs    float64
	expectedToks float64
	// oracleTokens is the client's per-request output-length hint, 0 when absent
	// or when --fluidserve-oracle-length is off. Carried on the request so that
	// commit() can hand it to the registry: a hint that shaped the arrival's own
	// feasibility test but not the incumbents' remaining work would answer a
	// different question from the one EXP-64 asks.
	oracleTokens int
	// nominalMs is the per-token pace this class is promised: the tier key for a
	// per-token budget, and the whole budget divided by the expected output for
	// an end-to-end one.
	nominalMs float64
	// isE2E and budgetMs describe an end-to-end budget, where time spent waiting
	// is spent out of the same account as time spent decoding. For a per-token
	// budget the wait is judged separately, against ttftSloMs.
	isE2E    bool
	budgetMs float64
	// promptHashes is the prompt as one chained hash per block, or nil when
	// there is nothing to match on. Computed once per request and cached in the
	// registry, because this struct is rebuilt on every scheduling call and a
	// pended request re-enters that path on every gateway recheck.
	promptHashes []uint64
}

// instanceFlux is one instance's state at the moment of a decision.
type instanceFlux struct {
	id string

	kvLogical  float64 // KV tokens as the latency model counts them
	kvPhysical float64 // blocks the engine has allocated
	kvCapacity float64 // physical pool size
	// sharing is the ratio of physical blocks to logical tokens, which is how
	// far prefix reuse stretches the pool. It converts the physical capacity
	// into the logical units everything else is counted in.
	sharing float64
	// blockSize is the engine's KV block size in tokens (InstanceMetadata
	// block_size; 16 when the metadata does not give it). Read only by the
	// v0.7-alpha trajectory's physical KV judgment, which rounds each
	// request's private KV up to whole blocks; no v0.62 figure reads it.
	blockSize      float64
	nDecode        float64
	pendingPrefill float64
	// arrivingPrefill is the prefill work expected to REACH this instance over
	// the horizon, from the rate it is being sent prompts and the measured share
	// of a prompt the engine actually computes. Adding it is what makes the
	// prediction describe the interval the engine will run rather than the
	// instant the status was sampled.
	arrivingPrefill float64
	// effectivePrefill is what the capacity model is queried with everywhere.
	//
	// It is the LARGER of the two, not their sum. They describe overlapping
	// work -- what is queued now is part of what the engine will next be
	// observed to prefill -- so adding them charges the same prompts twice. The
	// reasoning is at the assignment. This comment said "the sum of the two"
	// until 2026-08-25 and that wording produced one wrong diagnosis.
	effectivePrefill float64
	// The two inputs arrivingPrefill was built from, kept so the shadow judge
	// (fluidserve_shadow.go) can rebuild it at another horizon on the same state.
	prefillDuty   float64
	horizonPaceMs float64
	chunk         float64
	stepID        int64

	live []liveRequest
	// gateAllowance sets what this instance may take on: the tightest NOMINAL
	// pace among the requests on it that are still achievable. Nominal rather
	// than remaining, because the remaining budget shrinks as an instance falls
	// behind, so using it here would mean lateness reduces capacity, which
	// causes more lateness -- a feedback loop that was measured collapsing the
	// fleet. The nominal pace is a property of the class, so the gate is stable.
	gateAllowance float64
	// gateTier is the tier whose nominal budget IS gateAllowance -- the class
	// that sets this instance's gate -- and gateTierNominal is that budget.
	// Computed over exactly the same residents gateAllowance is (achievable,
	// nominal > 0), so the cap that counts gate holders counts the same gate
	// the feasibility test enforces. Zero / +Inf when nothing sets a gate.
	gateTier        int
	gateTierNominal float64
	// tightestAllowance is the tightest REMAINING budget on the instance. It
	// does not gate admission; it is what the damage estimate is measured
	// against and what the telemetry reports.
	tightestAllowance float64
	achievable        int
	unachievable      int

	inflow  float64
	outflow float64
	// arrivals is the mean prompt mass this instance received per horizon over
	// the last arrivalHorizons horizons. Zero when the term is off.
	arrivals float64
	proj     float64
	capKv    float64
	capMem   float64
	headroom float64
	meanStep float64
	// observedStep is the mean iteration time the engine actually achieved over
	// the last status interval, or -1 if it could not be measured. Comparing it
	// with meanStep is a live check on the capacity model.
	observedStep float64
	// vPeakMean, vPeakZ: the peak KV forecast without arrivals, for the shadow
	// variants M0/M1/U+M0 only (--fluidserve-shadow-variants). No decision reads them.
	vPeakMean, vPeakZ float64
	// kvPrice is the instance's KV price (value per KV-token-step, 0 = none) and
	// kvShortage the measured demand over the physical pool it was updated from
	// (--fluidserve-kv-price, fluidserve_price.go). Zero / unset when off.
	kvPrice    float64
	kvShortage float64
	// paceMu is the instance's GPU-time price (value per ms of GPU time), set
	// only with --fluidserve-kv-price=dual (EXP-177 candidate D3); 0 otherwise.
	paceMu float64

	// kvEngine and nEngine are the engine's RUNNING decode batch for the
	// v0.7-alpha trajectory: scheduler_running_to_decode_{tokens,requests}_num
	// plus requests loading in, and nothing else. They are deliberately not
	// decodeBatchOf(st, nil), for two reasons found in review (2026-12-07).
	// First, the waiting-to-decode fields of the Llumnix status collector
	// (status_collector.py, reproduced field for field by BLIS
	// sim/llumnixstatus/status.go updateWaiting) count EVERY waiting request
	// whose max_tokens > 1 with its full num_tokens, preempted ones included,
	// although a waiting request holds no decode KV and produces no token;
	// the trajectory already places those requests in its prefill queue, so
	// adding them to the decode batch counted each of them twice. Second, the
	// running fields count every running request, including one still in
	// chunked prefill (again with its full num_tokens); trajInputFor
	// subtracts the registry requests it places in the queue but knows to be
	// at the engine and not waiting. The CMS local account's in-flight
	// additions (which kvLogical and nDecode include) are left out for the same
	// reason: a dispatched-but-unreported request is a queued member.
	kvEngine, nEngine float64
	// enginePending is the engine's own queued prefill, the uncomputed tokens
	// of waiting and running prefills, WITHOUT the CMS local account's term
	// for requests dispatched since the last status. That term counts each
	// such request's whole prompt with no prefix discount
	// (instance_status_local_account.go, addRequestLocalAccount, with
	// enableCacheAwareScheduling off by default), which for an agentic turn
	// with a long cached prefix is several chunks of prefill the engine will
	// never perform; the trajectory replaces it with the prompt minus the
	// predicted hit that the placement recorded (trajInputFor). localPending
	// is the local account's term itself, kept so that in-flight requests the
	// registry does not know are not lost. statusTsMs is the engine's status
	// timestamp, read by the forecast-residual telemetry.
	enginePending, localPending float64
	// engineRunningPending is the running-prefill part of enginePending.
	engineRunningPending float64
	statusTsMs           int64
	// inflight is the set of request ids the CMS local account still holds as
	// dispatched but not yet seen by the engine (RequestLocalAccount with
	// FoundInCMS false). Filled only when the trajectory is computed; nil
	// otherwise.
	inflight map[string]bool
	// traj holds the v0.7-alpha trajectory of this instance without the
	// arriving request, built on first use and reused for every decision that
	// reads this flux, which is cached until the engine status or the dispatch
	// version changes (flux()). A pointer, so that the copies of a flux the
	// shadow variants make (fluidserve_variants.go) do not copy its lock.
	traj *trajSlot
	// instances is the instance count of the decision this flux was built
	// for (flux()'s cache key); --fluidserve-traj-base-refresh=status rebuilds
	// the trajectory when it changes.
	instances int
}

type fluidserveDispatchPolicy struct {
	baseDispatchPolicy

	cfg      fluidserveConfig
	capacity *capacityModel
	forecast forecastState
	// vforecast, vledger: state of the shadow variants (fluidserve_variants.go).
	vforecast forecastState
	vledgerMu sync.Mutex
	vledger   map[string]*variantReq
	// trajTrace is the --fluidserve-traj-trace-file writer, nil when off.
	trajTrace *trajTraceWriter
	registry  *requestRegistry
	lengths   *lengthModel
	prefix    *prefixIndex

	obsMu   sync.Mutex
	lastObs map[string]stepObservation

	// shedMu guards the ids the selector decided to reject. The gateway holds a
	// request across many scheduling calls, so "no endpoint" on its own cannot
	// tell the difference between "not yet" and "never"; the id is recorded here
	// and consumed by the one Schedule() call that is unwinding, which is what
	// turns the decision into a 503 the client sees immediately instead of one
	// it sees when the hold times out.
	shedMu  sync.Mutex
	shedIDs map[string]int64

	// fluxMu guards the per-instance view cache. See flux().
	fluxMu    sync.Mutex
	fluxCache map[string]cachedFlux

	// probeMu guards the placement probe below, which exists to answer one
	// question and is instrumentation only -- it changes no decision.
	//
	// §40.3 measured an engine taking 3.2 times its own headroom of new work in
	// one minute, and §41 measured that 50.4% of 500 ms status intervals carry
	// more than one placement to the same engine. Whether the second placement
	// in an interval SEES the first is the difference between a defect and a
	// design working as intended, and §42 could not settle it from a 1 Hz gauge.
	//
	// By design it should: onDispatch increments dispatchVersion and flux()
	// rebuilds the view when that changes. The probe records what actually
	// happened -- how many placements go out per status step, and whether the
	// headroom the decision read moved between them.
	probeMu   sync.Mutex
	lastProbe map[string]placementProbe
	// arrivalMu guards the per-instance record of prompt tokens this scheduler
	// has dispatched, which is what the arrivals term averages. It records
	// PLACEMENTS rather than arrivals at the gateway, so it is this policy's own
	// output and the loop it closes is negative: an instance that has been
	// receiving a lot is charged more and therefore receives less. The measured
	// loop delay is 5 to 25 s and the averaging window is deliberately of that
	// order, which is the gain-and-delay condition to watch.
	arrivalMu  sync.Mutex
	arrivalLog map[string][]arrivalRec

	// capMu guards the per-tier demand estimates behind the class-instance
	// cap. Fed once per request (first sighting) from calculateMetrics, read
	// by applyInstanceCap. See fluidserve_instancecap.go.
	capMu   sync.Mutex
	tierArr map[int]*tierArrivalState
	// priceMu guards the per-instance KV prices (fluidserve_price.go).
	priceMu  sync.Mutex
	kvPrices map[string]*kvPriceState
	// trajFcMu guards the v0.7-alpha forecast records (trajForecastNote in
	// fluidserve_trajectory.go): per instance, the trajectory built from the
	// first flux of the last engine status, kept to compare its prediction
	// with what the next status reports. Telemetry only.
	trajFcMu sync.Mutex
	trajFc   map[string]trajForecastRec
	// trajStMu guards trajSt, the per-instance trajectory bases of
	// --fluidserve-traj-base-refresh=status (fluidserve_traj_status.go).
	trajStMu sync.Mutex
	trajSt   map[string]*trajBaseState
}

// cachedFlux is one instance's state as of a particular engine status and a
// particular number of placements onto it.
type cachedFlux struct {
	stepID    int64
	version   uint64
	instances int
	flux      *instanceFlux
}

// flux returns the instance's state, rebuilding it only when something it
// depends on has changed.
//
// The state depends on two things: what the engine last reported, which is
// refreshed once per status pull, and what this scheduler has placed since,
// which changes on every dispatch. Between those events, rebuilding it produces
// the same answer at a cost that is paid on every scheduling call -- and a held
// request re-enters this path at every retry, so the call rate is a multiple of
// the arrival rate rather than equal to it. Measured, one call cost 2.05 ms
// against 0.109 ms for a filter-and-pick policy, which at a few hundred calls a
// second is most of a core spent recomputing an unchanged answer.
//
// The staleness this admits is bounded by the same two events. It is not bounded
// by time, deliberately: a view is reused only while neither the engine nor this
// scheduler has done anything that would change it.
func (p *fluidserveDispatchPolicy) flux(
	view *instanceViewScheduling, nowMs int64, instances int) *instanceFlux {
	if view.cmsView == nil || view.cmsView.Status == nil {
		return nil
	}
	id := view.GetInstanceId()
	stepID := int64(view.cmsView.Status.StepId)
	version := p.registry.version(id)

	p.fluxMu.Lock()
	if c, ok := p.fluxCache[id]; ok && c.stepID == stepID && c.version == version &&
		c.instances == instances {
		p.fluxMu.Unlock()
		return c.flux
	}
	p.fluxMu.Unlock()

	f := p.buildFlux(view, nowMs, instances)
	if f == nil {
		return nil
	}
	p.fluxMu.Lock()
	if p.fluxCache == nil {
		p.fluxCache = map[string]cachedFlux{}
	}
	p.fluxCache[id] = cachedFlux{stepID: stepID, version: version,
		instances: instances, flux: f}
	p.fluxMu.Unlock()
	return f
}

// noteShed records that this request was rejected on purpose.
func (p *fluidserveDispatchPolicy) noteShed(requestID string) {
	p.shedMu.Lock()
	defer p.shedMu.Unlock()
	if p.shedIDs == nil {
		p.shedIDs = map[string]int64{}
	}
	now := nowMillis()
	p.shedIDs[requestID] = now
	// The entry is consumed by the same call in the normal path, so anything
	// still here is from a call that unwound another way.
	if len(p.shedIDs) > 4096 {
		for id, t := range p.shedIDs {
			if now-t > 60_000 {
				delete(p.shedIDs, id)
			}
		}
	}
}

// admissionRejected reports and clears the flag. It satisfies the interface the
// generic scheduling path uses to turn an empty result into a rejection rather
// than a retry.
func (p *fluidserveDispatchPolicy) admissionRejected(requestID string) bool {
	p.shedMu.Lock()
	defer p.shedMu.Unlock()
	if _, ok := p.shedIDs[requestID]; !ok {
		return false
	}
	delete(p.shedIDs, requestID)
	return true
}

// calculateMetrics is the only per-request hook that sees both the request and
// the live instance set, so the whole controller runs from here: the online
// calibration is fed, the registry is reconciled against what the engines
// report, and the resulting decision context is stamped onto each instance view
// for the selector to read.
func (p *fluidserveDispatchPolicy) calculateMetrics(
	inferType consts.InferType,
	request *types.SchedulingRequest,
	instanceViews map[string]*instanceViewScheduling) {

	if p.baseDispatchPolicy[inferType] == nil {
		return
	}
	if inferType != consts.InferTypeNeutral || request == nil {
		p.baseDispatchPolicy.calculateMetrics(inferType, request, instanceViews)
		return
	}

	now := nowMillis()
	arrived, recheckMs, firstSighting := p.registry.noteArrival(
		request.Id, request.PromptNumTokens, now)

	tier := request.TpotSloMs
	if firstSighting {
		// Once per request, never per gateway recheck: a held request
		// re-enters every 500 ms, and counting those would inflate a held
		// tier's demand estimate exactly when the cap should be binding.
		p.noteTierArrival(tier, request.PromptNumTokens, now)
	}
	nominal, expected, isE2E, budgetMs := p.registry.requestBudget(tier)

	// EXP-64. With the flag on, a request that declares its own output length is
	// judged by that instead of by its class's distribution. `expected` is the
	// only quantity that changes here: `nominal` is the per-token pace the tier
	// was promised, which is a property of the class and not of this request, and
	// for the end-to-end form it is derived from the class mean so that an
	// instance's admissible occupancy does not move request by request.
	//
	// The fallback when no hint arrives is the class distribution, not zero, so a
	// gap in the client's table degrades to today's behaviour rather than to a
	// request that looks free.
	oracle := 0
	if p.cfg.oracleLength && request.PredictedOutputTokens > 0 {
		oracle = request.PredictedOutputTokens
		expected = float64(oracle)
		metrics.Counter("scheduler_fluidserve_oracle_total",
			metrics.Labels{{Name: "hint", Value: "used"}}).Inc()
	} else if p.cfg.oracleLength {
		metrics.Counter("scheduler_fluidserve_oracle_total",
			metrics.Labels{{Name: "hint", Value: "absent"}}).Inc()
	}

	// Hashed here rather than inside evaluate() because evaluate runs once per
	// CANDIDATE and this is a property of the request. The registry returns a
	// cached slice from the second call on, so a request held at the gateway and
	// re-examined every 500 ms is hashed once, not once per recheck.
	var hashes []uint64
	if p.cfg.prefixAware && p.prefix != nil {
		hashes = p.registry.hashesFor(
			request.Id, Uint32ToInt64(request.PromptTokenIds), p.cfg.prefixBlockToks)
	}

	ctx := &fluidserveRequest{
		id:           request.Id,
		tier:         tier,
		ttftSloMs:    float64(request.TtftSloMs),
		promptTokens: request.PromptNumTokens,
		promptHashes: hashes,
		arrivedMs:    arrived,
		recheckMs:    recheckMs,
		nowMs:        now,
		expectedToks: expected,
		oracleTokens: oracle,
		nominalMs:    nominal,
		isE2E:        isE2E,
		budgetMs:     budgetMs,
	}

	for _, view := range viewsInOrder(instanceViews) {
		observed := p.observeInstance(view)
		view.schedulingCtx.fluidserveRequest = ctx
		f := p.flux(view, now, len(instanceViews))
		if f != nil {
			f.observedStep = observed
			if observed >= 0 {
				// The correction is fed here, where the prediction and the
				// measurement of the same interval are both in hand.
				p.capacity.noteResidual(f.id, f.meanStep, observed)
				// Published only when the engine actually advanced, which is at
				// most once per status pull per instance. These are the series
				// the run is analysed from: the per-decision log lines do not
				// survive long enough, since the scheduler rotates its container
				// log within about a minute at the verbosity they need.
				lbl := metrics.Labels{{Name: "instance", Value: f.id}}
				metrics.Gauge("scheduler_fluidserve_observed_step_ms", lbl).Set(observed)
				metrics.Gauge("scheduler_fluidserve_predicted_step_ms", lbl).Set(f.meanStep)
				// The factor actually applied to THIS instance. Published under
				// its own name rather than as a label on the fleet series, so
				// that the existing unlabelled series keeps the meaning every
				// earlier run was analysed with and the two can be read side by
				// side. With per-instance mode off this equals the fleet value
				// on every instance, which is itself the check that the mode is
				// off.
				metrics.Gauge("scheduler_fluidserve_instance_correction", lbl).
					Set(p.capacity.correctionFor(f.id))
				metrics.Gauge("scheduler_fluidserve_headroom_tokens", lbl).Set(f.headroom)
				// An instance with no live request has no latency constraint at
				// all. Reporting -1 rather than leaving the previous value in
				// place keeps the series honest: a stale reading would look like
				// a real constraint that is no longer there.
				metrics.Gauge("scheduler_fluidserve_cap_kv_tokens", lbl).
					Set(finiteOrMinusOne(f.capKv))
				// The physical ceiling, beside the pace one. Admission takes the
				// smaller of the two, so which is smaller decides whether
				// tightening this instance's gate costs it anything: while capMem
				// is the smaller, a tighter gate lowers capKv without lowering
				// min(capKv, capMem), and the class-instance cap is then refusing a
				// placement to protect capacity that was never at risk. Measured,
				// the pace ceiling refused 38 placements per one the physical pool
				// refused on the four-instance 70B fleet, and 0.43 on the
				// eight-instance 8B one. Without this series that comparison can
				// only be inferred from the infeasibility counters.
				metrics.Gauge("scheduler_fluidserve_cap_mem_tokens", lbl).
					Set(finiteOrMinusOne(f.capMem))
				metrics.Gauge("scheduler_fluidserve_projected_kv_tokens", lbl).Set(f.proj)
				metrics.Gauge("scheduler_fluidserve_outflow_tokens", lbl).Set(f.outflow)
				metrics.Gauge("scheduler_fluidserve_live_requests", lbl).Set(float64(len(f.live)))
				metrics.Gauge("scheduler_fluidserve_unachievable_requests", lbl).
					Set(float64(f.unachievable))
				metrics.Gauge("scheduler_fluidserve_tightest_allowance_ms", lbl).
					Set(finiteOrMinusOne(f.tightestAllowance))
				metrics.Gauge("scheduler_fluidserve_gate_allowance_ms", lbl).
					Set(finiteOrMinusOne(f.gateAllowance))
				metrics.Gauge("scheduler_fluidserve_arriving_prefill_tokens", lbl).
					Set(f.arrivingPrefill)
				metrics.Gauge("scheduler_fluidserve_queued_prefill_tokens", lbl).
					Set(f.pendingPrefill)
				metrics.Gauge("scheduler_fluidserve_prefill_duty", lbl).
					Set(p.prefillDutyOf(f.id))
				// The remaining two terms of the prediction.
				//
				// decode_law_ms is the decode law at the batch the PREDICTION is
				// evaluated at, which is the current status rather than the one
				// that was running over the measured interval. Published beside
				// decode_only_ms so that the difference between the two -- how
				// far the batch moved between the two statuses -- is a readable
				// quantity rather than an assumption.
				//
				// pace_ms is the iteration time the planning horizon is
				// converted with. It enters the prefill term twice over: the
				// horizon in milliseconds is horizonSteps x pace, and the
				// arriving prefill is duty x that. Algebraically the prefill term
				// collapses to duty x pace, so an error in pace appears in the
				// prediction multiplied by the duty cycle and is invisible in
				// every other series.
				metrics.Gauge("scheduler_fluidserve_decode_law_ms", lbl).
					Set(p.capacity.decodeStepMs(f.kvLogical, f.nDecode))
				metrics.Gauge("scheduler_fluidserve_pace_ms", lbl).
					Set(p.paceMs(f.id, f.kvLogical, f.nDecode))
				// Telemetry only. This series is how a run is checked for how far
				// past the fleet's capacity it was driven; no decision reads it,
				// which is the whole point of the change that removed it from the
				// projection.
				metrics.Gauge("scheduler_fluidserve_offered_rate_tokens_per_ms",
					metrics.Labels{}).Set(p.registry.offeredRate())
				// What canWait now reserves for everything that happens after a
				// placement, and the mean it is bounded from. Published as a
				// pair because the gap between them IS the correction: the
				// modelled version this replaced had no spread at all, so a run
				// where the two are close is a run where this change could not
				// have mattered.
				if b, n := p.registry.PlacementDelayBound("", p.cfg.zSafety); n >= fsMinPlacementDelaySamples {
					metrics.Gauge("scheduler_fluidserve_placement_delay_bound_ms",
						metrics.Labels{}).Set(b)
					metrics.Gauge("scheduler_fluidserve_placement_delay_mean_ms",
						metrics.Labels{}).Set(p.registry.PlacementDelayMean())
				}
				// And this instance's own, which is what the per-instance mode
				// reads. -1 means it has no samples of its own yet, which is
				// deliberately distinguishable from a genuinely small value.
				if m, n := p.registry.PlacementDelayFor(f.id); n > 0 {
					metrics.Gauge("scheduler_fluidserve_instance_delay_mean_ms", lbl).Set(m)
					metrics.Gauge("scheduler_fluidserve_instance_delay_samples", lbl).Set(float64(n))
				} else {
					metrics.Gauge("scheduler_fluidserve_instance_delay_mean_ms", lbl).Set(-1)
				}
				// The two fleet-wide scalars -- the multiplicative correction and
				// the prefill fraction -- are already published by reportLoop as
				// scheduler_fluidserve_capacity_correction and
				// scheduler_fluidserve_prefill_fraction. Publishing them again
				// here under new names was a duplicate and is not done.
			}
		}
		view.schedulingCtx.fluidserveFlux = f
	}
	p.baseDispatchPolicy.calculateMetrics(inferType, request, instanceViews)
}

// decodeBatchOf is the decode batch as the latency model counts it: the KV in
// logical tokens and the number of requests producing them.
//
// It exists as one function because it is needed in two places -- to PREDICT an
// iteration and to MEASURE one -- and the two must count the same thing. They did
// not. The measurement used SchedulerRunningToDecodeTokensNum and
// SchedulerRunningToDecodeRequestsNum alone while the prediction summed five
// fields, so the decode-only cost subtracted during the measurement was computed
// for a smaller batch than the engine was actually running, and the difference
// was attributed to prefill.
//
// Measured at 80 req/s that put the prefill duty cycle at 0.20 on instances the
// engine reported as carrying no prefill at all (all_prefills_tokens_num = 0,
// waiting_requests = 0). The projection added 8.7 ms to a predicted iteration of
// 46.3 against an observed 37.6, and the gate is 45.0, so no instance was ever
// feasible: 84% of decisions became holds, and deep research spent 8.5 s of its
// 10 s budget waiting for a fleet that was running at 21% KV.
func decodeBatchOf(st *cms.InstanceStatus, view *cms.InstanceView) (kv, n float64) {
	kv = float64(st.HybridSchedulerWaitingToDecodeTokensNum +
		st.SchedulerWaitingToDecodeTokensNum +
		st.SchedulerRunningToDecodeTokensNum +
		st.NumTokensLoadingRequests)
	n = float64(st.HybridSchedulerWaitingToDecodeRequestsNum +
		st.NumLoadingRequests +
		st.SchedulerWaitingToDecodeRequestsNum +
		st.SchedulerRunningToDecodeRequestsNum)
	if view != nil {
		kv += float64(view.NumTokensInflightDispatchDecodeRequests)
		n += float64(view.NumInflightDispatchDecodeRequests)
	}
	return kv, n
}

// stepObservation is the previous status seen from one instance, kept so that
// the mean iteration time can be measured across the interval between two
// statuses.
type stepObservation struct {
	stepID      int64
	timestampMs int64
	kvLogical   float64
	nDecode     float64
	pending     float64
	// meanMs is the mean iteration time measured over the interval that ENDED
	// at this observation, or 0 before one has been measured. It is kept so the
	// planning horizon, which is counted in iterations, can be converted into
	// the milliseconds over which arrivals accumulate.
	meanMs float64
	// prefillDuty is the share of this instance's engine time spent on prefill,
	// smoothed over recent intervals. It is the RATIO of the two smoothed times
	// below rather than a smoothed ratio; see observeInstance for why.
	prefillDuty float64
	// prefillMsEwma and totalMsEwma are the two times the duty cycle is the
	// ratio of, each smoothed separately: milliseconds the engine spent beyond
	// what the decode law accounts for, and milliseconds it spent in total.
	// Kept as times rather than as a ratio because the quantity wanted is a
	// share of engine TIME, and an interval that covers three times as much time
	// is three times as much evidence about that share.
	prefillMsEwma float64
	totalMsEwma   float64
	// elapsedEwma and stepsEwma are what meanMs is the ratio of, for the same
	// reason. One status interval can cover a single 436 ms prefill iteration or
	// twelve 38 ms decode ones; averaging the two intervals' per-iteration times
	// with equal weight answers "the mean over intervals", and the quantity every
	// budget in this policy is expressed in is time per TOKEN, which is the total
	// time divided by the total iterations.
	//
	// Measured over ten million tokens at 80 req/s: the engines' own
	// inter-token latency reads 42.6 ms, the equal-weight average of the same
	// intervals reads 58.7, and the median reads 38.7.
	elapsedEwma float64
	stepsEwma   float64
	// kvSlope is the rate at which this instance's logical KV occupancy has
	// recently been changing, in tokens per millisecond, smoothed over status
	// intervals. Candidate H2 projects with this instead of modelling the growth
	// of the resident set and the release from completions separately.
	//
	// It is not the same quantity as inflow minus outflow, and the difference is
	// the point. Those two terms describe what the requests already resident will
	// do; the measured slope also contains the requests the scheduler places
	// during the interval, which is the term the modelled balance omits. Measured
	// over 14,676 paired samples of the `full` hour, the modelled balance
	// under-predicted the occupancy one horizon later 88.5% of the time by a mean
	// of 101,633 tokens, while the slope projection was unbiased (+1,393) with a
	// mean absolute error of 29,106 against the modelled balance's 106,416.
	kvSlope float64
}

const (
	// The prefill duty cycle below which the first-token estimate stops being
	// stretched by its reciprocal. Above twenty times, a multiplier is no longer
	// a correction. Measured on the mix-shift hour, an instance whose prefill
	// queue exceeds 10,000 tokens runs at 0.43 to 0.46 and an idle one at 0.16
	// to 0.29, so this floor is reached only where there is no queue to stretch
	// and the term it multiplies is near zero regardless.
	fsMinPrefillDuty = 0.05
)

const (
	// Weight of one status interval in the per-instance prefill duty cycle.
	//
	// A status interval is about 500 ms and carries roughly 25 iterations, of
	// which only a few carry a prefill chunk, so a single interval is a noisy
	// estimate of the share. At 0.1 the effective window is around ten intervals
	// (five seconds, some 250 iterations), which averages that noise out while
	// still following a change in the mix within a few seconds.
	//
	// A fast filter is safe here in a way it was not for the step correction,
	// and the reason is the sign of the loop it sits in. Charging more prefill
	// admits less work to this instance, which makes the engine spend LESS time
	// on prefill, which lowers the estimate: the feedback is negative and
	// settles. The correction's loop and the offered-rate loop it replaces were
	// positive in the rejection rate, which is why they needed a time constant
	// far slower than the loop to avoid running away.
	fsPrefillDutyAlpha = 0.1
)

// observeInstance measures how long the engine's iterations actually took since
// the previous status, and returns that mean in milliseconds (or -1 when it
// cannot be measured yet).
//
// The engine also publishes the duration of a single step, but only for steps
// that carried a prefill chunk and only while a bounded profiling budget lasts,
// so it is not a usable signal for decode cost. The step counter and the status
// timestamp are always published, and their differences give
//
//	mean iteration time = (elapsed engine time) / (iterations executed)
//
// over the interval. That is the same quantity the capacity model predicts, and
// measuring it as a window mean rather than per step avoids the attribution
// problem that makes single-step timings unusable here: the engine's scheduler
// runs asynchronously, so an individual step's measured gap is either almost
// zero, when the scheduler ran ahead, or the true forward time, when it blocked.
func (p *fluidserveDispatchPolicy) observeInstance(view *instanceViewScheduling) float64 {
	if view.cmsView == nil || view.cmsView.Status == nil {
		return -1
	}
	st := view.cmsView.Status
	id := view.GetInstanceId()

	curKv, curN := decodeBatchOf(st, view.cmsView)
	cur := stepObservation{
		stepID:      int64(st.StepId),
		timestampMs: st.TimestampMs,
		kvLogical:   curKv,
		nDecode:     curN,
		pending: float64(st.NumUncomputedTokensAllWaitingPrefills +
			st.NumUncomputedTokensSchedulerRunningPrefills),
	}

	p.obsMu.Lock()
	if p.lastObs == nil {
		p.lastObs = map[string]stepObservation{}
	}
	prev, seen := p.lastObs[id]
	// Only advance the stored observation when the engine has actually moved on,
	// so that repeated scheduling calls between two status pulls do not each
	// contribute a sample of the same interval.
	if !seen || cur.stepID > prev.stepID {
		p.lastObs[id] = cur
	}
	p.obsMu.Unlock()

	if !seen || cur.stepID <= prev.stepID || cur.timestampMs <= prev.timestampMs {
		return -1
	}
	steps := cur.stepID - prev.stepID
	elapsed := float64(cur.timestampMs - prev.timestampMs)
	// Guard against a status pair that straddles an engine restart or a long
	// stall, where the ratio would describe neither interval.
	if steps > 10000 || elapsed > 30000 {
		return -1
	}
	// An engine with nothing to decode still advances its step counter, but the
	// wall time between those steps is time spent waiting for work rather than
	// time spent computing. Dividing one by the other would report iteration
	// times of hundreds of milliseconds for an idle instance, which is the
	// opposite of the truth and would make the safety loop back off exactly when
	// there is most room.
	if prev.nDecode < 1 || cur.nDecode < 1 {
		return -1
	}
	measured := elapsed / float64(steps)

	// The same interval also measures how much of the prompts sent here the
	// engine actually had to compute. The decode-only prediction is taken at the
	// START of the interval, because that is the state the engine ran under for
	// most of it, and anything the engine spent beyond it is prefill.
	chunk := 8192.0
	if view.cmsView.Metadata != nil && view.cmsView.Metadata.MaxNumBatchedTokens > 0 {
		chunk = float64(view.cmsView.Metadata.MaxNumBatchedTokens)
	}
	decodeOnly := p.capacity.decodeStepMs(prev.kvLogical, prev.nDecode)
	// Which denominator depends on what the charge was made from, so that the
	// factor corrects the charge rather than re-applying a discount already in
	// it. Both accumulators are drained either way, otherwise the unused one
	// would keep growing and be wrong the moment the flag is flipped mid-run.
	whole := p.registry.takePromptTokens(id)
	charged := p.registry.takeChargedPrefill(id)
	denom, residual := whole, false
	if p.cfg.prefixAware {
		denom, residual = charged, true
	}
	p.capacity.notePrefill(measured, decodeOnly, float64(steps), chunk, denom, residual)

	// The three quantities that decompose the predicted iteration, published
	// here because this is the one place that holds both ends of a measured
	// interval. Without them the only readable series are the prediction and the
	// measurement, and a gap between those two can be produced at four different
	// places -- the decode law, the batch the law is evaluated at, the prefill
	// term, or the multiplicative correction -- with no way to tell which from
	// the outside. Three attempts at this gap have been made by reasoning from
	// the two endpoints alone and all three were wrong, so the decomposition is
	// measured instead.
	//
	//	decode_only_ms   the decode law at the batch that was RUNNING, which is
	//	                 what the prefill attribution subtracts from the measured
	//	                 mean. observed - decode_only is prefill time actually
	//	                 spent, by definition of the attribution.
	//	obs_kv_tokens    the KV the law was evaluated at, so that a gap caused by
	//	                 evaluating it at the wrong batch is visible as such
	//	                 rather than as a law error.
	//	obs_decode_batch same, for the request count term.
	obsLbl := metrics.Labels{{Name: "instance", Value: id}}
	metrics.Gauge("scheduler_fluidserve_decode_only_ms", obsLbl).Set(decodeOnly)
	metrics.Gauge("scheduler_fluidserve_obs_kv_tokens", obsLbl).Set(prev.kvLogical)
	metrics.Gauge("scheduler_fluidserve_obs_decode_batch", obsLbl).Set(prev.nDecode)

	// The same difference measures how much of THIS instance's engine time went
	// to prefill rather than decode. Everything the engine did beyond what the
	// decode law accounts for is prefill work, by the same attribution
	// notePrefill uses; the difference is that this is kept per instance and as
	// a rate, which is what the projection below needs.
	// The duty cycle is a ratio of two accumulated TIMES, smoothed separately
	// and divided at the end, rather than a smoothed average of per-interval
	// ratios clamped at zero.
	//
	// The previous form computed max(0, (measured - decodeOnly) / measured) for
	// each interval and smoothed that. Two things were wrong with it and they
	// pull in opposite directions, which is why the error was not visible as a
	// consistent bias:
	//
	//   the clamp   Half the intervals carry no prefill at all, and on those the
	//               measurement scatters either side of the decode law. Clamping
	//               each sample at zero keeps the intervals that ran slower than
	//               the law and discards the ones that ran faster, so the average
	//               of the clamped samples is the average of the POSITIVE PART,
	//               not the average. Measured at 80 req/s the instantaneous duty
	//               had mean 0.099 and median -0.007, and the smoothed value sat
	//               at 0.163 -- 65% above the quantity it claims to estimate,
	//               entirely from rectified noise.
	//   equal weight  A prefill-carrying interval covers several hundred
	//               milliseconds and a decode-only one about forty. Averaging the
	//               two intervals' ratios with equal weight answers "what share
	//               of a typical interval is prefill", which is not what the
	//               projection needs; carriedPrefillTokens multiplies this by a
	//               horizon in milliseconds, so it needs the share of engine TIME.
	//               Time-weighted, the same run reads 0.32.
	//
	// The two errors are not small and do not cancel: rectification raised the
	// estimate by half, equal weighting halved it. What came out sat between the
	// median observed iteration (38.7 ms) and the mean (57.5 ms), which is why
	// comparing the prediction against one statistic said it was 8 ms high and
	// against the other said it was 6 ms low.
	//
	// Rectifying the RATIO rather than each sample keeps the guarantee that
	// matters -- no negative prefill time is ever projected -- without discarding
	// the intervals that carry the evidence the law is not biased.
	prefillMs := (measured - decodeOnly) * float64(steps)
	totalMs := measured * float64(steps)

	p.obsMu.Lock()
	weighted := measured
	if o, ok := p.lastObs[id]; ok && o.stepID == cur.stepID {
		o.prefillMsEwma = prev.prefillMsEwma +
			fsPrefillDutyAlpha*(prefillMs-prev.prefillMsEwma)
		o.totalMsEwma = prev.totalMsEwma +
			fsPrefillDutyAlpha*(totalMs-prev.totalMsEwma)
		duty := 0.0
		if o.totalMsEwma > 0 {
			duty = o.prefillMsEwma / o.totalMsEwma
		}
		if duty < 0 {
			duty = 0
		}
		if duty > 1 {
			duty = 1
		}
		o.prefillDuty = duty

		// Time per token, as a ratio of two separately smoothed accumulations
		// rather than an average of per-interval ratios. Same correction as the
		// duty cycle above and for the same reason: an interval carrying one
		// 436 ms prefill iteration and an interval carrying twelve 38 ms decode
		// ones are not equal evidence about the time a token waits.
		//
		// This is what the whole policy is anchored to. meanMs sets the pace the
		// planning horizon is converted with, and the value returned from here is
		// what noteResidual trains the multiplicative correction against, so the
		// prediction converges to whatever this says. Anchoring it to the mean
		// over intervals put that target 16 ms above the latency the engines
		// report, and no change to any other term could move it: measured at
		// 80 req/s, halving the duty cycle simply drove the correction up by the
		// same amount and left the prediction where it was.
		// The rate this instance's occupancy is moving at, for candidate H2.
		// Smoothed with the same constant and for the same reason as the duty
		// cycle: one status interval is about 500 ms and a single interval is a
		// noisy estimate, while the feedback through it is negative -- a rising
		// slope raises the projection, which lowers the headroom, which places
		// less here, which lowers the slope -- so a fast filter settles rather
		// than running away.
		o.kvSlope = prev.kvSlope +
			fsPrefillDutyAlpha*((cur.kvLogical-prev.kvLogical)/elapsed-prev.kvSlope)

		o.elapsedEwma = prev.elapsedEwma + fsPrefillDutyAlpha*(elapsed-prev.elapsedEwma)
		o.stepsEwma = prev.stepsEwma +
			fsPrefillDutyAlpha*(float64(steps)-prev.stepsEwma)
		if o.stepsEwma > 0 {
			o.meanMs = o.elapsedEwma / o.stepsEwma
		} else {
			o.meanMs = measured
		}
		weighted = o.meanMs
		p.lastObs[id] = o
	}
	p.obsMu.Unlock()

	obsLbl2 := metrics.Labels{{Name: "instance", Value: id}}
	metrics.Gauge("scheduler_fluidserve_obs_steps", obsLbl2).Set(float64(steps))
	metrics.Gauge("scheduler_fluidserve_raw_step_ms", obsLbl2).Set(measured)

	return weighted
}

// prefillDutyOf is the share of engine time instance `id` has recently spent on
// prefill. Zero before anything has been measured, which is the permissive
// direction: a fresh process starts by admitting more rather than less, and the
// first measurement arrives within one status interval.
func (p *fluidserveDispatchPolicy) prefillDutyOf(id string) float64 {
	p.obsMu.Lock()
	defer p.obsMu.Unlock()
	if o, ok := p.lastObs[id]; ok {
		return o.prefillDuty
	}
	return 0
}

// kvSlopeOf is the rate instance `id`'s logical KV occupancy is moving at, in
// tokens per millisecond. Zero before anything has been measured, which makes
// the projection fall back to the current occupancy -- the permissive direction,
// and the first measurement arrives within one status interval.
func (p *fluidserveDispatchPolicy) kvSlopeOf(id string) float64 {
	p.obsMu.Lock()
	defer p.obsMu.Unlock()
	if o, ok := p.lastObs[id]; ok {
		return o.kvSlope
	}
	return 0
}

// carriedPrefillTokens converts an observed prefill duty cycle into the units
// the capacity model works in.
//
// The model takes queued prefill in TOKENS and turns it into a count of
// chunk-carrying iterations. Here the measurement is a share of engine TIME, so
// it is converted the other way through the same constant: the time the engine
// will spend on prefill over the horizon, divided by what one chunk-carrying
// iteration costs beyond a decode-only one, is the number of such iterations,
// and multiplying by the chunk size puts it back in tokens. Passing it through
// the same conversion the model uses in reverse is what makes the two agree.
func (p *fluidserveDispatchPolicy) carriedPrefillTokens(
	duty, horizonMs, chunk float64) float64 {

	if duty <= 0 || horizonMs <= 0 || chunk <= 0 {
		return 0
	}
	perChunk := p.capacity.prefillStepMs(chunk) - p.capacity.c0
	if math.IsInf(perChunk, 0) || perChunk <= 0 {
		return 0
	}
	return duty * horizonMs / perChunk * chunk
}

// paceMs is the iteration time to convert the planning horizon into a duration.
// The measured one is preferred; before anything has been measured the decode
// law stands in, which understates the duration and therefore the arrivals, so
// a fresh process starts by admitting more rather than less.
func (p *fluidserveDispatchPolicy) paceMs(id string, kvLogical, nDecode float64) float64 {
	p.obsMu.Lock()
	o, ok := p.lastObs[id]
	p.obsMu.Unlock()
	if ok && o.meanMs > 0 {
		return o.meanMs
	}
	return p.capacity.decodeStepMs(kvLogical, nDecode)
}

func (p *fluidserveDispatchPolicy) buildFlux(
	view *instanceViewScheduling, nowMs int64, instances int) *instanceFlux {

	if view.cmsView == nil || view.cmsView.Status == nil {
		return nil
	}
	st := view.cmsView.Status

	f := &instanceFlux{
		id:         view.GetInstanceId(),
		kvPhysical: float64(st.NumUsedGpuTokens),
		kvCapacity: float64(st.NumTotalGpuTokens),
		stepID:     int64(st.StepId),
		chunk:      8192,
		blockSize:  trajDefaultBlockSize,
		instances:  instances,
	}
	if view.cmsView.Metadata != nil && view.cmsView.Metadata.MaxNumBatchedTokens > 0 {
		f.chunk = float64(view.cmsView.Metadata.MaxNumBatchedTokens)
	}
	if view.cmsView.Metadata != nil && view.cmsView.Metadata.BlockSize > 0 {
		f.blockSize = float64(view.cmsView.Metadata.BlockSize)
	}

	// The latency model was fitted against the logical KV count (the sum of
	// each request's computed tokens), which is what the engine's own decode
	// accounting reports and what prefix-cache sharing inflates past the
	// physical pool. Queries have to use the same quantity as the fit.
	f.kvLogical, f.nDecode = decodeBatchOf(st, view.cmsView)
	f.traj = &trajSlot{}
	if p.cfg.trajectory || p.cfg.trajShadow {
		p.trajEngineView(f, st, view.cmsView)
	}
	f.pendingPrefill = math.Max(0, float64(
		st.NumUncomputedTokensAllWaitingPrefills+
			st.NumUncomputedTokensSchedulerRunningPrefills+
			view.cmsView.NumUncomputedTokensInflightDispatchPrefillRequests))

	p.registry.noteWaiting(f.id, st.WaitingRequests)
	f.live = p.registry.reconcile(f.id, int(st.SchedulerRunningToDecodeRequestsNum),
		f.stepID, nowMs)
	if p.registry.exactProgress {
		w := 0
		for i := range f.live {
			if f.live[i].waiting {
				w++
			}
		}
		metrics.Gauge("scheduler_fluidserve_waiting_residents",
			metrics.Labels{{Name: "instance", Value: f.id}}).Set(float64(w))
	}

	// Prefill the instance will carry over the horizon, not just what is queued
	// at this instant.
	//
	// The anticipation is necessary. The engine drains its prefill queue well
	// inside one status pull, so the queued figure read at a sampling instant is
	// usually near zero, while over the horizon the engine spends a real share of
	// every iteration on prompts that arrived in between. Leaving it out does not
	// merely make the prediction low: the measured-against-predicted correction
	// then absorbs the whole difference as a multiplier on the mean, which scales
	// the KV and batch-size terms with it and shrinks the admissible occupancy far
	// more than the missing prefill would. Measured at 600 rpm, that correction
	// climbed to 1.48 on a fleet whose interactive classes were at 100%.
	//
	// What it is built from has changed twice, and the reason is a property the
	// two earlier forms lacked rather than a difference in accuracy.
	//
	// It was this instance's own recent dispatch rate. That reads the scheduler's
	// own output back as an input: a higher estimate tightens the instance's gate,
	// which sends it less, which lowers the estimate. Two runs of the same binary
	// at the same offered rate settled in different places, 8 points apart.
	//
	// It was then the fleet's OFFERED token rate divided by the instance count.
	// That broke the loop through the placement decision but opened one through
	// the admission decision: the offered rate counts requests this policy is
	// about to reject, so with rejection rate s the projection is the served rate
	// over 1-s, and a higher s tightens the gate, which raises s. Measured at
	// 3000 rpm it settled with 54.6% rejected while the engines ran at 32.9 ms
	// against a gate demanding 61.7 ms. Being a fleet average, it was also
	// identical on every instance, so it could not order candidates at all: its
	// entire effect was to raise the level on every instance at once, which
	// closed the fleet to every class simultaneously. That is why 44% of chat --
	// 674-token prompts, which PolyServe served in full -- was rejected.
	//
	// It is now the share of engine time THIS instance has been observed to spend
	// on prefill, projected over the horizon. That quantity is measured at the
	// engine, so no belief of the scheduler's feeds it; it differs between
	// instances, so it orders candidates as well as gating them; and the loop it
	// does sit in has the opposite sign: charging more admits less to this
	// instance, which makes it spend less time on prefill, which lowers the
	// charge.
	//
	// Queue and duty cycle describe overlapping work -- what is queued now is
	// part of what the engine will be observed to prefill next -- so they are
	// combined by taking the larger rather than by adding, which would charge the
	// same prompts twice. Each covers a case the other misses: a burst that has
	// just landed shows in the queue before it shows in the duty cycle, and a
	// steady stream that the engine absorbs between status pulls shows in the
	// duty cycle while the queue reads zero.
	//
	// The horizon is counted in iterations, so it becomes a duration at the pace
	// the instance is delivering. The result is not clamped here because the
	// capacity model already caps the prefill-carrying share of the horizon at
	// one: an engine cannot absorb more than one chunk per iteration however
	// much arrives.
	f.horizonPaceMs = p.paceMs(f.id, f.kvLogical, f.nDecode)
	f.prefillDuty = p.prefillDutyOf(f.id)
	horizonMs := float64(p.paceHorizonSteps()) * f.horizonPaceMs
	f.arrivingPrefill = p.carriedPrefillTokens(f.prefillDuty, horizonMs, f.chunk)
	f.effectivePrefill = math.Max(f.pendingPrefill, f.arrivingPrefill)

	// The pace the instance is delivering right now. It is needed before the
	// loop because a request the instance is ALREADY failing cannot be made to
	// fail by admitting another one, and should therefore not be able to close
	// the instance to everything else.
	f.meanStep = p.capacity.meanStepMs(f.id, f.kvLogical, f.nDecode, f.effectivePrefill,
		f.chunk, p.paceHorizonSteps())

	floor := p.capacity.floorStepMs(f.id)
	f.tightestAllowance = math.Inf(1)
	f.gateAllowance = math.Inf(1)
	f.gateTierNominal = math.Inf(1)
	for i := range f.live {
		if f.live[i].allowanceMs < floor {
			// No batch composition can serve this request within its remaining
			// budget, because even an iteration on an empty instance costs more
			// than the time it has left per token. Holding the instance to that
			// request would stop it accepting anything else without helping this
			// request, so it is excluded from the gate and from the damage
			// estimate, and served on a best-effort basis.
			f.live[i].unachievable = true
			f.unachievable++
			continue
		}
		f.achievable++
		if f.live[i].nominalMs > 0 && f.live[i].nominalMs < f.gateAllowance {
			f.gateAllowance = f.live[i].nominalMs
			f.gateTier = f.live[i].tier
			f.gateTierNominal = f.live[i].nominalMs
		}
		// The protection is against CAUSING a miss. A request whose remaining
		// budget per token is already below what the instance is delivering is
		// being missed now, and refusing new work does not rescue it: the batch
		// it is in keeps running at the pace it is running at, and only shrinks
		// as those requests finish. Letting it set the limit would close the
		// instance to every other class while saving nobody. Measured, that is
		// what happened: instances sat at a tightest allowance of 28 ms against
		// a delivered 32 ms and refused work while holding a third of their
		// admissible occupancy.
		if f.live[i].allowanceMs < f.meanStep {
			continue
		}
		if f.live[i].allowanceMs < f.tightestAllowance {
			f.tightestAllowance = f.live[i].allowanceMs
		}
	}

	f.inflow = f.nDecode * float64(p.cfg.horizonSteps)
	if p.cfg.oracleFlux {
		// With a length in hand the growth is not "the whole horizon" but what
		// the request still owes, capped at the horizon. Residents without a
		// hint keep the flat charge, so a partial table degrades towards the
		// control rather than towards a fleet that looks free.
		f.inflow = 0
		for _, r := range f.live {
			if r.oracleTokens > 0 {
				f.inflow += math.Min(r.remaining, float64(p.cfg.horizonSteps))
			} else {
				f.inflow += float64(p.cfg.horizonSteps)
			}
		}
	}
	f.outflow = p.expectedOutflow(f.live, p.cfg.horizonSteps)
	if p.cfg.kvSlopeProjection {
		// Candidate H2. Project with the rate the engine's occupancy is actually
		// moving at instead of with the two modelled terms.
		//
		// The modelled balance has three terms where the quantity it estimates
		// has four. Occupancy one horizon ahead is the current occupancy, plus
		// the growth of the requests already resident, minus what completions
		// release, PLUS the footprint of the requests the scheduler places
		// during that horizon. The fourth is deliberately absent, because the
		// projection is meant to describe the instance before this one request is
		// added -- but at saturation about 48 placements go to an engine inside
		// one horizon (EXP-47 measured 5.24 per 500 ms status interval), which at
		// a mix-weighted footprint of some 1,732 tokens is about 83,000 tokens
		// the projection does not contain.
		//
		// The observed slope contains all four terms by construction, because it
		// is the difference of two occupancies the engine reported. What it gives
		// up is the ability to say WHY the occupancy is moving, which nothing in
		// the decision needs: the tests downstream compare a projected occupancy
		// against a capacity.
		//
		// The three properties that made the offered-rate projection wrong in v18
		// (section 15.3-15.4) are all absent here. The value differs per instance,
		// so it contributes to ordering candidates rather than shifting every
		// gate by the same amount. It is measured from the engine, so the loop is
		// negative and settles. And it counts requests that were actually placed
		// rather than requests that arrived, so a rising rejection rate cannot
		// feed back into a tighter gate.
		//
		// inflow and outflow are still published, as the positive and negative
		// part of the same movement, so the existing series keep a meaning.
		delta := p.kvSlopeOf(f.id) * horizonMs
		if delta >= 0 {
			f.inflow, f.outflow = delta, 0
		} else {
			f.inflow, f.outflow = 0, -delta
		}
	}
	if !p.cfg.enableFlux {
		// Ablation: fall back to judging the instance on its current occupancy
		// alone, which is what a level-based controller does.
		f.inflow, f.outflow = 0, 0
	}
	// The fourth term. inflow is what the requests ALREADY DECODING will produce
	// and this is the prompt mass of requests that will START during the horizon;
	// the two count different requests and neither contains the other, so this is
	// added rather than substituted. Off by default.
	f.arrivals = p.arrivalsPerHorizon(f.id, horizonMs, nowMs)
	f.proj = f.kvLogical + f.inflow + f.arrivals - f.outflow
	if f.proj < 0 {
		f.proj = 0
	}
	if p.cfg.peakForecast {
		f.proj = p.peakForecast(f, nowMs)
	}
	if p.cfg.shadowVariants {
		f.vPeakMean, f.vPeakZ = p.variantPeak(f, nowMs)
	}

	f.capKv = p.capacity.maxKvForAllowance(
		f.id, f.gateAllowance*p.gateUtil(), f.nDecode,
		f.effectivePrefill, f.chunk, p.paceHorizonSteps())
	if p.cfg.slackProtect {
		allow := f.gateAllowance * fsAllowanceUtilisation
		if p.cfg.ladderGate {
			allow = p.residentLadderAllowance(f)
		}
		f.capKv = p.sustainedMaxKv(f, allow)
	}

	// Physical capacity, converted into the logical units everything else is in.
	// The ratio is measured rather than assumed because prefix-cache sharing
	// makes it workload dependent: EXP-16 saw 7.0M logical tokens on a fleet
	// whose physical pool is about 0.6M, a ratio near 0.09.
	//
	// The floor matters. An instance that has just drained reports zero physical
	// tokens while its logical decode accounting is still catching up, giving a
	// ratio near zero and, once divided through, a memory capacity three orders
	// of magnitude too large. The floor is set an order of magnitude below the
	// lowest ratio ever measured, so it bounds nonsense without interfering with
	// a real reading.
	ratio := 1.0
	if f.kvLogical > 1000 && f.kvPhysical > 1000 {
		ratio = f.kvPhysical / f.kvLogical
	}
	if ratio < 0.01 {
		ratio = 0.01
	}
	if ratio > 1 {
		ratio = 1
	}
	safety := p.cfg.memorySafety
	if safety <= 0 {
		safety = fsMemorySafety
	}
	f.capMem = f.kvCapacity * safety / ratio
	f.sharing = ratio

	limit := math.Min(f.capKv, f.capMem)
	f.headroom = limit - f.proj

	// The KV price advances once per engine status (fluidserve_price.go).
	statusKey, statusMs := int64(st.TimestampMs), int64(st.TimestampMs)
	if statusKey == 0 {
		statusKey, statusMs = f.stepID, nowMs
	}
	p.updateKvPrice(f, statusKey, statusMs)
	return f
}

// expectedOutflow is the KV expected to be released over the horizon, reduced
// by a multiple of its standard deviation.
//
// Each request contributes its whole footprint with the probability that it
// finishes within the horizon, so the sum is over independent Bernoulli terms
// scaled by the footprint, and the variance follows directly. Subtracting
// z standard deviations turns the mean into a lower confidence bound, which is
// the conservative direction: releasing less than predicted only costs some
// utilisation, while releasing more than predicted means the instance was
// admitted past what it can hold.
func (p *fluidserveDispatchPolicy) expectedOutflow(live []liveRequest, horizon int) float64 {
	mean, variance := 0.0, 0.0
	for _, r := range live {
		if r.waiting {
			// Queued or preempted: it is not decoding, so it cannot finish
			// within the horizon from where it stands (--exact-progress).
			continue
		}
		prof := p.lengths.forTier(r.tier)
		if prof == nil {
			continue
		}
		q := prof.completionProb(r.j, horizon)
		if p.cfg.oracleFlux && r.oracleTokens > 0 {
			// A length, not a distribution: finishing inside the horizon is a
			// fact. q is 0 or 1, which also zeroes this request's term in the
			// variance below.
			if r.remaining <= float64(horizon) {
				q = 1
			} else {
				q = 0
			}
		}
		mean += q * r.kvTokens
		variance += q * (1 - q) * r.kvTokens * r.kvTokens
	}
	out := mean - p.cfg.zSafety*math.Sqrt(variance)
	if out < 0 {
		return 0
	}
	return out
}

// The per-decision log lines below are V(5), not V(3), and that is a
// performance decision rather than a taste one. The scheduler is deployed at
// -v 4, one line is emitted per scheduling call, and a held request re-enters
// the path at every retry, so at 3000 rpm the rate is around 400 lines a second
// through a mutex-protected writer. Measured, the whole call cost 4.0 ms
// against 0.109 ms for a policy that does not hold, and the scheduling path is
// serialised under the cluster-view lock, so that is 1.6 s of work offered per
// second and the requests queue in front of it. What the run is analysed from
// is the metric series, which the CLAUDE.md note already says; the lines are
// for reading one decision by hand at -v 5.
//
// fluidserveSelector holds the whole decision. Everything is done here rather
// than split across filters because the choice is not "which instances are
// acceptable" followed by "which is best" -- waiting and rejecting are also
// options, and choosing either needs to compare against every instance at once.
type fluidserveSelector struct {
	policy *fluidserveDispatchPolicy
}

type candidate struct {
	flux     *instanceFlux
	view     *instanceViewScheduling
	feasible bool
	// shadow is the verdict of the shadow judge per variant (fluidserve_shadow.go);
	// shadowOn says whether it was computed.
	shadow   [nShadowVariants]bool
	shadowOn bool
	// ledger is the shadow ledger's verdict per variant (fluidserve_ledger.go).
	ledger   [nLedgerVariants]bool
	ledgerOn bool
	// variant/variantOn: verdicts of the shadow variants (fluidserve_variants.go).
	variant   [nVariants]bool
	variantOn bool
	// ownPaceAfter is the pace the arriving request's own budget is judged by:
	// meanAfter, or the sustained step under --fluidserve-slack-protect.
	ownPaceAfter float64
	// ownAllowance is the arriving request's ladder allowance under
	// --fluidserve-ladder-gate (0 otherwise).
	ownAllowance float64
	// share is the fraction of the requests on this instance that belong to the
	// arriving request's class. It orders the FEASIBLE set only.
	share float64
	// sameCount is the same quantity UNNORMALISED: how many requests of the
	// arriving class this instance holds. Used when the affinity metric is
	// `count`; see sortCandidates for why the choice matters.
	sameCount int
	// harm is the slack that the still-achievable requests on this instance
	// would lose. It orders the INFEASIBLE set only.
	harm float64
	// room is free space after admitting, as a fraction of the instance's
	// physical capacity. It breaks ties in both sets.
	room       float64
	meanBefore float64
	meanAfter  float64
	gateAfter  float64
	// incumbentAfter is the pace this candidate must also fit to avoid pushing
	// a request already here past what it has LEFT. It is the instance's
	// tightest remaining budget, or +Inf when --fluidserve-incumbent-balance is
	// off. Stored for the same reason gateAfter is: the reason counter and the
	// snapshot comparison must read the condition the decision read, not
	// recompute a different one.
	incumbentAfter float64
	headroomAfter  float64
	// missesTtftDeadline is true when a placement here could not deliver this
	// request's FIRST TOKEN inside its budget, counting the wait it has already
	// spent and the prefill queued ahead of it on this instance. Computed for
	// every candidate; whether `feasible` reads it is --fluidserve-deadline-feasible.
	missesTtftDeadline bool
	// missesOwnBudget is true when placing the request here, right now, would
	// still miss the budget the request itself is judged by.
	missesOwnBudget bool
	prefillMs       float64
	// The two terms prefillMs is the sum of, kept apart for the dispatch line.
	// The offline analysis of the eight-instance hour could not separate them:
	// the pendingPrefill and arrivingPrefill gauges are written on every
	// candidate evaluation and scraped at 1 Hz, so at roughly 1,600 evaluations
	// per second the stored value is one arbitrary sample and reconstructing the
	// queue term from it had a median absolute error of 438 ms. Which of the two
	// terms carries the error is the open question about the forecast, so the
	// split is recorded rather than inferred.
	prefillOwnMs   float64
	prefillQueueMs float64
	// prefillCharge is the prompt tokens this placement was priced at on THIS
	// instance: the whole prompt scaled by the fleet factor when the prefix
	// index is off, and the prompt minus the blocks the instance is believed to
	// hold when it is on. Carried on the candidate so that commit records the
	// same number the decision was made from, which is what the calibration
	// divides by.
	prefillCharge float64
	// prefillRaw is the same charge BEFORE the calibration multiplies it. The
	// calibration divides by this, not by prefillCharge; see prefillChargeFor.
	prefillRaw float64

	// snapFeasible is what the SAME test would have returned had the instance
	// been judged on the KV it holds right now instead of on the projection.
	// Nothing reads it; it exists to be counted.
	//
	// The projection enters the decision at exactly one place, newKv = proj +
	// cost, and everything downstream follows from that. Measured at 80 req/s
	// the projection sits 48,501 tokens below the snapshot, which through the
	// decode law's KV coefficient is 0.68 ms on a predicted iteration of about
	// 46 against a gate of 45. So it can only change a decision when the
	// prediction lands within 0.68 ms of the gate, and how often that happens is
	// a fact about the workload that no amount of reasoning settles.
	//
	// Counted here rather than measured by running the ablation as a separate
	// arm, because that arm's effect reaches the score only after passing
	// through the feedback the change itself causes: fewer placements, a lighter
	// engine, a lower measured iteration time, and a correction factor that
	// follows it down. v25 was lost to exactly that loop. Computing both answers
	// from the same state at the same instant measures the projection where it
	// enters, before any of that.
	//
	// What this does NOT measure: the trajectory a snapshot-only policy would
	// have followed from the start. It is the marginal effect, not the system
	// effect, and it is meant to decide whether the system-effect experiment is
	// worth its two hours.
	snapFeasible bool
	snapRoom     float64
	// priceCost is the request's expected lifetime KV use on this instance and
	// priceCharge the price times it, set only with --fluidserve-kv-price=on
	// (priceCharge also breaks affinity ties there). pricedOut: the candidate was
	// feasible on every other condition and the price refused it (on or shadow).
	priceCost   float64
	priceCharge float64
	pricedOut   bool
	// memStockSole: with --fluidserve-kv-price=stock, the physical-stock memory
	// test was the only condition refusing this candidate (EXP-177 cand. A).
	memStockSole bool
	// paceUse is the GPU time (ms) the request adds over its lifetime on this
	// instance and paceSole whether the pace conditions (gate, incumbents)
	// alone refused it (dual mode only).
	paceUse  float64
	paceSole bool
	// traj is the v0.7-alpha verdict on this candidate and trajOn whether it
	// was computed (--fluidserve-trajectory or --fluidserve-traj-shadow).
	traj   trajVerdict
	trajOn bool
}

func (s *fluidserveSelector) selectInstance(
	instances map[string]*instanceViewScheduling, fallback bool) *instanceViewScheduling {

	p := s.policy
	if len(instances) == 0 {
		return nil
	}

	// Every view carries the same request context; take it from any of them.
	var req *fluidserveRequest
	for _, v := range instances {
		req = v.schedulingCtx.fluidserveRequest
		break
	}
	if req == nil {
		klog.Warning("FluidServe selector: no request context, falling back to first instance")
		return anyInstance(instances)
	}

	cands := make([]candidate, 0, len(instances))
	for _, view := range viewsInOrder(instances) {
		f := view.schedulingCtx.fluidserveFlux
		if f == nil {
			continue
		}
		cands = append(cands, p.evaluate(f, view, req))
	}
	if len(cands) == 0 {
		return nil
	}
	// v0.7-alpha (fluidserve_trajectory.go). With --fluidserve-trajectory the
	// trajectory judgments REPLACE each candidate's feasibility here, before
	// anything downstream reads it; with --fluidserve-traj-shadow they are only
	// recorded, and trajChoice (below, after the class pin and the instance
	// cap) is the instance they would have routed to ("" for none). Both off:
	// nothing is computed.
	p.trajJudgeCandidates(cands, req)
	cands = p.applyClassPin(cands, instances, req)
	// Whether the instance cap ALONE left this request with nowhere to go.
	//
	// instcap_blocked_feasible_total counts feasible instances the cap removed,
	// which is an upper bound on cap-caused non-placement and not a measurement
	// of it: a cycle that loses one feasible instance to the cap still routes if
	// another feasible one survives. On the eight-instance hour two windows
	// recorded 25,045 and 13,514 blocked-feasible chat candidates with zero
	// non-placing chat cycles, so the counter could not be converted into
	// refusals at all. This is the same `sole` construction the feasibility
	// conjunction already uses: it fires only when the permitted set has no
	// feasible member and the excluded set had one.
	feasibleBeforeCap := false
	for i := range cands {
		if cands[i].feasible {
			feasibleBeforeCap = true
			break
		}
	}
	cands = p.applyInstanceCap(cands, req)
	trajChoice := p.trajShadowChoice(cands)
	p.countPriceDecision(cands, req)
	if feasibleBeforeCap {
		feasibleAfterCap := false
		for i := range cands {
			if cands[i].feasible {
				feasibleAfterCap = true
				break
			}
		}
		if !feasibleAfterCap {
			metrics.Counter("scheduler_fluidserve_instcap_sole_block_total",
				capTierLabel(req.tier)).Inc()
		}
	}
	if len(cands) == 0 {
		// applyClassPin can return an empty slice only through its own
		// fallback bug surface and applyInstanceCap refuses to empty the list,
		// but an empty slice panics at cands[0] below, so guard it once here.
		return nil
	}
	if p.cfg.shadowHorizon > 0 {
		p.shadowCountDecision(cands, req)
	}
	if p.cfg.shadowLedger {
		p.ledgerCountDecision(cands, req)
	}
	if p.cfg.shadowVariants {
		p.variantCountDecision(cands, req)
	}
	// Would the projection have changed what happens to THIS request, as opposed
	// to what one instance looked like? Two different answers count separately:
	// whether the request gets placed at all, and if it does, whether it goes
	// somewhere else.
	anyFeasible, anySnap := false, false
	for i := range cands {
		anyFeasible = anyFeasible || cands[i].feasible
		anySnap = anySnap || cands[i].snapFeasible
	}
	metrics.Counter("scheduler_fluidserve_flux_evaluations_total",
		metrics.Labels{{Name: "level", Value: "decision"}}).Inc()
	if anyFeasible != anySnap {
		metrics.Counter("scheduler_fluidserve_flux_flips_total",
			metrics.Labels{{Name: "level", Value: "decision"}}).Inc()
	} else if anyFeasible {
		snap := make([]candidate, len(cands))
		copy(snap, cands)
		for i := range snap {
			snap[i].feasible = snap[i].snapFeasible
			snap[i].room = snap[i].snapRoom
		}
		sortCandidates(snap, p.affinityWeight(), p.cfg.affinityMetric)
		sortCandidates(cands, p.affinityWeight(), p.cfg.affinityMetric)
		if snap[0].flux.id != cands[0].flux.id {
			metrics.Counter("scheduler_fluidserve_flux_flips_total",
				metrics.Labels{{Name: "level", Value: "target"}}).Inc()
		}
	}

	sortCandidates(cands, p.affinityWeight(), p.cfg.affinityMetric)
	// v0.7-alpha with --fluidserve-traj-routing=loss: the feasible prefix is
	// re-ordered by capacity loss. The infeasible suffix keeps the v0.62 order,
	// so the hold-or-reject path below reads the same `best` it reads in v0.62.
	p.trajRank(cands)

	p.countSortPath(cands)

	best := cands[0]
	if best.feasible {
		if p.cfg.shadowVariants {
			p.variantLog(req, "route")
		}
		p.trajShadowNote(req, trajChoice, best.flux.id)
		p.commit(best, req, "route")
		return best.view
	}

	// EXP-177 candidate A: demand this instance could not take for memory
	// alone feeds its KV price (the request is held or shed below either way).
	if kvPriceStockLike(p.cfg.kvPrice) {
		for i := range cands {
			if cands[i].memStockSole {
				p.noteUnmetKv(cands[i].flux.id, req.id, cands[i].prefillRaw)
			}
			if kvPricePaced(p.cfg.kvPrice) && cands[i].paceSole && req.expectedToks > 0 {
				p.noteUnmetPace(cands[i].flux.id, req.id, cands[i].paceUse/req.expectedToks)
			}
		}
	}

	// Nothing can take the request within the pace its class was promised.
	// Waiting at the gateway costs the fleet nothing and keeps every option
	// open, so it is preferred for as long as the request can still afford it.
	realPend := p.cfg.enablePend && p.canWait(best, req)
	if p.cfg.shadowVariants {
		p.variantNoteWait(best, req, realPend)
	}
	if realPend {
		p.trajShadowNote(req, trajChoice, "")
		metrics.Counter("scheduler_fluidserve_decisions_total",
			metrics.Labels{{Name: "decision", Value: "pend"}}).Inc()
		klog.V(5).Infof("FluidServe pends request %s (tier %dms, waited %dms): best "+
			"instance %s would run at %.1fms per token against a gate of %.1fms",
			req.id, req.tier, req.nowMs-req.arrivedMs, best.flux.id,
			best.meanAfter, best.gateAfter)
		return nil
	}

	// Out of time to wait. Either the request can still meet its own budget on
	// the best instance available, in which case place it there even though
	// doing so pushes that instance past the pace it was holding; or it cannot,
	// in which case it is going to be a violation whatever happens next and the
	// only remaining question is whether it takes other requests down with it.
	// The test is against the placement that would actually be made, which is
	// the least damaging one, not against the best outcome available anywhere.
	// Another instance can sometimes still serve this request, and the reason
	// not to use it is the reason it was not chosen: doing so would push
	// requests that can still meet their budgets past them. Trading several
	// incumbents that are on track for one arrival is a losing trade under a
	// per-request rule, so if the placement we are willing to make would miss,
	// the placement is not worth making at all.
	// Which candidate the shed test reads is the axis of the independent
	// combination ablation. Coupled -- the default and every experiment so far --
	// asks about `best`, the placement that would actually be made. The fleet
	// form asks about the average of what the candidates would give, so the
	// refusal is made without knowing where the request would have gone.
	shedTest := best.missesOwnBudget
	if p.cfg.shedFleetScale > 0 {
		shedTest = p.missesOnFleet(req, cands, p.cfg.shedFleetScale)
	}
	// Two reasons to refuse, counted apart because they are different
	// statements. "cannot_meet": placing the request now would miss its own
	// budget -- refusing protects the request's class from a certain
	// violation occupying a slot. "no_feasible": the request could still meet
	// its budget, but every permitted placement is predicted to push requests
	// already running past theirs -- refusing protects the admitted. The
	// second used to fall through to a forced placement; with
	// --fluidserve-enable-force=false it is an explicit early rejection
	// instead, which is what the original design table specified for an
	// expired latency-sensitive request.
	shedReason := ""
	switch {
	case p.cfg.enableShed && shedTest:
		shedReason = "cannot_meet"
	case !p.cfg.enableForce:
		shedReason = "no_feasible"
	}
	if shedReason != "" {
		if p.cfg.shadowVariants {
			p.variantLog(req, "shed")
		}
		p.trajShadowNote(req, trajChoice, "")
		p.registry.forget(req.id)
		metrics.Counter("scheduler_fluidserve_decisions_total",
			metrics.Labels{{Name: "decision", Value: "shed"}}).Inc()
		metrics.Counter("scheduler_fluidserve_shed_reason_total",
			metrics.Labels{{Name: "reason", Value: shedReason}}).Inc()
		// The same line commit() writes, for a request that is refused instead
		// of placed. Without it the offline join sees only the placements, and
		// "the estimate never reaches the budget" cannot be told apart from
		// "everything that reached the budget was already refused and so is not
		// in the file" -- which were the two readings of the same table that
		// could not be separated after the control condition.
		//
		// There is no dispatch line for a refused request, so the analysis takes
		// the waited figure from this line rather than from a placement instant.
		// The reason token goes at the END of the line: the offline scripts
		// that parse fsplacement lines read the positional fields up to inst=,
		// and none of their patterns anchor at the line end.
		klog.Infof("[Schedule] dispatch request %s fsplacement tier=%d waited=%d "+
			"prefillest=%.1f prefillraw=%.1f prompt=%d decision=%s inst=%s reason=%s "+
			"prefillown=%.1f prefillqueue=%.1f",
			req.id, req.tier, req.nowMs-req.arrivedMs, best.prefillMs,
			best.prefillRaw, req.promptTokens, "shed", best.flux.id, shedReason,
			best.prefillOwnMs, best.prefillQueueMs)
		p.noteShed(req.id)
		klog.V(5).Infof("FluidServe sheds request %s (tier %dms, waited %dms): "+
			"placing it on %s would give %.1fms per token and %.0fms to first "+
			"token, and its budget no longer allows either",
			req.id, req.tier, req.nowMs-req.arrivedMs, best.flux.id,
			best.meanAfter, float64(req.nowMs-req.arrivedMs)+best.prefillMs)
		return nil
	}

	p.trajShadowNote(req, trajChoice, best.flux.id)
	p.commit(best, req, "force")
	return best.view
}

// sortCandidates puts the feasible instances first and orders each group by the
// quantity that group is chosen on.
//
// Feasible: most of this class first. An instance that already holds a class is
// the one to keep giving it, because an instance's admissible occupancy is set
// by the tightest pace on it, so mixing classes wastes capacity in both
// directions -- a tight request on a loose instance pulls the whole instance
// down, and a loose request on a tight instance gets less room than its budget
// entitles it to. Filling one instance with one class until it can take no more
// is what produces a separation without any instance being assigned to a class,
// and the feasibility test is what stops the filling.
//
// Infeasible: least damage first. Nothing here can serve the request at its
// promised pace, so the question is no longer where it runs best but which
// instance loses the least by taking it.
// The weight `w` is how strongly the class preference counts against free space
// in the feasible group. The two quantities are both fractions between 0 and 1 --
// share is the fraction of the instance's requests that belong to this class,
// room is the free space left after admitting as a fraction of the instance's
// physical capacity -- so a weighted sum of them is a comparison between
// commensurable things and needs no scaling constant.
//
// At w=1 the sum is the share, and equal shares fall through to the room
// comparison below, which is exactly the lexicographic order this function
// applied before EXP-58. At w=0 the sum is the room and the class plays no part,
// which is the ordering --fluidserve-enable-affinity=false produces. So the
// endpoints are the two arms EXP-56 measured and the values between them are the
// axis that experiment could not sweep.
// countSortPath records WHICH branch of sortCandidates decided this placement.
// It changes no decision; every value it reads is already on the candidate.
//
// Why it exists. Two readings of the sort were made from the code and could not
// be told apart from the data on disk, because the dispatch log records only the
// instance chosen. The first is that classShare is a RATIO and saturates at 1.0,
// so instances a class already dominates score identically and the comparator
// falls through to free space, which prefers the emptier one -- spreading the
// class instead of filling one instance, which is what the comment on
// sortCandidates says should happen. Reconstructed from residency, the top share
// was exactly tied on 45.7% of chat placements in the 93%-chat segment of the
// mix-shift trace against 1.2% when the same instants are ranked by COUNT. The
// second is that the top-share instance was simply not feasible, which is the
// only other way the sort can pass it over. The reconstruction cannot separate
// them because it rebuilds share from the client's residency while the policy
// counts its own registry.
//
// Three series, all labelled so one scrape answers the question:
//
//	scheduler_fluidserve_sort_tie_total{width}   how many FEASIBLE candidates
//	    shared the top score. width=1 means the score decided; width>1 means the
//	    room tie-break decided, and width is how many instances it chose among.
//	scheduler_fluidserve_topshare_total{outcome} whether the candidate with the
//	    highest share was the one taken, and if not, whether it was feasible.
//	    `blocked` is the case the second reading predicts; `tie` is the first.
//	scheduler_fluidserve_topshare_blocked_total{reason} which predicate stopped
//	    it, recomputed from the candidate's own stored fields by the same
//	    expressions the feasibility test uses.
func (p *fluidserveDispatchPolicy) countSortPath(c []candidate) {
	if len(c) == 0 {
		return
	}
	width := 0
	if c[0].feasible {
		w := p.affinityWeight()
		affOf := func(x candidate) float64 { return x.share }
		if p.cfg.affinityMetric == affinityMetricCount {
			maxN := 0
			for _, x := range c {
				if x.sameCount > maxN {
					maxN = x.sameCount
				}
			}
			if maxN > 0 {
				affOf = func(x candidate) float64 { return float64(x.sameCount) / float64(maxN) }
			}
		}
		top := w*affOf(c[0]) + (1-w)*c[0].room
		for _, x := range c {
			if !x.feasible {
				break
			}
			if s := w*affOf(x) + (1-w)*x.room; s == top {
				width++
			}
		}
	}
	metrics.Counter("scheduler_fluidserve_sort_tie_total",
		metrics.Labels{{Name: "width", Value: strconv.Itoa(width)}}).Inc()

	// The highest share on the fleet, and one candidate holding it.
	hi, at := -1.0, -1
	for i, x := range c {
		if x.share > hi {
			hi, at = x.share, i
		}
	}
	if at < 0 {
		return
	}
	outcome := "taken"
	switch {
	case c[0].share == hi:
		// The chosen one is at the top share. It may still be one of several.
		if width > 1 {
			outcome = "tie"
		}
	case c[at].feasible:
		// Feasible, higher share, and not chosen. The sort should not allow
		// this; count it separately rather than assume it cannot happen.
		outcome = "passed_over"
	default:
		outcome = "blocked"
		for _, r := range infeasibleReasons(&c[at]) {
			metrics.Counter("scheduler_fluidserve_topshare_blocked_total",
				metrics.Labels{{Name: "reason", Value: r}}).Inc()
		}
	}
	metrics.Counter("scheduler_fluidserve_topshare_total",
		metrics.Labels{{Name: "outcome", Value: outcome}}).Inc()
}

// infeasibleReasons recomputes why a candidate failed, from the fields the
// evaluation already stored. The expressions are the ones in the feasibility
// test; a candidate can fail several at once and all are counted.
func infeasibleReasons(c *candidate) []string {
	var out []string
	if math.IsInf(c.meanAfter, 0) {
		return []string{"unpredictable"}
	}
	if c.meanAfter > c.gateAfter {
		out = append(out, "gate")
	}
	if c.flux != nil && c.meanAfter > c.incumbentAfter {
		out = append(out, "incumbents")
	}
	if c.headroomAfter < 0 {
		out = append(out, "memory")
	}
	if len(out) == 0 {
		out = append(out, "other")
	}
	return out
}

// affinityMetric selects what "most of this class" means. See the note above
// sortCandidates.
const (
	affinityMetricShare = "share"
	affinityMetricCount = "count"
)

func sortCandidates(c []candidate, w float64, metric string) {
	// `share` is a RATIO and saturates at 1.0, so every instance the class
	// already dominates scores the same and the comparator falls through to the
	// room tie-break, which prefers the instance with MORE free space. That
	// spreads the class across the instances it has taken instead of filling
	// one, which is the opposite of what the note above this function describes.
	// Reconstructed from residency on the mix-shift trace, the top share was
	// exactly tied on 45.7% of chat placements in the 93%-chat segment while the
	// same instants ranked by COUNT were tied on 1.2%.
	//
	// `count` normalises by the largest count among the candidates instead of by
	// the instance's own occupancy. At w=1 that orders exactly by how many of the
	// class the instance holds, so the fullest keeps winning until the
	// feasibility test stops it; below w=1 it stays in 0..1 and therefore
	// commensurable with room, which is the property the weighted sum needs.
	aff := func(i int) float64 { return c[i].share }
	if metric == affinityMetricCount {
		maxN := 0
		for i := range c {
			if c[i].sameCount > maxN {
				maxN = c[i].sameCount
			}
		}
		if maxN > 0 {
			aff = func(i int) float64 { return float64(c[i].sameCount) / float64(maxN) }
		}
	}
	score := func(i int) float64 { return w*aff(i) + (1-w)*c[i].room }
	sort.Slice(c, func(a, b int) bool {
		if c[a].feasible != c[b].feasible {
			return c[a].feasible
		}
		if c[a].feasible {
			if sa, sb := score(a), score(b); sa != sb {
				return sa > sb
			}
		} else if c[a].harm != c[b].harm {
			return c[a].harm < c[b].harm
		}
		// The KV price (--fluidserve-kv-price=on): among equally preferred
		// instances, the one where this request costs least at current prices.
		// Zero everywhere when the price is off, so this never decides there.
		if c[a].feasible && c[a].priceCharge != c[b].priceCharge {
			return c[a].priceCharge < c[b].priceCharge
		}
		if c[a].room != c[b].room {
			return c[a].room > c[b].room
		}
		// Deterministic order so a run can be reproduced; Go randomises map
		// iteration, which would otherwise make two identical runs differ.
		return c[a].flux.id < c[b].flux.id
	})
}

func anyInstance(instances map[string]*instanceViewScheduling) *instanceViewScheduling {
	ids := make([]string, 0, len(instances))
	for id := range instances {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return instances[ids[0]]
}

// prefillChargeFor is how many prompt tokens this instance would actually have
// to compute for this request.
//
// Two regimes, and the difference between them is where the quantity comes from
// rather than how large it is.
//
//	prefix index off   the whole prompt scaled by capacityModel.prefillFractionOf,
//	                   one measured fleet-wide ratio. It is right about the level
//	                   -- charging a 6,472-token agent prompt in full raised the
//	                   predicted iteration by about 15 ms and made that class
//	                   infeasible almost everywhere, producing a 28.8% rejection
//	                   rate while the engines ran at 13.5 ms against budgets of 50
//	                   and 100 -- and it says nothing about WHICH instance is
//	                   cheap for this prompt, because it is the same number on all
//	                   of them.
//	prefix index on    the prompt minus the leading blocks this instance is
//	                   believed to already hold, then scaled by the same factor,
//	                   which now means the RESIDUAL error of that belief rather
//	                   than the discount itself. See notePrefill.
//
// With no hashes -- no token ids from the gateway, or a prompt shorter than one
// block -- the hit is zero and the two regimes coincide, so a request the index
// cannot speak about is charged exactly what it was charged before.
// The two returns are the SAME quantity before and after the calibration, and
// they are both needed because they go to different places. `charged` is what
// the decision is made from. `raw` is what the calibration must divide by, and
// dividing by `charged` instead makes the factor feed back on itself: with
// kappa applied to the charge and then measured as computed/charge, the
// equilibrium is kappa^2 = computed/raw, so kappa settles at the SQUARE ROOT of
// the residual it is meant to be. That was the first implementation, and it
// showed up in EXP-67 as kappa sitting at 0.55 to 0.8 where the design said
// 1.0 +/- 0.25. The direction is safe -- sqrt(r) > r for r < 1, so it charges
// more than it should rather than less -- but it leaves the whole gap between
// r and sqrt(r) unclaimed. See TestCalibrationConvergesToTheResidual.
func (p *fluidserveDispatchPolicy) prefillChargeFor(
	req *fluidserveRequest, instanceID string) (charged, raw float64) {

	raw = float64(req.promptTokens)
	if p.cfg.prefixAware && p.prefix != nil {
		hit := float64(p.prefix.hitTokens(req.promptHashes, instanceID))
		if hit > raw {
			hit = raw
		}
		raw -= hit
		if !p.cfg.prefixCalibrate {
			return raw, raw
		}
	}
	return raw * p.capacity.prefillFractionOf(), raw
}

// costOf is the KV a request adds over the horizon: its prompt, plus the tokens
// it will produce while the horizon lasts. A request that will outlive the
// horizon is charged only for the part that falls inside it, because the
// horizon is also the window over which the release of everything else is
// counted.
func (p *fluidserveDispatchPolicy) costOf(req *fluidserveRequest) float64 {
	// The charging window is normally the planning horizon, and is separable from
	// it so that this term can be ablated on its own. Moving the planning horizon
	// instead also moves the pace estimate -- meanStepMs divides the prefill
	// fraction by the same number -- so a small planning horizon refuses on the
	// pace rather than on the charge, which is what EXP-133's last step measured
	// by accident. See --fluidserve-charge-horizon.
	h := p.cfg.chargeHorizon
	if h <= 0 {
		h = p.cfg.horizonSteps
	}
	if p.cfg.chargePromptOnly {
		return float64(req.promptTokens)
	}
	growth := math.Min(float64(h), req.expectedToks)
	return float64(req.promptTokens) + growth
}

// paceHorizonSteps is the horizon the pace estimate divides queued prefill by
// (--fluidserve-pace-horizon, EXP-151). EXP-149/150 measured, on the same
// instance state, that this denominator is what most of the planning horizon's
// effect on feasibility comes from, so it is separable from the projection
// and the charge.
// gateUtil is the gate's share of the nominal budget (--fluidserve-gate-utilisation),
// fsAllowanceUtilisation when unset.
func (p *fluidserveDispatchPolicy) gateUtil() float64 {
	if p.cfg.gateUtil > 0 {
		return p.cfg.gateUtil
	}
	return fsAllowanceUtilisation
}

func (p *fluidserveDispatchPolicy) paceHorizonSteps() int {
	if p.cfg.paceHorizon > 0 {
		return p.cfg.paceHorizon
	}
	return p.cfg.horizonSteps
}

func (p *fluidserveDispatchPolicy) evaluate(
	f *instanceFlux, view *instanceViewScheduling, req *fluidserveRequest) candidate {

	c := candidate{flux: f, view: view}
	cost := p.costOf(req)

	// State after admitting this request.
	//
	// The prompt is charged only for the part the engine will actually compute,
	// measured live (see capacityModel.notePrefill). Charging it in full is
	// wrong by an order of magnitude wherever prompts share prefixes, and wrong
	// in the direction that hurts: it made the heaviest class infeasible almost
	// everywhere and produced a 28.8% rejection rate at an offered rate the
	// fleet was carrying at 13.5 ms per iteration against budgets of 50 and 100.
	//
	// An earlier version discounted it by the physical-to-logical KV ratio and
	// was reverted: that ratio measures block sharing among resident requests,
	// which is a different quantity that merely happens to have a similar value.
	// The measurement used now is of the prefill work the engine performed.
	//
	// The KV footprint below is NOT discounted, because the latency model counts
	// logical tokens and a shared block is charged to every request holding it.
	c.prefillCharge, c.prefillRaw = p.prefillChargeFor(req, f.id)
	newPending := f.effectivePrefill + c.prefillCharge
	newN := f.nDecode + 1
	newKv := f.proj + cost
	// The quantity the MEMORY test compares against capMem, which is not
	// necessarily the one the pace model and the sort use.
	//
	// EXP-114 measured proj against what the same instance actually held one
	// horizon later: median -81,240 tokens, -5.3% of the resident set, with the
	// sign wrong on 86-98% of samples, and proj/obs_kv = 0.943 where
	// capMem/obs_kv = 0.950. The 5% safety factor and the optimism are the same
	// size and cancel, and 40.6% of all routes landed on an instance already past
	// the engine's measured preemption onset of 0.973.
	//
	// The optimism is one missing term rather than an error in a term present.
	// Over a horizon the instance moves by generated + prompt tokens of requests
	// routed in - footprint of requests that left; measured per instance that is
	// 46,087 + 158,216 - 204,988 = -686, essentially flat, while the model
	// predicts 49,321 - 153,968 = -104,647. It prices departures and not
	// arrivals, so it forecasts a drain that the arrivals then fill.
	//
	// With arrivals and departures both absent the forecast is unbiased on this
	// workload: kvLogical alone scores +1,272 mean error against the shipped
	// projection's -85,599. So this makes the memory test a level test and leaves
	// memorySafety as the only margin. proj is untouched everywhere else, because
	// the pace ceiling is a different question and binds on a different fleet.
	//
	// Off by default, which reproduces the previous behaviour exactly.
	memKv := newKv
	if p.cfg.memLevelTest {
		memKv = f.kvLogical + cost
	}
	c.meanBefore = f.meanStep
	c.meanAfter = p.capacity.meanStepMs(f.id, newKv, newN, newPending, f.chunk, p.paceHorizonSteps())
	c.headroomAfter = math.Min(f.capKv, f.capMem) - newKv
	c.prefillMs, c.prefillOwnMs, c.prefillQueueMs = p.prefillEstimateParts(req, f)

	// Two separate conditions, because they protect two different things.
	//
	// The gate is the tightest pace PROMISED to anything that would then be on
	// the instance, including the arriving request itself. It is built from
	// nominal budgets, which are properties of the classes rather than of how
	// this instance has fared, so it does not move as the instance ages.
	//
	// The second condition protects the requests that are actually at risk
	// right now: no request that can still meet its budget may be pushed past
	// it by this placement. That one has to use the REMAINING budget, because
	// what is at stake is what each incumbent has left, not what it was
	// promised. It is the condition that keeps a class out of an instance
	// serving another class -- a 22k-token prompt raises the mean iteration by
	// about 15 ms, which is inside the 45 ms an interactive class is promised
	// but outside the slack its requests still have once they are running.
	// Requests already past saving are excluded from it, so a broken instance
	// does not become permanently unusable.
	// Candidate C. The instance minimum in this expression is redundant
	// protection and it is the binding one at saturation.
	//
	// Two things are being protected. The arriving request must be able to run
	// at the pace ITS class was promised, which is req.nominalMs. The requests
	// already here must not be pushed past what they can still meet, which is
	// f.tightestAllowance on the next line and which uses each incumbent's
	// REMAINING budget. f.gateAllowance protects the incumbents a second time,
	// using their nominal budgets instead, and because it is a minimum over
	// every class present it becomes chat's 50 ms within seconds of a run
	// starting -- chat is 76.9% of arrivals.
	//
	// Measured over minutes 50-56 of EXP-41's `full` trace: gateAllowance read
	// exactly 50.0 on all four instances while the delivered pace was 55.6 and
	// tightestAllowance was 68.3-72.7. A deep research request with a 100 ms
	// budget was therefore tested against 45.0, failed on every instance, was
	// held for 8.85 s of its 10 s budget and then shed 15.7% of the time -- while
	// the fleet it could not enter was running at 55.6, inside its budget. The
	// Llumnix SLO arm dispatches the same requests at 0.44 s and scores 100 on
	// that class.
	//
	// With the instance minimum removed the arriving request is judged on its
	// own promise and the incumbents on what they have left. Deep research
	// passes 55.6 <= 90 and 55.6 <= 68.3 and routes; chat still fails 55.6 <=
	// 45.0 and does not, which is correct -- that instance cannot serve chat at
	// 50 ms.
	//
	// The risk is on the second line: tightestAllowance excludes incumbents
	// already past their budgets, so the protection weakens exactly when a class
	// has begun to miss. EXP-46's acceptance conditions require chat not to get
	// worse for that reason.
	// The instance minimum and the request's own budget are not two options but
	// the two ends of one axis, and gateSlack is where on it this fleet sits.
	//
	//	gateSlack = 1      the instance minimum binds as promised. An instance
	//	                   carrying chat is held to chat's 50 ms for every
	//	                   arriving request whatever that request was promised.
	//	gateSlack = 1/0.90 the instance minimum binds at exactly chat's budget
	//	                   rather than at the margin below it, so foreign work may
	//	                   use the whole of what chat was promised and none of the
	//	                   safety margin.
	//	gateSlack = k      an instance may be driven to k times the tightest
	//	                   promise it carries in order to serve a class whose own
	//	                   promise is looser.
	//	gateSlack >= max class-budget ratio, or ownBudgetGate
	//	                   the instance minimum never binds and every request is
	//	                   judged against its own budget alone. For this workload
	//	                   the ratio is 100/50 = 2, so gateSlack >= 2 and
	//	                   ownBudgetGate are the same policy.
	//
	// The axis is worth naming because the two ends fail in opposite directions
	// and both failures are measured. At 1, deep research with a 100 ms budget is
	// refused by a fleet delivering 45 ms, and at 45 req/s that produces a
	// bistability: 5 of 14 runs end with chat on all four engines, every gate at
	// 45.0 ms, and 15% of decisions routing (implementation.md section 52). At
	// the far end, EXP-50 measured the whole hour losing 4.4 points because the
	// capacity freed for the loose-budget classes comes out of chat, which is
	// 76.9% of arrivals. Neither end is the right answer and the choice of
	// default is a statement about which aggregation the fleet is scored on.
	//
	// The incumbents are protected on the next line regardless, by what each of
	// them has LEFT rather than by what its class was promised.
	gate := req.nominalMs
	if !p.cfg.ownBudgetGate {
		if inst := f.gateAllowance * p.cfg.gateSlack; inst < gate {
			gate = inst
		}
	}
	c.gateAfter = gate * p.gateUtil()
	unpredictable := math.IsInf(c.meanAfter, 0)
	overGate := c.meanAfter > c.gateAfter
	c.incumbentAfter = f.tightestAllowance
	if !p.cfg.incumbentBalance {
		c.incumbentAfter = math.Inf(1)
	}
	overIncumbents := c.meanAfter > c.incumbentAfter
	c.ownPaceAfter = c.meanAfter
	if p.cfg.slackProtect {
		// EXP-155: neither test spreads this prompt over the pace horizon.
		sustained, overInc, unpred := p.slackTests(f, newKv, c.prefillCharge)
		c.ownPaceAfter = sustained
		if p.cfg.ladderGate {
			c.ownAllowance = p.arrivingLadderAllowance(req, &c)
			c.gateAfter = math.Min(p.residentLadderAllowance(f), c.ownAllowance)
		}
		overGate = sustained > c.gateAfter
		overIncumbents = overInc
		unpredictable = unpredictable || unpred
	}
	// The memory predicate, and which ceiling it reads.
	//
	// capMem is the physical pool: kvCapacity x 0.95 over the sharing ratio.
	// Because kvCapacity cancels it reduces to 0.95 x logical over physical
	// utilisation, so it equals the current occupancy at exactly 95% utilisation
	// and is larger than it below. It therefore refuses nothing until the pool
	// is nearly full, at which point preemption is already imminent -- EXP-97
	// section 17.3 measured proj past capMem on 50-76% of samples on the
	// dedicated deep-research engines, with 350-494 preemptions, while the
	// engines holding chat sat at 0.0-2.0%.
	//
	// capKv is the other ceiling and is already computed: the largest occupancy
	// at which this instance still meets the pace promised to it, prefill queue
	// included, since the queue's share of the horizon enters its overhead. It
	// currently reaches only c.room, whose weight is zero at the deployed
	// affinity weight of 1.0, so nothing in the feasibility conjunction reads
	// it. On the chat-holding engines proj sits at 0.92-1.01 of capKv while
	// being at half of capMem, so the policy computes that the instance is at
	// its pace ceiling and admits anyway.
	//
	// Off by default, which reproduces the previous behaviour exactly. An
	// instance with no live request has an infinite gate allowance and therefore
	// an infinite capKv, so min() falls back to capMem there either way.
	memLimit := f.capMem
	if p.cfg.memoryUsesPaceCap {
		memLimit = math.Min(f.capKv, f.capMem)
	}
	overMemory := memKv > memLimit
	// EXP-177 candidate A (--fluidserve-kv-price=stock): the memory test reads
	// the physical stock the engine must hold -- KV in use plus every prompt
	// not yet computed plus this request's prompt after prefix hits -- against
	// the pool itself, with no credit for departures that have not happened.
	// The pace-derived ceiling capKv is kept as it was.
	memStock, paceKv := false, false
	if kvPriceStockLike(p.cfg.kvPrice) {
		memStock = f.kvCapacity > 0 &&
			f.kvPhysical+math.Max(0, f.pendingPrefill)+c.prefillRaw > f.kvCapacity
		paceKv = p.cfg.memoryUsesPaceCap && memKv > f.capKv
		overMemory = memStock || paceKv
	}
	// The four conditions above are all about per-token pace and KV. None of them
	// asks when THIS request would see its own first token, and a pace inside the
	// gate is compatible with a long prefill queue ahead of it -- measured, an
	// instance delivering 66-70 ms per token while carrying 76,813-87,845 tokens of
	// queued prefill, onto which held deepresearch requests were routed and then
	// took 12.6-13.2 s to a first token against a 10 s budget. The test that asks
	// the question is missesTtftDeadline, on quantities already computed, and it
	// was only ever reached on the paths taken when the candidate is NOT feasible.
	//
	// Default false, which reproduces the previous behaviour exactly.
	c.missesTtftDeadline = p.missesTtftDeadline(req, c)
	overDeadline := p.cfg.deadlineFeasible && c.missesTtftDeadline
	c.feasible = !unpredictable && !overGate && !overIncumbents && !overMemory &&
		!overDeadline
	c.memStockSole = memStock && !paceKv && !unpredictable && !overGate &&
		!overIncumbents && !overDeadline
	c.paceSole = (overGate || overIncumbents) && !unpredictable && !overMemory && !overDeadline

	// The KV price (fluidserve_price.go). Off: nothing here runs.
	priceRefuses := p.priceCandidate(f, req, &c)
	c.pricedOut = c.feasible && priceRefuses
	overPrice := kvPriceDecides(p.cfg.kvPrice) && priceRefuses
	if !kvPriceDecides(p.cfg.kvPrice) {
		c.priceCharge = 0
	}
	if overPrice {
		c.feasible = false
	}

	// Which of the four conditions refused this placement. Instrumentation only;
	// no decision reads it.
	//
	// `feasible` is a conjunction and every analysis so far has had to infer from
	// the outside which term was binding -- §37 read it from the share of
	// decisions that routed, §47 from when preemptions began. Those inferences
	// were right about the shape and could not name the term. Each failing
	// condition is counted separately rather than only the first, so that two
	// conditions failing together is visible as such instead of being attributed
	// to whichever the code happens to test first.
	if !c.feasible {
		var failed []string
		// The tier label was added after the eight-instance hour run, where the
		// analysis of which condition refused each class could not be done: the
		// counters carried only `reason`, so one counter equation per window had
		// to serve three class unknowns and the decomposition was not identified.
		// The instance-cap counters have carried a tier label since they were
		// written and that is the only condition whose per-class behaviour could
		// be read. Cardinality is three tiers by six reasons.
		tier := strconv.Itoa(req.tier)
		reason := func(v string) {
			failed = append(failed, v)
			metrics.Counter("scheduler_fluidserve_infeasible_total",
				metrics.Labels{
					{Name: "reason", Value: v},
					{Name: "tier", Value: tier},
				}).Inc()
		}
		if unpredictable {
			reason("unpredictable")
		}
		if overGate {
			reason("gate")
		}
		if overIncumbents {
			reason("incumbents")
		}
		if overMemory {
			// Which ceiling refused it. Without this the pace-cap variant is
			// indistinguishable from the shipped one in the counters, and the
			// experiment cannot show that the condition fired at all. Both are
			// counted when both bind, for the reason the block above gives.
			if (kvPriceStockLike(p.cfg.kvPrice) && memStock) ||
				(!kvPriceStockLike(p.cfg.kvPrice) && memKv > f.capMem) {
				reason("memory")
			}
			if p.cfg.memoryUsesPaceCap && memKv > f.capKv {
				reason("pace_kv")
			}
		}
		if overDeadline {
			reason("deadline")
		}
		if overPrice {
			reason("price")
		}
		// And whether this condition was the ONLY one refusing the candidate.
		// The counters above answer "did this term fire"; they cannot answer
		// "did this term refuse anything that would otherwise have been
		// routed", because a candidate refused by the gate as well is refused
		// with or without the term under test. That question is what an
		// ablation of a single predicate has to answer, and the analysis of
		// the first-token deadline experiment could only approach it
		// indirectly, from the share of decisions whose feasible set was
		// already empty (63.9% against 61.9%). Counted here directly.
		if p.cfg.shadowVariants {
			metrics.Counter("scheduler_fluidserve_infeasible_mask_total",
				metrics.Labels{
					{Name: "mask", Value: strings.Join(failed, "+")},
					{Name: "tier", Value: tier},
				}).Inc()
		}
		if len(failed) == 1 {
			metrics.Counter("scheduler_fluidserve_infeasible_sole_total",
				metrics.Labels{
					{Name: "reason", Value: failed[0]},
					{Name: "tier", Value: tier},
				}).Inc()
		}
	}

	c.missesOwnBudget = p.missesOwnBudget(req, c)

	if p.cfg.enableAffinity {
		c.share = classShare(f, req.tier)
		c.sameCount = classCount(f, req.tier)
	}
	c.harm = p.harmToIncumbents(f, req.tier, c.meanBefore, c.meanAfter)

	// Free space is expressed as a fraction of the instance's physical capacity
	// so that the tie-break means the same thing regardless of instance size.
	// The memory capacity is the scale rather than the binding limit because the
	// binding limit goes negative once the pace cannot be met at any occupancy,
	// and dividing by a quantity that changes sign makes the comparison
	// meaningless exactly where it matters most.
	c.room = c.headroomAfter / math.Max(f.capMem, 1)

	// The same test on the snapshot. Only newKv differs; the gate, the tightest
	// allowance and the memory capacity are properties of the instance and the
	// request, not of the projection.
	snapKv := f.kvLogical + cost
	snapMean := p.capacity.meanStepMs(f.id, snapKv, newN, newPending, f.chunk, p.paceHorizonSteps())
	c.snapFeasible = !math.IsInf(snapMean, 0) &&
		snapMean <= c.gateAfter &&
		snapMean <= c.incumbentAfter &&
		snapKv <= f.capMem
	c.snapRoom = (math.Min(f.capKv, f.capMem) - snapKv) / math.Max(f.capMem, 1)
	if c.feasible != c.snapFeasible {
		metrics.Counter("scheduler_fluidserve_flux_flips_total",
			metrics.Labels{{Name: "level", Value: "candidate"}}).Inc()
	}
	metrics.Counter("scheduler_fluidserve_flux_evaluations_total",
		metrics.Labels{{Name: "level", Value: "candidate"}}).Inc()

	if p.cfg.shadowHorizon > 0 {
		p.shadowJudgeCandidate(f, req, &c, newPending)
	}
	if p.cfg.shadowLedger {
		p.ledgerJudgeCandidate(f, req, &c, newPending)
	}
	if p.cfg.shadowVariants {
		p.variantJudgeCandidate(f, req, &c)
	}
	return c
}

// missesOwnBudget asks whether placing this request on this candidate, right
// now, would still break the rule the request is judged by. It is the test that
// separates a placement worth making from one that only spends capacity.
//
// The two budget forms are asked different questions because they are scored
// differently. A request judged on time to first token and then on its mean time
// between tokens has two independent ways to fail, and the wait so far counts
// only against the first. A request judged end to end has one account, and the
// wait, the prefill and the whole decode all come out of it.
// missesTtftDeadline is the FIRST-TOKEN half of missesOwnBudget, on its own: can
// this request still see its first token inside the budget it is judged on, if it
// is placed on this candidate now.
//
// It is separated because the feasibility test needs exactly this question and
// nothing else.  `feasible` is four conditions about per-token pace and KV, and a
// pace inside the gate is compatible with a long prefill queue ahead of the
// request: an instance can deliver 66-70 ms per token while carrying 76,813-87,845
// tokens of queued prefill, which is what
// `28_backlog_at_placement.md` measured at the instant such placements were made.
// The result was that a held deepresearch request was routed the moment
// feasibility turned true and then took 12.6-13.2 s to its first token against a
// 10 s budget, while THIS test -- already computed, on `c.prefillMs`, which
// already prices that queue -- would have refused it at 3,300 + 11,000 > 10,000.
// It was simply never reached, because the decision returns at `best.feasible`.
//
// ONLY the time-to-first-token branch is here.  The end-to-end branch that swe is
// judged on also carries the whole decode, `expectedToks * meanAfter`, and folding
// it in would change two classes at once; swe is deliberately left as the
// unchanged control in EXP-87 and gets the same treatment separately.
func (p *fluidserveDispatchPolicy) missesTtftDeadline(
	req *fluidserveRequest, c candidate) bool {

	if req.isE2E || req.ttftSloMs <= 0 {
		return false
	}
	if math.IsInf(c.prefillMs, 0) {
		return true
	}
	waited := float64(req.nowMs - req.arrivedMs)
	after := c.prefillMs
	if p.cfg.deadlineUsesDelay {
		// c.prefillMs is the work, not the wait: it is the time to push this
		// prompt through prefill given what is already queued, computed as if
		// the engine did nothing else, while the engine interleaves decode and
		// on the backlogged instance spends 45.3% of its steps on prefill. The
		// residual between what the decision predicted and what the request
		// realised is exactly what the registry accumulates, so the same bound
		// canWait already adds on the holding path is added here. Without it
		// the two paths ask the same question with different quantities: a
		// request is refused a hold on `prefillMs + bound` and then granted a
		// placement on `prefillMs` alone.
		if q, n := p.registry.PlacementDelayBound(
			c.flux.id, p.cfg.zSafety); n >= fsMinPlacementDelaySamples {
			after += q
		} else {
			after += p.cfg.ttftSafetyMs
		}
	}
	return waited+after > req.ttftSloMs
}

func (p *fluidserveDispatchPolicy) missesOwnBudget(
	req *fluidserveRequest, c candidate) bool {

	waited := float64(req.nowMs - req.arrivedMs)
	if math.IsInf(c.meanAfter, 0) || math.IsInf(c.prefillMs, 0) {
		return true
	}
	if req.isE2E {
		return waited+c.prefillMs+req.expectedToks*c.meanAfter > req.budgetMs
	}
	if !p.cfg.shedIgnoresFirstToken && p.missesTtftDeadline(req, c) {
		return true
	}
	// The pace this is compared against is the same quantity `feasible` compares,
	// and until now the two comparisons used different thresholds: routing
	// required the predicted pace to be within fsAllowanceUtilisation of the
	// budget, while this test compared against the budget itself. A request whose
	// predicted pace sits between the two was therefore refused a routed
	// placement and then given a forced one.
	//
	// That gap is where the failures were. Measured at 60 req/s, chat's realised
	// mean inter-token latency has a median of 49.9 ms against a 50 ms budget and
	// 62% of admitted chat missed on it, while the prediction itself was accurate
	// to within 0.1 ms of the engine's own observation. The threshold, not the
	// prediction, was what let those placements through.
	//
	// Placing a request that then misses is not free: it holds a decode slot and
	// its KV for its whole life and returns nothing, and under the offered
	// denominator a rejection and a miss score the same. The margin is the one
	// already in use rather than a new constant, so this makes the two paths ask
	// the same question instead of introducing a second answer.
	budget := req.nominalMs
	if p.cfg.forceMargin {
		budget *= fsAllowanceUtilisation
	}
	pace := c.meanAfter
	if p.cfg.slackProtect && c.ownPaceAfter > 0 {
		pace = c.ownPaceAfter
	}
	if p.cfg.ladderGate && c.ownAllowance > 0 {
		budget = c.ownAllowance
	}
	return req.nominalMs > 0 && pace > budget
}

// missesOnFleet is missesOwnBudget asked of the fleet rather than of a chosen
// instance: the request is priced against the MEAN of what the candidates would
// give it, so the refusal carries no information about which one the router
// picked.
//
// This is the shed side of the "independent combination" row of the ablation
// matrix in fluidserve-design.md section 6.3, which that document names as the
// paper's core experiment. Both halves still use the flux model -- the pace and
// the prefill come from the same per-instance evaluation the router sorted on --
// and what is removed is only that the two halves share an answer.
//
// The mean is over ALL candidates including the infeasible ones, deliberately.
// Restricting it to the feasible set would be a second way of letting the
// placement decision leak into the refusal, since feasibility is exactly what
// the router sorts on.
//
// scale multiplies the budget the test compares against. It exists so the arm's
// rejection rate can be brought alongside the control's: without it the two arms
// would differ in how much they refuse as well as in how they decide, and the
// comparison could be answered with "you simply refused a better amount".
func (p *fluidserveDispatchPolicy) missesOnFleet(
	req *fluidserveRequest, cands []candidate, scale float64) bool {

	n, sumMean, sumPrefill := 0, 0.0, 0.0
	for _, c := range cands {
		if math.IsInf(c.meanAfter, 0) || math.IsInf(c.prefillMs, 0) {
			continue
		}
		sumMean += c.meanAfter
		sumPrefill += c.prefillMs
		n++
	}
	if n == 0 {
		// Every candidate is out of range, which is the case the coupled test
		// answers with "miss" as well.
		return true
	}
	fleet := candidate{
		meanAfter: sumMean / float64(n),
		prefillMs: sumPrefill / float64(n),
	}
	if scale != 1.0 {
		// Scaling the budget and scaling the predicted pace are the same
		// comparison; the pace is scaled because the budget lives in two forms
		// (per token and end to end) and this way one line covers both.
		fleet.meanAfter /= scale
		fleet.prefillMs /= scale
	}
	return p.missesOwnBudget(req, fleet)
}

// parseShedSignal turns the flag into the scale the fleet test uses, or 0 for
// the coupled default. An unparseable value is a configuration error and is
// refused loudly rather than silently treated as the default, because a typo
// that fell back to `coupled` would make the ablation arm identical to its
// control -- the failure this repository has hit twice with boolean flags.
func parseShedSignal(v string) float64 {
	v = strings.TrimSpace(v)
	switch {
	case v == "" || v == "coupled":
		return 0
	case v == "fleet":
		return 1.0
	case strings.HasPrefix(v, "fleet:"):
		f, err := strconv.ParseFloat(strings.TrimPrefix(v, "fleet:"), 64)
		if err != nil || f <= 0 {
			klog.Fatalf("--fluidserve-shed-signal=%q: scale must be a positive number", v)
		}
		return f
	default:
		klog.Fatalf("--fluidserve-shed-signal=%q: want `coupled`, `fleet` or `fleet:<scale>`", v)
		return 0
	}
}

// harmToIncumbents prices what placing this request does to the requests
// already on the instance.
//
// It is a statement about the WORK a request brings, not about the budget it
// declares. A long prompt makes several of the next iterations carry a prefill
// chunk, and every request decoding on that instance waits through them, so
// admitting one alongside requests that are close to their budget is what breaks
// them. Charging only for binding an instance to a tighter budget, as an earlier
// version did, never fired in the case that matters: an agent request with a
// 22k-token prompt has a LOOSER per-token budget than an interactive one, so it
// was charged nothing for landing on an instance full of interactive requests
// and pushing all of them past their limit.
//
// Requests whose budget is already spent contribute nothing. They are going to
// miss whatever happens next, so further delay is not an additional loss, and
// counting it would make the instance that has already absorbed the heavy work
// look expensive -- which is exactly the instance that should keep absorbing it.
// That asymmetry is what makes overload collect on the instances it has already
// broken and leave the others clean, with none of them reserved in advance.
//
// On its own the asymmetry has no notion of WHICH class did the breaking, and
// that is the gap the class term below closes: an instance broken by agent work
// and full of agent work should keep taking agent work, while an instance broken
// by one stray agent request and otherwise full of chat should not.
func (p *fluidserveDispatchPolicy) harmToIncumbents(
	f *instanceFlux, tier int, meanBefore, meanAfter float64) float64 {

	delta := meanAfter - meanBefore
	if delta <= 0 || math.IsInf(delta, 0) {
		return 0
	}
	harm := 0.0
	for _, r := range f.live {
		if r.unachievable {
			continue
		}
		slack := r.allowanceMs - meanBefore
		if slack <= 0 {
			continue // already past its budget; nothing more to lose here
		}
		h := delta / slack
		if h > fsHarmCap {
			h = fsHarmCap
		}
		harm += h
	}

	// The sum over incumbents is not the whole cost, and what it leaves out is
	// what decides where UNSERVABLE work goes.
	//
	// A request that has already passed its budget drops out of the sum, which is
	// correct as far as it goes: refusing to slow the instance does not rescue
	// it. The consequence is that an instance whose class has begun to miss reads
	// as costing nothing, so it attracts more foreign work, which makes the rest
	// of that class miss too, which lowers the reading further. Measured with
	// admission disabled at 3000 rpm, chat fell to 54.5% while PolyServe held it
	// at 100% by never letting agent work onto chat's servers at all.
	//
	// What the sum misses is that an instance is not only the requests on it now.
	// It is also where the class collecting there will arrive next, and that
	// claim does not disappear when the current occupants start missing. The
	// share of the instance belonging to OTHER classes measures that claim, and
	// it is charged at the scale of one maximally harmed request so that it
	// separates instances the incumbent sum cannot tell apart without overriding
	// a real, large difference between them.
	//
	// An empty instance is charged nothing: it belongs to no class yet, and it is
	// the placement that costs least by any reading.
	// Two switches, and they are separate on purpose. --fluidserve-enable-affinity
	// turns off ALL class preference, which is the ablation that asks where the
	// separation comes from at all. --fluidserve-class-harm turns off only this
	// term, which is the ablation that asks what it is worth to protect an
	// instance whose own class has already started missing -- a question the
	// feasible-set ordering cannot answer, because in that regime nothing is
	// feasible and that ordering never runs.
	if p.cfg.classHarm && len(f.live) > 0 {
		// Scaled by the same weight that scales the feasible-set ordering, so that
		// ONE number moves the class preference from absent to full strength in
		// both of the places it acts. Before EXP-58 this was a boolean and the two
		// places switched together; keeping them on one continuous scale is what
		// makes w=0 reproduce --fluidserve-enable-affinity=false exactly and w=1
		// reproduce every measurement taken before EXP-58, so the two endpoints of
		// the sweep are conditions that have already been measured three times
		// each and can be checked against those values.
		harm += p.affinityWeight() * (1 - classShare(f, tier)) * fsHarmCap
	}
	return harm
}

// applyClassPin restricts the candidate set to the instances a class is assigned
// to, when such an assignment is configured. It is off by default and exists
// only to be turned on for one experiment.
//
// Why it is here at all. The motivation argues that pinning classes to servers
// is one of two ways to get the assignment wrong, and the evidence for that half
// comes from a different system, which also differs from us in how it estimates
// demand, in having no spill between tiers, and in its admission rule. So
// "concentration this high scores this low" cannot be attributed to the
// concentration. This flag makes the fully-pinned end an ablation of our own
// system: the candidate list is filtered and nothing else changes -- the same
// capacity model, the same budgets, the same four-way ladder, the same
// preference among whatever survives the filter.
//
// No spill. A request whose pinned instances cannot take it is held or rejected
// like any other request that has nowhere to go; it is not allowed onto an
// instance outside its set. That is the property under test. The static
// partition being compared against does allow a limited spill, so this arm is
// the stricter version of it, and the difference has to be stated wherever the
// two are read together.
//
// Instances are identified by their position in the sorted list of instance ids
// rather than by name, so the same configuration string means the same thing
// across restarts and does not have to be rewritten when a pod is recreated.
func (p *fluidserveDispatchPolicy) applyClassPin(cands []candidate,
	instances map[string]*instanceViewScheduling, req *fluidserveRequest) []candidate {

	if len(p.cfg.classPin) == 0 {
		return cands
	}
	allowed, ok := p.cfg.classPin[req.tier]
	if !ok || len(allowed) == 0 {
		return cands
	}
	ids := make([]string, 0, len(instances))
	for id := range instances {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	idx := make(map[string]int, len(ids))
	for i, id := range ids {
		idx[id] = i
	}
	keep := cands[:0:0]
	for _, c := range cands {
		for _, a := range allowed {
			if idx[c.flux.id] == a {
				keep = append(keep, c)
				break
			}
		}
	}
	if len(keep) == 0 {
		// The configuration names instances that are not in the fleet. Falling
		// back to the unfiltered set is wrong for the experiment, so it is
		// reported rather than absorbed; the arm's start-up line prints the map
		// and the operator can compare it against the fleet size.
		klog.Warningf("FluidServe class pin: tier %d is assigned instances %v "+
			"but none of them are among the %d instances offered; "+
			"falling back to the unrestricted set for this request",
			req.tier, allowed, len(cands))
		return cands
	}
	return keep
}

// affinityWeight is how strongly the class preference counts, on a scale where 0
// is no preference at all and 1 is the preference deciding the order outright.
//
// The boolean switch is kept as the master because every experiment up to EXP-56
// records itself in terms of it, and because "off" should stay expressible
// without also having to say a number. When it is off the weight is zero
// whatever was configured, so there is exactly one quantity downstream.
func (p *fluidserveDispatchPolicy) affinityWeight() float64 {
	if !p.cfg.enableAffinity {
		return 0
	}
	w := p.cfg.affinityWeight
	if w < 0 {
		return 0
	}
	if w > 1 {
		return 1
	}
	return w
}

// classShare is the fraction of the requests on an instance that belong to the
// same tier as the one being placed.
//
// Every other quantity here is symmetric in the instances, which means a fleet
// where all instances hold the same mixture is a fixed point: each instance
// looks identical to every request, so nothing pushes any class towards any
// instance, and the mixture stays uniform. Seven configurations were measured
// and all of them sat at that fixed point, with the interactive class spread
// almost perfectly evenly (concentration 0.05 to 0.11 against PolyServe's 1.00).
//
// This quantity is deliberately not symmetric, and that is what makes the
// uniform mixture unstable: an instance already holding a class becomes the one
// that class goes to, and a separation grows from whatever imbalance the
// arrivals happen to produce. It is the same positive feedback an explicit
// assignment provides, without the assignment -- which instance a class collects
// on is decided by traffic rather than by configuration, and it dissolves on its
// own when that class stops arriving. Applying it only within the feasible set
// is what keeps the feedback bounded.
func classCount(f *instanceFlux, tier int) int {
	n := 0
	for _, r := range f.live {
		if r.tier == tier {
			n++
		}
	}
	return n
}

func classShare(f *instanceFlux, tier int) float64 {
	if len(f.live) == 0 {
		return 0
	}
	same := 0
	for _, r := range f.live {
		if r.tier == tier {
			same++
		}
	}
	return float64(same) / float64(len(f.live))
}

// canWait decides whether the request still has room to be held at the gateway.
//
// The limit is the last instant at which a placement could still succeed. It is
// not the whole budget: the request must still be prefilled once placed, and
// prefill of a long prompt takes several iterations of several hundred
// milliseconds each, so waiting past the point where prefill no longer fits
// converts a request that could have been served late into one certain to miss.
//
// The pace assumed after the wait is the one the best available instance would
// deliver if the request were placed on it now. An earlier version assumed the
// cost of an iteration on an EMPTY instance instead, on the grounds that the
// question is whether success is possible at all rather than whether it is
// likely. That is the wrong question once the offered load is a multiple of the
// capacity: the fleet is not going to empty, so the wait is spent and the
// request is rejected at the end of it anyway, having occupied a client slot
// throughout and re-entered the scheduling path at every retry. Measured at
// 3000 rpm, agent requests held for around sixteen seconds before being
// rejected, and the resulting call rate was what saturated the scheduler.
//
// Using the delivered pace also makes this test and the rejection test agree:
// one asks whether a placement made later could succeed, the other whether one
// made now would, and they should differ only in the time still available.
//
// An earlier version also capped the wait at a quarter of the time-to-first-token
// budget, on the grounds that a request held longer was a miss whatever happened
// next. That was wrong: the rule is time to first token AND mean time between
// tokens, so a request held 4.5 s of a 5 s budget and then served immediately
// meets both. The cap is gone and with it one hand-set fraction.
//
// The deadline reserves the re-decision interval as well as the fixed margin,
// and the two are subtracted rather than one of them taken, because they cover
// different things. The fixed margin covers error in the prefill estimate. The
// re-decision interval covers the fact that the request is only looked at on the
// gateway's retry cadence: a deadline that leaves less margin than one interval
// can be passed in the gap between two calls, with nothing ever evaluating it
// inside its budget. Measured, the margin was 300 ms against a 500 ms cadence,
// so a chat request whose deadline fell at 4,650 ms was asked at 4,500 -- still
// allowed to wait -- and then not asked again until 5,000, already past its
// 5,000 ms budget. That is the shape of the observed distribution: a median
// time to first token of 4.08 s and a 90th percentile of 5.95 s.
//
// The interval is MEASURED, not configured, so this stays correct whatever
// cadence the gateway is set to and adds no constant of its own.
// What is subtracted for "everything that still happens after the placement" is
// a MEASURED one-sided upper bound, not a modelled prefill time plus a constant.
//
// The modelled version priced the prefill compute and nothing else: not the
// engine's own queue, not the tail of the iteration running when the request
// lands, and not the spread of either. At 80 req/s it came to about 375 ms
// including the 300 ms safety constant, against a realised 500 ms median with a
// tail past 2 s. The consequence is visible directly in the time-to-first-token
// distribution, which is bimodal: a flat stretch up to 3.5 s of requests placed
// while waiting, and a spike of 70% of all admitted chat requests at 3.75-5.25 s
// -- the deadline pile-up. Every violation was the part of that spike that
// overshot the 5.0 s budget, so the failures were not misjudged feasibility,
// they were the deadline being set with no room for the variance of what
// follows it.
//
// Using mean + z*sd here makes this the same treatment expectedOutflow gives the
// KV it expects back, with the same z. It also removes ttftSafetyMs: that
// constant existed to stand in for exactly this quantity and is now measured.
func (p *fluidserveDispatchPolicy) canWait(best candidate, req *fluidserveRequest) bool {
	waited := float64(req.nowMs - req.arrivedMs)
	// Two parts, because they are two quantities. The prefill scales with THIS
	// request's prompt and the capacity model predicts it per request; the queue
	// residual does not depend on the prompt and is measured with its spread.
	// Collapsing both into one fleet-wide number made it an average over a class
	// mix that is 76.9% chat, and applying chat's number to an agent request with
	// a ten-times-longer prompt moved that class the wrong way.
	after := best.prefillMs
	if queue, samples := p.registry.PlacementDelayBound(best.flux.id, p.cfg.zSafety); samples >= fsMinPlacementDelaySamples {
		after += queue
	} else {
		after += p.cfg.ttftSafetyMs
	}
	if math.IsInf(after, 0) {
		return false
	}
	var deadline float64
	if req.isE2E {
		pace := best.meanAfter
		if math.IsInf(pace, 0) || pace <= 0 {
			return false
		}
		deadline = req.budgetMs - after - req.expectedToks*pace - req.recheckMs
	} else {
		if req.ttftSloMs <= 0 {
			return false
		}
		deadline = req.ttftSloMs - after - req.recheckMs
	}
	return waited < deadline
}

// prefillEstimateMs is the sum the decision uses. prefillEstimateParts returns
// the same number together with the two terms it is made of, so the dispatch
// line can record which one produced it.
func (p *fluidserveDispatchPolicy) prefillEstimateMs(
	req *fluidserveRequest, f *instanceFlux) float64 {
	total, _, _ := p.prefillEstimateParts(req, f)
	return total
}

// prefillEstimateParts returns (total, own, queued). own is this request's own
// prefill, never stretched by the duty cycle; queued is the instance-level term.
func (p *fluidserveDispatchPolicy) prefillEstimateParts(
	req *fluidserveRequest, f *instanceFlux) (float64, float64, float64) {

	chunk := 8192.0
	if f != nil && f.chunk > 0 {
		chunk = f.chunk
	}
	// Same discount as the admission test: the time to a first token is set by
	// the work the engine does, not by the length of the prompt. With the prefix
	// index on, "the work the engine does" is per instance, so this estimate is
	// too -- a prompt whose prefix is resident reaches its first token sooner
	// there, and that is what canWait and missesOwnBudget need to see.
	id := ""
	if f != nil {
		id = f.id
	}
	charge, _ := p.prefillChargeFor(req, id)
	steps := prefillSteps(charge, chunk)
	if steps <= 0 && !p.cfg.prefillResidentQueue {
		// ⚠ This returns before the queue term is added, so a prompt believed
		// wholly prefix-resident is forecast at exactly 0 ms no matter what is
		// queued on the instance. Measured across four eight-instance hours,
		// 1.50-1.95% of placements take this path; their swe subset is
		// 1,470-2,038 placements whose measured first token has a median of
		// 7,190-8,921 ms against a 7,000 ms budget, 52.0-73.6% of them past
		// budget, on instances whose queued prefill reads 238,674-470,852
		// tokens at p90. On the four-instance 70B fleet the same rows are
		// harmless: 276-303 swe placements, median 1,245-1,283 ms, 0.0% past
		// budget, instance queue 291-1,449 tokens at p90.
		//
		// The two terms answer different questions. `own` is how much prefill
		// compute this prompt costs on this instance, and the prefix index can
		// drive it to zero. `queued` is how long the engine takes to REACH this
		// request, and a prefix hit does not move a request forward in the
		// queue. Returning zero for the sum because one addend is zero is an
		// arithmetic error rather than a modelling choice, and
		// --fluidserve-prefill-resident-queue corrects it by falling through
		// to the instance term computed below and returning that alone.
		return 0, 0, 0
	}
	own := 0.0
	if steps > 0 {
		per := p.capacity.prefillStepMs(math.Min(float64(req.promptTokens), chunk))
		if math.IsInf(per, 0) {
			return 0, 0, 0
		}
		own = steps * per
	}
	// The work already ahead of this request is priced at ITS OWN chunk size, not
	// at this request's. The two are different quantities and mixing them is
	// wrong by the ratio between the prompts: the count is in units of the
	// engine's chunk, so charging it at the cost of a step carrying a 666-token
	// chat prompt when each of those chunks is 8,192 tokens understates the wait
	// by a factor of eight. Measured at 4800 rpm the instance carried 11,478
	// tokens of prefill, which is 728 ms of engine time, and this returned 84.
	//
	// It is the same error v21 fixed in the capacity model, in the other
	// direction: there a fractional count was rounded up against a full-chunk
	// price, here a full-chunk count is charged at a partial-chunk price. Both
	// come from the count and the unit price being taken from different prompts.
	//
	// Under light load the queued figure is a fraction of a chunk and this
	// changes almost nothing, which is the intended behaviour: the estimate
	// should only tighten where there is actually a backlog.
	queued := 0.0
	if f != nil && f.effectivePrefill > 0 {
		perQueued := p.capacity.prefillStepMs(math.Min(f.effectivePrefill, chunk))
		if !math.IsInf(perQueued, 0) {
			queued = prefillSteps(f.effectivePrefill, chunk) * perQueued
		}
	}

	// The queue drains at the rate the engine gives prefill, not at the rate a
	// prefill step costs.
	//
	// Everything above is prefill STEP time: a count of chunks multiplied by
	// what a chunk costs. It is therefore the answer to "how much engine prefill
	// time does this work take", and the first-token deadline needs "when does
	// this request's first token appear", which is longer by the decode the
	// engine interleaves. The measured duty cycle is that share, and it is
	// already observed per instance and already published.
	//
	// Only the OBSERVED queue is stretched, and the two halves of effectivePrefill
	// are separated to do it. pendingPrefill is work sitting in front of this
	// request, so its wall-clock drain is its cost over the duty. arrivingPrefill
	// is not work in front of anything: it is `duty * horizon` converted into
	// tokens, a throughput proxy for the case where the engine absorbs a steady
	// stream between status pulls and the queue reads zero. Dividing THAT by the
	// duty returns the horizon itself, which is not an estimate of anything. So
	// the two are priced separately and the larger is taken, which is the same
	// max the queue and the duty cycle were already combined by, one step later.
	//
	// This request's own prefill is deliberately NOT stretched, because
	// stretching it would enlarge an error that already has the wrong sign: the
	// estimate over-predicts chat's first token roughly twofold.
	//
	// ⚠ The reason recorded here until 2026-09-09 -- that chat's estimate "is
	// almost entirely its own prefill", 754 ms at the median -- does not hold at
	// the deployed 8,192-token chunk. Measured on the eight-instance hour,
	// chat's own term is 10.8 ms at the median and 0.8% of its forecast (49.1 ms
	// / 2.2% for deepresearch, 83.3 ms / 1.4% for swe). The forecast is 99% the
	// instance-level term below, and its error is largest where that term should
	// be smallest: 3.06-3.63x on instances whose queue reads zero, against
	// 1.17-1.24x above 50,000 queued tokens. The conclusion above survives, the
	// stated reason for it does not.
	if p.cfg.prefillInterleaveAware && f != nil {
		queued = p.queuedDrainMs(f, chunk, queued)
	}
	return own + queued, own, queued
}

// queuedDrainMs is the wall-clock time the engine needs to reach this request,
// given what is already queued on the instance. `fallback` is the unstretched
// prefill-only cost the caller computed, which is returned unchanged wherever
// this function has nothing better.
//
// TWO FORMS. The deployed one divides the prefill-only cost of the observed
// queue by the instance's measured prefill duty, and takes the larger of that
// and the prefill work expected to ARRIVE over the planning horizon. Both halves
// were measured wrong in 2026-09-10, on six one-hour runs across two fleet
// shapes and two arrival bands.
//
//  1. The divisor is the UNCONDITIONAL share of engine time spent on prefill,
//     measured over a window that includes intervals carrying no prefill at all.
//     What the conversion needs is the share while prefill work exists, and with
//     chunked prefill that share is close to one, because an iteration that
//     carries a chunk still carries the decode batch and nothing else. Measured
//     inside (5-minute window x instance) cells with at least 100 placements,
//     one millisecond of prefill-only queue cost is worth 0.35 to 1.03 ms of
//     wall clock at the median across five runs, while 1/duty asserts 3.0 to
//     3.6. The floor below the divisor also makes the estimate discontinuous in
//     a continuous input: with the prompt matched to within 9 tokens and the
//     recovered queue SMALLER on the high side, crossing fsMinPrefillDuty raises
//     the forecast by 5.4x to 7.9x in every one of five runs while the measured
//     first token moves 11 to 27%.
//
//  2. arrivingPrefill is duty x horizon converted back to tokens: the total
//     prefill time the engine will spend over the whole planning horizon. That
//     is a throughput over a forward window, not work standing between this
//     request and its first token, and the case its comment invokes -- the
//     engine absorbing a stream between status pulls so the queue reads zero --
//     is already inside pendingPrefill, whose third addend is the prompts this
//     scheduler has dispatched and the engine has not yet reported. The blind
//     window is one status interval, not one horizon. On placements whose queue
//     gauge read zero on both surrounding scrapes (29.6-46.2% of placements) the
//     deployed forecast is 1,619-2,275 ms of mean against 399-574 ms measured.
//
// The corrected form prices each chunk-carrying iteration at what the capacity
// model already says such an iteration costs, t_pre(chunk) + t_dec - c0 (the
// composition documented at the head of fluidserve_capacity.go and used by
// meanStepMs). It introduces no constant, has no floor, does not read the duty,
// and is continuous in every input. Measured, it takes the ratio of summed
// forecast to summed measurement from 1.85 to 0.50 on eight instances and from
// 3.34 to 0.84 on four, narrows the spread of the per-request ratio by about
// five, and IMPROVES the between-moment ordering (cell-median Spearman 0.88 to
// 0.94 and 0.95 to 0.98) rather than degrading it.
//
// ⚠ THE TWO CORRECTIONS ARE ONE FLAG ON PURPOSE. Removing the arriving term
// while keeping the 1/duty stretch collapses the ordering on the four-instance
// fleet, where the observed queue almost never binds: Spearman falls from 0.95
// to 0.29 and 0.55 on the two repeats, because the stretched pend term is then
// near zero and nothing tracks the moment.
func (p *fluidserveDispatchPolicy) queuedDrainMs(
	f *instanceFlux, chunk, fallback float64) float64 {

	if f.pendingPrefill <= 0 {
		return fallback
	}
	perPend := p.capacity.prefillStepMs(math.Min(f.pendingPrefill, chunk))
	if math.IsInf(perPend, 0) {
		return fallback
	}
	if p.cfg.prefillFullIteration {
		// decodeStepMs(0, 0) is c0 by construction, so this needs no new
		// accessor and cannot drift from the law the rest of the model uses.
		iter := perPend + p.capacity.decodeStepMs(f.kvLogical, f.nDecode) -
			p.capacity.decodeStepMs(0, 0)
		if iter < perPend {
			// A negative decode contribution is not physical; fall back to the
			// prefill cost itself rather than under-charging the drain.
			iter = perPend
		}
		return prefillSteps(f.pendingPrefill, chunk) * iter
	}
	duty := p.prefillDutyOf(f.id)
	// Below this the multiplier exceeds twenty and the estimate stops being
	// a prediction. Measured, an instance carrying a prefill queue over
	// 10,000 tokens runs at 0.43 to 0.46 and an idle one at 0.16 to 0.29, so
	// this floor is reached only where there is no queue to stretch and the
	// term it multiplies is near zero anyway.
	//
	// ⚠ That last clause is false at the deployed chunk: 7,928 placements in the
	// 0.05-0.06 band received a median forecast of 2.4 s. See the two numbered
	// findings above.
	if duty <= fsMinPrefillDuty {
		return fallback
	}
	pend := prefillSteps(f.pendingPrefill, chunk) * perPend / duty
	arriving := 0.0
	if f.arrivingPrefill > 0 {
		perArr := p.capacity.prefillStepMs(math.Min(f.arrivingPrefill, chunk))
		if !math.IsInf(perArr, 0) {
			arriving = prefillSteps(f.arrivingPrefill, chunk) * perArr
		}
	}
	return math.Max(pend, arriving)
}

// arrivalRec is one placement: when it was made and how many prompt tokens it
// committed to that instance.
type arrivalRec struct {
	ms     int64
	tokens float64
}

// noteArrival records a placement so that the arrivals term can average it.
func (p *fluidserveDispatchPolicy) noteArrival(id string, nowMs int64, tokens float64) {
	if p.cfg.arrivalHorizons <= 0 || tokens <= 0 {
		return
	}
	p.arrivalMu.Lock()
	if p.arrivalLog == nil {
		p.arrivalLog = map[string][]arrivalRec{}
	}
	p.arrivalLog[id] = append(p.arrivalLog[id], arrivalRec{ms: nowMs, tokens: tokens})
	p.arrivalMu.Unlock()
}

// arrivalsPerHorizon is the mean prompt tokens this instance received per horizon
// over the last arrivalHorizons horizons. Entries older than the window are
// dropped here rather than on a timer, so the log cannot grow without bound while
// an instance keeps receiving work; an instance that stops receiving keeps at most
// one window of entries.
//
// It returns the MEAN per horizon rather than the sum, so that the window length
// changes how much noise is averaged away and not how much is charged. That is
// what makes arrivalHorizons a window rather than a gain.
func (p *fluidserveDispatchPolicy) arrivalsPerHorizon(id string, horizonMs float64, nowMs int64) float64 {
	k := p.cfg.arrivalHorizons
	if k <= 0 || horizonMs <= 0 || math.IsInf(horizonMs, 0) {
		return 0
	}
	cut := nowMs - int64(float64(k)*horizonMs)
	p.arrivalMu.Lock()
	defer p.arrivalMu.Unlock()
	rec := p.arrivalLog[id]
	i := 0
	for i < len(rec) && rec[i].ms < cut {
		i++
	}
	if i > 0 {
		rec = append(rec[:0], rec[i:]...)
		p.arrivalLog[id] = rec
	}
	sum := 0.0
	for j := range rec {
		sum += rec[j].tokens
	}
	return sum / float64(k)
}

// placementProbe is the previous placement on one instance: which engine step it
// was judged against, how many placements that step has now carried, and the
// headroom the decision read.
type placementProbe struct {
	stepID   int64
	ordinal  int
	headroom float64
}

// noteePlacement publishes the two quantities §42.4 asked for.
//
//	dispatch_ordinal_in_step  how many placements this engine step has carried.
//	                          1 everywhere means each placement gets a fresh
//	                          view; a long tail means several are judged against
//	                          the same status pull.
//	headroom_move_in_step     for the second and later placement in a step, the
//	                          change in the headroom the decision read. Negative
//	                          means the view moved and the earlier placement was
//	                          accounted for. ZERO IS THE DEFECT: it means the
//	                          same capacity was offered twice.
func (p *fluidserveDispatchPolicy) commit(c candidate, req *fluidserveRequest, kind string) {
	p.probeMu.Lock()
	if p.lastProbe == nil {
		p.lastProbe = map[string]placementProbe{}
	}
	prev, seen := p.lastProbe[c.flux.id]
	ord := 1
	if seen && prev.stepID == c.flux.stepID {
		ord = prev.ordinal + 1
		metrics.Histogram("scheduler_fluidserve_headroom_move_in_step",
			metrics.Labels{}).Observe(c.flux.headroom - prev.headroom)
	}
	p.lastProbe[c.flux.id] = placementProbe{
		stepID: c.flux.stepID, ordinal: ord, headroom: c.flux.headroom}
	p.probeMu.Unlock()
	metrics.Histogram("scheduler_fluidserve_dispatch_ordinal_in_step",
		metrics.Labels{}).Observe(float64(ord))

	p.noteArrival(c.flux.id, req.nowMs, float64(req.promptTokens))
	if p.cfg.peakForecast {
		p.noteArrivalRate(c.flux.id, req.nowMs, float64(req.promptTokens))
	}
	p.registry.onDispatch(c.flux.id, req.id, req.tier, req.promptTokens,
		c.flux.chunk, c.flux.stepID, req.nowMs, c.prefillMs, c.prefillRaw,
		req.oracleTokens)
	p.registry.noteTtftBudget(c.flux.id, req.id, req.ttftSloMs)
	if c.trajOn && c.traj.firstTokenMs > 0 && !math.IsInf(c.traj.firstTokenMs, 0) {
		// The trajectory's first-token estimate for the placement actually made,
		// so its realised error is measured (registry trajDelay) in both the
		// deciding and the shadow mode.
		p.registry.noteTrajFirstEstimate(c.flux.id, req.id, c.traj.firstTokenMs)
	}
	// Recorded only for a placement that was actually made. A pended or shed
	// request never reached an engine and therefore put nothing in a cache.
	if p.cfg.prefixAware {
		p.prefix.note(req.promptHashes, c.flux.id)
	}

	metrics.Counter("scheduler_fluidserve_decisions_total",
		metrics.Labels{{Name: "decision", Value: kind}}).Inc()

	// One line per placement carrying what the decision PREDICTED, so that the
	// prediction can be compared against what the request actually did.
	//
	// This exists because the scheduler cannot observe the quantity it
	// predicts. reconcile marks a request as having started decoding when the
	// engine's GLOBAL step counter passes stepAtDispatch + prefillSteps, which
	// is a modelled number of steps and not an observation of this request: a
	// request sitting behind fifteen seconds of other work trips that within a
	// second, because the counter counts the engine's steps rather than its
	// own. Measured on the EXP-101 control condition, the scheduler's implied
	// time from placement to first token is 314 ms of mean with ZERO placements
	// over ten seconds, while the ground truth -- the client's first-token
	// latency minus the arrival-to-dispatch wait, joined through the dispatch
	// log for all 77,920 placements -- is 0.90 s of median and 16.20 s of p90
	// for deep research, of which 22.8% exceed its ten-second budget.
	//
	// So the two counters published in reconcile compare one model against
	// another, and the ratio they report says nothing about the estimate. This
	// line is what makes the real comparison possible: it is joined offline
	// against request_ids.jsonl and metrics.csv, both of which are recorded per
	// run already, and needs no per-request reporting from the engine.
	//
	// The prefix is "[Schedule] dispatch request <uuid>" because
	// llumnix_metrics.py greps the scheduler's output at the source and that
	// pattern is already in its filter. build_request_engine_map.py requires
	// "to <something> instance <digits>" after the uuid and so ignores this
	// line, which is correct: the attribution join must keep reading the
	// generic dispatch line, not this one.
	klog.Infof("[Schedule] dispatch request %s fsplacement tier=%d waited=%d "+
		"prefillest=%.1f prefillraw=%.1f prompt=%d decision=%s inst=%s "+
		"prefillown=%.1f prefillqueue=%.1f",
		req.id, req.tier, req.nowMs-req.arrivedMs, c.prefillMs, c.prefillRaw,
		req.promptTokens, kind, c.flux.id, c.prefillOwnMs, c.prefillQueueMs)
	metrics.Histogram("scheduler_fluidserve_headroom_at_dispatch",
		metrics.Labels{}).Observe(c.headroomAfter)
	metrics.Histogram("scheduler_fluidserve_harm", metrics.Labels{}).Observe(c.harm)
	metrics.Histogram("scheduler_fluidserve_class_share",
		metrics.Labels{}).Observe(c.share)

	klog.V(5).Infof("FluidServe %s request %s (tier %dms, prompt %d) -> %s: "+
		"headroom %.0f->%.0f cap(kv %.0f mem %.0f) proj %.0f meanStep %.1f->%.1fms "+
		"gate %.1fms harm %.2f share %.2f live %d (%d unachievable)",
		kind, req.id, req.tier, req.promptTokens, c.flux.id,
		c.flux.headroom, c.headroomAfter, c.flux.capKv, c.flux.capMem, c.flux.proj,
		c.flux.meanStep, c.meanAfter, c.gateAfter, c.harm, c.share,
		len(c.flux.live), c.flux.unachievable)
}

func finiteOrMinusOne(v float64) float64 {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return -1
	}
	return v
}

// C6, the slow safety loop, was implemented and removed. It adjusted the
// safety factor z from the rate at which measured iterations ran slower than
// predicted. In its first form it compared the measurement against the BUDGET,
// which under sustained overload is exceeded on every instance no matter what is
// routed where, so it fired continuously and pinned z at its ceiling; that
// throttled the fleet without making any request meet its SLO. Rebuilt against
// the model residual instead, it never moved in any measured run -- the offline
// law reads within a few percent of the engine -- and it cost seven constants
// (trigger rate, residual threshold, backoff factor, step, two bounds, quiet
// window count) to produce a quantity that stayed at its initial value. z is now
// what it was configured as. The loop is worth rebuilding only if a run is
// observed where the residual is both large and persistent.

// newFluidserveDispatchFullMode assembles the policy. Only Neutral is defined
// because the fleet is co-located; baseDispatchPolicy is a map of pointers, so
// an infer type that is present in the cluster but missing here would be a nil
// dereference rather than a graceful skip, which is why calculateMetrics guards
// on it.
func newFluidserveDispatchFullMode(p *options.SchedulerConfig) *fluidserveDispatchPolicy {
	predictor := GetLatencyPredictor(p.TtftProfilingDataPath, p.TpotProfilingDataPath)
	profile, lengths := loadFluidserveProfile(p.FluidserveProfilePath)

	budgets, err := parseClassBudgets(p.FluidserveClassBudgets)
	if err != nil {
		panic(fmt.Sprintf("invalid --fluidserve-class-budgets: %v", err))
	}

	// A malformed pin map would silently become "no pinning", which is the
	// control arm, so the process refuses to start instead. The same reasoning
	// as the budgets above: an ablation that quietly turns into its own baseline
	// has already cost this project four hours of measurement once.
	pin, err := parseClassPin(p.FluidserveClassPin)
	if err != nil {
		panic(fmt.Sprintf("invalid --fluidserve-class-pin: %v", err))
	}

	cfg := fluidserveConfig{
		horizonSteps:      p.FluidserveHorizonSteps,
		chargeHorizon:     p.FluidserveChargeHorizon,
		shadowHorizon:     p.FluidserveShadowHorizon,
		paceHorizon:       p.FluidservePaceHorizon,
		shadowLedger:      p.FluidserveShadowLedger,
		shadowVariants:    p.FluidserveShadowVariants,
		gateUtil:          p.FluidserveGateUtilisation,
		chargePromptOnly:  p.FluidserveChargePromptOnly,
		latencyCorrection: p.FluidserveLatencyCorrection,
		peakForecast:      p.FluidservePeakForecast,
		arrivalHalfLifeMs: float64(p.FluidserveArrivalHalfLifeMs),
		forecastZ:         p.FluidserveForecastZ,
		slackProtect:      p.FluidserveSlackProtect,
		ladderGate:        p.FluidserveLadderGate,
		zSafety:           p.FluidserveZSafety,
		ttftSafetyMs:      float64(p.FluidserveTtftSafetyMs),
		enablePend:        p.FluidserveEnablePend,
		enableShed:        p.FluidserveEnableShed,
		shedFleetScale:    parseShedSignal(p.FluidserveShedSignal),
		oracleLength:      p.FluidserveOracleLength,
		oracleFlux:        p.FluidserveOracleFlux,
		enableAffinity:    p.FluidserveEnableAffinity,
		affinityWeight:    p.FluidserveAffinityWeight,
		affinityMetric:    p.FluidserveAffinityMetric,

		perInstanceCorrection: p.FluidservePerInstanceCorrection,
		memoryUsesPaceCap:     p.FluidserveMemoryUsesPaceCap,
		classPin:              pin,
		enableFlux:            p.FluidserveEnableFlux,
		classHarm:             p.FluidserveClassHarm,
		forceMargin:           p.FluidserveForceMargin,
		ownBudgetGate:         p.FluidserveOwnBudgetGate,
		incumbentBalance:      p.FluidserveIncumbentBalance,
		deadlineFeasible:      p.FluidserveDeadlineFeasible,
		memLevelTest:          p.FluidserveMemLevelTest,
		memorySafety:          p.FluidserveMemorySafety,
		prefillFullIteration:  p.FluidservePrefillFullIteration,
		prefillResidentQueue:  p.FluidservePrefillResidentQueue,
		arrivalHorizons:       p.FluidserveArrivalHorizons,

		kvSlopeProjection: p.FluidserveKvSlopeProjection,
		gateSlack:         p.FluidserveGateSlack,

		perInstanceDelay:       p.FluidservePerInstanceDelay,
		shedIgnoresFirstToken:  p.FluidserveShedIgnoresFirstToken,
		prefillInterleaveAware: p.FluidservePrefillInterleaveAware,
		deadlineUsesDelay:      p.FluidserveDeadlineUsesDelay,

		prefixAware:     p.FluidservePrefixAware,
		prefixCalibrate: p.FluidservePrefixCalibration,
		prefixBlockToks: p.FluidservePrefixBlockTokens,
		prefixCapacity:  p.FluidservePrefixCapacity,

		classInstanceCap: p.FluidserveClassInstanceCap,
		capWindowMult:    p.FluidserveClassInstanceCapWindowMult,
		capCostsCapacity: p.FluidserveCapCostsCapacity,
		enableForce:      p.FluidserveEnableForce,
		kvPrice:          p.FluidserveKvPrice,

		trajectory:   p.FluidserveTrajectory,
		trajShadow:   p.FluidserveTrajShadow,
		trajSlack:    p.FluidserveTrajSlack,
		trajDeadline: p.FluidserveTrajDeadline,
		trajRouting:  p.FluidserveTrajRouting,
		trajPace:     p.FluidserveTrajPace,

		trajTraceFile: p.FluidserveTrajTraceFile,
		trajFast:      p.FluidserveTrajFast,

		trajBaseRefresh: p.FluidserveTrajBaseRefresh,

		progressSource: p.FluidserveProgressSource,
	}
	if err := normaliseTrajConfig(&cfg); err != nil {
		// Same reasoning as the other enumerated flags: a typo that fell back
		// to a default would make an arm identical to another arm.
		panic(err.Error())
	}
	if err := trajNeedsExactProgress(&cfg, p.ExactProgress); err != nil {
		panic(err.Error())
	}
	switch cfg.kvPrice {
	case "":
		cfg.kvPrice = kvPriceOff
	case kvPriceOff, kvPriceShadow, kvPriceOn, kvPriceLimit, kvPriceStock, kvPriceDual, kvPriceTime:
	default:
		panic("--fluidserve-kv-price must be off, shadow, on, limit, stock, dual or time, got " + cfg.kvPrice)
	}
	if cfg.prefixAware && cfg.prefixBlockToks <= 0 {
		panic("--fluidserve-prefix-block-tokens must be positive")
	}
	if cfg.horizonSteps <= 0 {
		panic("--fluidserve-horizon-steps must be positive")
	}
	if cfg.gateSlack < 1 {
		panic("--fluidserve-gate-slack must be at least 1: below 1 the gate " +
			"would refuse work the tightest resident class was promised")
	}
	if !cfg.enableShed && !cfg.enableForce {
		// A silent auto-enable was considered and rejected: the deployment
		// script verifies the startup line against the REQUESTED values, so a
		// flipped effective value either aborts the run anyway or, worse,
		// passes verification while the binary does the opposite of what the
		// arm configured. Refusing to start is the same outcome, earlier and
		// louder.
		panic("--fluidserve-enable-shed=false and --fluidserve-enable-force=false " +
			"together leave a request that no instance can take with no exit: the " +
			"gateway would hold it to its retry ceiling and time it out. Enable " +
			"one of the two.")
	}
	if cfg.classInstanceCap && cfg.capWindowMult <= 0 {
		panic("--fluidserve-class-instance-cap-window-mult must be positive")
	}

	policy := &fluidserveDispatchPolicy{
		cfg:       cfg,
		capacity:  newCapacityModel(profile, predictor, cfg.perInstanceCorrection, !cfg.latencyCorrection),
		lengths:   lengths,
		registry:  newRequestRegistry(lengths, budgets),
		lastObs:   map[string]stepObservation{},
		shedIDs:   map[string]int64{},
		fluxCache: map[string]cachedFlux{},
		tierArr:   map[int]*tierArrivalState{},
	}
	activeRegistry.Store(policy.registry)
	policy.registry.exactResidency = p.ExactResidency
	policy.registry.exactProgress = p.ExactProgress
	policy.registry.progressReport = cfg.progressSource == progressSourceReport
	policy.preRegisterCapMetrics()
	policy.registry.SetPerInstanceDelay(cfg.perInstanceDelay)
	if cfg.prefixAware {
		policy.prefix = newPrefixIndex(cfg.prefixBlockToks, cfg.prefixCapacity)
	}
	if cfg.trajTraceFile != "" {
		policy.trajTrace = openTrajTrace(cfg.trajTraceFile)
	}
	policy.baseDispatchPolicy = baseDispatchPolicy{
		consts.InferTypeNeutral: {
			// No load metrics: the decision reads the instance state directly
			// rather than through the metric abstraction, because it needs
			// several quantities together and their joint interpretation.
			metrics: map[string]func() instanceSchedulingMetric{},
			globalFilters: []globalFilter{
				&failoverFilter{failoverDomain: p.FailoverDomain},
			},
			// Only liveness filters here. Anything that removed instances on
			// load grounds would also trigger the fallback pass, and the
			// fallback pass exists to relax constraints -- which is the opposite
			// of what should happen when no instance can meet a budget. Holding
			// the request is the correct response, and that is expressed by the
			// selector returning nothing.
			singleInstanceFilters: []singleInstanceFilter{
				&schedulabilityFilter{},
				&stalenessFilter{instanceStalenessSeconds: p.InstanceStalenessSeconds},
			},
			selectors: &fluidserveSelector{policy: policy},
		},
	}

	klog.Infof("FluidServe dispatch policy created: horizon %d steps, z=%.2f, "+
		"ttft margin %dms, pend=%v, shed=%v, affinity=%v, affweight=%.2f, affmetric=%s, "+
		// Both new fields go here, before the prefix block, for the reason the
		// comment below gives about classpin.
		"percorr=%v, pacecap=%v, perdelay=%v, deadlinedelay=%v, shednoft=%v, interleave=%v, "+
		"flux=%v, classharm=%v, deadlinefeasible=%v, "+
		"forcemargin=%v, ownbudgetgate=%v, incumbentbalance=%v, kvslope=%v, gateslack=%.3f, "+
		"shedsignal=%s, oraclelen=%v, oracleflux=%v, "+
		// The prefix fields sit BEFORE classpin because the deployment script
		// reads the pin with `classpin=(.+?), budgets `, which needs those two
		// to stay adjacent. A field inserted between them is swallowed by that
		// group and the pin check silently compares the wrong text.
		"prefix=%v, prefixcalib=%v, prefixblock=%d, prefixcap=%d, "+
		// The three EXP-107 fields go AFTER budgets, at the very end, for the
		// same reason the prefix fields sit before classpin: nothing may be
		// inserted between classpin and budgets.
		"classpin=%v, budgets %q, instancecap=%v, capmult=%.1f, enableforce=%v, "+
		"capcost=%v, memlevel=%v, memsafety=%.3f, prefillfulliter=%v, prefillresidentq=%v, arrivalhorizons=%d, "+
		// exactresidency goes last, after everything the deployment script parses.
		"chargehorizon=%d, exactresidency=%v, exactprogress=%v, shadowhorizon=%d, pacehorizon=%d, shadowledger=%v, chargepromptonly=%v, latencycorr=%v, peakforecast=%v, arrivalhalflife=%.0f, forecastz=%.2f, slackprotect=%v, laddergate=%v, shadowvariants=%v, gateutil=%.2f, kvprice=%s, "+
		// v0.7-alpha fields, appended after everything the deployment script parses.
		"trajectory=%v, trajshadow=%v, trajslack=%s, trajdeadline=%s, trajrouting=%s, "+
		// research ticket C4, appended after the v0.7-alpha fields.
		"progresssource=%s, "+
		// --fluidserve-traj-pace (2026-12-10).
		"trajpace=%s, "+
		// --fluidserve-traj-trace-file (2026-12-10).
		"trajtrace=%q, "+
		// --fluidserve-traj-fast (2026-12-13, research ticket C13).
		"trajfast=%s, "+
		// --fluidserve-traj-base-refresh (2026-12-13, research ticket C13), appended last.
		"trajbaserefresh=%s",
		cfg.horizonSteps, cfg.zSafety, p.FluidserveTtftSafetyMs, cfg.enablePend,
		cfg.enableShed, cfg.enableAffinity, policy.affinityWeight(), cfg.affinityMetric,
		cfg.perInstanceCorrection, cfg.memoryUsesPaceCap,
		cfg.perInstanceDelay, cfg.deadlineUsesDelay, cfg.shedIgnoresFirstToken,
		cfg.prefillInterleaveAware,
		cfg.enableFlux, cfg.classHarm,
		cfg.deadlineFeasible,
		cfg.forceMargin, cfg.ownBudgetGate, cfg.incumbentBalance, cfg.kvSlopeProjection, cfg.gateSlack,
		p.FluidserveShedSignal, cfg.oracleLength, cfg.oracleFlux,
		cfg.prefixAware, cfg.prefixCalibrate, cfg.prefixBlockToks, cfg.prefixCapacity,
		formatClassPin(cfg.classPin),
		p.FluidserveClassBudgets,
		cfg.classInstanceCap, cfg.capWindowMult, cfg.enableForce,
		cfg.capCostsCapacity, cfg.memLevelTest, effectiveMemorySafety(cfg),
		cfg.prefillFullIteration, cfg.prefillResidentQueue, cfg.arrivalHorizons, cfg.chargeHorizon,
		p.ExactResidency, p.ExactProgress, cfg.shadowHorizon, cfg.paceHorizon, cfg.shadowLedger, cfg.chargePromptOnly, cfg.latencyCorrection, cfg.peakForecast, cfg.arrivalHalfLifeMs, cfg.forecastZ, cfg.slackProtect, cfg.ladderGate, cfg.shadowVariants, policy.gateUtil(), cfg.kvPrice,
		cfg.trajectory, cfg.trajShadow, cfg.trajSlack, cfg.trajDeadline, cfg.trajRouting,
		cfg.progressSource, cfg.trajPace, cfg.trajTraceFile, cfg.trajFast,
		cfg.trajBaseRefresh)

	// Telemetry only, on a real ticker. The simulator host turns it off (see
	// DisableBackgroundLoops): it feeds no decision, and under simulated time it
	// would read state the host is mutating on a wall-clock schedule.
	if !backgroundLoopsDisabled.Load() {
		go policy.reportLoop()
	}
	return policy
}

// reportLoop publishes state that is otherwise only visible in per-decision log
// lines, which do not survive a run long enough to be analysed: the scheduler
// rotates its container log in about a minute at the verbosity these lines need.
func (p *fluidserveDispatchPolicy) reportLoop() {
	for range time.Tick(5 * time.Second) {
		metrics.Gauge("scheduler_fluidserve_capacity_correction",
			metrics.Labels{}).Set(p.capacity.correctionFactor())
		// With the prefix index on this is no longer the discount -- it is the
		// residual error of the discount the index predicted, and 1.0 means the
		// prediction was right. Published under the same name because it is the
		// same measurement of the same interval; which reading applies is in the
		// startup line, and prefix_index_blocks below is zero exactly when the
		// old reading applies.
		metrics.Gauge("scheduler_fluidserve_prefill_fraction",
			metrics.Labels{}).Set(p.capacity.prefillFractionOf())
		if p.prefix != nil {
			blocks, lookups, matched := p.prefix.stats()
			metrics.Gauge("scheduler_fluidserve_prefix_index_blocks",
				metrics.Labels{}).Set(float64(blocks))
			metrics.Gauge("scheduler_fluidserve_prefix_lookups_total",
				metrics.Labels{}).Set(float64(lookups))
			metrics.Gauge("scheduler_fluidserve_prefix_matched_total",
				metrics.Labels{}).Set(float64(matched))
		}
		byCount, bySurvival, byAge := p.registry.counters()
		metrics.Gauge("scheduler_fluidserve_retired_total",
			metrics.Labels{{Name: "reason", Value: "count"}}).Set(float64(byCount))
		metrics.Gauge("scheduler_fluidserve_retired_total",
			metrics.Labels{{Name: "reason", Value: "survival"}}).Set(float64(bySurvival))
		metrics.Gauge("scheduler_fluidserve_retired_total",
			metrics.Labels{{Name: "reason", Value: "age"}}).Set(float64(byAge))
		metrics.Gauge("scheduler_fluidserve_retired_total",
			metrics.Labels{{Name: "reason", Value: "completion"}}).Set(float64(p.registry.completions()))
		p.registry.logSummary()
	}
}

// parseClassPin reads "50:0;100:1,2;25:3" into {50: [0], 100: [1,2], 25: [3]}:
// the class whose per-token budget tier is 50 may only be placed on the first
// instance in the sorted list of instance ids, the tier-100 class on the second
// and third, and the tier-25 class on the fourth.
//
// The empty string means no pinning. Every other malformed input is an error
// rather than a silent fallback, because the fallback is the control arm.
func parseClassPin(s string) (map[int][]int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	out := map[int][]int{}
	seen := map[int]string{}
	for _, group := range strings.Split(s, ";") {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		tierStr, listStr, ok := strings.Cut(group, ":")
		if !ok {
			return nil, fmt.Errorf("group %q is not tier:instances", group)
		}
		tier, err := strconv.Atoi(strings.TrimSpace(tierStr))
		if err != nil {
			return nil, fmt.Errorf("group %q: tier %q is not a number", group, tierStr)
		}
		if prev, dup := seen[tier]; dup {
			return nil, fmt.Errorf("tier %d appears twice, in %q and %q", tier, prev, group)
		}
		seen[tier] = group
		idxs := []int{}
		for _, one := range strings.Split(listStr, ",") {
			one = strings.TrimSpace(one)
			if one == "" {
				continue
			}
			i, err := strconv.Atoi(one)
			if err != nil {
				return nil, fmt.Errorf("group %q: instance %q is not a number", group, one)
			}
			if i < 0 {
				return nil, fmt.Errorf("group %q: instance index %d is negative", group, i)
			}
			idxs = append(idxs, i)
		}
		if len(idxs) == 0 {
			return nil, fmt.Errorf("group %q names no instances; a class with no "+
				"instances could never be placed, which is a different experiment", group)
		}
		sort.Ints(idxs)
		out[tier] = idxs
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no groups parsed from %q", s)
	}
	return out, nil
}

// formatClassPin renders the map for the start-up line in a stable order, so
// that the line can be compared against what the arm asked for.
func formatClassPin(m map[int][]int) string {
	if len(m) == 0 {
		return "off"
	}
	tiers := make([]int, 0, len(m))
	for t := range m {
		tiers = append(tiers, t)
	}
	sort.Ints(tiers)
	parts := make([]string, 0, len(tiers))
	for _, t := range tiers {
		s := make([]string, 0, len(m[t]))
		for _, i := range m[t] {
			s = append(s, strconv.Itoa(i))
		}
		parts = append(parts, fmt.Sprintf("%d:%s", t, strings.Join(s, ",")))
	}
	return strings.Join(parts, ";")
}

// effectiveMemorySafety is what capMem will actually be built with, so the
// start-up line reports the value in force rather than the flag as given. The
// start-up line is the only authority on what a run was configured with, and a
// zero printed there would read as "the safety factor is off" rather than "the
// compiled default applies".
func effectiveMemorySafety(cfg fluidserveConfig) float64 {
	if cfg.memorySafety > 0 {
		return cfg.memorySafety
	}
	return fsMemorySafety
}
