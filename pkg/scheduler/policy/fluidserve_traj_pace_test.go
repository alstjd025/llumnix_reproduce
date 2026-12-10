package policy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for --fluidserve-traj-pace (user decision 2026-12-10, a comparison
// variant of the merged judgment): under now the merged judgment, judgment C
// and the routing loss read one decode step time f_now, the decode law at the
// composition at the decision instant with every member at full weight and at
// its current logical KV, instead of the forecast f(k).

// f_now on a constructed state with every kind of member:
//
//	decoding  prompt 1,000, j 50          count 1, KV 1,050
//	queued    prompt 2,000, not started   count 1, KV 2,000
//	preempted prompt   500, j 30          count 1, KV   530
//	anonymous 3 requests at 100 + 5,000   count 3, KV 5,300
//	q         prompt   700                count 1, KV   700
//
// n_now = 7, KVlog_now = 9,580; with c0 16, c_kv 1e-5, c_n 0.08, corr 1.1:
// f_now = 1.1 x (16 + 0.0958 + 0.56) = 18.32138 ms. Without q (the base
// composition): n 6, KV 8,880, f_now = 1.1 x (16 + 0.0888 + 0.48) = 18.22568.
func TestTrajectoryPaceNowFormula(t *testing.T) {
	dec := decodingMember("dec", 50, 0, 1000, 50, 200)
	qd := queuedMember("qd", 50, 2000, 200, 0)
	pre := queuedMember("pre", 100, 500, 200, 0)
	pre.started, pre.j = true, 30
	anon := &trajMember{id: "anon", anon: true, count: 3, promptKv: 100, constKv: 5000, oracle: 10}
	in := trajTestInput(2500, dec, qd, pre, anon)
	in.corr = 1.1
	base := buildTrajectory(in, nil, trajDefaultGrid)
	tq := base.withArrival(arrivalMember("q", 50, 700, 100, 700))

	assert.InDelta(t, 1.1*(16+1e-5*8880+0.08*6), base.fNow(), 1e-12)
	assert.InDelta(t, 18.22568, base.fNow(), 1e-9)
	assert.InDelta(t, 1.1*(16+1e-5*9580+0.08*7), tq.fNow(), 1e-12)
	assert.InDelta(t, 18.32138, tq.fNow(), 1e-9)

	// The pace view: forecast leaves the trajectory's own times, now replaces
	// every decode-only step by f_now and keeps the prefill extras.
	p := paceFor(tq, trajPaceNow)
	require.True(t, p.on)
	assert.Equal(t, trajPace{}, paceFor(tq, trajPaceForecast))
	assert.Equal(t, trajPace{}, paceFor(tq, ""))
	for _, k := range []int{0, 1, len(tq.steps), len(tq.steps) + 5} {
		assert.InDelta(t, tq.timeTo(k), tq.timeToPace(k, trajPace{}), 1e-12)
		assert.InDelta(t, float64(k)*p.f+tq.D(0)-tq.D(k), tq.timeToPace(k, p), 1e-9)
	}
	for idx := range tq.cells {
		c := &tq.cells[idx]
		assert.InDelta(t, float64(c.w)*p.f+c.extra, tq.cellTime(idx, p), 1e-9)
		assert.InDelta(t, tq.cellMs[idx], tq.cellTime(idx, trajPace{}), 0)
	}
}

// Judgment M passes under forecast only because another resident is expected
// to finish. No KV term, oracle lengths, no prefill extra (the one-token
// arrival's step costs the same as a decode-only step), c0 16, c_n 12:
//
//	x  chat (50 ms), slack 0, 400 tokens left     judged
//	y  not judged, 10 tokens left                 leaves after step 9
//	q  not judged, one prompt token, one token    decodes at step 1
//
// forecast: step 0 has x, y (40 ms), step 1 x, y, q (52), steps 2-9 x, y (40),
// steps 10-399 x alone (28): T_x = 40 + 52 + 8 x 40 + 390 x 28 = 11,332 ms
// within B_x = 400 x 50 = 20,000: passes.
// now: f_now = 16 + 12 x 3 = 52 ms at every step: T_x = 400 x 52 = 20,800 >
// 20,000: refused. Without q, f_now = 40 and T_x = 16,000: not a base failure.
func TestTrajectoryPaceNowRefusesWhatOnlyDeparturesPass(t *testing.T) {
	for _, slack := range []string{trajSlackMerged, trajSlackMergedCap} {
		x := decodingMember("x", 50, 0, 1000, 0, 400)
		y := decodingMember("y", 0, 0, 1000, 0, 10)
		in := mergedInput(16, 1, 12, 0, x, y)
		base := buildTrajectory(in, nil, trajDefaultGrid)
		tq := base.withArrival(unjudgedQ())

		r, tm := mergedSums(tq, tq.rows[0])
		require.InDelta(t, 400, r, 1e-9)
		require.InDelta(t, 11332, tm, 1e-6)
		r, tm = mergedSumsPace(tq, tq.rows[0], paceFor(tq, trajPaceNow))
		require.InDelta(t, 400, r, 1e-9, "x's own survival still weights its tokens")
		require.InDelta(t, 20800, tm, 1e-6)

		prm := mergedPrm(slack)
		prm.pace = trajPaceForecast
		v := judgeTrajectory(base, tq, prm)
		assert.True(t, v.feasible, "%s forecast: %v", slack, v.failed())
		assert.Zero(t, v.stepNowMs)

		prm.pace = trajPaceNow
		v = judgeTrajectory(base, tq, prm)
		assert.False(t, v.feasible, slack)
		assert.Equal(t, []string{"M"}, v.failed())
		assert.Equal(t, "x", v.bindM)
		assert.False(t, v.bindMBehind, "required pace 50 = nominal")
		assert.False(t, v.bBaseFail, "base f_now 40: T = 16,000 within 20,000")
		assert.InDelta(t, 52, v.stepNowMs, 1e-12)
	}
}

// Judgment C under now. q has 20,000 prompt tokens: three prefill steps at
// chunk 8,192, each costing 100 ms beyond a decode-only step. Residents a
// (one token left, leaves after step 0) and b (100 left), neither judged;
// c0 16, c_n 10, no KV term.
//
//	forecast  steps 0, 1, 2 decode a+b, b, b: 36 + 26 + 26 + 300 = 388 ms
//	now       f_now = 16 + 10 x 3 (a, b, q) = 46: 3 x 46 + 300   = 438 ms
//
// With a 400 ms first-token budget, nothing waited and no delay bound,
// forecast passes C and now refuses it.
func TestTrajectoryPaceNowFirstToken(t *testing.T) {
	a := decodingMember("a", 0, 0, 100, 0, 1)
	b := decodingMember("b", 0, 0, 100, 0, 100)
	in := mergedInput(16, 1, 10, 100, a, b)
	base := buildTrajectory(in, nil, trajDefaultGrid)
	q := arrivalMember("q", 0, 20000, 1, 20000)
	tq := base.withArrival(q)
	require.Equal(t, 3, tq.qEntry)
	require.InDelta(t, 388, tq.qEntryMs, 1e-9)
	require.InDelta(t, 46, tq.fNow(), 1e-12)

	prm := mergedPrm(trajSlackMerged)
	prm.ttftMs = 400
	prm.pace = trajPaceForecast
	v := judgeTrajectory(base, tq, prm)
	assert.InDelta(t, 388, v.firstTokenMs, 1e-9)
	assert.False(t, v.failC)
	assert.True(t, v.feasible, "%v", v.failed())

	prm.pace = trajPaceNow
	v = judgeTrajectory(base, tq, prm)
	assert.InDelta(t, 438, v.firstTokenMs, 1e-9)
	assert.True(t, v.failC)
	assert.Equal(t, []string{"C"}, v.failed())
	// D reads the same forecast trajectory under either pace.
	vf := judgeTrajectory(base, tq, trajParams{slack: trajSlackMerged, deadline: trajDeadlineArrival,
		prefillRaw: 1, pace: trajPaceForecast})
	assert.Equal(t, vf.peakPhysKv, v.peakPhysKv)
	assert.Equal(t, vf.peakKv, v.peakKv)
}

// The routing loss under now weights by f_now plus the prefill extras. With a
// pace of forecast (or unset) it is byte-identical to before.
func TestTrajectoryPaceLossWeighting(t *testing.T) {
	x := decodingMember("x", 50, 0, 1000, 0, 400)
	y := decodingMember("y", 0, 0, 1000, 0, 10)
	in := mergedInput(16, 1, 12, 0, x, y)
	base := buildTrajectory(in, nil, trajDefaultGrid)
	q := arrivalMember("q", 50, 1000, 50, 1)
	tq := base.withArrival(q)
	unset := judgeTrajectory(base, tq, mergedPrm(trajSlackMerged))
	prm := mergedPrm(trajSlackMerged)
	prm.pace = trajPaceForecast
	fc := judgeTrajectory(base, tq, prm)
	assert.Equal(t, unset, fc, "forecast is the unset behaviour")

	prm.pace = trajPaceNow
	now := judgeTrajectory(base, tq, prm)
	// q lives at steps 1..50; under now every one of its steps is 52 ms. The
	// KV term: sum over q's cells of phys x 52 / pool.
	want := 0.0
	for idx, ph := range tq.qPhys {
		if ph > 0 {
			want += ph * float64(tq.cells[idx].w) * 52 / in.kvCapacity
		}
	}
	assert.InDelta(t, want, now.kvUse, 1e-9)
	assert.Greater(t, now.kvUse, fc.kvUse, "forecast steps after y leaves are 40 ms, below 52")
	assert.Equal(t, fc.prefillUse, now.prefillUse, "prefill extras are the same under either pace")
}

func TestTrajectoryPaceConfigIsValidated(t *testing.T) {
	cfg := fluidserveConfig{}
	require.NoError(t, normaliseTrajConfig(&cfg))
	assert.Equal(t, trajPaceForecast, cfg.trajPace)
	for _, slack := range []string{trajSlackMerged, trajSlackMergedCap} {
		c := fluidserveConfig{trajSlack: slack, trajPace: trajPaceNow}
		assert.NoError(t, normaliseTrajConfig(&c), slack)
	}
	for _, bad := range []fluidserveConfig{
		{trajPace: "later"},
		{trajSlack: trajSlackPrefill, trajPace: trajPaceNow},
		{trajSlack: trajSlackAll, trajPace: trajPaceNow},
		{trajSlack: trajSlackNone, trajPace: trajPaceNow},
		{trajPace: trajPaceNow}, // slack defaults to prefill
	} {
		c := bad
		assert.Error(t, normaliseTrajConfig(&c), "%+v", bad)
	}
}
