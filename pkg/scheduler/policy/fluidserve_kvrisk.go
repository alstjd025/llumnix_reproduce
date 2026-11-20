package policy

import (
	"math"
	"sort"
	"sync"
)

// Committed-work KV test with a measured margin (EXP-172 candidate 2,
// --fluidserve-kv-epsilon). Off when the flag is 0, which is v0.6.
//
// Measurement-based admission control in the sense of Jamin et al. (1995) and
// Grossglauser-Tse (1997): the test looks only at work already committed to the
// instance plus the one request being decided, never at forecast arrivals,
// because every later arrival is itself put through the same test (recursive
// feasibility). The margin is not a fixed fraction of the pool but the
// (1 - eps) quantile of this instance's own forecast error, measured online,
// so the test keeps P(committed demand exceeds the pool | admitted) near eps.
//
// Committed demand on instance i, tau iterations ahead (all in the logical
// KV units the rest of the policy uses):
//
//	D_i(tau) = level + nDecode*tau - sum_k q_k(tau)*kv_k
//	level    = max(kvLogical + queuedPrefill, sum over live records of prompt + produced)
//
// queuedPrefill is the engine's waiting and running prefill plus the prompts
// dispatched but not yet in the engine report (the CMS local account), i.e.
// prompts the engine must still allocate; the registry sum covers preempted
// requests (see committedLevel). q_k(tau) is the class-profile
// probability that decoding resident k finishes within tau iterations; it is
// the mean release, with no lower confidence bound (the margin carries risk).
// The arriving request r adds A_r(tau) = prompt + min(tau, E[L_c]).
//
// Departures are taken at the trajectory PEAK, not credited at an end point:
//
//	need = max over tau in kvRiskGrid of D_i(tau) + A_r(tau)
//	admit on memory iff need <= pool * (1 - m_i)
//	pool = kvCapacity / (physical/logical ratio)   (the whole pool, safety 1.0)
//	m_i  = (1 - eps) empirical quantile of e = (R_max - peak)/pool
//
// where peak = max_tau D_i(tau) recorded at time t, and R_max is the largest
// realised committed demand seen at the status refreshes in (t, t + 2*tau*]
// (tau* = argmax, at least the next refresh): R = level minus the footprint
// (prompt + produced) of requests dispatched to the instance after t, so
// later admissions, which are tested on their own, do not enter the error.
//
// The horizon is not a parameter here: the grid reaches 512 iterations (19 s
// at 8B decode speed), well past where the residents-only trajectory peaks
// (1-2 s, EXP-171), and the max picks the peak wherever it is. eps is the one
// knob. It replaces the fixed memory safety 0.95 and the outflow bound z=1.65
// in the memory test; neither is read when this test is on.

// kvRiskGrid are the iteration offsets the committed trajectory is evaluated
// at. Geometric so the early peak is resolved finely and the search still
// reaches well past it. A numerical grid, not a tuning constant.
var kvRiskGrid = [...]float64{0, 16, 32, 64, 128, 256, 512}

const (
	// kvRiskSamples is how many matured forecast errors an instance's
	// quantile is taken over: at one sample per 250 ms about two minutes,
	// and 25 samples above the 1-in-20 tail at eps = 5 %.
	kvRiskSamples = 512
	// kvRiskSampleMs bounds how often a forecast is recorded (as in
	// fluidserve_forecast.go): statuses arrive every 500 ms.
	kvRiskSampleMs = 250
	// kvRiskMaxPending bounds memory if statuses stop arriving.
	kvRiskMaxPending = 1024
)

type kvRiskSample struct {
	atMs     int64
	stepID   int64
	dueMs    int64
	peak     float64
	pool     float64
	realised float64
	seen     bool
}

type kvRiskInstance struct {
	errs    [kvRiskSamples]float64
	n, next int
	pending []kvRiskSample
	lastMs  int64
	margin  float64 // fraction of the pool, (1-eps) quantile of errs, >= 0
	matured int64
}

type kvRiskState struct {
	mu   sync.Mutex
	inst map[string]*kvRiskInstance
}

// committedTrajectory fills f.commitTraj with D_i(tau) on kvRiskGrid and
// returns the peak and its offset. One pass over the residents.
func (p *fluidserveDispatchPolicy) committedTrajectory(f *instanceFlux) (peak, peakTau float64) {
	base := committedLevel(f)
	var rel [len(kvRiskGrid)]float64
	for _, r := range f.live {
		if r.waiting {
			continue
		}
		prof := p.lengths.forTier(r.tier)
		if prof == nil {
			continue
		}
		for k := 1; k < len(kvRiskGrid); k++ {
			rel[k] += prof.completionProb(r.j, int(kvRiskGrid[k])) * r.kvTokens
		}
	}
	peak = math.Inf(-1)
	for k, tau := range kvRiskGrid {
		v := base + f.nDecode*tau - rel[k]
		if v < 0 {
			v = 0
		}
		f.commitTraj[k] = v
		if v > peak {
			peak, peakTau = v, tau
		}
	}
	return peak, peakTau
}

// committedLevel is the committed demand now: the engine's resident KV plus
// the prefill it must still allocate, or the registry's own sum of
// prompt + produced over every request placed on the instance and not yet
// completed, whichever is larger. The second covers requests the engine has
// preempted: vLLM frees their blocks and the CMS local account counts their
// recompute as zero uncomputed tokens, so the engine-side sum drops exactly
// when the pool is over-committed.
func committedLevel(f *instanceFlux) float64 {
	level := f.kvLogical + f.pendingPrefill
	reg := 0.0
	for _, r := range f.live {
		reg += r.kvTokens
	}
	return math.Max(level, reg)
}

// kvRiskObserve scores the forecasts on f's instance that have come due,
// records the present forecast, and returns the instance's margin (fraction
// of the pool). Called once per flux build, i.e. at every status refresh and
// after every dispatch to the instance.
func (p *fluidserveDispatchPolicy) kvRiskObserve(f *instanceFlux, nowMs int64) float64 {
	eps := p.cfg.kvEpsilon
	s := &p.kvRisk
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inst == nil {
		s.inst = map[string]*kvRiskInstance{}
	}
	st := s.inst[f.id]
	if st == nil {
		st = &kvRiskInstance{lastMs: math.MinInt64 / 2}
		s.inst[f.id] = st
	}

	if len(st.pending) > 0 {
		// Footprint of requests dispatched after each sample: sort the live
		// set by dispatch time once, suffix sums, then one search per sample.
		type d struct {
			at int64
			kv float64
		}
		ds := make([]d, 0, len(f.live))
		for _, r := range f.live {
			ds = append(ds, d{r.dispatchedMs, r.kvTokens})
		}
		sort.Slice(ds, func(a, b int) bool { return ds[a].at < ds[b].at })
		suffix := make([]float64, len(ds)+1)
		for k := len(ds) - 1; k >= 0; k-- {
			suffix[k] = suffix[k+1] + ds[k].kv
		}
		level := committedLevel(f)
		changed := false
		keep := st.pending[:0]
		for _, smp := range st.pending {
			// Only a status newer than the one the forecast was made from is
			// an observation of the future.
			if f.stepID > smp.stepID {
				k := sort.Search(len(ds), func(x int) bool { return ds[x].at > smp.atMs })
				r := level - suffix[k]
				if !smp.seen || r > smp.realised {
					smp.realised, smp.seen = r, true
				}
			}
			if smp.seen && nowMs >= smp.dueMs {
				e := 0.0
				if smp.pool > 0 {
					e = (smp.realised - smp.peak) / smp.pool
				}
				st.errs[st.next] = e
				st.next = (st.next + 1) % kvRiskSamples
				if st.n < kvRiskSamples {
					st.n++
				}
				st.matured++
				changed = true
				continue
			}
			keep = append(keep, smp)
		}
		st.pending = keep
		if changed {
			st.margin = quantileUpper(st.errs[:st.n], 1-eps)
		}
	}

	if nowMs-st.lastMs >= kvRiskSampleMs && len(st.pending) < kvRiskMaxPending {
		win := 2 * f.commitPeakTau * f.horizonPaceMs
		st.pending = append(st.pending, kvRiskSample{
			atMs: nowMs, stepID: f.stepID, dueMs: nowMs + int64(win), peak: f.commitPeak, pool: f.pool,
		})
		st.lastMs = nowMs
	}
	return st.margin
}

// quantileUpper is the empirical q-quantile of xs taken from above (the
// ceil(q*n)-th smallest), clamped to [0, 1). With fewer than 1/(1-q) samples
// it is the largest error seen. Zero when there are none.
func quantileUpper(xs []float64, q float64) float64 {
	n := len(xs)
	if n == 0 {
		return 0
	}
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	k := int(math.Ceil(q*float64(n))) - 1
	if k < 0 {
		k = 0
	}
	if k >= n {
		k = n - 1
	}
	v := c[k]
	if v < 0 {
		v = 0
	}
	if v > 0.99 {
		v = 0.99
	}
	return v
}

// kvRiskNeed is the peak of the committed trajectory with request req added:
// max over the grid of D_i(tau) + prompt + min(tau, E[L_c]).
func kvRiskNeed(f *instanceFlux, req *fluidserveRequest) float64 {
	need := 0.0
	for k, tau := range kvRiskGrid {
		v := f.commitTraj[k] + float64(req.promptTokens) + math.Min(tau, req.expectedToks)
		if v > need {
			need = v
		}
	}
	return need
}

// kvRiskMarginOf reports an instance's current margin (fraction of pool) and
// the number of matured samples, for gauges and tests.
func (p *fluidserveDispatchPolicy) kvRiskMarginOf(id string) (float64, int64) {
	s := &p.kvRisk
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.inst[id]; st != nil {
		return st.margin, st.matured
	}
	return 0, 0
}
