package policy

import (
	"fmt"
	"math"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"llumnix/pkg/cms"
)

// Tests added after the multi-lens review of v0.7-alpha (2026-12-07). Each one
// names the review finding it covers. The earlier tests (a)-(g) in
// fluidserve_trajectory_test.go build trajInput directly with queued members
// whose slack is +Inf and an engine view with no waiting list, so none of them
// ran the engine-view reconciliation, the zero slack a queued request has under
// rule 2b, or the verdicts of the all / none / arrival modes.

// liveFor is a registry live view entry with the fields trajInputFor reads.
func liveFor(id string, tier int, prompt, j int, decoding, waiting bool, dispatchedMs int64,
	charged float64) liveRequest {
	return liveRequest{id: id, tier: tier, j: j, nominalMs: float64(tier),
		promptTokens: prompt, decoding: decoding, waiting: waiting, dispatchedMs: dispatchedMs,
		chargedPrefill: charged, slackDecodeMs: 1000, slackLadderMs: 3000}
}

// An engine status in the shape the Llumnix status collector (and BLIS, which
// reproduces it field for field) produces: a running chunked prefill counted
// in the running decode counters with its whole prompt, waiting requests and a
// preempted request in the waiting list, and one request dispatched since the
// last status that only the CMS local account knows, at its whole prompt.
// Review findings: anonymous double count (state-mismatch 1, spec-fidelity
// registry-lag), phantom local-account prefill (design), queue order
// (state-mismatch 5), and "no test calls trajInputFor" (state-mismatch 6).
func TestTrajectoryInputReconcilesTheEngineView(t *testing.T) {
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
		c.trajectory = true
	})
	mk := func() *instanceFlux {
		return &instanceFlux{
			id: "i", chunk: 8192, kvCapacity: 600_000, kvPhysical: 200_000, sharing: 1,
			// Running: d1 decoding (1,000 + 50) and rp in chunked prefill
			// (80,000, whole prompt).
			nEngine: 2, kvEngine: 1050 + 80_000,
			// rp has 40,000 left; w1, w2 (30,000 each) and the preempted
			// request (5,000 + 100) wait.
			enginePending:        40_000 + 60_000 + 5_100,
			engineRunningPending: 40_000,
			// inf: dispatched since the status, 50,000-token prompt with a
			// predicted hit of 48,000.
			localPending: 50_000,
			inflight:     map[string]bool{"inf": true},
			live: []liveRequest{
				liveFor("inf", 100, 50_000, 0, false, false, 60, 2_000),
				liveFor("w2", 100, 30_000, 0, false, true, 40, 30_000),
				liveFor("d1", 50, 1000, 50, true, false, 10, 1000),
				liveFor("w1", 100, 30_000, 0, false, true, 30, 30_000),
				liveFor("pre", 75, 5_000, 100, true, true, 5, 5_000),
				liveFor("rp", 100, 80_000, 0, false, false, 20, 80_000),
			},
		}
	}
	in := p.trajInputFor(mk(), 1000)
	var order []string
	for _, m := range in.members {
		require.False(t, m.anon, "every running request is known to the registry: no anonymous member")
		order = append(order, m.id)
	}
	assert.Equal(t, []string{"d1", "rp", "pre", "w1", "w2", "inf"}, order,
		"decoding, then the running prefill, then the preempted request, then the waiting queue, then in flight")
	assert.InDelta(t, 105_100, in.pending, 1e-9, "the local account's prompt is wholly attributed to inf")
	assert.InDelta(t, 40_000, in.pendingRunning, 1e-9)

	tr := buildTrajectory(in, nil, trajDefaultGrid)
	idx := map[string]int{}
	for i, m := range in.members {
		idx[m.id] = i
	}
	assert.Equal(t, 0, tr.entry[idx["d1"]])
	assert.Equal(t, 5, tr.entry[idx["rp"]], "rp's 40,000 remaining tokens take five steps")
	assert.Equal(t, 6, tr.entry[idx["pre"]], "45,100 tokens")
	assert.Equal(t, 10, tr.entry[idx["w1"]], "75,100 tokens")
	assert.Equal(t, 13, tr.entry[idx["w2"]], "105,100 tokens")
	assert.Equal(t, 14, tr.entry[idx["inf"]], "107,100: inf's 2,000 uncached tokens, not its 50,000-token prompt")
	assert.InDelta(t, 107_100, tr.baseTokens, 1e-9)

	// The physical side (judgment D since 2026-12-09). Each member's private
	// prompt is its placement's prompt minus predicted hit (inf: 2,000 of
	// 50,000); the preempted request re-allocates its whole prompt plus its
	// 100 tokens. Of the engine's 200,000 physical tokens, d1 holds 1,050 and
	// rp the 40,000 of its 80,000 already scheduled; the rest, 158,950, is
	// the shared base.
	assert.InDelta(t, 2000, tr.physP[idx["inf"]], 1e-9)
	assert.InDelta(t, 5000, tr.physP[idx["pre"]], 1e-9)
	assert.InDelta(t, 40_000, tr.physA0[idx["rp"]], 1e-9)
	assert.InDelta(t, 158_950, tr.sharedBase, 1e-9)

	// One running request the registry does not know: it, and only it, is
	// the anonymous member.
	f := mk()
	f.nEngine++
	f.kvEngine += 2000
	in = p.trajInputFor(f, 1000)
	last := in.members[len(in.members)-1]
	require.True(t, last.anon)
	assert.InDelta(t, 1, last.count, 1e-9)
	assert.InDelta(t, 2000, last.promptKv, 1e-9)

	// The registry has not yet seen rp decode but the engine has finished its
	// prefill (no running prefill left): rp enters the decode batch at step 0
	// and does not take a share of the waiting queue's tokens.
	f = mk()
	f.enginePending -= 40_000
	f.engineRunningPending = 0
	f.kvEngine += 30 // rp has produced 30 tokens
	in = p.trajInputFor(f, 1000)
	tr = buildTrajectory(in, nil, trajDefaultGrid)
	assert.Equal(t, 0, tr.entry[idx["rp"]])
	assert.Equal(t, 1, tr.entry[idx["pre"]])
	for _, m := range in.members {
		if m.anon {
			assert.InDelta(t, 0, m.count, 1e-9, "rp is not counted a second time as anonymous decode load")
		}
	}

	// An in-flight request this registry does not know keeps the local
	// account's whole prompt in the queue.
	f = mk()
	f.localPending += 7_000
	in = p.trajInputFor(f, 1000)
	assert.InDelta(t, 112_100, in.pending, 1e-9)
}

// The engine-side figures read from one status (state-mismatch 1): the waiting
// requests' to-decode counters are not decode load, and the local account's
// in-flight set is the requests it has not yet found in the engine.
func TestTrajectoryEngineViewReadsOnlyTheRunningBatch(t *testing.T) {
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) { c.trajectory = true })
	st := &cms.InstanceStatus{
		SchedulerRunningToDecodeRequestsNum:         3,
		SchedulerRunningToDecodeTokensNum:           9000,
		SchedulerWaitingToDecodeRequestsNum:         4,
		SchedulerWaitingToDecodeTokensNum:           120_000,
		NumUncomputedTokensAllWaitingPrefills:       100_000,
		NumUncomputedTokensSchedulerRunningPrefills: 7_000,
		TimestampMs: 1234,
	}
	view := &cms.InstanceView{Status: st}
	view.RequestLocalAccount = map[string]*cms.RequestLocalAccount{
		"a": {FoundInCMS: false}, "b": {FoundInCMS: true},
	}
	view.NumUncomputedTokensInflightDispatchPrefillRequests = 11_000
	f := &instanceFlux{}
	p.trajEngineView(f, st, view)
	assert.InDelta(t, 3, f.nEngine, 1e-9)
	assert.InDelta(t, 9000, f.kvEngine, 1e-9)
	assert.InDelta(t, 107_000, f.enginePending, 1e-9)
	assert.InDelta(t, 7_000, f.engineRunningPending, 1e-9)
	assert.InDelta(t, 11_000, f.localPending, 1e-9)
	assert.Equal(t, map[string]bool{"a": true}, f.inflight)
	assert.Equal(t, int64(1234), f.statusTsMs)
}

// q's prefill tokens are the prompt minus the predicted hit in whole tokens,
// not the v0.62 calibrated charge (state-mismatch 4, defects "fractional last
// step").
func TestTrajectoryArrivalTokensAreUncalibratedWholeTokens(t *testing.T) {
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) { c.trajectory = true })
	req := &fluidserveRequest{id: "q", tier: 100, nominalMs: 100, promptTokens: 5000}
	for _, tc := range []struct{ raw, charge, want float64 }{
		{1234.3, 4937.2, 1235}, {0, 0, 1}, {4000, 1000, 4000},
	} {
		q := p.trajArrivalFor(req, &candidate{prefillRaw: tc.raw, prefillCharge: tc.charge})
		assert.InDelta(t, tc.want, q.tokens, 1e-9, "raw %.1f charge %.1f", tc.raw, tc.charge)
	}

	// A fractional remainder below one token in the last step is read as one
	// token, not as "the table cannot answer".
	in := trajTestInput(8192)
	in.preMs = func(tok float64) float64 {
		if int32(tok) == 0 {
			return math.Inf(1)
		}
		return trajTestPre(tok)
	}
	q := arrivalMember("q", 100, 9000, 50, 8192.4)
	v := judgeOn(in, q, trajParams{slack: trajSlackPrefill, deadline: trajDeadlineFirst,
		ttftMs: 10_000, prefillRaw: 8192}, trajDefaultGrid)
	assert.False(t, v.unpredictable)
	assert.True(t, v.feasible, "%v", v.failed())
}

// The trajectory without q is cached per flux and shared by every candidate
// evaluation; judging many q on it at once must not race (defects "data race").
// Run with -race.
func TestTrajectoryConcurrentJudgementsOnOneBase(t *testing.T) {
	in := trajTestInput(11_000, trajProfileMembers()...)
	base := buildTrajectory(in, nil, trajDefaultGrid)
	want := make([]trajVerdict, 8)
	for i := range want {
		q := arrivalMember("q", 100, 2000, 0, float64(500+1500*i))
		q.prof = testLengths().forTier(25)
		want[i] = judgeTrajectory(base, base.withArrival(q), trajParams{slack: trajSlackPrefill,
			deadline: trajDeadlineFirst, ttftMs: 10_000, prefillRaw: q.tokens})
	}
	base = buildTrajectory(trajTestInput(11_000, trajProfileMembers()...), nil, trajDefaultGrid)
	var wg sync.WaitGroup
	got := make([]trajVerdict, 8)
	for i := range got {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			q := arrivalMember("q", 100, 2000, 0, float64(500+1500*i))
			q.prof = testLengths().forTier(25)
			got[i] = judgeTrajectory(base, base.withArrival(q), trajParams{slack: trajSlackPrefill,
				deadline: trajDeadlineFirst, ttftMs: 10_000, prefillRaw: q.tokens})
		}(i)
	}
	wg.Wait()
	for i := range got {
		assert.Equal(t, want[i].failed(), got[i].failed())
		assert.Equal(t, want[i].lateExcluded, got[i].lateExcluded)
		assert.InDelta(t, want[i].loss, got[i].loss, 1e-9)
	}
}

// The property of the default mode that the review found and that awaits a
// decision (D3, rule 2b with queued requests in judgment A): a queued request
// that has not started has zero slack at its first token, so any q whose
// prompt does not fit in the room left in the queue's last partial chunk is
// refused, bound to that request. This test pins the CURRENT behaviour so that
// a change of rule shows up here; it is not a statement that the behaviour is
// intended.
func TestTrajectoryQueuedUnstartedRequestHasZeroSlackUnderRule2b(t *testing.T) {
	mk := func() *trajInput {
		w := queuedMember("w", 50, 6000, 300, 1)
		w.slackFirstNow, w.slackArrivalNow = 0, 4000 // as trajInputFor sets them
		return trajTestInput(6000, decodingMember("d", 50, 5000, 1000, 50, 300), w)
	}
	first := trajParams{slack: trajSlackPrefill, deadline: trajDeadlineFirst, ttftMs: 10_000}
	for _, tc := range []struct {
		tokens float64
		failA  bool
	}{{1000, false}, {2192, false}, {2193, true}, {5000, true}} {
		prm := first
		prm.prefillRaw = tc.tokens
		v := judgeOn(mk(), arrivalMember("q", 100, int(tc.tokens), 100, tc.tokens), prm, trajDefaultGrid)
		assert.Equal(t, tc.failA, v.failA, "q %.0f tokens (room in the last chunk: 2,192)", tc.tokens)
		if tc.failA {
			assert.Equal(t, "w", v.bindA)
			assert.Equal(t, "queued_unstarted", v.bindAKind)
		}
	}
	arrival := first
	arrival.deadline = trajDeadlineArrival
	arrival.prefillRaw = 5000
	v := judgeOn(mk(), arrivalMember("q", 100, 5000, 100, 5000), arrival, trajDefaultGrid)
	assert.False(t, v.failA, "under rule 2a w keeps the rest of its first-token budget")
}

// Mode all, hand-computed (spec-fidelity "modes have no verdict tests"). One
// chat request (50 ms) with three tokens to go decodes through q's single
// 8,192-token prefill step, which costs 0.055 x 8,192 = 450.56 ms more than a
// decode-only step. Its running balance after that step is s + 50 - f(0) -
// 450.56 with f(0) about 16.1 ms: negative for s = 100, positive for s = 500.
func TestTrajectoryModeAllCumulativeCheck(t *testing.T) {
	prm := trajParams{slack: trajSlackAll, deadline: trajDeadlineFirst, ttftMs: 10_000, prefillRaw: 8192}
	for _, tc := range []struct {
		slack float64
		fail  bool
	}{{100, true}, {500, false}} {
		in := trajTestInput(0, decodingMember("r", 50, tc.slack, 1000, 0, 3))
		v := judgeOn(in, arrivalMember("q", 100, 8192, 20, 8192), prm, trajDefaultGrid)
		assert.Equal(t, tc.fail, v.failB, "slack %.0f: %v", tc.slack, v.failed())
		if tc.fail {
			assert.Equal(t, "r", v.bindB)
		}
		assert.False(t, v.failA, "mode all has no judgment A")
	}
}

// Mode none, hand-computed: q (50 ms, ten tokens) is judged against
// min(nominal, nominal + s/R). Under rule 2a its slack at entry is its
// remaining first-token budget minus the time to its first token, so a budget
// already overspent by 1 s (about -1.13 s at entry, -113 ms per token over ten
// tokens) lowers the cap below the mean step time of about 16 ms and q fails B.
// A decoding resident cannot reach a cap below nominal this way: a negative
// slack is below the queue's interference (at least zero), so step 0 excludes
// it as late first.
func TestTrajectoryModeNoneAllowanceCap(t *testing.T) {
	prm := trajParams{slack: trajSlackNone, deadline: trajDeadlineArrival, ttftMs: 10_000, prefillRaw: 2000}
	for _, tc := range []struct {
		budget float64
		fail   bool
	}{{5000, false}, {-1000, true}} {
		in := trajTestInput(0, decodingMember("r", 100, 5000, 1000, 0, 400))
		q := arrivalMember("q", 50, 2000, 10, 2000)
		q.slackArrivalNow = tc.budget
		v := judgeOn(in, q, prm, trajDefaultGrid)
		assert.Equal(t, tc.fail, v.failB, "remaining first-token budget %.0f: %v", tc.budget, v.failed())
		if tc.fail {
			assert.Equal(t, "q", v.bindB)
		}
	}
}

// Rule 2a: a queued request's slack at its first token is its remaining
// first-token budget minus the time to that token.
func TestTrajectoryArrivalSlackOfAQueuedRequest(t *testing.T) {
	w := queuedMember("w", 50, 12_000, 300, 1)
	w.slackArrivalNow = 3000
	in := trajTestInput(12_000, decodingMember("d", 50, 5000, 1000, 50, 300), w)
	tr := buildTrajectory(in, nil, trajDefaultGrid)
	require.Equal(t, 2, tr.entry[1])
	assert.InDelta(t, 3000-tr.entryMs[1], slackAtEntry(tr, w, tr.entryMs[1], trajDeadlineArrival), 1e-9)
	assert.InDelta(t, 0, slackAtEntry(tr, w, tr.entryMs[1], trajDeadlineFirst), 1e-9)
}

// Judgments C, D, stock and the base-failure flag each as the only refusal.
func TestTrajectoryEachJudgmentCanRefuseAlone(t *testing.T) {
	prm := trajParams{slack: trajSlackPrefill, deadline: trajDeadlineFirst, ttftMs: 10_000, prefillRaw: 3000}
	q := func() *trajMember { return arrivalMember("q", 100, 3000, 300, 3000) }

	// C: 9.9 s already waited and about 0.2 s to the first token.
	c := prm
	c.waitedMs = 9_900
	v := judgeOn(trajTestInput(0, decodingMember("r", 100, 5000, 1000, 0, 300)), q(), c, trajDefaultGrid)
	assert.Equal(t, []string{"C"}, v.failed())

	// D (physical, 2026-12-09): two 9,000-token residents with no prefix
	// sharing known and q grow to about 18,000 + 3,000 + 600 = 21,600
	// physical KV tokens on a 20,000-token pool, while the KV held now is
	// small (the engine figure, 1,000, is below their private parts, so the
	// shared base is 0). A measured physical-to-logical ratio no longer
	// stretches the pool: before 2026-12-09 a sharing of 0.5 made the pool
	// 40,000 logical tokens and this was feasible.
	in := trajTestInput(0, decodingMember("a", 100, 5000, 9000, 0, 300),
		decodingMember("b", 100, 5000, 9000, 0, 300))
	in.kvCapacity, in.kvPhysical = 20_000, 1_000
	v = judgeOn(in, q(), prm, trajDefaultGrid)
	assert.Equal(t, []string{"D"}, v.failed())
	in.sharing = 0.5
	v = judgeOn(in, q(), prm, trajDefaultGrid)
	assert.Equal(t, []string{"D"}, v.failed())
	// When 5,000 tokens of each prompt are a prefix both share, held once
	// (engine figure 5,000 + 2 x 4,000 = 13,000), the peak is about
	// 5,000 + 2 x 4,300 + 3,300 = 16,900: feasible.
	for _, m := range in.members {
		m.privPrompt, m.privKnown = 4000, true
	}
	in.kvPhysical = 13_000
	v = judgeOn(in, q(), prm, trajDefaultGrid)
	assert.True(t, v.feasible, "%v", v.failed())

	// Stock: 18,000 held now + 8,192 queued + 3,000 new > 20,000, while the
	// physical trajectory stays below the pool because the resident holding
	// 17,000 of it finishes in step 0, before q's prefill (step 1, after the
	// 8,192 queued tokens, of which only 100 are the waiting request's
	// private prompt). Step 0 holds 17,000 + 1,000 + 100 = 18,100.
	gone := decodingMember("gone", 0, 5000, 17_000, 0, 1)
	stay := decodingMember("stay", 0, 5000, 1000, 0, 300)
	w := queuedMember("w", 0, 8192, 300, 1)
	w.privPrompt, w.privKnown = 100, true
	in = trajTestInput(8192, gone, stay, w)
	in.kvCapacity, in.kvPhysical = 20_000, 18_000
	v = judgeOn(in, q(), prm, trajDefaultGrid)
	assert.InDelta(t, 18_100, v.peakPhysKv, 1e-6)
	assert.Equal(t, []string{"stock"}, v.failed())

	// Base failure: a 17 ms resident among twenty others already decodes at
	// about 17.7 ms per step without q.
	var ms []*trajMember
	ms = append(ms, decodingMember("tight", 17, 5000, 100, 0, 300))
	for i := 0; i < 20; i++ {
		ms = append(ms, decodingMember(fmt.Sprintf("o%d", i), 100, 5000, 100, 0, 300))
	}
	v = judgeOn(trajTestInput(0, ms...), q(), prm, trajDefaultGrid)
	assert.True(t, v.failB)
	assert.True(t, v.bBaseFail)
	assert.Equal(t, "tight", v.bindB)
}

// meanDecodeRatio is judgment B's quantity for one member in prefill mode:
// the expected mean decode-only step time over its life divided by its budget.
func meanDecodeRatio(t *trajectory, row trajRow, nominal float64) float64 {
	num, den := 0.0, 0.0
	for i, s := range row.s {
		if s.sw <= 0 {
			continue
		}
		c := &t.cells[row.from+i]
		wt := s.sw * float64(c.w-c.np)
		num += wt * t.fdec(c)
		den += wt
	}
	return num / den / nominal
}

// The grid is a precision setting only, checked where it can matter
// (spec-fidelity "grid test never near a boundary"): judgment B within 2 % of
// its limit, and judgment D within 2 % of the pool, on the default grid, with
// the coarse spacing halved, and with the fine region halved.
func TestTrajectoryGridNearTheBoundaries(t *testing.T) {
	grids := []trajGrid{trajDefaultGrid, {fine: trajFineSteps, coarse: trajGridSteps / 2}, {fine: 128, coarse: trajGridSteps}}
	mkQ := func() *trajMember {
		q := arrivalMember("q", 100, 3400, 0, 3000)
		q.prof = testLengths().forTier(25)
		return q
	}
	prm := trajParams{slack: trajSlackPrefill, deadline: trajDeadlineFirst, ttftMs: 10_000, prefillRaw: 3000}

	// B: put the long-class resident l4's budget 2 % either side of its mean.
	in := trajTestInput(11_000, trajProfileMembers()...)
	var l4 int
	for i, m := range in.members {
		if m.id == "l4" {
			l4 = i
		}
	}
	base := buildTrajectory(in, nil, trajDefaultGrid)
	tq := base.withArrival(mkQ())
	ratio := meanDecodeRatio(tq, tq.rows[l4], in.members[l4].nominalMs)
	mean := ratio * in.members[l4].nominalMs
	for _, f := range []float64{1.02, 0.98} {
		var verdicts [][]string
		for _, g := range grids {
			in := trajTestInput(11_000, trajProfileMembers()...)
			in.members[l4].nominalMs = mean * f
			v := judgeOn(in, mkQ(), prm, g)
			verdicts = append(verdicts, v.failed())
			assert.Equal(t, f < 1, v.failB, "budget %.2f x mean, grid %v", f, g)
		}
		for i := 1; i < len(verdicts); i++ {
			assert.Equal(t, verdicts[0], verdicts[i], "budget %.2f x mean, grid %v", f, grids[i])
		}
	}

	// D: the pool 2 % either side of the expected physical peak.
	v := judgeOn(trajTestInput(11_000, trajProfileMembers()...), mkQ(), prm, trajDefaultGrid)
	for _, f := range []float64{1.02, 0.98} {
		for _, g := range grids {
			in := trajTestInput(11_000, trajProfileMembers()...)
			in.kvCapacity, in.kvPhysical = v.peakPhysKv*f, 0
			got := judgeOn(in, mkQ(), prm, g)
			assert.Equal(t, f < 1, got.failD, "pool %.2f x peak, grid %v", f, g)
		}
	}
}

// Through the whole selector, with the v0.62 count sort and the loss ranking
// disagreeing (spec-fidelity "end-to-end routing test cannot detect a broken
// loss ranking"). X holds three chat requests 380 tokens into a uniform
// [0, 400] length, so all three are about to finish, and four deep research
// requests; Y holds two chat requests that stay and the same four. The count
// sort prefers X (three chat requests to two); on X, q would soon hold the
// 50 ms gate alone, so the loss prefers Y.
func TestTrajectoryRoutingEndToEndLossAgainstCount(t *testing.T) {
	want := map[string]string{trajRoutingLoss: "Y", trajRoutingV062: "X"}
	for _, routing := range []string{trajRoutingLoss, trajRoutingV062} {
		p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
			c.trajectory = true
			c.trajRouting = routing
			c.gateUtil = 1.0
			c.affinityMetric = affinityMetricCount
		})
		now := nowMillis()
		views := map[string]*instanceViewScheduling{
			"X": fsView(fsViewOpts{id: "X", decodeReqs: 7, decodeTokens: 3*1380 + 4*1010, usedGpu: 9000, stepID: 5000}),
			"Y": fsView(fsViewOpts{id: "Y", decodeReqs: 6, decodeTokens: 2*1010 + 4*1010, usedGpu: 7000, stepID: 5000}),
		}
		fill(p, "X", 50, 1000, 3, 5000-381, now)
		fill(p, "X", 100, 1000, 4, 4989, now)
		fill(p, "Y", 50, 1000, 2, 4989, now)
		fill(p, "Y", 100, 1000, 4, 4989, now)
		got := decide(p, fsRequest("q", 50, 5000, 1000), views)
		require.NotNil(t, got, routing)
		assert.Equal(t, want[routing], got.GetInstanceId(), routing)
	}
}

func TestTrajectoryNeedsExactProgress(t *testing.T) {
	assert.NoError(t, trajNeedsExactProgress(&fluidserveConfig{}, false))
	assert.Error(t, trajNeedsExactProgress(&fluidserveConfig{trajectory: true}, false))
	assert.Error(t, trajNeedsExactProgress(&fluidserveConfig{trajShadow: true}, false))
	assert.NoError(t, trajNeedsExactProgress(&fluidserveConfig{trajectory: true}, true))
}

func TestTrajectoryTiesFollowInstanceNumber(t *testing.T) {
	assert.True(t, trajIDLess("inst-2", "inst-10"))
	assert.False(t, trajIDLess("inst-10", "inst-2"))
	assert.True(t, trajIDLess("a", "b"))
	assert.True(t, trajIDLess("X", "Y"))
	assert.True(t, trajIDLess("a-9", "b-1"), "different prefixes compare as strings")
}

// The forecast record is kept from the first flux of a status and compared
// at the next status (spec-fidelity "missing shadow telemetry").
func TestTrajectoryForecastRecordPerStatus(t *testing.T) {
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) { c.trajShadow = true })
	b1 := buildTrajectory(trajTestInput(11_000, trajProfileMembers()...), nil, trajDefaultGrid)
	b2 := buildTrajectory(trajTestInput(0, trajProfileMembers()...), nil, trajDefaultGrid)
	p.trajForecastNote(&instanceFlux{id: "i", stepID: 100, statusTsMs: 1000}, b1)
	p.trajForecastNote(&instanceFlux{id: "i", stepID: 100, statusTsMs: 1000}, b2)
	assert.Same(t, b1, p.trajFc["i"].base, "a second flux under the same status keeps the first")
	p.trajForecastNote(&instanceFlux{id: "i", stepID: 120, statusTsMs: 1500, kvEngine: 5000}, b2)
	assert.Same(t, b2, p.trajFc["i"].base)
	assert.Equal(t, int64(120), p.trajFc["i"].stepID)
}
