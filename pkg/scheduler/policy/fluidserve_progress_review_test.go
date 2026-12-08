package policy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"llumnix/pkg/types"
)

// Tests for the fixes from the 2026-12-08 review of the progress-report path
// (fluidserve-v0.7-alpha-review-20261207.md section 9).

// A first-token report newer than the engine status overrides the status's
// view of the request, and the stale copy of its prompt leaves the status's
// queued-prefill figures (trajReportedPlacement, trajRemoveMovedPending):
//   - pre: decoding before the status, waiting at it: preempted (queued,
//     started), as before.
//   - w:   waiting at the status, first token after it: decode batch; its
//     share of the engine's waiting prefills leaves in.pending; not in the
//     running-counter subtraction.
//   - pf:  in the running list without output at the status, first token
//     after it: decode batch; its share of the running prefills leaves
//     in.pending and in.pendingRunning; still subtracted from the running
//     counters, which include it.
//   - x:   in flight (not in the status), first token reported: decode batch;
//     its prompt leaves the CMS local account's pending; not subtracted from
//     the running counters.
//   - w2, pf2: no report: as the estimate places them (fallback).
//
// Numbers: engine pending 6,000 of which running 2,000; running pool pf 1,000 +
// pf2 1,000 -> pf's share 1,000; waiting pool w 1,000 + w2 1,000 + pre
// (1,500 + 500) -> w's share 4,000 x 1,000 / 4,000 = 1,000; local account
// pending 3,000 = x's prompt. So in.pending = 6,000 - 1,000 - 1,000 = 4,000 and
// in.pendingRunning = 1,000. The running counters hold pf, pf2 and one request
// this scheduler did not place (n 3, KV 2,500): the anonymous member is that
// one request, which it would not be if w or x were subtracted as well.
func TestTrajectoryReportAfterStatusOverridesTheStatus(t *testing.T) {
	resetProgressForTest(t)
	const now = int64(100_000)
	const status = now - 400
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
		c.trajectory = true
		c.progressSource = progressSourceReport
	})
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{
		report("pre", now-2000, 500), report("w", now-100, 1),
		report("pf", now-200, 1), report("x", now-50, 1)}})
	f := progressFlux(
		liveWithBudget("pre", 50, 1500, 500, true, true, 5000, 0, 0),
		liveWithBudget("w", 50, 1000, 0, false, true, 5000, 0, 0),
		liveWithBudget("w2", 50, 1000, 0, false, true, 5000, 0, 0),
		liveWithBudget("pf", 50, 1000, 0, false, false, 5000, 0, 0),
		liveWithBudget("pf2", 50, 1000, 0, false, false, 5000, 0, 0),
		liveWithBudget("x", 50, 3000, 0, false, false, 5000, 0, 0),
	)
	f.statusTsMs = status
	f.enginePending, f.engineRunningPending = 6000, 2000
	f.localPending = 3000
	f.inflight = map[string]bool{"x": true}
	f.nEngine, f.kvEngine = 3, 2500
	in := p.trajInputFor(f, now)

	pre := memberByID(in, "pre")
	require.NotNil(t, pre)
	assert.True(t, pre.queued && pre.started, "first token before the status, waiting at it: preempted")
	for _, id := range []string{"w", "pf", "x"} {
		m := memberByID(in, id)
		require.NotNil(t, m, id)
		assert.False(t, m.queued, "%s: reported after the status: decode batch", id)
	}
	w2 := memberByID(in, "w2")
	require.NotNil(t, w2)
	assert.True(t, w2.queued && !w2.atEngine)
	pf2 := memberByID(in, "pf2")
	require.NotNil(t, pf2)
	assert.True(t, pf2.queued && pf2.atEngine)

	assert.InDelta(t, 4000, in.pending, 1e-9, "stale prompts of w, pf and x removed")
	assert.InDelta(t, 1000, in.pendingRunning, 1e-9)

	var anon *trajMember
	for _, m := range in.members {
		if m.anon {
			anon = m
		}
	}
	require.NotNil(t, anon, "the request this scheduler did not place is still anonymous")
	assert.InDelta(t, 1, anon.count, 1e-9)
	assert.InDelta(t, 2500-1001-1000, anon.promptKv, 1e-9)
}

// The same request waiting at a status that is NEWER than its first token is
// preempted (the status saw it go back to the waiting queue after producing).
func TestTrajectoryReportBeforeStatusKeepsPreemption(t *testing.T) {
	resetProgressForTest(t)
	const now = int64(100_000)
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
		c.trajectory = true
		c.progressSource = progressSourceReport
	})
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("w", now-1000, 40)}})
	f := progressFlux(liveWithBudget("w", 50, 1000, 0, false, true, 5000, 0, 0))
	f.statusTsMs = now - 400
	f.enginePending = 1040
	in := p.trajInputFor(f, now)
	w := memberByID(in, "w")
	require.NotNil(t, w)
	assert.True(t, w.queued && w.started)
	assert.InDelta(t, 1040, in.pending, 1e-9, "nothing removed from the pending figure")
}

// Under report mode the trajectory is rebuilt when a report changes the
// tracker; under estimate mode it is built once per flux whatever arrives.
func TestTrajectoryRebuildsOnReportsInReportModeOnly(t *testing.T) {
	for _, reportMode := range []bool{false, true} {
		resetProgressForTest(t)
		const now = int64(100_000)
		p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
			c.trajectory = true
			if reportMode {
				c.progressSource = progressSourceReport
			}
		})
		ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("d", now-2000, 30)}})
		f := progressFlux(liveWithBudget("d", 50, 1000, 30, true, false, 5000, 0, 0))
		f.statusTsMs = now - 3000
		b1 := p.trajBaseOf(f, now)
		assert.Same(t, b1, p.trajBaseOf(f, now+10), "no report in between: cached")
		ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("d", now-2000, 31)}})
		b2 := p.trajBaseOf(f, now+100)
		if reportMode {
			assert.NotSame(t, b1, b2, "report mode: a changed report rebuilds the trajectory")
		} else {
			assert.Same(t, b1, b2, "estimate mode: built once per flux")
		}
		// A report that changes nothing (not newer) does not rebuild.
		ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("d", now-2000, 31)}})
		assert.Same(t, b2, p.trajBaseOf(f, now+150))
	}
}

// Report mode on a scheduler that has never received a progress report
// samples the step-counter residual (once), so judgment C's correction keeps
// learning when the reports are missing altogether; a report arriving later
// does not add a second sample. With reports flowing, a request whose own
// report is not in yet when the step counter shows progress waits for its
// report (the step counter can be early, review state mismatch S3).
func TestTrajectoryResidualWithoutReportFallsBack(t *testing.T) {
	for _, anyReport := range []bool{false, true} {
		resetProgressForTest(t)
		p := fsPolicy(t, "25:decode:75,50:decode,100:decode", nil)
		r := p.registry
		r.progressReport = true
		const t0 = int64(1_000_000)
		if anyReport {
			ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("other", t0, 1)}})
		}
		r.noteArrival("x", 0, t0)
		r.onDispatch("i", "x", 50, 100, 8192, 100, t0, 0, 100, 0)
		r.noteTrajFirstEstimate("i", "x", 200)
		r.reconcile("i", 1, 110, t0+1500)
		ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("x", t0+700, 1)}})
		r.reconcile("i", 1, 120, t0+2000)
		mean, seen := r.TrajDelayMean()
		require.Equal(t, int64(1), seen, "one sample per record")
		if anyReport {
			assert.InDelta(t, 500, mean, 1e-9, "the report's residual")
		} else {
			assert.InDelta(t, 1300, mean, 1e-9, "no report ever: the step-counter residual")
		}
	}
}

// The estimate-versus-report j comparison adds the one token of definition
// difference: an estimate j of k decode steps after the first token is k + 1
// tokens, so an exact estimate differs by 0.
func TestTrajectoryProgressComparisonCountsTheFirstToken(t *testing.T) {
	assert.Equal(t, int64(0), trajEstimateJDiff(9, 10))
	assert.Equal(t, int64(-2), trajEstimateJDiff(9, 12))
	assert.Equal(t, int64(3), trajEstimateJDiff(12, 10))
}
