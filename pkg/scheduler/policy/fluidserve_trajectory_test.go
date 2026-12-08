package policy

import (
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"llumnix/pkg/consts"
)

// Tests for the v0.7-alpha trajectory (fluidserve_trajectory.go), numbered as
// in research ticket D3 section 7 item 1 and the implementation task:
//
//	(a) with oracle lengths the trajectory equals a step-by-step simulation
//	(b) q added incrementally equals a trajectory rebuilt with q
//	(c) the worked example of the design conversation
//	(d) one tight-class request about to finish against ten that stay
//	(e) late-request exclusion
//	(f) flag off / shadow: decisions identical to v0.62
//	(g) halving the grid changes no decision

// The step model the hand-worked numbers below are written against: the
// decode law of testProfile (16 ms + 1e-5 ms per KV token + 0.08 ms per
// request) and a prefill table t_pre(c) = 16 + 0.055 c ms, so that a
// prefill-carrying step costs exactly 0.055 ms per prompt token more than the
// decode-only step with the same batch.
func trajTestPre(tokens float64) float64 { return 16 + 0.055*tokens }

func trajTestInput(pending float64, members ...*trajMember) *trajInput {
	in := &trajInput{
		c0: 16, cKv: 1e-5, cN: 0.08, corr: 1,
		preMs:      trajTestPre,
		chunk:      8192,
		pending:    pending,
		kvCapacity: 600_000, kvPhysical: 10_000, sharing: 1,
	}
	in.members = members
	for i, m := range members {
		m.idx = i
	}
	return in
}

// decodingMember is a resident already in the decode batch.
func decodingMember(id string, nominal, slack float64, prompt, j, oracle int) *trajMember {
	return &trajMember{id: id, tier: int(nominal), nominalMs: nominal, promptKv: float64(prompt),
		j: j, count: 1, oracle: oracle, slackFirstNow: slack, slackArrivalNow: slack}
}

// queuedMember is a resident still in the prefill queue.
func queuedMember(id string, nominal float64, prompt, oracle int, dispatchedMs int64) *trajMember {
	return &trajMember{id: id, tier: int(nominal), nominalMs: nominal, promptKv: float64(prompt),
		count: 1, oracle: oracle, queued: true, weight: float64(prompt), dispatchedMs: dispatchedMs,
		slackFirstNow: math.Inf(1), slackArrivalNow: math.Inf(1)}
}

func arrivalMember(id string, nominal float64, prompt, oracle int, tokens float64) *trajMember {
	return &trajMember{id: id, tier: int(nominal), nominalMs: nominal, promptKv: float64(prompt),
		count: 1, oracle: oracle, queued: true, arrival: true, tokens: tokens,
		slackFirstNow: 0, slackArrivalNow: math.Inf(1)}
}

func judgeOn(in *trajInput, q *trajMember, prm trajParams, g trajGrid) trajVerdict {
	base := buildTrajectory(in, nil, g)
	return judgeTrajectory(base, base.withArrival(q), prm)
}

// (a) ------------------------------------------------------------------------

func TestTrajectoryMatchesStepByStepSimulationWithOracleLengths(t *testing.T) {
	// Three requests decoding, two queued (5,000 and 7,000 prompt tokens, so
	// the queue is 12,000 tokens and the engine reports exactly that), and q
	// with 9,000 tokens: 21,000 tokens in steps of 8,192, 8,192 and 4,616. The
	// first queued request finishes in step 0, the second in step 1, q in step
	// 2, so they start decoding at steps 1, 2 and 3.
	in := trajTestInput(12_000,
		decodingMember("d1", 50, 1000, 700, 10, 40),
		decodingMember("d2", 100, 1000, 3000, 0, 7),
		decodingMember("d3", 75, 1000, 5000, 250, 300),
		queuedMember("w1", 50, 5000, 20, 1),
		queuedMember("w2", 100, 7000, 33, 2),
	)
	q := arrivalMember("q", 100, 9000, 25, 9000)
	fine := trajGrid{fine: 1 << 20, coarse: 1}
	tr := buildTrajectory(in, q, fine)

	type sim struct {
		prompt, j, entry, life int
	}
	reqs := []sim{
		{700, 10, 0, 30}, {3000, 0, 0, 7}, {5000, 250, 0, 50},
		{5000, 0, 1, 20}, {7000, 0, 2, 33}, {9000, 0, 3, 25},
	}
	stepTokens := []float64{8192, 8192, 4616}
	cum := 0.0
	end := 0
	for _, r := range reqs {
		if r.entry+r.life > end {
			end = r.entry + r.life
		}
	}
	require.Equal(t, end, len(tr.cells), "the trajectory ends when the last request does")
	for k := 0; k < end; k++ {
		n, kv := 0.0, 0.0
		for _, r := range reqs {
			if k >= r.entry && k-r.entry < r.life {
				n++
				kv += float64(r.prompt + r.j + (k - r.entry))
			}
		}
		ms := 16 + 1e-5*kv + 0.08*n
		if k < len(stepTokens) {
			ms += 0.055 * stepTokens[k]
		}
		c := tr.cells[k]
		assert.InDelta(t, n, c.n, 1e-12, "n at step %d", k)
		assert.InDelta(t, kv, c.kv, 1e-9, "kv at step %d", k)
		assert.InDelta(t, ms, tr.cellMs[k], 1e-9, "step time at step %d", k)
		if k == 0 {
			assert.InDelta(t, cum+ms, tr.entryMs[3], 1e-9, "w1's first token ends step 0")
		}
		if k == 1 {
			assert.InDelta(t, cum+ms, tr.entryMs[4], 1e-9, "w2's first token ends step 1")
		}
		if k == 2 {
			assert.InDelta(t, cum+ms, tr.qEntryMs, 1e-9, "q's first token ends step 2")
		}
		cum += ms
	}
	assert.Equal(t, []int{0, 0, 0, 1, 2}, tr.entry)
	assert.Equal(t, 3, tr.qEntry)
}

// (b) ------------------------------------------------------------------------

func trajProfileMembers() []*trajMember {
	lengths := testLengths()
	chat, long := lengths.forTier(50), lengths.forTier(25)
	var ms []*trajMember
	for i := 0; i < 12; i++ {
		m := decodingMember(fmt.Sprintf("c%d", i), 50, float64(200+90*i), 600+37*i, 13*i, 0)
		m.prof = chat
		ms = append(ms, m)
	}
	for i := 0; i < 5; i++ {
		m := decodingMember(fmt.Sprintf("l%d", i), 100, float64(900+300*i), 4000+500*i, 40*i, 0)
		m.prof = long
		ms = append(ms, m)
	}
	w := queuedMember("w0", 50, 900, 0, 1)
	w.prof = chat
	pre := queuedMember("p0", 75, 3000, 0, 5)
	pre.started, pre.j, pre.weight = true, 120, 3120
	pre.prof = long
	pre.slackFirstNow, pre.slackArrivalNow = 2500, 4000
	ms = append(ms, pre, w)
	anon := &trajMember{id: "(anon)", anon: true, count: 2, promptKv: 1500, prof: long,
		slackFirstNow: math.Inf(1), slackArrivalNow: math.Inf(1)}
	return append(ms, anon)
}

func assertTrajEqual(t *testing.T, a, b *trajectory) {
	t.Helper()
	require.Equal(t, len(a.steps), len(b.steps))
	for k := range a.steps {
		assert.InDelta(t, a.steps[k].tokens, b.steps[k].tokens, 1e-9)
		assert.InDelta(t, a.steps[k].extra, b.steps[k].extra, 1e-9)
	}
	require.Equal(t, len(a.cells), len(b.cells))
	for i := range a.cells {
		ca, cb := a.cells[i], b.cells[i]
		require.Equal(t, ca.k0, cb.k0)
		require.Equal(t, ca.w, cb.w)
		require.Equal(t, ca.np, cb.np, "prefill steps in cell %d", i)
		assert.InDelta(t, ca.extra, cb.extra, 1e-9, "extra in cell %d", i)
		assert.InDelta(t, ca.n, cb.n, 1e-9, "n in cell %d", i)
		assert.InDelta(t, ca.kv, cb.kv, 1e-6, "kv in cell %d", i)
		assert.InDelta(t, a.cellMs[i], b.cellMs[i], 1e-9, "time of cell %d", i)
	}
	assert.Equal(t, a.entry, b.entry)
	for i := range a.entryMs {
		assert.InDelta(t, a.entryMs[i], b.entryMs[i], 1e-9)
	}
	assert.Equal(t, a.qEntry, b.qEntry)
	assert.InDelta(t, a.qEntryMs, b.qEntryMs, 1e-9)
}

func TestTrajectoryIncrementalEqualsRebuild(t *testing.T) {
	for _, g := range []trajGrid{trajDefaultGrid, {fine: 1 << 20, coarse: 1}} {
		// 11,000 queued tokens ends in a partial chunk that q's first tokens
		// share; 16,384 is an exact multiple, so q starts a fresh step.
		for _, pending := range []float64{11_000, 16_384, 0} {
			for _, qTokens := range []float64{1, 700, 12_000, 40_000} {
				in := trajTestInput(pending, trajProfileMembers()...)
				q := arrivalMember("q", 100, int(qTokens)+500, 0, qTokens)
				q.prof = testLengths().forTier(25)
				q.slackArrivalNow = 9000
				full := buildTrajectory(in, q, g)
				base := buildTrajectory(in, nil, g)
				inc := base.withArrival(q)
				name := fmt.Sprintf("grid %v pending %.0f q %.0f", g, pending, qTokens)
				t.Run(name, func(t *testing.T) {
					assertTrajEqual(t, full, inc)
					for _, slack := range []string{trajSlackPrefill, trajSlackAll, trajSlackNone} {
						for _, dl := range []string{trajDeadlineFirst, trajDeadlineArrival} {
							prm := trajParams{slack: slack, deadline: dl, ttftMs: 10_000,
								waitedMs: 500, prefillRaw: qTokens}
							vf := judgeTrajectory(base, full, prm)
							vi := judgeTrajectory(base, inc, prm)
							assert.Equal(t, vf.failed(), vi.failed(), "%s %s", slack, dl)
							assert.Equal(t, vf.lateExcluded, vi.lateExcluded)
							assert.InDelta(t, vf.loss, vi.loss, 1e-6*math.Max(1, vf.loss))
						}
					}
				})
			}
		}
	}
}

// (c) ------------------------------------------------------------------------

// The example of the design conversation: chat A (50 ms, slack 1.2 s), deep
// research B (100 ms, slack 5.0 s) and swe C (75 ms, slack 1.0 s) are
// decoding; 4,000 prefill tokens are queued; q is a deep research request with
// a 12,000-token prompt. The prefill segment is 16,000 tokens in two steps
// (8,192 + 7,808), and with this step model the interference is
// 0.055 x 16,000 = 880 ms, so judgment A passes while every slack is above
// 880 ms and fails once C's slack is 0.5 s.
func workedExample(slackC float64) (*trajInput, *trajMember) {
	in := trajTestInput(4000,
		decodingMember("A", 50, 1200, 2000, 100, 400),
		decodingMember("B", 100, 5000, 2000, 100, 400),
		decodingMember("C", 75, slackC, 2000, 100, 400),
	)
	return in, arrivalMember("q", 100, 12_000, 500, 12_000)
}

func TestTrajectoryWorkedExample(t *testing.T) {
	prm := trajParams{slack: trajSlackPrefill, deadline: trajDeadlineFirst,
		ttftMs: 10_000, prefillRaw: 12_000}

	in, q := workedExample(1000)
	base := buildTrajectory(in, nil, trajDefaultGrid)
	tq := base.withArrival(q)
	assert.InDelta(t, 220, base.D(0), 1e-9, "the queue alone: 0.055 x 4,000")
	assert.InDelta(t, 880, tq.D(0), 1e-9, "queue + q: 0.055 x 16,000")
	require.Len(t, tq.steps, 2)
	assert.InDelta(t, 8192, tq.steps[0].tokens, 1e-9)
	assert.InDelta(t, 7808, tq.steps[1].tokens, 1e-9)
	v := judgeTrajectory(base, tq, prm)
	assert.True(t, v.feasible, "880 ms of interference fits every slack (1.0 s is the smallest): %v", v.failed())
	assert.Zero(t, v.lateExcluded)
	// q's first token: the two prefill steps, each also running the decode
	// batch of three (about 16.4 ms), plus nothing else.
	assert.InDelta(t, 880+2*(16+1e-5*3*(2100.0)+0.08*3), v.firstTokenMs, 0.1)

	in, q = workedExample(500)
	v = judgeOn(in, q, prm, trajDefaultGrid)
	assert.False(t, v.feasible)
	assert.True(t, v.failA, "C's 0.5 s cannot absorb 880 ms")
	assert.Equal(t, "C", v.bindA)
	assert.False(t, v.failB || v.failC || v.failD || v.failStock, "only A refuses: %v", v.failed())
	assert.Zero(t, v.lateExcluded, "C is not late: the queue alone costs it 220 ms < 500 ms")
}

// (d) ------------------------------------------------------------------------

// The user's "one A against ten A" view of routing. Both instances also hold
// four deep research requests (100 ms). On X the only other chat request is
// 20 tokens from its end, so for most of q's 200-token life q alone holds the
// instance's gate at 50 ms where deep research would hold it at 100 ms; on Y
// ten chat requests outlive q and the gate is 50 ms with or without it.
func lossInstances() (x, y *trajInput, q *trajMember) {
	var xm, ym []*trajMember
	xm = append(xm, decodingMember("x-chat", 50, 2000, 1000, 0, 20))
	for i := 0; i < 10; i++ {
		ym = append(ym, decodingMember(fmt.Sprintf("y-chat%d", i), 50, 2000, 1000, 0, 300))
	}
	for i := 0; i < 4; i++ {
		xm = append(xm, decodingMember(fmt.Sprintf("x-dr%d", i), 100, 5000, 1000, 0, 400))
		ym = append(ym, decodingMember(fmt.Sprintf("y-dr%d", i), 100, 5000, 1000, 0, 400))
	}
	return trajTestInput(0, xm...), trajTestInput(0, ym...),
		arrivalMember("q", 50, 1000, 200, 1000)
}

func TestTrajectoryLossPrefersTheInstanceWhereTheClassStays(t *testing.T) {
	x, y, q := lossInstances()
	prm := trajParams{slack: trajSlackPrefill, deadline: trajDeadlineFirst,
		ttftMs: 5000, prefillRaw: 1000}
	vx := judgeOn(x, q, prm, trajDefaultGrid)
	vy := judgeOn(y, q, prm, trajDefaultGrid)
	require.True(t, vx.feasible, "%v", vx.failed())
	require.True(t, vy.feasible, "%v", vy.failed())
	t.Logf("X: loss %.2f = max(kv %.2f, gpu %.2f = pre %.2f + dec %.2f + gate %.2f)",
		vx.loss, vx.kvUse, vx.gpuUse, vx.prefillUse, vx.decodeUse, vx.gateUse)
	t.Logf("Y: loss %.2f = max(kv %.2f, gpu %.2f = pre %.2f + dec %.2f + gate %.2f)",
		vy.loss, vy.kvUse, vy.gpuUse, vy.prefillUse, vy.decodeUse, vy.gateUse)
	assert.Less(t, vy.loss, vx.loss, "ten chat requests that stay make q cheaper")
	assert.InDelta(t, 0, vy.gateUse, 1e-6, "on Y q never holds the gate alone")
	assert.Greater(t, vx.gateUse, 10*vy.decodeUse, "on X the gate cost dominates")
	// The prefill part is the same on both: 1,000 tokens at 0.055 ms each.
	assert.InDelta(t, 55, vx.prefillUse, 1e-9)
	assert.InDelta(t, 55, vy.prefillUse, 1e-9)
}

// The same through the whole decision path: registry, flux, selector.
func TestTrajectoryRoutingEndToEnd(t *testing.T) {
	for _, routing := range []string{trajRoutingLoss, trajRoutingV062} {
		p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
			c.trajectory = true
			c.trajRouting = routing
			c.gateUtil = 1.0
			c.affinityMetric = affinityMetricCount
		})
		now := nowMillis()
		// X: one chat request 380 tokens into a uniform [0, 400] length, so it
		// has 20 to go; four deep research. Y: ten fresh chat requests and the
		// same four deep research.
		views := map[string]*instanceViewScheduling{
			"X": fsView(fsViewOpts{id: "X", decodeReqs: 5, decodeTokens: 5420, usedGpu: 6000, stepID: 5000}),
			"Y": fsView(fsViewOpts{id: "Y", decodeReqs: 14, decodeTokens: 14140, usedGpu: 15000, stepID: 5000}),
		}
		fill(p, "X", 50, 1000, 1, 5000-381, now)
		fill(p, "X", 100, 1000, 4, 4989, now)
		fill(p, "Y", 50, 1000, 10, 4989, now)
		fill(p, "Y", 100, 1000, 4, 4989, now)
		got := decide(p, fsRequest("q", 50, 5000, 1000), views)
		require.NotNil(t, got, routing)
		assert.Equal(t, "Y", got.GetInstanceId(), routing)
	}
}

// (e) ------------------------------------------------------------------------

func TestTrajectoryLateRequestsAreExcluded(t *testing.T) {
	prm := trajParams{slack: trajSlackPrefill, deadline: trajDeadlineFirst, prefillRaw: 2000}
	q := arrivalMember("q", 100, 2000, 100, 2000)

	// The queue alone (4,000 tokens) costs every decoding request 220 ms. A
	// request with 100 ms of slack is already going to miss: it is excluded,
	// and q, which adds 110 ms, is judged on the others.
	in := trajTestInput(4000,
		decodingMember("late", 50, 100, 1000, 50, 300),
		decodingMember("ok", 50, 2000, 1000, 50, 300))
	v := judgeOn(in, q, prm, trajDefaultGrid)
	assert.Equal(t, 1, v.lateExcluded)
	assert.True(t, v.feasible, "%v", v.failed())

	// 300 ms is enough for the queue (220) but not for queue + q (330): not
	// late, and judgment A refuses q because of it.
	in = trajTestInput(4000,
		decodingMember("tight", 50, 300, 1000, 50, 300),
		decodingMember("ok", 50, 2000, 1000, 50, 300))
	v = judgeOn(in, q, prm, trajDefaultGrid)
	assert.Zero(t, v.lateExcluded)
	assert.True(t, v.failA)
	assert.Equal(t, "tight", v.bindA)

	// A queued request that has not started has zero slack at its first token
	// under rule 2b; with q's prefill behind it in a later step it would be hit
	// by q's chunk, so q is refused -- unless the queue behind it already does
	// that, in which case it is late and excluded.
	big := arrivalMember("q", 100, 8000, 100, 8000)
	prm.prefillRaw = 8000
	in = trajTestInput(9000, queuedMember("w", 50, 9000, 300, 1))
	v = judgeOn(in, big, prm, trajDefaultGrid)
	assert.True(t, v.failA, "w finishes in step 1 and q's last tokens follow in step 2")
	assert.Equal(t, "w", v.bindA)
	// With a 2,000-token q, q's prompt fits in the step that completes w
	// (8,192 + 808 + 2,000 tokens over two steps): nothing follows w.
	prm.prefillRaw = 2000
	v = judgeOn(in, q, prm, trajDefaultGrid)
	assert.False(t, v.failA, "q shares w's last step")
	prm.prefillRaw = 8000
	in = trajTestInput(17000, queuedMember("w", 50, 9000, 300, 1), queuedMember("w2", 50, 8000, 300, 2))
	v = judgeOn(in, big, prm, trajDefaultGrid)
	assert.Equal(t, 1, v.lateExcluded, "w is hit by w2's chunk with or without q")
}

// A late request is skipped by judgment A only; judgment B still holds it to
// its nominal budget (user decision 2026-12-08, review finding 21). A 1 ms
// budget cannot be met by any step, so a late request with it must refuse q
// through B, in every slack mode, where the first version let q through.
func TestTrajectoryLateRequestsStayInJudgmentB(t *testing.T) {
	q := arrivalMember("q", 100, 2000, 100, 2000)
	for _, slack := range []string{trajSlackPrefill, trajSlackAll, trajSlackNone} {
		prm := trajParams{slack: slack, deadline: trajDeadlineArrival, prefillRaw: 2000}
		in := trajTestInput(4000,
			decodingMember("late", 1, 100, 1000, 50, 300),
			decodingMember("ok", 50, 2000, 1000, 50, 300))
		v := judgeOn(in, q, prm, trajDefaultGrid)
		assert.Equal(t, 1, v.lateExcluded, slack)
		assert.True(t, v.failB, "%s: %v", slack, v.failed())
		assert.Equal(t, "late", v.bindB, slack)
		assert.True(t, v.bBaseFail, "%s: it fails B without q too", slack)
	}
}

// (f) ------------------------------------------------------------------------

func TestTrajectoryConfigIsValidated(t *testing.T) {
	cfg := fluidserveConfig{}
	require.NoError(t, normaliseTrajConfig(&cfg))
	assert.Equal(t, trajSlackPrefill, cfg.trajSlack)
	assert.Equal(t, trajDeadlineArrival, cfg.trajDeadline)
	assert.Equal(t, trajRoutingLoss, cfg.trajRouting)
	for _, bad := range []fluidserveConfig{
		{trajSlack: "some"}, {trajDeadline: "last"}, {trajRouting: "count"},
		{trajectory: true, trajShadow: true},
	} {
		c := bad
		assert.Error(t, normaliseTrajConfig(&c), "%+v", bad)
	}
}

// With the flag off the trajectory is not computed at all, and with the shadow
// on it is computed and changes nothing: on every scenario below the instance
// chosen (or the hold) is the same as with both off.
func TestTrajectoryOffAndShadowKeepTheV062Decision(t *testing.T) {
	type scenario func(p *fluidserveDispatchPolicy) *instanceViewScheduling
	scenarios := map[string]scenario{
		"price views, deep research": func(p *fluidserveDispatchPolicy) *instanceViewScheduling {
			fill(p, "busy", 100, 1000, 10, 4990, nowMillis())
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
			return decide(p, fsRequest("chat-new", 50, 5000, 1000), views)
		},
		"queued prefill": func(p *fluidserveDispatchPolicy) *instanceViewScheduling {
			views := map[string]*instanceViewScheduling{
				"a": fsView(fsViewOpts{id: "a", decodeReqs: 4, decodeTokens: 8000,
					pendingPre: 60_000, usedGpu: 9000, stepID: 100}),
				"b": fsView(fsViewOpts{id: "b", decodeReqs: 4, decodeTokens: 8000,
					usedGpu: 9000, stepID: 100}),
			}
			return decide(p, fsRequest("r", 50, 5000, 3000), views)
		},
		"overloaded": func(p *fluidserveDispatchPolicy) *instanceViewScheduling {
			views := map[string]*instanceViewScheduling{
				"a": fsView(fsViewOpts{id: "a", decodeReqs: 300, decodeTokens: 3_000_000,
					pendingPre: 200_000, usedGpu: 590_000, stepID: 100}),
			}
			return decide(p, fsRequest("r", 50, 5000, 3000), views)
		},
	}
	for name, sc := range scenarios {
		var got [3]string
		for i, mode := range []string{"off", "shadow", "shadow-all"} {
			p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
				c.gateUtil = 1.0
				c.trajShadow = mode != "off"
				if mode == "shadow-all" {
					c.trajSlack, c.trajDeadline = trajSlackAll, trajDeadlineArrival
				}
			})
			if v := sc(p); v != nil {
				got[i] = v.GetInstanceId()
			}
		}
		assert.Equal(t, got[0], got[1], name)
		assert.Equal(t, got[0], got[2], name)
	}

	// Off: nothing is computed.
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", nil)
	views := priceViews()
	req := fsRequest("x", 100, 10000, 500)
	p.calculateMetrics(consts.InferTypeNeutral, req, views)
	var cands []candidate
	for _, v := range viewsInOrder(views) {
		cands = append(cands, p.evaluate(v.schedulingCtx.fluidserveFlux, v,
			v.schedulingCtx.fluidserveRequest))
	}
	p.trajJudgeCandidates(cands, views["busy"].schedulingCtx.fluidserveRequest)
	assert.Equal(t, "", p.trajShadowChoice(cands))
	for _, c := range cands {
		assert.False(t, c.trajOn)
		assert.Nil(t, c.flux.traj.base, "no trajectory was built")
	}
}

// (g) ------------------------------------------------------------------------

func TestTrajectoryGridHalvingKeepsDecisions(t *testing.T) {
	half := trajGrid{fine: trajFineSteps, coarse: trajGridSteps / 2}
	type tc struct {
		name string
		in   func() *trajInput
		q    func() *trajMember
		prm  trajParams
	}
	var cases []tc
	for _, s := range []float64{1000, 500} {
		s := s
		cases = append(cases, tc{fmt.Sprintf("worked example C=%.0f", s),
			func() *trajInput { in, _ := workedExample(s); return in },
			func() *trajMember { _, q := workedExample(s); return q },
			trajParams{ttftMs: 10_000, prefillRaw: 12_000}})
	}
	for _, pending := range []float64{0, 11_000, 60_000} {
		for _, qt := range []float64{600, 9000, 30_000} {
			pending, qt := pending, qt
			cases = append(cases, tc{fmt.Sprintf("profile pending %.0f q %.0f", pending, qt),
				func() *trajInput { return trajTestInput(pending, trajProfileMembers()...) },
				func() *trajMember {
					q := arrivalMember("q", 100, int(qt)+400, 0, qt)
					q.prof = testLengths().forTier(25)
					q.slackArrivalNow = 9000
					return q
				},
				trajParams{ttftMs: 10_000, waitedMs: 300, prefillRaw: qt}})
		}
	}
	for _, c := range cases {
		for _, slack := range []string{trajSlackPrefill, trajSlackAll, trajSlackNone} {
			for _, dl := range []string{trajDeadlineFirst, trajDeadlineArrival} {
				prm := c.prm
				prm.slack, prm.deadline = slack, dl
				a := judgeOn(c.in(), c.q(), prm, trajDefaultGrid)
				b := judgeOn(c.in(), c.q(), prm, half)
				assert.Equal(t, a.failed(), b.failed(), "%s %s %s", c.name, slack, dl)
				assert.Equal(t, a.lateExcluded, b.lateExcluded, "%s %s %s", c.name, slack, dl)
				assert.InDelta(t, a.loss, b.loss, 0.01*math.Max(1, a.loss), "%s %s %s", c.name, slack, dl)
			}
		}
	}
	// And the routing order of the two loss instances.
	x, y, q := lossInstances()
	prm := trajParams{slack: trajSlackPrefill, deadline: trajDeadlineFirst, ttftMs: 5000, prefillRaw: 1000}
	for _, g := range []trajGrid{trajDefaultGrid, half} {
		assert.Less(t, judgeOn(y, q, prm, g).loss, judgeOn(x, q, prm, g).loss, "grid %v", g)
	}
}

// BenchmarkTrajectoryPerCandidate is the cost the trajectory adds per
// candidate per decision on a loaded instance: 200 decoding residents under
// the measured-shape survival functions, a queue, and q (the cached trajectory
// without q is built once outside the loop, as in production).
func BenchmarkTrajectoryPerCandidate(b *testing.B) {
	lengths := testLengths()
	var ms []*trajMember
	for i := 0; i < 200; i++ {
		m := decodingMember(fmt.Sprintf("r%d", i), 50, 1000, 1000+10*i, i%300, 0)
		m.prof = lengths.forTier(25)
		ms = append(ms, m)
	}
	in := trajTestInput(20_000, ms...)
	base := buildTrajectory(in, nil, trajDefaultGrid)
	prm := trajParams{slack: trajSlackPrefill, deadline: trajDeadlineFirst, ttftMs: 5000, prefillRaw: 3000}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		q := arrivalMember("q", 50, 3000, 0, 3000)
		q.prof = lengths.forTier(50)
		judgeTrajectory(base, base.withArrival(q), prm)
	}
}

// BenchmarkTrajectoryBuild is the once-per-status cost of the same instance.
func BenchmarkTrajectoryBuild(b *testing.B) {
	lengths := testLengths()
	var ms []*trajMember
	for i := 0; i < 200; i++ {
		m := decodingMember(fmt.Sprintf("r%d", i), 50, 1000, 1000+10*i, i%300, 0)
		m.prof = lengths.forTier(25)
		ms = append(ms, m)
	}
	in := trajTestInput(20_000, ms...)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buildTrajectory(in, nil, trajDefaultGrid)
	}
}
