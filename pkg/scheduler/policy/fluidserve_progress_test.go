package policy

import (
	"math"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"llumnix/pkg/types"
)

// Tests for the gateway progress reports (research ticket C4, 2026-12-08):
// the tracker (progress.go) and the trajectory reading reported values under
// --fluidserve-progress-source=report (fluidserve_progress.go).

func resetProgressForTest(t *testing.T) {
	t.Helper()
	globalResidency.reset()
	globalProgress.reset()
	t.Cleanup(func() {
		globalResidency.reset()
		globalProgress.reset()
	})
}

func report(id string, firstTokenMs, tokens int64) types.ProgressReport {
	return types.ProgressReport{Id: id, FirstTokenMs: firstTokenMs, Tokens: tokens}
}

// The tracker keeps the first first-token time it receives and the largest
// token count, ignores a report that is not newer (two reports delivered out
// of order), and drops the record on completion; a report that arrives after
// the completion notice does not bring it back.
func TestProgressTrackerKeepsMonotoneReports(t *testing.T) {
	resetProgressForTest(t)
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("a", 1000, 1)}})
	rec, ok := Progress().get("a")
	require.True(t, ok)
	assert.Equal(t, int64(1000), rec.firstTokenMs)
	assert.Equal(t, int64(1), rec.tokens)
	at := rec.reportedAtMs

	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("a", 1000, 9)}})
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("a", 1234, 5)}})
	rec, _ = Progress().get("a")
	assert.Equal(t, int64(1000), rec.firstTokenMs, "the first-token time is not changed by a later report")
	assert.Equal(t, int64(9), rec.tokens, "a smaller count delivered late does not lower the count")
	assert.GreaterOrEqual(t, rec.reportedAtMs, at)

	// A report without a first token creates a record with no first token.
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("b", 0, 0)}})
	rec, ok = Progress().get("b")
	require.True(t, ok)
	assert.Equal(t, int64(0), rec.firstTokenMs)

	CompleteRequest("a")
	_, ok = Progress().get("a")
	assert.False(t, ok, "completion drops the record")
	assert.True(t, Residency().Completed("a"), "CompleteRequest is also the residency completion")
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("a", 1000, 12)}})
	_, ok = Progress().get("a")
	assert.False(t, ok, "a report after the completion notice is dropped")
	assert.Equal(t, 1, Progress().size())

	ApplyProgress(nil)
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("", 5, 5)}})
	assert.Equal(t, 1, Progress().size(), "nil notices and empty ids are ignored")
}

// liveWithBudget is liveFor with the fields the reported slacks are recomputed
// from: arrival 0 ms, first-token budget ttft, per-token budget = the tier.
func liveWithBudget(id string, tier, prompt, j int, decoding, waiting bool, ttft float64,
	slackFirst, slackArrival float64) liveRequest {
	r := liveFor(id, tier, prompt, j, decoding, waiting, 10, float64(prompt))
	r.arrivalMs, r.ttftMs, r.perTokMs = 0, ttft, float64(tier)
	r.slackDecodeMs, r.slackLadderMs = slackFirst, slackArrival
	return r
}

func progressFlux(live ...liveRequest) *instanceFlux {
	n, kv := 0.0, 0.0
	for _, r := range live {
		if r.decoding && !r.waiting {
			n++
			kv += float64(r.promptTokens + r.j)
		}
	}
	return &instanceFlux{id: "i", chunk: 8192, kvCapacity: 600_000, kvPhysical: 600_000, sharing: 1,
		nEngine: n, kvEngine: kv, live: live}
}

func memberByID(in *trajInput, id string) *trajMember {
	for _, m := range in.members {
		if m.id == id {
			return m
		}
	}
	return nil
}

// With --fluidserve-progress-source=report the trajectory takes j, the
// decoding/queued classification and both slacks from the report:
//   - d1: the estimate says decoding with j = 50; the report says 30 tokens
//     since a first token at 2,000 ms before now. j = 30 (the last reported
//     count, not extrapolated), and the slacks are recomputed from the
//     reported first token: rule 2b s = first + j x TBT - now, rule 2a s =
//     arrival + TTFT + j x TBT - now.
//   - q1: the estimate still has it queued (no status has shown progress),
//     the report has its first token: it is in the decode batch (review state
//     mismatch S5).
//   - n1: estimate decoding, no report while reports are flowing: read as not
//     started (queued, j = 0, slack = what is left of the first-token budget),
//     whatever the estimate says (user decision 2026-12-08).
//   - n2: estimate queued, no report: queued, the same reading.
func TestTrajectoryUsesReportedProgress(t *testing.T) {
	resetProgressForTest(t)
	const now = int64(100_000)
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
		c.trajectory = true
		c.progressSource = progressSourceReport
	})
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{
		report("d1", now-2000, 30), report("q1", now-300, 2)}})
	f := progressFlux(
		liveWithBudget("d1", 50, 1000, 50, true, false, 5000, 900, 2900),
		liveWithBudget("q1", 100, 4000, 0, false, false, 10_000, 9000, 9000),
		liveWithBudget("n1", 50, 2000, 40, true, false, 5000, 700, 2700),
		liveWithBudget("n2", 100, 3000, 0, false, true, 10_000, 8000, 8000),
	)
	in := p.trajInputFor(f, now)

	d1 := memberByID(in, "d1")
	require.NotNil(t, d1)
	assert.False(t, d1.queued)
	assert.Equal(t, 30, d1.j, "j is the last reported count")
	assert.InDelta(t, float64(now-2000)+50*30-float64(now), d1.slackFirstNow, 1e-9)
	assert.InDelta(t, 0+5000+50*30-float64(now), d1.slackArrivalNow, 1e-9)

	q1 := memberByID(in, "q1")
	require.NotNil(t, q1)
	assert.False(t, q1.queued, "a reported first token puts the request in the decode batch")
	assert.Equal(t, 2, q1.j)
	assert.InDelta(t, float64(now-300)+100*2-float64(now), q1.slackFirstNow, 1e-9)

	n1 := memberByID(in, "n1")
	require.NotNil(t, n1)
	assert.True(t, n1.queued, "no report while reports flow: not started, whatever the estimate says")
	assert.Equal(t, 0, n1.j)
	assert.Equal(t, 0.0, n1.slackFirstNow)
	assert.InDelta(t, 0+5000-float64(now), n1.slackArrivalNow, 1e-9, "what is left of the first-token budget")

	n2 := memberByID(in, "n2")
	require.NotNil(t, n2)
	assert.True(t, n2.queued)
	assert.Equal(t, 0, n2.j)

	// The fallback flag, per member: with reports flowing nothing falls back to
	// the estimate.
	for _, tc := range []struct {
		i                    int
		fromReport, fallback bool
	}{{0, true, false}, {1, true, false}, {2, false, false}, {3, false, false}} {
		pg := p.trajProgressOf("i", &f.live[tc.i], now, true)
		assert.Equal(t, tc.fromReport, pg.fromReport, f.live[tc.i].id)
		assert.Equal(t, tc.fallback, pg.fallbackEstim, f.live[tc.i].id)
	}

	// The survival is conditioned on the reported j: the member's S(j) is the
	// class profile at 30, not at 50.
	if d1.prof != nil && len(d1.prof.Grid) > 0 {
		d1.prepared = false
		d1.prepare()
		assert.InDelta(t, d1.prof.survivalAt(30), d1.sjC, 1e-12)
	}

	// The registry's live view is untouched (the v0.62 path reads it).
	assert.Equal(t, 50, f.live[0].j)
	assert.False(t, f.live[1].decoding)
}

// A first-token report without any count is still at least one token.
func TestTrajectoryReportedFirstTokenIsAtLeastOneToken(t *testing.T) {
	resetProgressForTest(t)
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
		c.trajectory = true
		c.progressSource = progressSourceReport
	})
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("a", 500, 0)}})
	r := liveWithBudget("a", 50, 100, 0, false, false, 5000, 1, 1)
	pg := p.trajProgressOf("i", &r, 1000, true)
	assert.True(t, pg.decoding)
	assert.Equal(t, 1, pg.j)
}

// An end-to-end budget has no measurable slack, with or without a report.
func TestTrajectoryReportedSlackOfAnEndToEndBudget(t *testing.T) {
	r := liveRequest{budgetE2E: true, perTokMs: 50, ttftMs: 5000}
	a, b := reportedSlacks(&r, 100, 10, 1000)
	assert.True(t, math.IsInf(a, 1))
	assert.True(t, math.IsInf(b, 1))
}

// With --fluidserve-progress-source=estimate the reports change nothing the
// trajectory reads: the same flux gives the same members with and without
// reports.
func TestTrajectoryEstimateIgnoresReports(t *testing.T) {
	resetProgressForTest(t)
	const now = int64(100_000)
	mk := func() *instanceFlux {
		return progressFlux(
			liveWithBudget("d1", 50, 1000, 50, true, false, 5000, 900, 2900),
			liveWithBudget("q1", 100, 4000, 0, false, false, 10_000, 9000, 9000))
	}
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
		c.trajectory = true
	})
	before := p.trajInputFor(mk(), now)
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{
		report("d1", now-2000, 30), report("q1", now-300, 2)}})
	after := p.trajInputFor(mk(), now)
	require.Equal(t, len(before.members), len(after.members))
	for i := range before.members {
		b, a := before.members[i], after.members[i]
		assert.Equal(t, b.id, a.id)
		assert.Equal(t, b.j, a.j, b.id)
		assert.Equal(t, b.queued, a.queued, b.id)
		assert.Equal(t, b.slackFirstNow, a.slackFirstNow, b.id)
		assert.Equal(t, b.slackArrivalNow, a.slackArrivalNow, b.id)
	}
}

// The v0.62 decision does not depend on --fluidserve-progress-source or on
// reports being present, with the trajectory off and in shadow: reports with
// values far from the estimate are fed for every resident request.
func TestProgressSourceKeepsTheV062Decision(t *testing.T) {
	scenarios := map[string]func(p *fluidserveDispatchPolicy) *instanceViewScheduling{
		"price views, deep research": func(p *fluidserveDispatchPolicy) *instanceViewScheduling {
			fill(p, "busy", 100, 1000, 10, 4990, nowMillis())
			feedReports("busy", 100, 10)
			return decide(p, fsRequest("arrival", 100, 10000, 5000), priceViews())
		},
		"class goes where it is": func(p *fluidserveDispatchPolicy) *instanceViewScheduling {
			now := nowMillis()
			views := map[string]*instanceViewScheduling{
				"mostlyChat": fsView(fsViewOpts{id: "mostlyChat", decodeReqs: 10,
					decodeTokens: 200_000, usedGpu: 40_000, stepID: 5000}),
				"mixed": fsView(fsViewOpts{id: "mixed", decodeReqs: 10,
					decodeTokens: 200_000, usedGpu: 40_000, stepID: 5000}),
			}
			fill(p, "mostlyChat", 50, 1000, 10, 4990, now)
			fill(p, "mixed", 100, 1000, 10, 4990, now)
			feedReports("mostlyChat", 50, 10)
			feedReports("mixed", 100, 10)
			return decide(p, fsRequest("chat-new", 50, 5000, 1000), views)
		},
	}
	for name, sc := range scenarios {
		var got []string
		for _, mode := range []string{"off", "shadow"} {
			for _, src := range []string{progressSourceEstimate, progressSourceReport} {
				for _, withReports := range []bool{false, true} {
					globalResidency.reset()
					globalProgress.reset()
					p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
						c.gateUtil = 1.0
						c.trajShadow = mode == "shadow"
						c.progressSource = src
					})
					p.registry.progressReport = src == progressSourceReport
					if !withReports {
						feedOff = true
					}
					v := sc(p)
					feedOff = false
					id := ""
					if v != nil {
						id = v.GetInstanceId()
					}
					got = append(got, id)
				}
			}
		}
		for i := range got {
			assert.Equal(t, got[0], got[i], "%s: combination %d", name, i)
		}
	}
	globalResidency.reset()
	globalProgress.reset()
}

// feedOff suppresses feedReports inside the scenario functions above.
var feedOff bool

// feedReports reports, for the n requests fill put on inst, a first token long
// ago and a large count, far from the step-counter estimate.
func feedReports(inst string, tier, n int) {
	if feedOff {
		return
	}
	var reps []types.ProgressReport
	for i := 0; i < n; i++ {
		reps = append(reps, report(
			inst+"-"+strconv.Itoa(tier)+"-"+strconv.Itoa(i), nowMillis()-60_000, int64(500+i)))
	}
	ApplyProgress(&types.ProgressNotice{Reports: reps})
}

// Under report mode the trajectory's first-token residual is sampled from the
// reported first token (once per record), and not at the step-counter
// detection; under estimate mode it is sampled at the detection as before.
func TestTrajectoryResidualFromReportedFirstToken(t *testing.T) {
	for _, reportMode := range []bool{false, true} {
		resetProgressForTest(t)
		p := fsPolicy(t, "25:decode:75,50:decode,100:decode", nil)
		r := p.registry
		r.progressReport = reportMode
		const t0 = int64(1_000_000)
		r.noteArrival("x", 0, t0)
		r.onDispatch("i", "x", 50, 100, 8192, 100, t0, 0, 100, 0)
		r.noteTrajFirstEstimate("i", "x", 200)
		// Reported first token 700 ms after the dispatch: residual 500 ms.
		ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("x", t0+700, 1)}})
		// A status much later shows progress (j > 0) at t0 + 1,500: the
		// estimate's residual would be 1,300 ms.
		r.reconcile("i", 1, 110, t0+1500)
		r.reconcile("i", 1, 120, t0+2000)
		mean, seen := r.TrajDelayMean()
		require.Equal(t, int64(1), seen, "one sample per record")
		if reportMode {
			assert.InDelta(t, 500, mean, 1e-9)
		} else {
			assert.InDelta(t, 1300, mean, 1e-9)
		}
	}
}

// --fluidserve-progress-source accepts estimate (the default) and report only.
func TestProgressSourceIsValidated(t *testing.T) {
	cfg := fluidserveConfig{}
	require.NoError(t, normaliseTrajConfig(&cfg))
	assert.Equal(t, progressSourceEstimate, cfg.progressSource)
	cfg = fluidserveConfig{progressSource: progressSourceReport}
	require.NoError(t, normaliseTrajConfig(&cfg))
	cfg = fluidserveConfig{progressSource: "gateway"}
	assert.Error(t, normaliseTrajConfig(&cfg))
}

// Research ticket B8 (2026-12-11): a request whose completion notice arrived
// after the last status is still in the registry's live view until the next
// status, and its progress record is gone. It must not become a member read as
// "not started" (which, with its large negative slack, closed the instance),
// and completing a request with a record changes the tracker version so a
// cached base trajectory is rebuilt.
func TestTrajectorySkipsACompletedRequestStillInTheLiveView(t *testing.T) {
	resetProgressForTest(t)
	const now = int64(100_000)
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
		c.trajectory = true
		c.progressSource = progressSourceReport
	})
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{
		report("done", 1000, 800), report("d1", now-2000, 30)}})
	v0 := Progress().version()
	CompleteRequest("done")
	assert.Greater(t, Progress().version(), v0, "a completion with a record changes the version")
	f := progressFlux(
		liveWithBudget("done", 50, 1000, 800, true, false, 5000, 900, 2900),
		liveWithBudget("d1", 50, 1000, 50, true, false, 5000, 900, 2900),
	)
	in := p.trajInputFor(f, now)
	assert.Nil(t, memberByID(in, "done"), "a completed request is not a member")
	require.NotNil(t, memberByID(in, "d1"))

	// Completing a request with no record leaves the version as it was.
	v1 := Progress().version()
	CompleteRequest("never-reported")
	assert.Equal(t, v1, Progress().version())
}
