package policy

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for --fluidserve-traj-slack=slack-now (judgment N, 2026-12-10) and
// for the decision trace (--fluidserve-traj-trace-file).
//
// Judgment N for a member with R remaining tokens, slack s at its first decode
// step, prefill extra D(q) / D(base) ahead of it with and without q, step time
// now f, budget TBT:
//
//	p = TBT + min(s - D(q), 0) / R
//	excluded when p < floor; else
//	1  D(q) <= max(s, 0)  or  D(q) - D(base) <= eps
//	2  f <= p

func TestSlackNowJudgeHandComputed(t *testing.T) {
	const tbt, floor, r = 50.0, 16.0, 100.0
	for _, c := range []struct {
		name          string
		s, dQ, dB, f  float64
		out           int
		cond          string
		p, mPre, mPac float64
	}{
		// Ahead: 400 ms of delay within 800 ms of slack; p = 50.
		{"ahead", 800, 400, 300, 45, mergedPass, "", 50, 400, 500},
		// Behind by 200 ms and q adds 1 ms: condition 1 fails although the
		// pace (50 - 201 / 100 = 47.99) would hold.
		{"behind+1ms", -200, 1, 0, 45, mergedFail, "prefill", 47.99, -1, 299},
		// Behind, q adds no delay (D(q) = D(base) = 300): condition 1 holds;
		// p = 50 - 500 / 100 = 45 and f = 45 meets it exactly.
		{"behind+0ms", -200, 300, 300, 45, mergedPass, "", 45, math.Inf(1), 0},
		// Pace: p = 50 - 400 / 100 = 46 against f 45: pass.
		{"pace 45<=46", 0, 400, 400, 45, mergedPass, "", 46, math.Inf(1), 100},
		// p = 50 - 600 / 100 = 44 against f 45: fail on pace.
		{"pace 45>44", 0, 600, 600, 45, mergedFail, "pace", 44, math.Inf(1), -100},
		// Both fail: recorded as prefill.
		{"both", 100, 700, 0, 45, mergedFail, "prefill", 44, -600, -100},
		// p = 50 - 4,000 / 100 = 10 below the 16 ms floor: excluded.
		{"unachievable", -3600, 400, 0, 45, mergedUnachievable, "", 10, -400, -3500},
	} {
		res := slackNowJudge(r, c.s, c.dQ, c.dB, c.f, tbt, floor)
		assert.Equal(t, c.out, res.out, c.name)
		assert.Equal(t, c.cond, res.cond, c.name)
		assert.InDelta(t, c.p, res.p, 1e-9, c.name)
		if math.IsInf(c.mPre, 1) {
			assert.True(t, math.IsInf(res.marginPrefill, 1), c.name)
		} else {
			assert.InDelta(t, c.mPre, res.marginPrefill, 1e-9, c.name)
		}
		assert.InDelta(t, c.mPac, res.marginPace, 1e-9, c.name)
	}
	// An unmeasurable slack is taken as zero; nothing left to judge passes.
	res := slackNowJudge(r, math.Inf(1), 10, 0, 45, tbt, floor)
	assert.Equal(t, mergedFail, res.out)
	assert.Equal(t, "prefill", res.cond)
	assert.Equal(t, mergedPass, slackNowJudge(0, -1e9, 1e9, 0, 1e9, tbt, floor).out)
}

func slackNowPrm() trajParams {
	return trajParams{slack: trajSlackNow, deadline: trajDeadlineArrival, prefillRaw: 1, pace: trajPaceNow}
}

// On whole trajectories (mergedInput: no KV term, oracle lengths, every
// prefill step costs `extra` beyond a decode-only step; c0 16, c_n 10).
// x decodes with 100 tokens left and a 50 ms budget; q is a one-token arrival
// with no budget, so D_x(base) = 0 and D_x(q) = extra, and
// f_now = 16 + 10 x 2 = 36.
func TestTrajectorySlackNowResidents(t *testing.T) {
	run := func(s, extra float64) trajVerdict {
		x := decodingMember("x", 50, s, 1000, 0, 100)
		in := mergedInput(16, 1, 10, extra, x)
		base := buildTrajectory(in, nil, trajDefaultGrid)
		tq := base.withArrival(unjudgedQ())
		require.InDelta(t, extra, tq.D(0), 1e-9)
		require.InDelta(t, 0, base.D(0), 1e-9)
		return judgeTrajectory(base, tq, slackNowPrm())
	}
	// Ahead: s 800, D(q) 400.
	v := run(800, 400)
	assert.True(t, v.feasible, "%v", v.failed())
	assert.InDelta(t, 36, v.stepNowMs, 1e-12)
	assert.Equal(t, 1, v.judgedResidents)

	// Behind by 200 ms, q adds 1 ms.
	v = run(-200, 1)
	assert.False(t, v.feasible)
	assert.Equal(t, []string{"N"}, v.failed())
	assert.Equal(t, "x", v.bindN)
	assert.Equal(t, "decoding", v.bindNKind)
	assert.Equal(t, "prefill", v.bindNCond)
	assert.False(t, v.bBaseFail, "without q: p = 48, f_now 26")

	// Unachievable: p = 50 + (-3,700 - 1) / 100 = 12.99 < 16: excluded.
	v = run(-3700, 1)
	assert.True(t, v.feasible, "%v", v.failed())
	assert.Equal(t, 1, v.unachievable)
	assert.Equal(t, 1, v.unachievableResidents)
	assert.Equal(t, []int{50}, v.unachievableTiers)

	// Validation is enforced at configuration; a direct caller with the pace
	// unset still gets the step time now.
	x := decodingMember("x", 50, -200, 1000, 0, 100)
	in := mergedInput(16, 1, 10, 1, x)
	prm := slackNowPrm()
	prm.pace = ""
	v = judgeOn(in, unjudgedQ(), prm, trajDefaultGrid)
	assert.InDelta(t, 36, v.stepNowMs, 1e-12)
	assert.True(t, v.failN)
}

// Behind, and q adds no delay: the queue ahead holds one 1,000-token prompt
// (a queued request with no budget), q's one token joins that step, and the
// step's extra is the same constant, so D_x(q) = D_x(base) = extra = 100.
// p = 50 + (-200 - 100) / 100 = 47; f_now = 16 + 10 x 3 = 46 <= 47: passes.
// With a 250 ms extra p = 50 - 4.5 = 45.5 < 46: fails on pace.
func TestTrajectorySlackNowBehindWithoutAddedDelay(t *testing.T) {
	for _, c := range []struct {
		extra float64
		ok    bool
	}{{100, true}, {250, false}} {
		x := decodingMember("x", 50, -200, 1000, 0, 100)
		w := queuedMember("w", 0, 1000, 10, 0)
		in := mergedInput(16, 1, 10, c.extra, x, w)
		in.pending = 1000
		base := buildTrajectory(in, nil, trajDefaultGrid)
		tq := base.withArrival(unjudgedQ())
		require.Equal(t, len(base.steps), len(tq.steps), "q joins the queue's last step")
		require.InDelta(t, base.D(0), tq.D(0), 1e-9)
		require.InDelta(t, c.extra, tq.D(0), 1e-9)
		v := judgeTrajectory(base, tq, slackNowPrm())
		require.InDelta(t, 46, v.stepNowMs, 1e-12)
		assert.Equal(t, c.ok, v.feasible, "extra %v: %v", c.extra, v.failed())
		if !c.ok {
			assert.Equal(t, "pace", v.bindNCond)
		}
	}
}

// q's own pace: an unjudged decoding y sets f_now = 16 + 10 x 2 = 36; q (50 ms,
// 100 tokens, no prefill extra) reaches its first decode step after one 36 ms
// step, so s_q = slackArrivalNow - 36 and p_q = 50 + min(s_q, 0) / 100.
func TestTrajectorySlackNowArrivalPace(t *testing.T) {
	for _, c := range []struct {
		sq             float64
		ok, unachieved bool
	}{{-1400, true, false}, {-1500, false, false}, {-4000, true, true}} {
		y := decodingMember("y", 0, 0, 1000, 0, 1000)
		in := mergedInput(16, 1, 10, 0, y)
		q := arrivalMember("q", 50, 1, 100, 1)
		q.slackArrivalNow = c.sq + 36
		v := judgeOn(in, q, slackNowPrm(), trajDefaultGrid)
		assert.Equal(t, c.ok, v.feasible, "s_q %v: %v", c.sq, v.failed())
		assert.Equal(t, c.unachieved, v.qUnachievable, "s_q %v", c.sq)
		if !c.ok {
			assert.Equal(t, "q", v.bindNKind)
			assert.Equal(t, "pace", v.bindNCond)
		}
	}
}

func TestTrajectorySlackNowConfigIsValidated(t *testing.T) {
	c := fluidserveConfig{trajSlack: trajSlackNow, trajPace: trajPaceNow}
	assert.NoError(t, normaliseTrajConfig(&c))
	for _, bad := range []fluidserveConfig{
		{trajSlack: trajSlackNow},
		{trajSlack: trajSlackNow, trajPace: trajPaceForecast},
	} {
		c := bad
		assert.Error(t, normaliseTrajConfig(&c), "%+v", bad)
	}
}

// The trace changes nothing in the verdict but its own fields, and records the
// tightest and the binding members.
func TestTrajectoryTraceKeepsTheVerdict(t *testing.T) {
	for _, prm := range []trajParams{slackNowPrm(), mergedPrm(trajSlackMergedCap),
		{slack: trajSlackMerged, deadline: trajDeadlineArrival, prefillRaw: 1, pace: trajPaceNow},
		{slack: trajSlackPrefill, deadline: trajDeadlineArrival, prefillRaw: 1}} {
		for _, s := range []float64{800, -200, -3700} {
			x := decodingMember("x", 50, s, 1000, 0, 100)
			z := decodingMember("z", 100, 300, 1000, 0, 50)
			in := mergedInput(16, 1, 10, 1, x, z)
			base := buildTrajectory(in, nil, trajDefaultGrid)
			q := arrivalMember("q", 50, 1, 100, 1)
			tq := base.withArrival(q)
			off := judgeTrajectory(base, tq, prm)
			on := prm
			on.trace = true
			got := judgeTrajectory(base, tq, on)
			if prm.slack != trajSlackPrefill {
				require.NotNil(t, got.traceMin, "%s s=%v", prm.slack, s)
			}
			got.traceMin, got.traceBind = nil, nil
			assert.Equal(t, off, got, "%s s=%v", prm.slack, s)
		}
	}

	// Behind by 200 ms with 1 ms added: x binds on the prefill condition and
	// is the tightest (margin -1).
	x := decodingMember("x", 50, -200, 1000, 0, 100)
	in := mergedInput(16, 1, 10, 1, x)
	prm := slackNowPrm()
	prm.trace = true
	v := judgeOn(in, unjudgedQ(), prm, trajDefaultGrid)
	require.NotNil(t, v.traceMin)
	m := v.traceMin
	assert.Equal(t, "x", m.ID)
	assert.Equal(t, "decoding", m.Kind)
	assert.Equal(t, "prefill", m.Cond)
	assert.True(t, m.Fail)
	assert.InDelta(t, -1, float64(m.Margin), 1e-9)
	assert.InDelta(t, 1, float64(m.DQ), 1e-9)
	assert.InDelta(t, 0, float64(m.DBase), 1e-9)
	assert.InDelta(t, 100, float64(m.R), 1e-9)
	assert.InDelta(t, 47.99, float64(m.P), 1e-9)
	assert.Same(t, v.traceMin, v.traceBind)

	// The line, through the writer.
	path := filepath.Join(t.TempDir(), "trace.jsonl")
	p := &fluidserveDispatchPolicy{cfg: fluidserveConfig{trajectory: true}, trajTrace: openTrajTrace(path)}
	base := buildTrajectory(in, nil, trajDefaultGrid)
	tq := base.withArrival(unjudgedQ())
	p.trajTraceNote(&fluidserveRequest{id: "q", tier: 0, nowMs: 1234}, "inst-a", tq.q, tq, prm, &v)
	FlushTrajTraces()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	var line map[string]any
	require.NoError(t, json.Unmarshal(b, &line))
	for _, k := range []string{"t_ms", "q", "q_tier", "q_tbt_ms", "q_prefill", "instance", "mode", "slack", "pace",
		"feasible", "failed", "f_now_ms", "first_token_ms", "n_judged", "n_excluded", "q_excluded", "tightest"} {
		assert.Contains(t, line, k)
	}
	assert.EqualValues(t, 1234, line["t_ms"])
	assert.Equal(t, []any{"N"}, line["failed"])
	tight := line["tightest"].(map[string]any)
	for _, k := range []string{"id", "tier", "kind", "j", "r", "s", "p", "t", "b", "d_base", "d_q", "margin",
		"excluded", "fail", "margin_prefill", "margin_pace", "cond"} {
		assert.Contains(t, tight, k)
	}
	assert.NotContains(t, line, "binding", "the binding member is the tightest")
}
