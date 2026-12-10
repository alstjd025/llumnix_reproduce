package policy

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"strconv"
	"sync"
	"time"

	"k8s.io/klog/v2"
)

// The decision trace of the trajectory path (--fluidserve-traj-trace-file,
// 2026-12-10). Observability only: it reads what judgeTrajectory computed and
// writes it; no decision reads anything back from it.
//
// One JSON line per candidate instance judged on the trajectory path
// (deciding or shadow), in the order the candidates are judged:
//
//	t_ms            decision time on the policy clock (req.nowMs)
//	q, q_tier       the arriving request and its class (tier)
//	q_tbt_ms        its per-token budget
//	q_prefill       its prefill tokens on this instance (prompt minus the
//	                predicted prefix hit, at least one)
//	instance        the candidate
//	mode            decide | shadow
//	slack, pace     --fluidserve-traj-slack, the pace actually read
//	feasible        the verdict; failed: the judgments that refused
//	f_now_ms        under pace now, the decode-only step time now with q;
//	f_first_ms      under forecast, the decode-only step time of the first
//	                step of the trajectory with q
//	first_token_ms  q's expected time to its first token
//	n_judged        residents (q not included) the slack mode judged
//	n_excluded      of them, excluded as unachievable; q_excluded for q
//	tightest        the judged member with the smallest margin under the
//	                active slack mode (an excluded one only when every judged
//	                member was excluded); null in modes prefill, all, none
//	binding         the member that bound the refusal of M or N, when it is
//	                not the tightest (else omitted)
//
// A member record: id, tier, kind (decoding | queued_unstarted | preempted |
// q), j, r (R_x, expected remaining tokens), s (slack at its first decode
// step, as read: +Inf when unmeasurable), p (required pace), t, b, d_base,
// d_q (D_x without and with q: the prefill extra from its first decode step
// to the end of the prefill queue), margin, excluded, fail, and for slack-now
// margin_prefill, margin_pace and cond.
//
//	merged, merged-cap  b = R TBT + s' (s' = s, capped at 0 under merged-cap,
//	                    0 when unmeasurable), t = T_x (expected time to make
//	                    its remaining tokens, prefill extras included),
//	                    p = b / R, margin = b - t
//	slack-now           p = TBT + min(s' - D(q), 0) / R, b = R p,
//	                    t = R f_now, margin = min(margin_prefill, margin_pace)
//	                    with margin_prefill = max(s', 0) - D(q) (+Inf when q
//	                    adds no delay) and margin_pace = R (p - f_now) = b - t
//
// Non-finite numbers are written as the strings "+Inf" / "-Inf" (NaN as
// null), since JSON has no infinity.

// trajTraceMember is one member's quantities in the trace.
type trajTraceMember struct {
	ID            string `json:"id"`
	Tier          int    `json:"tier"`
	Kind          string `json:"kind"`
	J             int    `json:"j"`
	R             jnum   `json:"r"`
	S             jnum   `json:"s"`
	P             jnum   `json:"p"`
	T             jnum   `json:"t"`
	B             jnum   `json:"b"`
	DBase         jnum   `json:"d_base"`
	DQ            jnum   `json:"d_q"`
	Margin        jnum   `json:"margin"`
	Excluded      bool   `json:"excluded"`
	Fail          bool   `json:"fail"`
	MarginPrefill *jnum  `json:"margin_prefill,omitempty"`
	MarginPace    *jnum  `json:"margin_pace,omitempty"`
	Cond          string `json:"cond,omitempty"`
}

// jnum is a float64 that encodes +-Inf as strings and NaN as null.
type jnum float64

func (x jnum) MarshalJSON() ([]byte, error) {
	f := float64(x)
	switch {
	case math.IsNaN(f):
		return []byte("null"), nil
	case math.IsInf(f, 1):
		return []byte(`"+Inf"`), nil
	case math.IsInf(f, -1):
		return []byte(`"-Inf"`), nil
	}
	return strconv.AppendFloat(nil, f, 'g', -1, 64), nil
}

func jp(x float64) *jnum { v := jnum(x); return &v }

// mergedRecord is the trace record of one member under merged / merged-cap.
func mergedRecord(m *trajMember, kind string, out int, r, tm, s, pace, dQ, dB float64,
	capSlack bool) *trajTraceMember {
	sEff := s
	if math.IsInf(sEff, 0) || math.IsNaN(sEff) {
		sEff = 0
	}
	if capSlack {
		sEff = math.Min(sEff, 0)
	}
	b := r*m.nominalMs + sEff
	margin := b - tm
	if r <= 0 {
		margin = math.Inf(1)
	}
	return &trajTraceMember{
		ID: m.id, Tier: m.tier, Kind: kind, J: m.j,
		R: jnum(r), S: jnum(s), P: jnum(pace), T: jnum(tm), B: jnum(b),
		DBase: jnum(dB), DQ: jnum(dQ), Margin: jnum(margin),
		Excluded: out == mergedUnachievable, Fail: out == mergedFail,
	}
}

// record is the trace record of one member under slack-now.
func (res slackNowResult) record(m *trajMember, kind string, s, dQ, dB, r, f float64) *trajTraceMember {
	return &trajTraceMember{
		ID: m.id, Tier: m.tier, Kind: kind, J: m.j,
		R: jnum(r), S: jnum(s), P: jnum(res.p), T: jnum(r * f), B: jnum(r * res.p),
		DBase: jnum(dB), DQ: jnum(dQ), Margin: jnum(math.Min(res.marginPrefill, res.marginPace)),
		Excluded: res.out == mergedUnachievable, Fail: res.out == mergedFail,
		MarginPrefill: jp(res.marginPrefill), MarginPace: jp(res.marginPace), Cond: res.cond,
	}
}

// noteTrace keeps the tightest member and the binding one. firstFail says
// that rec is the first member to fail M or N on this candidate.
func (v *trajVerdict) noteTrace(rec *trajTraceMember, firstFail bool) {
	if firstFail {
		v.traceBind = rec
	}
	if rec.Excluded {
		if v.traceExcluded == nil || rec.Margin < v.traceExcluded.Margin {
			v.traceExcluded = rec
		}
		return
	}
	if v.traceMin == nil || rec.Margin < v.traceMin.Margin {
		v.traceMin = rec
	}
}

// trajTraceLine is one line of the trace.
type trajTraceLine struct {
	TMs          int64            `json:"t_ms"`
	Q            string           `json:"q"`
	QTier        int              `json:"q_tier"`
	QTbtMs       jnum             `json:"q_tbt_ms"`
	QPrefill     jnum             `json:"q_prefill"`
	Instance     string           `json:"instance"`
	Mode         string           `json:"mode"`
	Slack        string           `json:"slack"`
	Pace         string           `json:"pace"`
	Feasible     bool             `json:"feasible"`
	Failed       []string         `json:"failed"`
	FNowMs       *jnum            `json:"f_now_ms,omitempty"`
	FFirstMs     *jnum            `json:"f_first_ms,omitempty"`
	FirstTokenMs jnum             `json:"first_token_ms"`
	NJudged      int              `json:"n_judged"`
	NExcluded    int              `json:"n_excluded"`
	QExcluded    bool             `json:"q_excluded"`
	Tightest     *trajTraceMember `json:"tightest"`
	Binding      *trajTraceMember `json:"binding,omitempty"`
}

// trajTraceWriter appends lines to one file. Writers are shared per path, so
// that two policies in one process (tests, or a restart of the policy) do not
// interleave partial lines through two buffers.
type trajTraceWriter struct {
	path   string
	mu     sync.Mutex
	f      *os.File
	w      *bufio.Writer
	failed bool
}

var (
	trajTraceMu      sync.Mutex
	trajTraceWriters = map[string]*trajTraceWriter{}
)

// openTrajTrace returns the writer for path, opening the file for appending
// on first use. An open error is logged and yields a writer that writes
// nothing.
func openTrajTrace(path string) *trajTraceWriter {
	trajTraceMu.Lock()
	defer trajTraceMu.Unlock()
	if w := trajTraceWriters[path]; w != nil {
		return w
	}
	tw := &trajTraceWriter{path: path}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		klog.Errorf("FluidServe traj trace: cannot open %s, tracing off: %v", path, err)
		tw.failed = true
	} else {
		tw.f = f
		tw.w = bufio.NewWriterSize(f, 1<<20)
	}
	trajTraceWriters[path] = tw
	if !tw.failed && !backgroundLoopsDisabled.Load() {
		// The deployed scheduler is not stopped through a path that would
		// flush, so flush on a timer; the simulator host flushes at exit
		// (FlushTrajTraces) and needs no timer.
		go func() {
			for range time.Tick(2 * time.Second) {
				tw.flush()
			}
		}()
	}
	return tw
}

// write appends one line. Never blocks a decision on an error: the first
// error is logged and the trace stops.
func (tw *trajTraceWriter) write(line *trajTraceLine) {
	if tw == nil {
		return
	}
	b, err := json.Marshal(line)
	tw.mu.Lock()
	defer tw.mu.Unlock()
	if tw.failed {
		return
	}
	if err == nil {
		b = append(b, '\n')
		_, err = tw.w.Write(b)
	}
	if err != nil {
		klog.Errorf("FluidServe traj trace: write to %s failed, tracing off: %v", tw.path, err)
		tw.failed = true
	}
}

func (tw *trajTraceWriter) flush() {
	tw.mu.Lock()
	defer tw.mu.Unlock()
	if tw.failed || tw.w == nil {
		return
	}
	if err := tw.w.Flush(); err != nil {
		klog.Errorf("FluidServe traj trace: flush to %s failed, tracing off: %v", tw.path, err)
		tw.failed = true
	}
}

// FlushTrajTraces flushes every open decision trace. The simulator host
// calls it before it exits.
func FlushTrajTraces() {
	trajTraceMu.Lock()
	ws := make([]*trajTraceWriter, 0, len(trajTraceWriters))
	for _, w := range trajTraceWriters {
		ws = append(ws, w)
	}
	trajTraceMu.Unlock()
	for _, w := range ws {
		w.flush()
	}
}

// trajTraceNote writes the line of one judged candidate.
func (p *fluidserveDispatchPolicy) trajTraceNote(req *fluidserveRequest, instance string, q *trajMember,
	tq *trajectory, prm trajParams, v *trajVerdict) {
	mode := "decide"
	if p.cfg.trajShadow {
		mode = "shadow"
	}
	pace := prm.pace
	if prm.slack == trajSlackNow {
		pace = trajPaceNow
	}
	line := &trajTraceLine{
		TMs: req.nowMs, Q: req.id, QTier: req.tier, QTbtMs: jnum(req.nominalMs), QPrefill: jnum(q.tokens),
		Instance: instance, Mode: mode, Slack: prm.slack, Pace: pace,
		Feasible: v.feasible, Failed: v.failed(), FirstTokenMs: jnum(v.firstTokenMs),
		NJudged: v.judgedResidents, NExcluded: v.unachievableResidents, QExcluded: v.qUnachievable,
		Tightest: v.traceMin,
	}
	if line.Failed == nil {
		line.Failed = []string{}
	}
	if pace == trajPaceNow {
		line.FNowMs = jp(v.stepNowMs)
	} else if len(tq.cells) > 0 {
		line.FFirstMs = jp(tq.fdec(&tq.cells[0]))
	}
	if v.traceBind != nil && v.traceBind != v.traceMin {
		line.Binding = v.traceBind
	}
	p.trajTrace.write(line)
}
