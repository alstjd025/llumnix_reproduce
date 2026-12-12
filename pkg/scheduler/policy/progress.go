package policy

import (
	"sync"

	"llumnix/pkg/clock"
	"llumnix/pkg/metrics"
	"llumnix/pkg/types"
)

// progressTracker is the record of each request's streaming progress as the
// gateway reports it on /progress (gateway --notify-progress; research ticket
// C4, 2026-12-08): when the first output token passed through the gateway and
// how many output tokens it has relayed, with the scheduler-clock time at which
// the report arrived.
//
// Why it exists. FluidServe's registry infers a resident request's progress
// from the engine's step counter: tokens produced j = steps since dispatch -
// expected prefill steps - steps seen waiting, and the first-token time is the
// decision instant at which j > 0 was first seen (fluidserve_registry.go
// reconcile). The dispatch step can be ~0.5 s stale, a prefix hit shortens the
// real prefill, and the first-token instant is detected one status write plus
// one CMS pull late, so the accumulated slack the v0.7-alpha trajectory spends
// is overstated (review 2026-12-07, state mismatches S3 and S4). The gateway
// relays every response, so it knows both exactly. What remains: the count
// lags by the report interval (fewer tokens than produced: a smaller j and a
// smaller slack, the conservative direction); the trajectory built from a
// report is reused until the next report changes the tracker, and its slacks
// are as of the build, so between reports they are larger than the truth by
// the time since the build (the permissive direction; trajBaseOf); and in
// deployment the first-token time is the gateway pod's clock while the slack
// subtracts the scheduler pod's, so their skew shifts every reported slack.
//
// The record is kept SEPARATE from the registry's dispatch records on purpose:
// the v0.62 path reads only the registry's own fields, so a scheduler that
// receives reports but runs with --fluidserve-progress-source=estimate makes
// exactly the decisions it made before. Only the trajectory path with
// --fluidserve-progress-source=report reads these values for decisions; the
// estimate-versus-report error metrics read them in either mode.
//
// Semantics:
//   - tokens only grow: a report with a smaller count than the stored one (two
//     reports delivered out of order, each sent from its own goroutine) leaves
//     the count, and the time it was reported, as they were;
//   - the first-token time is the first non-zero one received and is not
//     changed afterwards (the gateway's value for a request is fixed);
//   - a report for a request whose completion notice has already arrived is
//     dropped, so a report that overtakes /complete cannot resurrect a record;
//   - CompleteRequest drops the record; records older than
//     progressMaxAgeMs are swept as a backstop for a lost completion notice.
type progressTracker struct {
	mu          sync.Mutex
	byID        map[string]progressRecord
	lastSweepMs int64
	// ver counts the reports that changed a record (a new first-token time or
	// a larger count). The trajectory rebuilds on a change under
	// --fluidserve-progress-source=report (trajBaseOf). Never reset, so a
	// trajectory cached before a reset cannot match a later version by chance.
	ver uint64
	// received is true once any report with an id has been applied since the
	// last reset (report mode's residual fallback, fluidserve_registry.go).
	received bool
}

// progressRecord is one request's latest reported progress.
type progressRecord struct {
	// firstTokenMs is the reported first-token time on the scheduler's clock
	// (the gateway reports Unix ms; the simulator host adds its epoch), 0 when
	// no first token has been reported.
	firstTokenMs int64
	// tokens is the largest cumulative output-token count reported.
	tokens int64
	// reportedAtMs is when the report that set tokens arrived (scheduler clock).
	reportedAtMs int64
}

const (
	// Same backstop as the residency tracker's: no request in these workloads
	// outlives it.
	progressMaxAgeMs     = residencyMaxAgeMs
	progressSweepEveryMs = residencySweepEveryMs
)

var globalProgress = &progressTracker{byID: map[string]progressRecord{}}

// Progress is the process-wide tracker, written by the scheduler service's
// /progress handler (and by the simulator host's "progress" op, which calls the
// same ApplyProgress) and read by the FluidServe policy.
func Progress() *progressTracker { return globalProgress }

// ApplyProgress is what the scheduler's /progress handler does with one
// notice. cmd/simhost calls it for its "progress" op so that the simulated
// path and the deployed one are the same code.
func ApplyProgress(n *types.ProgressNotice) {
	if n == nil {
		return
	}
	globalProgress.report(n.Reports)
}

// CompleteRequest is what the scheduler's /complete handler does: the
// residency record leaves (residency.go) and the progress record is dropped.
// The progress part changes no decision of any policy that does not read
// progress reports.
func CompleteRequest(id string) {
	Residency().Complete(id)
	globalProgress.forget(id)
}

// ProgressDebug, when not nil, is called on every change of a progress record
// and on every read of a missing one by the trajectory (research ticket B8,
// 2026-12-11: decoding requests read as not started). The simulator host sets
// it from SIMHOST_PROGRESS_DEBUG; nothing else does, and it changes no
// decision. event is "create", "first_set", "after_completion", "forget",
// "sweep" or "unstarted"; a and b are event-specific.
var ProgressDebug func(event, id string, nowMs, a, b int64)

func (t *progressTracker) report(reports []types.ProgressReport) {
	if len(reports) == 0 {
		return
	}
	now := clock.NowMillis()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sweepLocked(now)
	accepted, stale, late := 0, 0, 0
	for _, r := range reports {
		if r.Id == "" {
			continue
		}
		if Residency().Completed(r.Id) {
			late++
			if ProgressDebug != nil {
				ProgressDebug("after_completion", r.Id, now, r.FirstTokenMs, r.Tokens)
			}
			continue
		}
		t.received = true
		rec, ok := t.byID[r.Id]
		if !ok {
			rec = progressRecord{}
			if ProgressDebug != nil {
				ProgressDebug("create", r.Id, now, r.FirstTokenMs, r.Tokens)
			}
		}
		changed := false
		if rec.firstTokenMs == 0 && r.FirstTokenMs > 0 {
			rec.firstTokenMs = r.FirstTokenMs
			changed = true
			if ok && ProgressDebug != nil {
				ProgressDebug("first_set", r.Id, now, r.FirstTokenMs, r.Tokens)
			}
		}
		if !ok || r.Tokens > rec.tokens {
			rec.tokens = r.Tokens
			rec.reportedAtMs = now
			accepted++
			changed = true
		} else {
			stale++
		}
		if changed {
			t.ver++
		}
		t.byID[r.Id] = rec
	}
	for _, c := range []struct {
		outcome string
		n       int
	}{{"accepted", accepted}, {"not_newer", stale}, {"after_completion", late}} {
		if c.n > 0 {
			metrics.Counter("scheduler_progress_reports_total",
				metrics.Labels{{Name: "outcome", Value: c.outcome}}).Add(c.n)
		}
	}
}

// get returns the latest report for id; ok is false when none has arrived.
func (t *progressTracker) get(id string) (progressRecord, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	rec, ok := t.byID[id]
	return rec, ok
}

// getMany reads the records of ids under one lock acquisition: recs[i] and
// oks[i] are what get(ids[i]) would return (both slices must have len(ids)).
// n is the number of records held, size()'s value at the same instant.
func (t *progressTracker) getMany(ids []string, recs []progressRecord, oks []bool) (n int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, id := range ids {
		recs[i], oks[i] = t.byID[id]
	}
	return len(t.byID)
}

// size is the number of requests with a record. The decision path uses it to
// skip all report lookups on a scheduler that receives no reports.
func (t *progressTracker) size() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.byID)
}

// version is the number of reports so far that changed a record.
func (t *progressTracker) version() uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ver
}

// receivedAny reports whether any report has been applied since the last
// reset.
func (t *progressTracker) receivedAny() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.received
}

func (t *progressTracker) forget(id string) {
	if id == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if ProgressDebug != nil {
		_, had := t.byID[id]
		existed := int64(0)
		if had {
			existed = 1
		}
		ProgressDebug("forget", id, clock.NowMillis(), existed, 0)
	}
	if _, had := t.byID[id]; had {
		// A completion changes the trajectory (the member leaves, B8), so the
		// cached base must be rebuilt like after any other changing report.
		t.ver++
	}
	delete(t.byID, id)
}

// sweepLocked drops records not updated for progressMaxAgeMs, at most once per
// progressSweepEveryMs.
func (t *progressTracker) sweepLocked(now int64) {
	if now-t.lastSweepMs < progressSweepEveryMs {
		return
	}
	t.lastSweepMs = now
	for id, rec := range t.byID {
		if now-rec.reportedAtMs > progressMaxAgeMs {
			if ProgressDebug != nil {
				ProgressDebug("sweep", id, now, rec.reportedAtMs, rec.tokens)
			}
			delete(t.byID, id)
		}
	}
	metrics.Gauge("scheduler_progress_records", metrics.Labels{}).Set(float64(len(t.byID)))
}

// reset empties the tracker (tests and ResetForSimulation).
func (t *progressTracker) reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.byID = map[string]progressRecord{}
	t.lastSweepMs = 0
	t.received = false
}

// ProgressOf returns the latest reported progress of a request: first-token
// time (scheduler clock, 0 when none) and token count; ok is false when no
// report is held. Read-only; for tests and diagnostics.
func ProgressOf(id string) (firstTokenMs, tokens int64, ok bool) {
	rec, ok := globalProgress.get(id)
	return rec.firstTokenMs, rec.tokens, ok
}
