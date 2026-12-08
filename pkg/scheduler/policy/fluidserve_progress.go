package policy

import (
	"math"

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
// reported token count, NOT extrapolated to the decision instant (the
// remaining error is the tokens produced since that report, which makes j and
// the slack smaller than the truth, the conservative direction); the slacks
// are the same formulas with the reported first-token time and j. A request
// with no first-token report keeps the estimate's three values, and that
// fallback is counted (scheduler_fluidserve_traj_progress_fallback_total,
// labelled by what the estimate said).
//
// The liveRequest values are not modified: the v0.62 path reads them, and it
// must decide exactly as before whatever this flag says.

// trajProgress is the per-member progress the trajectory uses.
type trajProgress struct {
	decoding                  bool
	j                         int
	slackFirst, slackArrival  float64
	fromReport, fallbackEstim bool
}

// trajProgressOf returns r's progress for the trajectory and publishes the
// estimate-versus-report comparison when a report exists (in either mode, so a
// run deciding on the estimate measures the estimate's error).
func (p *fluidserveDispatchPolicy) trajProgressOf(instance string, r *liveRequest,
	nowMs int64, haveReports bool) trajProgress {
	out := trajProgress{decoding: r.decoding, j: r.j,
		slackFirst: r.slackDecodeMs, slackArrival: r.slackLadderMs}
	reportMode := p.cfg.progressSource == progressSourceReport
	if !haveReports && !reportMode {
		return out
	}
	var rec progressRecord
	ok := false
	if haveReports {
		rec, ok = Progress().get(r.id)
	}
	hasFirst := ok && rec.firstTokenMs > 0
	trajCompareProgress(instance, r, rec, hasFirst, nowMs)
	if !reportMode {
		return out
	}
	if !hasFirst {
		est := "queued"
		if r.decoding {
			est = "decoding"
		}
		metrics.Counter("scheduler_fluidserve_traj_progress_fallback_total",
			metrics.Labels{{Name: "instance", Value: instance}, {Name: "estimate", Value: est}}).Inc()
		out.fallbackEstim = true
		return out
	}
	j := int(rec.tokens)
	if j < 1 {
		// A reported first token is at least one token. Not an extrapolation:
		// the gateway sends the first report when that token passes.
		j = 1
	}
	out.decoding, out.j, out.fromReport = true, j, true
	out.slackFirst, out.slackArrival = reportedSlacks(r, rec.firstTokenMs, j, nowMs)
	return out
}

// reportedSlacks is liveViewLocked's decoding branch with the reported
// first-token time in place of decodeStartMs and the reported j.
func reportedSlacks(r *liveRequest, firstTokenMs int64, j int, nowMs int64) (first, arrival float64) {
	if r.budgetE2E {
		return math.Inf(1), math.Inf(1)
	}
	first = float64(firstTokenMs) + r.perTokMs*float64(j) - float64(nowMs)
	arrival = first
	if r.ttftMs > 0 {
		arrival = float64(r.arrivalMs) + r.ttftMs + r.perTokMs*float64(j) - float64(nowMs)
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
//	    for members both call decoding: count, sum of (estimated j - reported
//	    j) where positive, and sum of (reported j - estimated j) where positive
//	    (S3);
//	scheduler_fluidserve_traj_progress_report_age_ms_total{instance}
//	    sum over the same members of the age of the report at the decision.
//
// Counters are per member and per trajectory build (one build per engine
// status and dispatch version), not per request.
func trajCompareProgress(instance string, r *liveRequest, rec progressRecord, hasFirst bool, nowMs int64) {
	est, rep := "queued", "none"
	if r.decoding {
		est = "decoding"
	}
	if hasFirst {
		rep = "decoding"
	}
	lbl := metrics.Labels{{Name: "instance", Value: instance}}
	metrics.Counter("scheduler_fluidserve_traj_progress_class_total",
		metrics.Labels{{Name: "instance", Value: instance}, {Name: "estimate", Value: est},
			{Name: "report", Value: rep}}).Inc()
	if !r.decoding || !hasFirst {
		return
	}
	d := int64(r.j) - rec.tokens
	metrics.Counter("scheduler_fluidserve_traj_progress_j_samples_total", lbl).Inc()
	if d > 0 {
		metrics.Counter("scheduler_fluidserve_traj_progress_j_over_total", lbl).Add(int(d))
	} else if d < 0 {
		metrics.Counter("scheduler_fluidserve_traj_progress_j_under_total", lbl).Add(int(-d))
	}
	if age := nowMs - rec.reportedAtMs; age > 0 {
		metrics.Counter("scheduler_fluidserve_traj_progress_report_age_ms_total", lbl).Add(int(age))
	}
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
//     estimated (trajFirstEstMs > 0).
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
