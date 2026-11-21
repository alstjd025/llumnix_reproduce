package policy

import (
	"math"
	"sync"

	"llumnix/pkg/metrics"
)

// --fluidserve-prefill-flow (EXP-173 candidate C): the first-token wait as a
// flow balance on each instance's prefill backlog, read with Little's law.
//
// The backlog Q is the instance's uncomputed prompt tokens: the engine's waiting
// and running prefills plus the prompts this scheduler has dispatched and the
// engine has not reported yet (instanceFlux.pendingPrefill). Between two status
// reports it changes by
//
//	Q_now - Q_prev = D + R - C
//
// where D is the prompt tokens this scheduler dispatched to the instance, R the
// recompute that engine preemptions put back into the queue (vLLM V1 prepends a
// preempted request to the waiting queue, so R is served before anything that
// was already waiting), and C the prompt tokens the engine computed or skipped
// through a prefix-cache hit. D and Q are observed; C and R are not observed
// separately, but their difference is:
//
//	n = (Q_prev + D - Q_now) / dt = C/dt - R/dt = mu - r
//
// n is the NET drain rate of the backlog: the prefill service rate mu minus the
// recompute inflow rate r. It is the quantity the wait needs. A request that
// joins the queue now waits until the engine has served the backlog ahead of
// it, its own prompt, and the recompute that will be prepended ahead of it
// during the wait:
//
//	W = (Q + p + r*W) / mu   =>   W = (Q + p) / (mu - r) = (Q + p) / nu
//
// which is Little's law on a fluid queue whose server loses a share r/mu of its
// rate to a higher-priority inflow (the completion-time result for a
// preemptive-priority queue). nu is the EWMA of n over intervals in which the
// backlog was non-zero at both ends, with time constant one planning horizon.
// An interval in which the queue emptied measures the arrival rate, not the
// service rate, so it is used only if it raises the estimate -- the rule BBR
// applies to application-limited delivery-rate samples. nu comes from the engine's
// own queue, never from the capacity model, which over-predicts the wait 3x.
//
// r is published separately (EWMA of the rise in Q that dispatches do not
// explain); it is a lower bound because service inside the same interval hides
// part of each jump, and no decision reads it: the decision uses nu, in which
// the recompute is already netted out.
//
// What the fluid model leaves out -- that the first token appears only at the
// end of the iteration carrying the last chunk, the status-report lag, and the
// gateway and streaming path -- is a delay that does not grow with the backlog.
// It is measured, not modelled: the registry's existing per-placement residual
// (realised first token minus the estimate recorded at dispatch), whose mean is
// added on BOTH the routing path (missesTtftDeadline) and the holding path
// (canWait). This is the base delay of a path, the min-RTT term in BBR's
// RTT = base + inflight / bottleneck-rate.
//
// Parameters, compared with v0.6: none new. Removed from the first-token test:
// the 1/duty stretch and its 0.05 floor (fsMinPrefillDuty), the duty x horizon
// arrival floor (arrivingPrefill), the z=1.65 spread on the holding path, and
// the 300 ms fallback (ttftSafetyMs; with fewer than 50 matured placements the
// base delay is taken as zero). The smoothing constants are the existing ones:
// one planning horizon for nu and r, fsPlacementDelayAlpha for the base delay.

// prefillFlowState is one instance's flow estimator.
type prefillFlowState struct {
	seen     bool
	stepPrev int64
	tsPrev   int64
	qPrev    float64
	nu       float64 // net drain rate, tokens per ms
	nuSet    bool
	r        float64 // recompute inflow lower bound, tokens per ms
}

// observe folds one interval into the estimator. qPrev/qNow are the backlog at
// the two ends, dispatched the prompt tokens sent in between, dtMs the interval
// and tauMs the smoothing time constant. It returns the two raw samples.
func (s *prefillFlowState) observe(qPrev, qNow, dispatched, dtMs, tauMs float64) (n, j float64) {
	if dtMs <= 0 {
		return 0, 0
	}
	if tauMs < dtMs {
		tauMs = dtMs
	}
	a := 1 - math.Exp(-dtMs/tauMs)
	n = (qPrev + dispatched - qNow) / dtMs
	j = math.Max(0, qNow-qPrev-dispatched) / dtMs
	backlogged := qPrev > 0 && qNow > 0
	switch {
	case backlogged:
		if !s.nuSet {
			s.nu, s.nuSet = n, true
		} else {
			s.nu += a * (n - s.nu)
		}
	case n > 0 && (!s.nuSet || n > s.nu):
		// The queue emptied inside the interval, so n is a lower bound on what
		// the engine could have drained. It can only raise the estimate.
		if !s.nuSet {
			s.nu, s.nuSet = n, true
		} else {
			s.nu += a * (n - s.nu)
		}
	}
	if s.nuSet && s.nu < 0 {
		// Recompute exceeded service over the window: the backlog grows with no
		// admissions at all. Held at zero (the wait is unbounded) rather than
		// negative, so the first positive sample restores it at once.
		s.nu = 0
	}
	s.r += a * (j - s.r)
	return n, j
}

type prefillFlowTracker struct {
	mu sync.Mutex
	by map[string]*prefillFlowState
}

// observePrefillFlow advances instance id's estimator when a new status has
// arrived. q is the backlog as buildFlux counts it.
func (p *fluidserveDispatchPolicy) observePrefillFlow(id string, stepID, tsMs int64, q float64,
	kvLogical, nDecode float64) {

	dispatched := 0.0
	p.flow.mu.Lock()
	if p.flow.by == nil {
		p.flow.by = map[string]*prefillFlowState{}
	}
	s, ok := p.flow.by[id]
	if !ok {
		s = &prefillFlowState{}
		p.flow.by[id] = s
	}
	if s.seen && stepID <= s.stepPrev {
		p.flow.mu.Unlock()
		return
	}
	first := !s.seen
	qPrev, tsPrev := s.qPrev, s.tsPrev
	s.seen, s.stepPrev, s.tsPrev, s.qPrev = true, stepID, tsMs, q
	p.flow.mu.Unlock()

	// Drained on every advance, including the first, so the interval and the
	// dispatches counted against it always cover the same stretch.
	dispatched = p.registry.takeFlowPromptTokens(id)
	if first {
		return
	}
	dt := float64(tsMs - tsPrev)
	if dt <= 0 || dt > 30000 {
		return
	}
	tau := float64(p.paceHorizonSteps()) * p.paceMs(id, kvLogical, nDecode)
	p.flow.mu.Lock()
	s.observe(qPrev, q, dispatched, dt, tau)
	nu, r := s.nu, s.r
	p.flow.mu.Unlock()

	lbl := metrics.Labels{{Name: "instance", Value: id}}
	metrics.Gauge("scheduler_fluidserve_flow_net_drain_tokens_per_s", lbl).Set(nu * 1000)
	metrics.Gauge("scheduler_fluidserve_flow_recompute_tokens_per_s", lbl).Set(r * 1000)
	metrics.Gauge("scheduler_fluidserve_flow_service_tokens_per_s", lbl).Set((nu + r) * 1000)
}

// flowRate returns instance id's net drain rate in tokens per ms and whether it
// has been measured.
func (p *fluidserveDispatchPolicy) flowRate(id string) (float64, bool) {
	p.flow.mu.Lock()
	defer p.flow.mu.Unlock()
	if s, ok := p.flow.by[id]; ok && s.nuSet {
		return s.nu, true
	}
	return 0, false
}

// flowWaitParts is the Little's-law wait (total, own, queued) in ms, or ok=false
// before the instance's drain rate has been measured.
func (p *fluidserveDispatchPolicy) flowWaitParts(req *fluidserveRequest, f *instanceFlux) (
	total, own, queued float64, ok bool) {

	nu, ok := p.flowRate(f.id)
	if !ok {
		return 0, 0, 0, false
	}
	if nu <= 0 {
		inf := math.Inf(1)
		return inf, inf, inf, true
	}
	own = float64(req.promptTokens) / nu
	queued = math.Max(0, f.pendingPrefill) / nu
	return own + queued, own, queued, true
}

// flowBaseDelayMs is the measured part of the first token the fluid wait does
// not contain: the mean placement residual (z = 0), zero below the sample floor.
func (p *fluidserveDispatchPolicy) flowBaseDelayMs(id string) float64 {
	if q, n := p.registry.PlacementDelayBound(id, 0); n >= fsMinPlacementDelaySamples && q > 0 {
		return q
	}
	return 0
}

// flowOwnModelMs is this prompt's own prefill as the capacity model prices it,
// the same `own` term prefillEstimateParts computes for v0.6. ok=false when the
// model cannot price it, in which case the caller falls through to v0.6.
func (p *fluidserveDispatchPolicy) flowOwnModelMs(req *fluidserveRequest, f *instanceFlux,
	id string, chunk float64) (float64, bool) {
	charge, _ := p.prefillChargeFor(req, id)
	steps := prefillSteps(charge, chunk)
	if steps <= 0 {
		return 0, true
	}
	per := p.capacity.prefillStepMs(math.Min(float64(req.promptTokens), chunk))
	if math.IsInf(per, 0) {
		return 0, false
	}
	return steps * per, true
}
