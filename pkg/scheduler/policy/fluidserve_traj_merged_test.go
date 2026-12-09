package policy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for the merged judgment M (--fluidserve-traj-slack=merged and
// merged-cap; research tickets C18 and C19, user decision 2026-12-09).
//
// The inputs are chosen so that every quantity is exact by hand: no KV term
// (cKv = 0), oracle lengths (survival 1 over the whole life), and a prefill
// table that makes the one-token step carrying q's prompt cost exactly `extra`
// ms more than a decode-only step. A decoding member with oracle length R and
// j = 0 then has R tokens left, and on a trajectory with no other prefill its
// expected time to produce them is
//
//	T = R x corr x (c0 + cN n) + extra
//
// so its mean step over its remaining life, prefill step included, is
// corr x (c0 + cN n) + extra / R.

func mergedInput(c0, corr, cN, extra float64, members ...*trajMember) *trajInput {
	in := trajTestInput(0, members...)
	in.c0, in.corr, in.cKv, in.cN = c0, corr, 0, cN
	in.preMs = func(float64) float64 { return c0 + extra/corr }
	return in
}

// unjudgedQ is a one-token arrival with no per-token budget: it carries the
// prefill extra and is not judged itself.
func unjudgedQ() *trajMember { return arrivalMember("q", 0, 1, 1, 1) }

func mergedPrm(slack string) trajParams {
	return trajParams{slack: slack, deadline: trajDeadlineArrival, prefillRaw: 1}
}

// meanToExtra is the q prefill extra that makes a 400-token member's mean step
// incl. prefill equal to mean, with decode steps of 16 ms.
func meanToExtra(mean float64) float64 { return (mean - 16) * 400 }

// (1) A member 1,000 ms behind (rule 2a), chat budget 50 ms, 400 tokens left:
// B = 400 x 50 - 1000 = 19,000 ms, required pace 47.5 ms, in both variants.
func TestTrajectoryMergedBehindMemberCatchUpPace(t *testing.T) {
	for _, slack := range []string{trajSlackMerged, trajSlackMergedCap} {
		for _, c := range []struct {
			mean float64
			ok   bool
		}{{48, false}, {47.5, true}, {47, true}} {
			x := decodingMember("x", 50, -1000, 1000, 0, 400)
			in := mergedInput(16, 1, 0, meanToExtra(c.mean), x)
			base := buildTrajectory(in, nil, trajDefaultGrid)
			tq := base.withArrival(unjudgedQ())
			r, tm := mergedSums(tq, tq.rows[0])
			require.InDelta(t, 400, r, 1e-9)
			require.InDelta(t, 400*c.mean, tm, 1e-6, "T = 400 x mean step incl. prefill")
			_, pace := mergedJudge(r, tm, -1000, 50, 16, slack == trajSlackMergedCap)
			assert.InDelta(t, 47.5, pace, 1e-12, slack)

			v := judgeTrajectory(base, tq, mergedPrm(slack))
			assert.Equal(t, c.ok, v.feasible, "%s mean %.1f: %v", slack, c.mean, v.failed())
			assert.Equal(t, !c.ok, v.failM, slack)
			assert.False(t, v.failA || v.failB, "A and B are not made in the merged modes")
			assert.Zero(t, v.lateExcluded, "no late-request exclusion in the merged modes")
			assert.Zero(t, v.unachievable)
			if !c.ok {
				assert.Equal(t, "x", v.bindM)
				assert.Equal(t, "decoding", v.bindMKind)
				assert.True(t, v.bindMBehind, "47.5 < 50: behind and catching up")
				assert.False(t, v.bBaseFail, "without q its time is 6,400 ms")
				assert.Equal(t, []string{"M"}, v.failed())
			}
		}
	}
}

// (2) 14,000 ms behind with 400 tokens left: B = 6,000 ms, required pace 15 ms,
// below the empty-instance step 16 x 1.0225 = 16.36 ms. No batch can serve it
// within its budget, so it is excluded, does not refuse q, and is counted.
func TestTrajectoryMergedUnachievableIsExcluded(t *testing.T) {
	for _, slack := range []string{trajSlackMerged, trajSlackMergedCap} {
		x := decodingMember("x", 50, -14000, 1000, 0, 400)
		in := mergedInput(16, 1.0225, 0, 12800, x)
		v := judgeOn(in, unjudgedQ(), mergedPrm(slack), trajDefaultGrid)
		assert.True(t, v.feasible, "%s: %v", slack, v.failed())
		assert.False(t, v.failM)
		assert.Equal(t, 1, v.unachievable, slack)
		assert.Equal(t, []int{50}, v.unachievableTiers)
		assert.Zero(t, v.lateExcluded)

		out, pace := mergedJudge(400, 1e9, -14000, 50, 16*1.0225, slack == trajSlackMergedCap)
		assert.Equal(t, mergedUnachievable, out)
		assert.InDelta(t, 15, pace, 1e-12)
	}
}

// (3) 3,000 ms ahead with 400 tokens left: merged allows a mean step up to
// (20,000 + 3,000) / 400 = 57.5 ms; merged-cap ignores the positive slack and
// allows only the nominal 50 ms.
func TestTrajectoryMergedAheadMemberVariantsDiffer(t *testing.T) {
	cases := []struct {
		slack string
		mean  float64
		ok    bool
	}{
		{trajSlackMerged, 57.5, true}, {trajSlackMerged, 58, false}, {trajSlackMerged, 50, true},
		{trajSlackMergedCap, 50, true}, {trajSlackMergedCap, 51, false}, {trajSlackMergedCap, 57.5, false},
	}
	for _, c := range cases {
		x := decodingMember("x", 50, 3000, 1000, 0, 400)
		in := mergedInput(16, 1, 0, meanToExtra(c.mean), x)
		v := judgeOn(in, unjudgedQ(), mergedPrm(c.slack), trajDefaultGrid)
		assert.Equal(t, c.ok, v.feasible, "%s mean %.1f: %v", c.slack, c.mean, v.failed())
		if !c.ok {
			assert.False(t, v.bindMBehind, "%s: required pace >= 50", c.slack)
		}
	}
}

// (4) The prefill extra is part of T. A member with 100 tokens left, budget
// 50 ms, 500 ms ahead; q's prefill adds 2,000 ms. With 40 ms decode steps
// T = 4,000 + 2,000 = 6,000 ms: over 5,500 (merged) and over 5,000
// (merged-cap). With 34.5 ms steps T = 3,450 + 2,000 = 5,450 ms: within 5,500
// (merged passes) and over 5,000 (merged-cap refuses). Decode steps alone
// (34.5 ms <= 50 ms) would pass in both.
func TestTrajectoryMergedCountsPrefillExtra(t *testing.T) {
	cases := []struct {
		c0, wantT      float64
		merged, capped bool
		decodeOnlyPass bool
	}{
		{40, 6000, false, false, true},
		{34.5, 5450, true, false, true},
	}
	for _, c := range cases {
		for _, slack := range []string{trajSlackMerged, trajSlackMergedCap} {
			x := decodingMember("x", 50, 500, 1000, 0, 100)
			in := mergedInput(c.c0, 1, 0, 2000, x)
			base := buildTrajectory(in, nil, trajDefaultGrid)
			tq := base.withArrival(unjudgedQ())
			_, tm := mergedSums(tq, tq.rows[0])
			require.InDelta(t, c.wantT, tm, 1e-6)
			ok, _ := meanOK(tq, tq.rows[0], 50, true)
			require.Equal(t, c.decodeOnlyPass, ok, "decode-only mean leaves the extra out")
			want := c.merged
			if slack == trajSlackMergedCap {
				want = c.capped
			}
			v := judgeTrajectory(base, tq, mergedPrm(slack))
			assert.Equal(t, want, v.feasible, "c0 %.1f %s: %v", c.c0, slack, v.failed())
		}
	}
}

// (5) q is judged with its own slack: what is left of its first-token budget
// at its first decode step. q's prefill step costs 16 + 84 = 100 ms (empty
// decode batch), so its entry is at 100 ms; it then decodes 100 tokens alone
// at 16 + 4 x 1 = 20 ms: T = 2,000 ms, R = 100, budget 50 ms.
func TestTrajectoryMergedJudgesQWithItsOwnSlack(t *testing.T) {
	cases := []struct {
		slackNow     float64
		deadline     string
		feasible     bool
		unachievable int
	}{
		{-2900, trajDeadlineArrival, true, 0},  // s = -3,000: B = 2,000 = T
		{-3000, trajDeadlineArrival, false, 0}, // s = -3,100: B = 1,900 < T, pace 19 >= 16
		{-3500, trajDeadlineArrival, true, 1},  // s = -3,600: pace 14 < 16, excluded
		{-3000, trajDeadlineFirst, true, 0},    // rule 2b: s = 0 at q's first token
	}
	for _, slack := range []string{trajSlackMerged, trajSlackMergedCap} {
		for _, c := range cases {
			q := arrivalMember("q", 50, 1, 100, 1)
			q.slackArrivalNow = c.slackNow
			in := mergedInput(16, 1, 4, 84)
			base := buildTrajectory(in, nil, trajDefaultGrid)
			tq := base.withArrival(q)
			require.InDelta(t, 100, tq.qEntryMs, 1e-9)
			r, tm := mergedSums(tq, tq.qRow)
			require.InDelta(t, 100, r, 1e-9)
			require.InDelta(t, 2000, tm, 1e-9)
			prm := mergedPrm(slack)
			prm.deadline = c.deadline
			v := judgeTrajectory(base, tq, prm)
			assert.Equal(t, c.feasible, v.feasible, "%s %+v: %v", slack, c, v.failed())
			assert.Equal(t, c.unachievable, v.unachievable, "%s %+v", slack, c)
			if !c.feasible {
				assert.Equal(t, "q", v.bindM)
				assert.Equal(t, "q", v.bindMKind)
				assert.True(t, v.bindMBehind)
				assert.False(t, v.bBaseFail, "q is not on the base trajectory")
			}
		}
	}
}

// A member that already fails without q sets bBaseFail. One member alone at
// 16 + 30 = 46 ms per step, 400 tokens, 2,000 ms behind: B = 18,000 ms, pace
// 45 ms >= 16, T without q = 18,400 ms.
func TestTrajectoryMergedBaseFail(t *testing.T) {
	x := decodingMember("x", 50, -2000, 1000, 0, 400)
	in := mergedInput(16, 1, 30, 100, x)
	v := judgeOn(in, unjudgedQ(), mergedPrm(trajSlackMerged), trajDefaultGrid)
	assert.True(t, v.failM)
	assert.True(t, v.bBaseFail)
}

// A queued member that has not started is judged from its first decode step,
// with its slack at that step under rule 2a, and is reported with its kind.
func TestTrajectoryMergedQueuedMemberKind(t *testing.T) {
	w := queuedMember("w", 50, 1000, 400, 1)
	w.slackArrivalNow = 0 // s at its entry = -(time to its first token)
	in := mergedInput(16, 1, 0, 4000, w)
	in.pending = 1000
	v := judgeOn(in, unjudgedQ(), mergedPrm(trajSlackMerged), trajDefaultGrid)
	// Its prefill step (1,000 tokens of w plus q's one token) costs 16 + 4,000
	// ms, so it enters at 4,016 ms: s = -4,016, B = 15,984, pace 39.96; it then
	// decodes at 16 ms with no extra: T = 6,400 ms, passes.
	assert.True(t, v.feasible, "%v", v.failed())
	w.slackArrivalNow = -10000 // s = -14,016: pace 14.96 < 16, excluded
	v = judgeOn(in, unjudgedQ(), mergedPrm(trajSlackMerged), trajDefaultGrid)
	assert.True(t, v.feasible)
	assert.Equal(t, 1, v.unachievable)
	w.slackArrivalNow = -9200 // s = -13,216: B = 6,784, pace 16.96; T = 6,400 passes
	v = judgeOn(in, unjudgedQ(), mergedPrm(trajSlackMerged), trajDefaultGrid)
	assert.True(t, v.feasible)
	in.cN = 2 // decode steps 18 ms: T = 7,200 > 6,784
	v = judgeOn(in, unjudgedQ(), mergedPrm(trajSlackMerged), trajDefaultGrid)
	assert.True(t, v.failM)
	assert.Equal(t, "queued_unstarted", v.bindMKind)
}

func TestTrajectoryMergedConfigValues(t *testing.T) {
	for _, s := range []string{trajSlackMerged, trajSlackMergedCap} {
		cfg := fluidserveConfig{trajSlack: s}
		require.NoError(t, normaliseTrajConfig(&cfg), s)
		assert.Equal(t, s, cfg.trajSlack)
	}
	cfg := fluidserveConfig{}
	require.NoError(t, normaliseTrajConfig(&cfg))
	assert.Equal(t, trajSlackPrefill, cfg.trajSlack, "the default stays prefill")
	bad := fluidserveConfig{trajSlack: "merge"}
	assert.Error(t, normaliseTrajConfig(&bad))
}
