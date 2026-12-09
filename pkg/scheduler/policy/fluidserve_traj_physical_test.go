package policy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for judgment D on the expected PHYSICAL KV trajectory (2026-12-09,
// user decision "do it the exact way"): buildPhysical, physPrefill and the
// physical part of contribute in fluidserve_trajectory.go. Every number is
// hand-computed on the step model of trajTestInput (block size 1 unless a
// test sets it).
//
//	(a) growth with a sharing ratio of 0.625 does not use inflated headroom
//	(b) a queued member's private prompt counts from its prefill steps,
//	    chunk by chunk
//	(c) departures free private blocks, weighted by survival
//	(d) block rounding
//	(e) the routing loss's KV term is in the same physical units and pool

func physPrm(prefillRaw float64) trajParams {
	return trajParams{slack: trajSlackPrefill, deadline: trajDeadlineFirst, prefillRaw: prefillRaw}
}

// (a) 100 decoding requests of 8,000 logical prompt tokens, 5,000 of them a
// prefix held once (private 3,000 each), so the engine holds 500,000 physical
// tokens (shared base 200,000 + 100 x 3,000) for 800,000 logical: sharing
// 0.625. On a pool of 584,928 the old judgment compared the logical peak
// against 584,928 / 0.625 = 935,885 and accepted 100 x 1,000 tokens of growth
// (logical peak about 898,350). Each generated token costs one physical token,
// so the physical peak is 200,000 + 100 x (3,000 + 983.5) = 598,350 (the last
// whole cell of the 1,000-step life covers steps 976-991, midpoint 983.5) and
// D must refuse. With 500 steps of growth the peak is 200,000 + 100 x
// (3,000 + 487.5) = 548,750 and D accepts.
func TestTrajectoryPhysicalGrowthDoesNotUseSharingHeadroom(t *testing.T) {
	mk := func(oracle int) *trajInput {
		var ms []*trajMember
		for i := 0; i < 100; i++ {
			m := decodingMember("r", 0, 5000, 8000, 0, oracle)
			m.privPrompt, m.privKnown = 3000, true
			ms = append(ms, m)
		}
		in := trajTestInput(0, ms...)
		in.kvCapacity, in.kvPhysical, in.sharing = 584_928, 500_000, 0.625
		return in
	}
	q := func() *trajMember { return arrivalMember("q", 0, 100, 10, 100) }

	in := mk(1000)
	v := judgeOn(in, q(), physPrm(100), trajDefaultGrid)
	base := buildTrajectory(mk(1000), nil, trajDefaultGrid)
	assert.InDelta(t, 200_000, base.sharedBase, 1e-6)
	assert.InDelta(t, 598_350, v.peakPhysKv, 1e-6)
	assert.InDelta(t, 584_928, v.poolKv, 1e-9)
	assert.Equal(t, []string{"D"}, v.failed())
	// The logical peak is below the old logical pool: the old judgment D
	// would have accepted.
	assert.Less(t, v.peakKv, 584_928/0.625)

	v = judgeOn(mk(500), q(), physPrm(100), trajDefaultGrid)
	assert.InDelta(t, 548_750, v.peakPhysKv, 1e-6)
	assert.True(t, v.feasible, "%v", v.failed())
}

// (b) A decoding request d (private prompt 1,000) and a waiting request w of
// 12,000 queued tokens whose private prompt is 6,000. The engine holds 1,000,
// so the shared base is 0. Step 0 schedules w's first 8,192 tokens (8,192 /
// 12,000 of its segment) and allocates that share of its private prompt,
// 4,096; step 1 the rest, 6,000; w decodes from step 2. The logical KV, the
// step-time law's input, still counts w only from step 2.
//
// (b2) A request the engine is already prefilling: private prompt 10,000, of
// which 4,000 tokens are not yet scheduled (the running-prefill figure). It
// holds 6,000 now, which the shared base subtracts from the engine's 6,000,
// and all 10,000 once step 0 schedules the rest.
func TestTrajectoryPhysicalQueuedPromptFromItsPrefillSteps(t *testing.T) {
	d := decodingMember("d", 0, 5000, 1000, 0, 100)
	d.privPrompt, d.privKnown = 1000, true
	w := queuedMember("w", 0, 12_000, 100, 1)
	w.privPrompt, w.privKnown = 6000, true
	in := trajTestInput(12_000, d, w)
	in.kvPhysical = 1000
	tr := buildTrajectory(in, nil, trajDefaultGrid)
	require.Equal(t, 2, tr.entry[1])
	assert.InDelta(t, 0, tr.sharedBase, 1e-9)
	assert.InDelta(t, 1000+4096, tr.cells[0].phys, 1e-6)
	assert.InDelta(t, 1001+6000, tr.cells[1].phys, 1e-6)
	assert.InDelta(t, 1002+6000, tr.cells[2].phys, 1e-6)
	assert.InDelta(t, 1000, tr.cells[0].kv, 1e-6)
	assert.InDelta(t, 1001, tr.cells[1].kv, 1e-6)
	assert.InDelta(t, 1002+12_000, tr.cells[2].kv, 1e-6)

	r := queuedMember("r", 0, 10_000, 100, 1)
	r.atEngine = true
	r.privPrompt, r.privKnown = 10_000, true
	in = trajTestInput(4000, r)
	in.pendingRunning, in.kvPhysical = 4000, 6000
	tr = buildTrajectory(in, nil, trajDefaultGrid)
	assert.InDelta(t, 6000, tr.physA0[0], 1e-9)
	assert.InDelta(t, 0, tr.sharedBase, 1e-9)
	assert.InDelta(t, 10_000, tr.cells[0].phys, 1e-6)
	assert.InDelta(t, 10_000, tr.cells[1].phys, 1e-6)

	// Under report mode the part trajHiddenPrefill adds is already scheduled,
	// hence already allocated: with the whole running figure hidden the
	// request holds its whole private prompt now.
	in = trajTestInput(0, queuedMember("r", 0, 10_000, 100, 1))
	in.members[0].atEngine = true
	in.members[0].privPrompt, in.members[0].privKnown = 4000, true
	in.kvPhysical = 4000
	trajHiddenPrefill(in, 4000)
	tr = buildTrajectory(in, nil, trajDefaultGrid)
	assert.InDelta(t, 4000, tr.physA0[0], 1e-9)
	assert.InDelta(t, 0, tr.sharedBase, 1e-9)
}

// (c) a (private 2,000, 5 steps left) and b (private 1,000, 20 steps left)
// decode on an engine holding 3,500: shared base 500. At step 4 both are
// there (2,004 + 1,004); at step 5 a has finished and freed its blocks
// (1,005). A request with a measured length distribution frees its blocks in
// expectation: each cell holds its survival-weighted private KV, the same
// weight its logical KV carries.
func TestTrajectoryPhysicalDeparturesFreePrivateBlocks(t *testing.T) {
	a := decodingMember("a", 0, 5000, 4000, 0, 5)
	a.privPrompt, a.privKnown = 2000, true
	b := decodingMember("b", 0, 5000, 4000, 0, 20)
	b.privPrompt, b.privKnown = 1000, true
	in := trajTestInput(0, a, b)
	in.kvPhysical = 3500
	tr := buildTrajectory(in, nil, trajDefaultGrid)
	assert.InDelta(t, 500, tr.sharedBase, 1e-9)
	assert.InDelta(t, 500+2004+1004, tr.physAt(4), 1e-6)
	assert.InDelta(t, 500+1005, tr.physAt(5), 1e-6)

	c := decodingMember("c", 0, 5000, 900, 13, 0)
	c.prof = testLengths().forTier(50)
	c.privPrompt, c.privKnown = 500, true
	tr = buildTrajectory(trajTestInput(0, c), nil, trajDefaultGrid)
	row := tr.rows[0]
	require.NotEmpty(t, row.s)
	for i, s := range row.s {
		idx := row.from + i
		assert.InDelta(t, s.sw*(500+13+s.tmid), tr.cells[idx].phys, 1e-6, "cell %d", idx)
		assert.InDelta(t, s.sw*(900+13+s.tmid), tr.cells[idx].kv, 1e-6, "cell %d", idx)
	}
	assert.Less(t, row.s[len(row.s)-1].sw, row.s[0].sw)
}

// (d) Block size 16. A decoding request with private prompt 1,000 and j = 5
// holds ceil(1,005 / 16) = 63 blocks = 1,008 tokens now; the engine holds
// 3,000, so the shared base is 1,992. At step 3 it has 1,008 tokens (still 63
// blocks), at step 11 1,016 tokens (64 blocks = 1,024). A queued request's
// 100-token private prompt takes 7 blocks = 112 tokens.
func TestTrajectoryPhysicalBlockRounding(t *testing.T) {
	m := decodingMember("m", 0, 5000, 1500, 5, 100)
	m.privPrompt, m.privKnown = 1000, true
	in := trajTestInput(0, m)
	in.blockSize, in.kvPhysical = 16, 3000
	tr := buildTrajectory(in, nil, trajDefaultGrid)
	assert.InDelta(t, 1992, tr.sharedBase, 1e-9)
	assert.InDelta(t, 1008, tr.cells[0].phys, 1e-9)
	assert.InDelta(t, 1008, tr.cells[3].phys, 1e-9)
	assert.InDelta(t, 1024, tr.cells[11].phys, 1e-9)

	w := queuedMember("w", 0, 100, 10, 1)
	in = trajTestInput(100, w)
	in.blockSize, in.kvPhysical = 16, 0
	tr = buildTrajectory(in, nil, trajDefaultGrid)
	assert.InDelta(t, 112, tr.cells[0].phys, 1e-9)
}

// (e) q alone on an engine holding 5,000 shared tokens: logical prompt 3,000,
// prefill 1,000 tokens (2,000 a prefix hit), 3 tokens. Step 0 carries its
// prefill: 16 + 0.055 x 1,000 = 71 ms, 1,000 private tokens allocated. Steps
// 1-3 decode with logical KV 3,000 + t (the step-time law reads the whole
// context: 16 + 1e-5 x (3,000 + t) + 0.08 ms) and physical 1,000 + t. KV use is
// q's own physical KV times the step times over the physical pool, the same
// pool judgment D compares against; the shared base is in D's peak, not in
// q's use.
func TestTrajectoryPhysicalLossUsesTheSameUnits(t *testing.T) {
	in := trajTestInput(0)
	in.kvCapacity, in.kvPhysical = 600_000, 5000
	q := arrivalMember("q", 0, 3000, 3, 1000)
	v := judgeOn(in, q, physPrm(1000), trajDefaultGrid)
	step := func(t float64) float64 { return 16 + 1e-5*(3000+t) + 0.08 }
	want := (1000*71 + 1000*step(0) + 1001*step(1) + 1002*step(2)) / 600_000
	assert.InDelta(t, want, v.kvUse, 1e-12)
	assert.InDelta(t, 600_000, v.poolKv, 1e-9)
	assert.InDelta(t, 5000+1002, v.peakPhysKv, 1e-9)
}

// withArrival derives the physical trajectory with q exactly as a rebuild with
// q does (the residents' cells are reused, q's added).
func TestTrajectoryPhysicalIncrementalEqualsRebuild(t *testing.T) {
	mkQ := func() *trajMember {
		q := arrivalMember("q", 100, 3400, 0, 3000)
		q.prof = testLengths().forTier(25)
		return q
	}
	in := trajTestInput(11_000, trajProfileMembers()...)
	in.blockSize, in.kvPhysical = 16, 60_000
	base := buildTrajectory(in, nil, trajDefaultGrid)
	inc := base.withArrival(mkQ())
	in2 := trajTestInput(11_000, trajProfileMembers()...)
	in2.blockSize, in2.kvPhysical = 16, 60_000
	full := buildTrajectory(in2, mkQ(), trajDefaultGrid)
	require.Equal(t, len(full.cells), len(inc.cells))
	assert.InDelta(t, full.sharedBase, inc.sharedBase, 1e-9)
	for i := range full.cells {
		assert.InDelta(t, full.cells[i].phys, inc.cells[i].phys, 1e-6, "cell %d", i)
		assert.InDelta(t, full.qPhys[i], inc.qPhys[i], 1e-6, "cell %d", i)
	}
	assert.InDelta(t, full.physPeak(), inc.physPeak(), 1e-6)
}
