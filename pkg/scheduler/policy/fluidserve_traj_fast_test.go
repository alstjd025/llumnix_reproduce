package policy

import (
	"fmt"
	"math"
	"math/rand"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"llumnix/pkg/metrics"
)

// Tests for the fast slack-now judgment (fluidserve_traj_fast.go): it must give
// the verdict of withArrival + judgeTrajectory bit for bit.

// trajFastProfiles returns the length profiles the random instances draw from:
// the two hand-made test classes and, when the repository has them, the
// measured profiles of the deployed models (grids up to 8,192 tokens, uneven
// spacing).
func trajFastProfiles(t testing.TB) []*classProfile {
	out := append([]*classProfile(nil), testProfile().Classes...)
	paths, _ := filepath.Glob("../../../deploy/profiling/*/fluidserve.json")
	for _, p := range paths {
		prof, _, err := readFluidserveProfile(p)
		if err != nil {
			t.Logf("skipping %s: %v", p, err)
			continue
		}
		out = append(out, prof.Classes...)
	}
	return out
}

type trajFastCase struct {
	in  *trajInput
	q   func() *trajMember // a fresh q per path (prepare caches on it)
	prm trajParams
	g   trajGrid
}

// randomTrajFastCase draws one instance, one arriving request and one set of
// judgment parameters. Every resident kind the registry produces is drawn:
// decoding, queued not started, preempted (queued, started), in flight (exact),
// at the engine, and the anonymous remainder (with a request count or as
// count-less KV); oracle lengths and profile survival; budgets that are judged,
// infinite (not judged) or absent.
func randomTrajFastCase(rng *rand.Rand, profs []*classProfile, nMembers int) trajFastCase {
	chunks := []float64{8192, 8192, 2048, 512, 256}
	chunk := chunks[rng.Intn(len(chunks))]
	budgets := []float64{25, 50, 75, 100, math.Inf(1), 0}
	prof := func() *classProfile { return profs[rng.Intn(len(profs))] }
	slack := func() float64 {
		switch rng.Intn(8) {
		case 0:
			return math.Inf(1)
		case 1:
			return 0
		default:
			return -4000 + 12000*rng.Float64()
		}
	}
	var members []*trajMember
	for i := 0; i < nMembers; i++ {
		m := &trajMember{id: fmt.Sprintf("m%d", i), count: 1,
			nominalMs:    budgets[rng.Intn(len(budgets))],
			promptKv:     float64(1 + rng.Intn(12000)),
			dispatchedMs: int64(rng.Intn(1000)),
		}
		m.tier = int(m.nominalMs)
		if math.IsInf(m.nominalMs, 0) {
			m.tier = 999
		}
		if rng.Intn(4) == 0 {
			m.oracle = 1 + rng.Intn(3000)
		} else {
			m.prof = prof()
		}
		m.slackFirstNow, m.slackArrivalNow = slack(), slack()
		if rng.Intn(3) > 0 {
			m.privKnown = true
			m.privPrompt = m.promptKv * rng.Float64()
		}
		m.kvAfterStatus = rng.Intn(6) == 0
		switch rng.Intn(6) {
		case 0, 1: // decoding
			m.j = rng.Intn(2000)
		case 2: // queued, not started
			m.queued = true
			m.weight = m.promptKv
		case 3: // preempted
			m.queued, m.started = true, true
			m.j = 1 + rng.Intn(1000)
			m.weight = m.promptKv + float64(m.j)
		case 4: // in flight
			m.queued, m.exact = true, true
			m.tokens = math.Max(1, math.Ceil(m.promptKv*rng.Float64()))
		case 5: // at the engine
			m.queued, m.atEngine = true, true
			m.weight = m.promptKv
		}
		members = append(members, m)
	}
	if rng.Intn(2) == 0 {
		a := &trajMember{id: "(anon)", anon: true, prof: prof(),
			slackFirstNow: math.Inf(1), slackArrivalNow: math.Inf(1)}
		if rng.Intn(3) == 0 {
			a.constKv = float64(rng.Intn(50000))
		} else {
			a.count = float64(1 + rng.Intn(5))
			a.promptKv = float64(rng.Intn(8000))
		}
		members = append(members, a)
	}

	// The queued prefill: none, an exact multiple of the chunk, or anything.
	var pending float64
	switch rng.Intn(4) {
	case 0:
		pending = 0
	case 1:
		pending = chunk * float64(rng.Intn(6))
	default:
		pending = float64(rng.Intn(int(chunk) * 8))
	}
	in := trajTestInput(pending, members...)
	in.chunk = chunk
	in.corr = 0.8 + 0.5*rng.Float64()
	in.pendingRunning = pending * rng.Float64()
	if rng.Intn(3) == 0 {
		in.hiddenRunning = in.pendingRunning * rng.Float64()
	}
	in.blockSize = []float64{0, 1, 16}[rng.Intn(3)]
	switch rng.Intn(4) {
	case 0:
		in.kvCapacity = 0
	case 1:
		in.kvCapacity = 20_000 + 200_000*rng.Float64() // small: judgment D refuses
	default:
		in.kvCapacity = 600_000 + 1_000_000*rng.Float64()
	}
	in.kvPhysical = 100_000 * rng.Float64()
	if rng.Intn(10) == 0 {
		// A prefill table that cannot answer above some size: unpredictable.
		lim := float64(1 + rng.Intn(int(chunk)))
		in.preMs = func(tok float64) float64 {
			if tok > lim {
				return math.Inf(1)
			}
			return trajTestPre(tok)
		}
	}

	// q's prefill tokens: one token, fitting in the queue's last partial
	// chunk, ending exactly at a chunk boundary, or several chunks.
	exactTok := 0.0
	for _, m := range members {
		if m.queued && m.exact {
			exactTok += m.tokens
		}
	}
	total := pending + exactTok
	room := chunk*math.Ceil(total/chunk) - total
	var qTok float64
	switch rng.Intn(5) {
	case 0:
		qTok = 1
	case 1:
		if room >= 1 {
			qTok = math.Max(1, math.Floor(room*rng.Float64()))
		} else {
			qTok = 1 + float64(rng.Intn(int(chunk)))
		}
	case 2:
		qTok = room + chunk*float64(rng.Intn(3))
		if qTok < 1 {
			qTok = chunk
		}
	default:
		qTok = 1 + float64(rng.Intn(int(chunk)*5))
	}
	qNominal := budgets[rng.Intn(len(budgets))]
	qOracle := 0
	var qProf *classProfile
	if rng.Intn(4) == 0 {
		qOracle = 1 + rng.Intn(3000)
	} else {
		qProf = prof()
	}
	qSlack := slack()
	qPrompt := int(qTok) + rng.Intn(4000)
	newQ := func() *trajMember {
		q := arrivalMember("q", qNominal, qPrompt, qOracle, qTok)
		q.prof = qProf
		q.tier = 7
		q.slackArrivalNow = qSlack
		return q
	}
	prm := trajParams{
		slack:        trajSlackNow,
		deadline:     []string{trajDeadlineArrival, trajDeadlineFirst}[rng.Intn(2)],
		pace:         trajPaceNow,
		waitedMs:     float64(rng.Intn(3000)),
		ttftMs:       []float64{0, 2000, 10000, 60000}[rng.Intn(4)],
		isE2E:        rng.Intn(8) == 0,
		delayBoundMs: 300 * rng.Float64(),
		prefillRaw:   qTok * (0.5 + rng.Float64()),
	}
	g := trajDefaultGrid
	if rng.Intn(4) == 0 {
		// A small fine region puts the prefill segment, and q's entry, inside
		// coarse cells.
		g = trajGrid{fine: 1 + rng.Intn(8), coarse: 2 + rng.Intn(15)}
	}
	return trajFastCase{in: in, q: newQ, prm: prm, g: g}
}

// trajFastCheck judges one case both ways and returns the differing fields.
func trajFastCheck(t *testing.T, c trajFastCase) []trajFieldDiff {
	t.Helper()
	base := buildTrajectory(c.in, nil, c.g)
	tq := base.withArrival(c.q())
	vs := judgeTrajectory(base, tq, c.prm)
	vf, info, ok := judgeFast(newTrajFastBase(base), c.q(), c.prm)
	require.True(t, ok)
	diffs := trajVerdictDiff(&vs, &vf)
	want := trajInfoOf(tq)
	if math.Float64bits(want.prefillTotal) != math.Float64bits(info.prefillTotal) {
		diffs = append(diffs, trajFieldDiff{"info.prefillTotal", fmt.Sprint(want.prefillTotal),
			fmt.Sprint(info.prefillTotal)})
	}
	if want.steps != info.steps || want.cells != info.cells {
		diffs = append(diffs, trajFieldDiff{"info.steps/cells", fmt.Sprint(want.steps, want.cells),
			fmt.Sprint(info.steps, info.cells)})
	}
	return diffs
}

func TestTrajFastEqualsSlow(t *testing.T) {
	profs := trajFastProfiles(t)
	nCases := 6000
	if testing.Short() {
		nCases = 600
	}
	counts := map[string]int{}
	for seed := 0; seed < nCases; seed++ {
		rng := rand.New(rand.NewSource(int64(seed)))
		n := []int{0, 1, 3, 10, 40, 120}[seed%6]
		c := randomTrajFastCase(rng, profs, n)
		diffs := trajFastCheck(t, c)
		if len(diffs) > 0 {
			t.Fatalf("seed %d (members %d, chunk %.0f, pending %.0f, grid %v): %+v",
				seed, n, c.in.chunk, c.in.pending, c.g, diffs)
		}
		// What the cases covered, so that a generator change that stops
		// reaching a branch shows up.
		base := buildTrajectory(c.in, nil, c.g)
		vf, _, _ := judgeFast(newTrajFastBase(base), c.q(), c.prm)
		for name, on := range map[string]bool{
			"feasible": vf.feasible, "failN": vf.failN, "failC": vf.failC, "failD": vf.failD,
			"failStock": vf.failStock, "unpredictable": vf.unpredictable, "bBaseFail": vf.bBaseFail,
			"qUnachievable": vf.qUnachievable, "residentUnachievable": vf.unachievableResidents > 0,
			"bindN=q": vf.bindNKind == "q", "cond=prefill": vf.bindNCond == "prefill",
			"cond=pace": vf.bindNCond == "pace", "gateUse>0": vf.gateUse > 0, "kvUse>0": vf.kvUse > 0,
			"emptyQueue": len(base.steps) == 0, "partialLastChunk": len(base.steps) > 0 &&
				math.Mod(base.totalTokens, c.in.chunk) != 0,
			"qEntry>256": base.stepsFor(base.totalTokens+c.q().tokens) > 256,
		} {
			if on {
				counts[name]++
			}
		}
	}
	t.Logf("%d random cases, all bit-identical; coverage %v", nCases, counts)
	for _, name := range []string{"feasible", "failN", "failC", "failD", "failStock", "unpredictable",
		"bBaseFail", "qUnachievable", "residentUnachievable", "bindN=q", "cond=prefill", "cond=pace",
		"gateUse>0", "kvUse>0", "emptyQueue", "partialLastChunk", "qEntry>256"} {
		assert.Positive(t, counts[name], "no random case reached %s", name)
	}
}

// The hand-built instances of the incremental-equals-rebuild test, under
// slack-now.
func TestTrajFastEqualsSlowOnTheProfileMembers(t *testing.T) {
	for _, g := range []trajGrid{trajDefaultGrid, {fine: 1 << 20, coarse: 1}} {
		for _, pending := range []float64{11_000, 16_384, 0} {
			for _, qTokens := range []float64{1, 700, 5384, 12_000, 40_000} {
				for _, dl := range []string{trajDeadlineFirst, trajDeadlineArrival} {
					in := trajTestInput(pending, trajProfileMembers()...)
					newQ := func() *trajMember {
						q := arrivalMember("q", 100, int(qTokens)+500, 0, qTokens)
						q.prof = testLengths().forTier(25)
						q.slackArrivalNow = 9000
						return q
					}
					c := trajFastCase{in: in, q: newQ, g: g, prm: trajParams{slack: trajSlackNow, deadline: dl,
						ttftMs: 10_000, waitedMs: 500, prefillRaw: qTokens}}
					assert.Empty(t, trajFastCheck(t, c), "grid %v pending %.0f q %.0f %s", g, pending, qTokens, dl)
				}
			}
		}
	}
}

// The fast path declines what it does not cover, and the caller judges slow.
func TestTrajFastDeclines(t *testing.T) {
	in := trajTestInput(0, trajProfileMembers()...)
	fb := newTrajFastBase(buildTrajectory(in, nil, trajDefaultGrid))
	q := arrivalMember("q", 50, 100, 10, 100)
	for _, prm := range []trajParams{
		{slack: trajSlackMerged, pace: trajPaceNow},
		{slack: trajSlackPrefill},
		{slack: trajSlackNow, pace: trajPaceNow, trace: true},
	} {
		_, _, ok := judgeFast(fb, q, prm)
		assert.False(t, ok, "%+v", prm)
	}
}

// survivalAtHalf returns survivalAtF's float at every half-integer of the
// grid and at other arguments (which fall back).
func TestSurvivalHalfTableEqualsInterpolation(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, c := range trajFastProfiles(t) {
		last := c.Grid[len(c.Grid)-1]
		for h := -2; h <= 2*last+4; h++ {
			x := float64(h) / 2
			require.Equal(t, math.Float64bits(survivalAtF(c, x)), math.Float64bits(survivalAtHalf(c, x)),
				"%s at %v", c.Name, x)
		}
		for i := 0; i < 2000; i++ {
			x := float64(last+10) * rng.Float64()
			require.Equal(t, math.Float64bits(survivalAtF(c, x)), math.Float64bits(survivalAtHalf(c, x)),
				"%s at %v", c.Name, x)
		}
		// (survivalAtF itself does not accept NaN.)
		for _, x := range []float64{math.Inf(1), math.Inf(-1), math.Copysign(0, -1), 1e300} {
			require.Equal(t, math.Float64bits(survivalAtF(c, x)), math.Float64bits(survivalAtHalf(c, x)),
				"%s at %v", c.Name, x)
		}
	}
	// No grid: no table, and survivalAtF's answer.
	empty := &classProfile{}
	assert.Equal(t, 0.0, survivalAtHalf(empty, 3))
}

// --- benchmark ---------------------------------------------------------------

// trajFastBenchInstance is an instance with n residents in the shape of the
// deployed mix: most decoding, some queued, measured profiles, the 8,192-token
// chunk.
func trajFastBenchInstance(b *testing.B, n int) (*trajectory, func() *trajMember, trajParams) {
	profs := trajFastProfiles(b)
	rng := rand.New(rand.NewSource(int64(n)))
	var members []*trajMember
	budgets := []float64{50, 75, 100}
	for i := 0; i < n; i++ {
		m := &trajMember{id: fmt.Sprintf("m%d", i), count: 1, nominalMs: budgets[i%3],
			promptKv: float64(500 + rng.Intn(8000)), prof: profs[rng.Intn(len(profs))],
			slackFirstNow: 2000 * rng.Float64(), slackArrivalNow: 2000 * rng.Float64(),
			dispatchedMs: int64(i)}
		m.tier = int(m.nominalMs)
		if i%10 == 0 {
			m.queued, m.weight = true, m.promptKv
		} else {
			m.j = rng.Intn(1500)
		}
		members = append(members, m)
	}
	in := trajTestInput(20_000, members...)
	in.blockSize = 16
	in.kvCapacity = 2_000_000
	base := buildTrajectory(in, nil, trajDefaultGrid)
	newQ := func() *trajMember {
		q := arrivalMember("q", 50, 3000, 0, 2500)
		q.prof = profs[0]
		q.slackArrivalNow = 4000
		return q
	}
	prm := trajParams{slack: trajSlackNow, deadline: trajDeadlineArrival, pace: trajPaceNow,
		ttftMs: 10_000, waitedMs: 100, prefillRaw: 2500}
	return base, newQ, prm
}

func BenchmarkTrajJudgeSlow(b *testing.B) {
	for _, n := range []int{100, 300, 1000} {
		b.Run(fmt.Sprintf("residents=%d", n), func(b *testing.B) {
			base, newQ, prm := trajFastBenchInstance(b, n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = judgeTrajectory(base, base.withArrival(newQ()), prm)
			}
		})
	}
}

func BenchmarkTrajJudgeFast(b *testing.B) {
	for _, n := range []int{100, 300, 1000} {
		b.Run(fmt.Sprintf("residents=%d", n), func(b *testing.B) {
			base, newQ, prm := trajFastBenchInstance(b, n)
			fb := newTrajFastBase(base)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, _, _ = judgeFast(fb, newQ(), prm)
			}
		})
	}
}

// BenchmarkTrajFastBase is the per-base precomputation, paid once per
// trajectory without q.
func BenchmarkTrajFastBase(b *testing.B) {
	for _, n := range []int{100, 300, 1000} {
		b.Run(fmt.Sprintf("residents=%d", n), func(b *testing.B) {
			base, _, _ := trajFastBenchInstance(b, n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = newTrajFastBase(base)
			}
		})
	}
}

// trajCounterSum is the sum of a counter's series in the metrics registry.
func trajCounterSum(t *testing.T, name string) float64 {
	t.Helper()
	fams, err := metrics.Registry().Gather()
	require.NoError(t, err)
	sum := 0.0
	for _, f := range fams {
		if f.GetName() != name {
			continue
		}
		for _, m := range f.GetMetric() {
			sum += m.GetCounter().GetValue()
		}
	}
	return sum
}

// Through the whole decision path (registry, flux, selector): the three
// settings of --fluidserve-traj-fast route the same requests to the same
// instances, and verify finds no differing field.
func TestTrajFastDecisionPath(t *testing.T) {
	chosen := map[string][]string{}
	for _, mode := range []string{trajFastOff, trajFastOn, trajFastVerify} {
		p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
			c.trajectory = true
			c.trajSlack = trajSlackNow
			c.trajPace = trajPaceNow
			c.trajDeadline = trajDeadlineArrival
			c.trajFast = mode
			c.gateUtil = 1.0
			c.affinityMetric = affinityMetricCount
		})
		now := nowMillis()
		views := map[string]*instanceViewScheduling{
			"X": fsView(fsViewOpts{id: "X", decodeReqs: 5, decodeTokens: 5420, usedGpu: 6000, stepID: 5000,
				pendingPre: 3000}),
			"Y": fsView(fsViewOpts{id: "Y", decodeReqs: 14, decodeTokens: 14140, usedGpu: 15000, stepID: 5000}),
			"Z": fsView(fsViewOpts{id: "Z", decodeReqs: 2, decodeTokens: 2000, usedGpu: 2500, stepID: 5000,
				pendingPre: 20000}),
		}
		fill(p, "X", 50, 1000, 1, 5000-381, now)
		fill(p, "X", 100, 1000, 4, 4989, now)
		fill(p, "Y", 50, 1000, 10, 4989, now)
		fill(p, "Y", 100, 1000, 4, 4989, now)
		fill(p, "Z", 25, 4000, 2, 4999, now)
		before := trajCounterSum(t, "scheduler_fluidserve_traj_fast_mismatch_total")
		verified := trajCounterSum(t, "scheduler_fluidserve_traj_fast_verified_total")
		for i, tier := range []int{50, 100, 25, 50, 100, 50, 25, 100} {
			got := decide(p, fsRequest(fmt.Sprintf("q%d", i), tier, 5000, 500+700*i), views)
			id := ""
			if got != nil {
				id = got.GetInstanceId()
			}
			chosen[mode] = append(chosen[mode], id)
		}
		if mode == trajFastVerify {
			assert.Equal(t, before, trajCounterSum(t, "scheduler_fluidserve_traj_fast_mismatch_total"))
			assert.Greater(t, trajCounterSum(t, "scheduler_fluidserve_traj_fast_verified_total"), verified,
				"verify compared the two paths")
		}
	}
	t.Logf("choices %v", chosen)
	assert.Equal(t, chosen[trajFastOff], chosen[trajFastOn])
	assert.Equal(t, chosen[trajFastOff], chosen[trajFastVerify])
}

func TestTrajFastConfigIsValidated(t *testing.T) {
	c := fluidserveConfig{}
	require.NoError(t, normaliseTrajConfig(&c))
	assert.Equal(t, trajFastOff, c.trajFast, "off by default")
	for _, ok := range []string{trajFastOff, trajFastOn, trajFastVerify} {
		c := fluidserveConfig{trajFast: ok}
		assert.NoError(t, normaliseTrajConfig(&c), ok)
	}
	c = fluidserveConfig{trajFast: "yes"}
	assert.Error(t, normaliseTrajConfig(&c))
}

// BenchmarkTrajBaseBuild is the trajectory without q itself (buildTrajectory),
// paid once per flux, i.e. after every placement on the instance; the fast
// judgment does not change it.
func BenchmarkTrajBaseBuild(b *testing.B) {
	for _, n := range []int{100, 300, 1000} {
		b.Run(fmt.Sprintf("residents=%d", n), func(b *testing.B) {
			base, _, _ := trajFastBenchInstance(b, n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = buildTrajectory(base.in, nil, trajDefaultGrid)
			}
		})
	}
}
