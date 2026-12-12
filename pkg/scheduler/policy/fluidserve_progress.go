package policy

import (
	"math"
	"sync/atomic"

	"k8s.io/klog/v2"

	"llumnix/pkg/metrics"
)

// FluidServe v0.7-alpha with gateway progress reports (research ticket C4,
// 2026-12-08; reports recorded by progress.go).
//
// The trajectory (fluidserve_trajectory.go trajInputFor) needs three facts
// about each resident request:
//
//	j          output tokens produced so far: the KV it holds (prompt + j), and
//	           the point its class survival is conditioned on, S(j + t) / S(j);
//	decoding   whether it has produced its first token, which puts it in the
//	           decode batch rather than in the prefill queue;
//	slack      how far ahead of its deadline ladder it is, s_x = first-token
//	           time + j x TBT - now (rule 2b) or arrival + TTFT + j x TBT - now
//	           (rule 2a).
//
// With --fluidserve-progress-source=estimate all three come from the
// registry's step-counter inference (liveRequest.j, .decoding, .slackDecodeMs,
// .slackLadderMs). With report they come from the last /progress report of the
// request: decoding = a first-token time has been reported; j = the last
// reported token count, NOT extrapolated to the decision instant (the tokens
// produced since that report make j and the slack smaller than the truth, the
// conservative direction); the slacks are the same formulas with the reported
// first-token time and j, evaluated at the instant the trajectory is built.
// The trajectory is rebuilt whenever a report changes the tracker
// (trajBaseOf), and between two rebuilds a decision reuses slacks that are
// larger than the truth by the time since the build (the permissive
// direction). So the error is NOT only the report interval and NOT only
// conservative: it is the report lag (conservative) plus the reuse age
// (permissive), recorded as scheduler_fluidserve_traj_base_age_ms_total.
// Where the report is newer than the engine status the member's place is
// decided by trajReportedPlacement (fluidserve_trajectory.go).
//
// While reports are flowing, a request with no first-token report is read as
// not started (no decode, j = 0, slack = what is left of its first-token
// budget), since the first report is sent the moment the first token passes
// (user decision 2026-12-08); scheduler_fluidserve_traj_progress_unstarted_total
// counts these, labelled by what the estimate said. Only when no report has
// ever arrived does report mode fall back to the estimate, counted in
// scheduler_fluidserve_traj_progress_fallback_total, with a one-time warning.
//
// The liveRequest values are not modified: the v0.62 path reads them, and it
// must decide exactly as before whatever this flag says.

// trajProgress is the per-member progress the trajectory uses.
type trajProgress struct {
	decoding                  bool
	j                         int
	slackFirst, slackArrival  float64
	fromReport, fallbackEstim bool
	// firstTokenMs is the reported first-token time (scheduler clock) when
	// fromReport.
	firstTokenMs int64
}

// trajProgressOf returns r's progress for the trajectory and publishes the
// estimate-versus-report comparison when a report exists (in either mode, so a
// run deciding on the estimate measures the estimate's error).
func (p *fluidserveDispatchPolicy) trajProgressOf(instance string, r *liveRequest,
	nowMs int64, haveReports bool) trajProgress {
	return p.trajProgressTally(instance, r, nowMs, haveReports, nil)
}

// trajProgressTally is trajProgressOf with its counters added to tally (one
// trajectory build's local counts, published once by trajInputFor) instead of
// to the metrics registry one member at a time; nil publishes directly.
func (p *fluidserveDispatchPolicy) trajProgressTally(instance string, r *liveRequest,
	nowMs int64, haveReports bool, tally *trajTally) trajProgress {
	if !haveReports && p.cfg.progressSource != progressSourceReport {
		return p.trajProgressWith(instance, r, nowMs, false, progressRecord{}, false, tally)
	}
	var rec progressRecord
	ok := false
	if haveReports {
		rec, ok = Progress().get(r.id)
	}
	return p.trajProgressWith(instance, r, nowMs, haveReports, rec, ok, tally)
}

// trajProgressWith is trajProgressTally with r's progress record already read
// (rec, ok: what Progress().get(r.id) returned; trajInputFor reads every
// member's record under one lock acquisition, research ticket C13).
func (p *fluidserveDispatchPolicy) trajProgressWith(instance string, r *liveRequest,
	nowMs int64, haveReports bool, rec progressRecord, ok bool, tally *trajTally) trajProgress {
	out := trajProgress{decoding: r.decoding, j: r.j,
		slackFirst: r.slackDecodeMs, slackArrival: r.slackLadderMs}
	reportMode := p.cfg.progressSource == progressSourceReport
	if !haveReports && !reportMode {
		return out
	}
	if !haveReports {
		rec, ok = progressRecord{}, false
	}
	hasFirst := ok && rec.firstTokenMs > 0
	trajCompareProgress(instance, r, rec, hasFirst, nowMs, tally)
	if !reportMode {
		return out
	}
	if !hasFirst {
		est := "queued"
		if r.decoding {
			est = "decoding"
		}
		if !haveReports {
			// No report has ever reached this scheduler (gateway without
			// --notify-progress, or BLIS without BLIS_POLICY_PROGRESS=1): absence
			// means nothing here, so keep the estimate and say so.
			if r.decoding {
				warnReportModeWithoutReports()
			}
			tally.add2("scheduler_fluidserve_traj_progress_fallback_total", instance, "estimate", est, 1)
			out.fallbackEstim = true
			return out
		}
		// Reports are flowing and this request has none: its first token has not
		// passed, because the first report is sent the moment it does. So it is
		// read as not started -- no decode, j = 0, and under rule 2a the slack is
		// what is left of its first-token budget -- whatever the step-counter
		// estimate says (user decision 2026-12-08: report mode must not lean on
		// the estimate). How often the estimate disagreed is counted.
		if ProgressDebug != nil {
			had := int64(0)
			if ok {
				had = 1
			}
			ProgressDebug("unstarted_est_"+est, r.id, nowMs, had, rec.firstTokenMs)
		}
		tally.add2("scheduler_fluidserve_traj_progress_unstarted_total", instance, "estimate", est, 1)
		out.decoding, out.j = false, 0
		out.slackFirst, out.slackArrival = unstartedSlacks(r.budgetE2E, r.arrivalMs, r.ttftMs, nowMs)
		return out
	}
	j := int(rec.tokens)
	if j < 1 {
		// A reported first token is at least one token. Not an extrapolation:
		// the gateway sends the first report when that token passes.
		j = 1
	}
	out.decoding, out.j, out.fromReport, out.firstTokenMs = true, j, true, rec.firstTokenMs
	out.slackFirst, out.slackArrival = reportedSlacks(r, rec.firstTokenMs, j, nowMs)
	return out
}

// warnedNoReports makes warnReportModeWithoutReports log once per process.
var warnedNoReports atomic.Bool

// warnReportModeWithoutReports is called when report mode builds a trajectory
// with a member the estimate already sees decoding (so a first token passed at
// least one status ago) while the tracker holds no report at all: the gateway
// runs without --notify-progress, or the simulator without
// BLIS_POLICY_PROGRESS=1. Such a run decides on the estimate throughout and is
// neither the estimate arm nor the report arm; the fallback counter shows it
// too, but only to someone who looks.
func warnReportModeWithoutReports() {
	if warnedNoReports.CompareAndSwap(false, true) {
		klog.Warning("FluidServe: --fluidserve-progress-source=report but no progress report has been " +
			"received while a resident request is already decoding; is the gateway running with " +
			"--notify-progress (simulator: BLIS_POLICY_PROGRESS=1)? Deciding on the estimate.")
	}
}

// reportedSlacks is liveViewLocked's decoding branch with the reported
// first-token time in place of decodeStartMs and the reported j.
func reportedSlacks(r *liveRequest, firstTokenMs int64, j int, nowMs int64) (first, arrival float64) {
	return reportedSlacksOf(r.budgetE2E, r.arrivalMs, r.ttftMs, r.perTokMs, firstTokenMs, j, nowMs)
}

// reportedSlacksOf is reportedSlacks from the request's absolute quantities
// (the status-refresh mode keeps them on the trajectory member).
func reportedSlacksOf(e2e bool, arrivalMs int64, ttftMs, perTokMs float64, firstTokenMs int64, j int,
	nowMs int64) (first, arrival float64) {
	if e2e {
		return math.Inf(1), math.Inf(1)
	}
	first = float64(firstTokenMs) + perTokMs*float64(j) - float64(nowMs)
	arrival = first
	if ttftMs > 0 {
		arrival = float64(arrivalMs) + ttftMs + perTokMs*float64(j) - float64(nowMs)
	}
	return first, arrival
}

// unstartedSlacks are the slacks of a request with no first-token report
// while reports are flowing (trajProgressWith): rule 2b 0, rule 2a what is
// left of arrival + TTFT (+Inf when not measurable).
func unstartedSlacks(e2e bool, arrivalMs int64, ttftMs float64, nowMs int64) (first, arrival float64) {
	first, arrival = 0, math.Inf(1)
	if !e2e && ttftMs > 0 {
		arrival = float64(arrivalMs) + ttftMs - float64(nowMs)
	}
	return first, arrival
}

// trajCompareProgress publishes, per trajectory build and member, how the
// step-counter estimate compares with the report:
//
//	scheduler_fluidserve_traj_progress_class_total{instance, estimate, report}
//	    estimate decoding|queued against report decoding|none (state mismatch
//	    S5 of the 2026-12-07 review: the estimate keeps a request queued until
//	    a status shows progress);
//	scheduler_fluidserve_traj_progress_j_{samples,over,under}_total{instance}
//	    for members both call decoding: count, sum of (estimated j + 1 -
//	    reported j) where positive, and sum of (reported j - estimated j - 1)
//	    where positive (S3). The + 1 is a difference of definitions, not an
//	    error: the estimate j = steps since dispatch - prefill steps - stalled
//	    steps counts decode steps AFTER the first token, because the last
//	    prefill step samples the first token (fluidserve_registry.go
//	    reconcile), while the reported count includes the first token. Without
//	    it every member would show one token "under";
//	scheduler_fluidserve_traj_progress_report_age_ms_total{instance}
//	    sum over the same members of the age of the report at the decision.
//
// Counters are per member and per trajectory build (one build per engine
// status and dispatch version), not per request.
func trajCompareProgress(instance string, r *liveRequest, rec progressRecord, hasFirst bool, nowMs int64,
	tally *trajTally) {
	est, rep := "queued", "none"
	if r.decoding {
		est = "decoding"
	}
	if hasFirst {
		rep = "decoding"
	}
	tally.add3("scheduler_fluidserve_traj_progress_class_total", instance, "estimate", est, "report", rep, 1)
	if !r.decoding || !hasFirst {
		return
	}
	d := trajEstimateJDiff(r.j, rec.tokens)
	tally.add("scheduler_fluidserve_traj_progress_j_samples_total", instance, 1)
	if d > 0 {
		tally.add("scheduler_fluidserve_traj_progress_j_over_total", instance, int(d))
	} else if d < 0 {
		tally.add("scheduler_fluidserve_traj_progress_j_under_total", instance, int(-d))
	}
	if age := nowMs - rec.reportedAtMs; age > 0 {
		tally.add("scheduler_fluidserve_traj_progress_report_age_ms_total", instance, int(age))
	}
}

// trajTally accumulates one trajectory build's per-member counters locally
// and publishes each total once (flush), instead of one metrics-registry
// lookup (a read lock and a label flatten) per member and counter. The totals
// published are the same. A nil tally publishes each addition directly.
type trajTally struct {
	order []trajTallyKey
	n     map[trajTallyKey]int
}

// trajTallyKey is a counter name with up to three labels; the first label is
// always the instance.
type trajTallyKey struct {
	name, instance, l2n, l2v, l3n, l3v string
}

func (k trajTallyKey) labels() metrics.Labels {
	lbl := metrics.Labels{{Name: "instance", Value: k.instance}}
	if k.l2n != "" {
		lbl = append(lbl, metrics.Label{Name: k.l2n, Value: k.l2v})
	}
	if k.l3n != "" {
		lbl = append(lbl, metrics.Label{Name: k.l3n, Value: k.l3v})
	}
	return lbl
}

func (t *trajTally) addKey(k trajTallyKey, n int) {
	if t == nil {
		metrics.Counter(k.name, k.labels()).Add(n)
		return
	}
	if t.n == nil {
		t.n = map[trajTallyKey]int{}
	}
	if _, ok := t.n[k]; !ok {
		t.order = append(t.order, k)
	}
	t.n[k] += n
}

func (t *trajTally) add(name, instance string, n int) {
	t.addKey(trajTallyKey{name: name, instance: instance}, n)
}

func (t *trajTally) add2(name, instance, l2n, l2v string, n int) {
	t.addKey(trajTallyKey{name: name, instance: instance, l2n: l2n, l2v: l2v}, n)
}

func (t *trajTally) add3(name, instance, l2n, l2v, l3n, l3v string, n int) {
	t.addKey(trajTallyKey{name: name, instance: instance, l2n: l2n, l2v: l2v, l3n: l3n, l3v: l3v}, n)
}

// flush publishes the accumulated totals, in first-seen order.
func (t *trajTally) flush() {
	if t == nil {
		return
	}
	for _, k := range t.order {
		metrics.Counter(k.name, k.labels()).Add(t.n[k])
	}
	t.order, t.n = nil, nil
}

// trajEstimateJDiff is estimated count - reported count for a member both call
// decoding, with the estimate's j (decode steps after the first token) turned
// into a count by adding the first token.
func trajEstimateJDiff(estimateJ int, reportedTokens int64) int64 {
	return int64(estimateJ) + 1 - reportedTokens
}

// noteReportedFirstTokenLocked runs in reconcile for every record (r.mu
// held). Two things, each once per record, and only when a first-token report
// exists:
//
//  1. Under --fluidserve-progress-source=report, the trajectory's first-token
//     residual (the batch-delay correction of judgment C, noteTrajDelayLocked)
//     is sampled as reported first token - dispatch - the trajectory's own
//     estimate, instead of at the instant the step counter first showed
//     progress, which adds one status write and one CMS pull to every sample
//     (review state mismatch S16). Only for placements the trajectory
//     estimated (trajFirstEstMs > 0). When this scheduler has never received
//     any report, reconcile samples the step-counter residual instead (as in
//     estimate mode) and marks the record done, so a later report does not
//     add a second sample.
//  2. In either mode, once the registry has its own first-token estimate
//     (decodeStartMs), the difference estimate - report is published:
//     scheduler_fluidserve_progress_first_token_{samples,late_ms,early_ms}_total
//     {instance} (late = the estimate is after the report; S4).
//
// Neither changes a v0.62 statistic or decision.
func (r *requestRegistry) noteReportedFirstTokenLocked(instance string, rec *dispatchRecord) {
	needResidual := r.progressReport && rec.trajFirstEstMs > 0 && !rec.trajResidualDone
	needErr := rec.decodeStartMs != 0 && !rec.firstTokenErrDone
	if !needResidual && !needErr {
		return
	}
	pr, ok := Progress().get(rec.id)
	if !ok || pr.firstTokenMs == 0 {
		return
	}
	lbl := metrics.Labels{{Name: "instance", Value: instance}}
	if needResidual {
		rec.trajResidualDone = true
		r.noteTrajDelayLocked(instance, float64(pr.firstTokenMs-rec.dispatchedMs)-rec.trajFirstEstMs)
		metrics.Counter("scheduler_fluidserve_traj_residual_from_report_total", lbl).Inc()
	}
	if needErr {
		rec.firstTokenErrDone = true
		d := rec.decodeStartMs - pr.firstTokenMs
		metrics.Counter("scheduler_fluidserve_progress_first_token_samples_total", lbl).Inc()
		if d > 0 {
			metrics.Counter("scheduler_fluidserve_progress_first_token_late_ms_total", lbl).Add(int(d))
		} else if d < 0 {
			metrics.Counter("scheduler_fluidserve_progress_first_token_early_ms_total", lbl).Add(int(-d))
		}
	}
}
