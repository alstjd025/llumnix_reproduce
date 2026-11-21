package policy

import (
	"math"
	"sync"
)

// KV admission as a flow balance with a rate-limited inlet (EXP-173 candidate B,
// --fluidserve-kv-bucket).
//
// The quantity controlled is the instance's committed logical KV, the stock
//
//	K = kvLogical + uncomputed tokens of the prefills the engine has queued or is running
//
// (kvLogical already holds the requests this scheduler has dispatched and the
// engine has not yet reported, through the local account). The prefill queue is
// part of the stock because vLLM admits waiting requests into the KV pool by
// itself whenever blocks are free: KV the scheduler has sent is going to be
// held whether or not the engine has allocated it yet, and a stock that leaves
// the queue out cannot see the backlog that later turns into preemption.
//
// Its flows over the planning horizon of h iterations, T_h = h x pace ms:
//
//	inflow : prompts this scheduler admits (the valve), plus decode growth n x h
//	         of the requests already decoding (the same growth term v0.6 uses);
//	outflow: KV released by completions, the MEAN of the class length model
//	         (expectedRelease: sum of completionProb(j, h) x footprint).
//
// v0.6 compares the END POINT of that balance with a cap at every decision,
// proj + cost <= capMem, which grants the whole projected release of the next
// horizon at once and again at the next decision; in a saturated steady state
// that holds K at about capMem + (release - growth over h), above the cap
// (EXP-170: 8.1 % of logical KV credited, engines at >= 0.973 physical).
//
// Here the same balance sets an admission RATE instead:
//
//	r = (K* - Kproj) / T_h,   Kproj = K + n x h - release(h)
//	  = release(h)/T_h - n/pace + (K* - K)/T_h
//	  = forecast release rate - residents' growth rate + level error / T_h
//
// which is a feed-forward term (replace what is forecast to leave, minus what
// the residents add) plus a proportional term that closes the gap to the target
// level K* with time constant T_h. Admissions draw their prompt (logical
// tokens) from a token bucket refilled at max(r, 0); an instance whose bucket is
// not positive is not feasible for this request. With the plant
// dK/dt = admitted + growth - release, the closed loop is
//
//	dK/dt = (K* - K)/T_h + (actual release - forecast release),
//
// so K settles at K* + T_h x (forecast bias) rather than at the cap plus the
// release credit, and the release forecast's error is the only thing that moves
// it off K*.
//
// The target K* is the physical pool in logical units minus z times the
// measured error of this same forecast at the horizon:
//
//	K* = kvCapacity / sharing - z x dev_h
//
// dev_h is the mean absolute error of earlier forecasts of K one horizon ahead
// (Kproj plus the prompts actually admitted in between), scored when they come
// due and averaged with the gain RFC 6298 uses for RTTVAR (fsForecastDevGain).
// z is the existing --fluidserve-z (1.65). It replaces the fixed 0.95 of capMem,
// so the margin below the pool is what the forecast has been observed to need.
//
// The growth of an admitted request is not drawn from the bucket: once
// dispatched it is in nDecode (local account), so it lowers r by 1/pace per ms,
// which is its growth charged as it happens. Drawing min(h, E[L]) up front as
// well would charge it twice.
//
// Bucket depth. The release forecast is only corrected when an engine status
// arrives; between two statuses the controller is open loop on the outflow,
// so the bucket may hold at most what r grants over one status interval Delta
// (measured per instance, not configured): depth = max(0, r x Delta). That is
// the receding-horizon rule of applying only the first interval of the plan
// and re-planning on the next measurement. A request larger than the bucket is
// still admitted when the level is positive and leaves the bucket in debt, as a
// token bucket with deficit accounting does, so large prompts are not starved
// and the long-run admitted rate is r whatever the request sizes. When r <= 0
// the depth is zero: stored credit is dropped, and debt is not deepened because
// the level error that made r negative is already in K.

const (
	kvBucketOff    = "off"
	kvBucketShadow = "shadow"
	kvBucketOn     = "on"
)

// kvBucketSample is one forecast of the stock one horizon ahead, kept until it
// comes due. drawn0 is the bucket's cumulative draw when it was made, so the
// prompts admitted in between can be added to the forecast when it is scored.
type kvBucketSample struct {
	dueMs  int64
	pred   float64
	drawn0 float64
}

// kvBucket is one instance's valve state. All rates are tokens per ms.
type kvBucket struct {
	level  float64 // tokens; may be negative (debt)
	rate   float64 // r as of the last flux build
	depth  float64 // max(0, rate x interval)
	lastMs int64   // time the level was last brought forward

	statusMs   int64   // last engine status timestamp seen
	intervalMs float64 // average status interval, 0 until two statuses are seen

	drawn   float64 // cumulative tokens drawn, for scoring forecasts
	dev     float64 // mean absolute forecast error at the horizon, tokens
	bias    float64 // mean signed error (actual - forecast), telemetry only
	matured int64
	pending []kvBucketSample
	started bool
}

type kvBucketState struct {
	mu   sync.Mutex
	inst map[string]*kvBucket
}

// kvBucketRate is r = (target - projected) / horizon, tokens per ms.
func kvBucketRate(target, projected, horizonMs float64) float64 {
	if horizonMs <= 0 || math.IsInf(target, 0) || math.IsNaN(target) {
		return 0
	}
	return (target - projected) / horizonMs
}

// advance brings the level forward to nowMs at the stored rate, capped at the
// stored depth. Time that runs backwards (out-of-order callers) is ignored.
func (b *kvBucket) advance(nowMs int64) {
	if !b.started {
		b.lastMs = nowMs
		b.started = true
		b.level = b.depth
		return
	}
	if nowMs > b.lastMs {
		if b.rate > 0 {
			b.level += b.rate * float64(nowMs-b.lastMs)
		}
		b.lastMs = nowMs
	}
	if b.level > b.depth {
		b.level = b.depth
	}
}

// levelAt is the level advance(nowMs) would produce, without changing state.
func (b *kvBucket) levelAt(nowMs int64) float64 {
	if !b.started {
		return b.depth
	}
	l := b.level
	if nowMs > b.lastMs && b.rate > 0 {
		l += b.rate * float64(nowMs-b.lastMs)
	}
	if l > b.depth {
		l = b.depth
	}
	return l
}

// setRate re-plans: the level is first brought forward at the old rate, then
// the new rate and depth take effect from now.
// The first call starts the bucket full.
func (b *kvBucket) setRate(nowMs int64, rate, intervalMs float64) {
	first := !b.started
	b.advance(nowMs)
	b.rate = rate
	b.depth = math.Max(0, rate*intervalMs)
	if first || b.level > b.depth {
		b.level = b.depth
	}
}

// draw takes tokens out at nowMs.
func (b *kvBucket) draw(nowMs int64, tokens float64) {
	b.advance(nowMs)
	b.level -= tokens
	b.drawn += tokens
}

// refillMs is how long the bucket needs to become positive again at the
// current rate; 0 when it already is, +Inf when r <= 0.
func kvBucketRefillMs(level, rate float64) float64 {
	if level > 0 {
		return 0
	}
	if rate <= 0 {
		return math.Inf(1)
	}
	return -level / rate
}

// noteStatus updates the measured status interval from engine timestamps.
func (b *kvBucket) noteStatus(statusMs int64) {
	if statusMs <= 0 || statusMs == b.statusMs {
		return
	}
	if b.statusMs > 0 && statusMs > b.statusMs {
		d := float64(statusMs - b.statusMs)
		if d < 30000 { // a gap this long is a restart, not a cadence
			if b.intervalMs <= 0 {
				b.intervalMs = d
			} else {
				b.intervalMs += fsForecastDevGain * (d - b.intervalMs)
			}
		}
	}
	b.statusMs = statusMs
}

// score matures every forecast whose time has come against the stock held
// now, and records a new one only when none is outstanding: one measurement
// per horizon, so successive errors come from windows that do not overlap and
// the average with gain 1/4 spans about four horizons. This is RFC 6298's rule
// of timing one segment per round trip; overlapping windows would make the
// average follow the last error instead of measuring its spread.
func (b *kvBucket) score(nowMs int64, stockNow, projected, horizonMs float64) {
	keep := b.pending[:0]
	for _, s := range b.pending {
		if nowMs < s.dueMs {
			keep = append(keep, s)
			continue
		}
		err := stockNow - (s.pred + (b.drawn - s.drawn0))
		if b.matured == 0 {
			// RFC 6298 starts its variance from the first sample.
			b.dev = math.Abs(err)
			b.bias = err
		} else {
			b.dev += fsForecastDevGain * (math.Abs(err) - b.dev)
			b.bias += fsForecastDevGain * (err - b.bias)
		}
		b.matured++
	}
	b.pending = keep
	if horizonMs > 0 && len(b.pending) == 0 {
		b.pending = append(b.pending, kvBucketSample{
			dueMs: nowMs + int64(horizonMs), pred: projected, drawn0: b.drawn})
	}
}

func (p *fluidserveDispatchPolicy) kvBucketOf(id string) *kvBucket {
	s := &p.kvBuckets
	if s.inst == nil {
		s.inst = map[string]*kvBucket{}
	}
	b := s.inst[id]
	if b == nil {
		b = &kvBucket{}
		s.inst[id] = b
	}
	return b
}

// updateKvBucket is called once per flux build. engineQueued is the uncomputed
// prompt tokens the engine reports as waiting or running prefill (the in-flight
// dispatches are already in kvLogical). It fills the kvb* fields of f.
func (p *fluidserveDispatchPolicy) updateKvBucket(f *instanceFlux, engineQueued float64,
	statusMs, nowMs int64) {
	if p.cfg.kvBucket == "" || p.cfg.kvBucket == kvBucketOff {
		return
	}
	h := float64(p.cfg.horizonSteps)
	pace := f.horizonPaceMs
	if pace <= 0 {
		pace = p.capacity.decodeStepMs(f.kvLogical, f.nDecode)
	}
	horizonMs := h * pace
	f.kvbStock = f.kvLogical + math.Max(0, engineQueued)
	f.kvbRelease = p.expectedRelease(f.live, h)
	f.kvbProj = f.kvbStock + f.nDecode*h - f.kvbRelease
	if f.kvbProj < 0 {
		f.kvbProj = 0
	}
	f.kvbHorizonMs = horizonMs

	s := &p.kvBuckets
	s.mu.Lock()
	defer s.mu.Unlock()
	b := p.kvBucketOf(f.id)
	b.noteStatus(statusMs)
	b.score(nowMs, f.kvbStock, f.kvbProj, horizonMs)

	pool := math.Inf(1)
	if f.sharing > 0 && f.kvCapacity > 0 {
		pool = f.kvCapacity / f.sharing
	}
	if b.matured > 0 {
		f.kvbTarget = pool - p.cfg.zSafety*b.dev
	} else {
		// Warm-up, before the first forecast has come due (about one horizon):
		// the v0.6 ceiling.
		f.kvbTarget = f.capMem
	}
	f.kvbDev = b.dev
	f.kvbBias = b.bias
	interval := b.intervalMs
	if interval <= 0 {
		// No cadence measured yet: one iteration, the smallest interval at
		// which anything can be re-decided.
		interval = pace
	}
	f.kvbRate = kvBucketRate(f.kvbTarget, f.kvbProj, horizonMs)
	b.setRate(nowMs, f.kvbRate, interval)
	f.kvbLevel = b.level
	f.kvbDepth = b.depth
}

// kvBucketPeek is the level and refill time the instance's bucket has at nowMs.
func (p *fluidserveDispatchPolicy) kvBucketPeek(id string, nowMs int64) (level, refillMs float64) {
	s := &p.kvBuckets
	s.mu.Lock()
	defer s.mu.Unlock()
	b := p.kvBucketOf(id)
	level = b.levelAt(nowMs)
	return level, kvBucketRefillMs(level, b.rate)
}

// kvBucketDraw charges an admitted prompt to the instance's bucket.
func (p *fluidserveDispatchPolicy) kvBucketDraw(id string, nowMs int64, tokens float64) {
	if p.cfg.kvBucket == "" || p.cfg.kvBucket == kvBucketOff {
		return
	}
	s := &p.kvBuckets
	s.mu.Lock()
	defer s.mu.Unlock()
	p.kvBucketOf(id).draw(nowMs, tokens)
}
