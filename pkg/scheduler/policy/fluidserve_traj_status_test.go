package policy

import (
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"llumnix/pkg/clock"
	"llumnix/pkg/cms"
	"llumnix/pkg/metrics"
	"llumnix/pkg/types"
)

// Tests for --fluidserve-traj-base-refresh=status (fluidserve_traj_status.go).

// trajClose is the comparison of a promoted trajectory with a rebuilt one:
// equal bits, or within 1e-9 relative (and 1e-9 absolute near zero, where a
// cell's prefill extra updated as withArrival does, old - new + new, can
// leave a residue the rebuild's fresh sum does not have). The two compute the
// same quantities with additions in a different order.
func trajClose(a, b float64) bool {
	if math.Float64bits(a) == math.Float64bits(b) {
		return true
	}
	if math.IsInf(a, 0) || math.IsInf(b, 0) || math.IsNaN(a) || math.IsNaN(b) {
		return false
	}
	d := math.Abs(a - b)
	return d <= 1e-9*math.Max(math.Abs(a), math.Abs(b)) || d <= 1e-9
}

// trajDiffs lists where two trajectories without q differ: every array the
// judgments read, members matched by id (the anonymous member's place in the
// order differs by design, see promote).
func trajDiffs(a, b *trajectory) []string { return trajDiffsOpt(a, b, true) }

// trajDiffsOpt is trajDiffs, comparing the members' build-time slacks only
// when slacks is set (the status mode re-reads them at each decision instead,
// trajLiveFor).
func trajDiffsOpt(a, b *trajectory, slacks bool) []string {
	var out []string
	add := func(format string, args ...any) {
		if len(out) < 20 {
			out = append(out, fmt.Sprintf(format, args...))
		}
	}
	fl := func(name string, x, y float64) {
		if !trajClose(x, y) {
			add("%s: %v vs %v", name, x, y)
		}
	}
	if a.unpredictable != b.unpredictable {
		add("unpredictable %v vs %v", a.unpredictable, b.unpredictable)
	}
	fl("baseTokens", a.baseTokens, b.baseTokens)
	fl("totalTokens", a.totalTokens, b.totalTokens)
	fl("sharedBase", a.sharedBase, b.sharedBase)
	fl("fNow", a.fNow(), b.fNow())
	if len(a.steps) != len(b.steps) {
		add("steps %d vs %d", len(a.steps), len(b.steps))
	} else {
		for k := range a.steps {
			fl(fmt.Sprintf("steps[%d].tokens", k), a.steps[k].tokens, b.steps[k].tokens)
			fl(fmt.Sprintf("steps[%d].extra", k), a.steps[k].extra, b.steps[k].extra)
		}
	}
	for k := 0; k <= len(a.steps); k++ {
		fl(fmt.Sprintf("D(%d)", k), a.D(k), b.D(k))
	}
	if len(a.cells) != len(b.cells) {
		add("cells %d vs %d", len(a.cells), len(b.cells))
		return out
	}
	for k := range a.cells {
		ca, cb := a.cells[k], b.cells[k]
		if ca.k0 != cb.k0 || ca.w != cb.w || ca.np != cb.np {
			add("cell %d layout %+v vs %+v", k, ca, cb)
		}
		fl(fmt.Sprintf("cells[%d].extra", k), ca.extra, cb.extra)
		fl(fmt.Sprintf("cells[%d].n", k), ca.n, cb.n)
		fl(fmt.Sprintf("cells[%d].kv", k), ca.kv, cb.kv)
		fl(fmt.Sprintf("cells[%d].phys", k), ca.phys, cb.phys)
		fl(fmt.Sprintf("cellMs[%d]", k), a.cellMs[k], b.cellMs[k])
		fl(fmt.Sprintf("cumMs[%d]", k), a.cumMs[k], b.cumMs[k])
	}
	if fmt.Sprint(a.classes) != fmt.Sprint(b.classes) {
		add("classes %v vs %v", a.classes, b.classes)
	} else {
		for k := range a.cells {
			for c := range a.classes {
				fl(fmt.Sprintf("notAlive[%d,%d]", k, c), a.notAliveAt(k, c), b.notAliveAt(k, c))
			}
		}
	}
	idx := func(t *trajectory) map[string]int {
		m := map[string]int{}
		for i, x := range t.members {
			m[x.id] = i
		}
		return m
	}
	ia, ib := idx(a), idx(b)
	if len(ia) != len(ib) || len(a.members) != len(b.members) {
		add("members %d vs %d", len(a.members), len(b.members))
		return out
	}
	for id, i := range ia {
		j, ok := ib[id]
		if !ok {
			add("member %s missing", id)
			continue
		}
		ma, mb := a.members[i], b.members[j]
		if ma.queued != mb.queued || ma.exact != mb.exact || ma.atEngine != mb.atEngine || ma.started != mb.started ||
			ma.j != mb.j || ma.nominalMs != mb.nominalMs || ma.anon != mb.anon {
			add("member %s kind differs", id)
		}
		fl(id+".tokens", ma.tokens, mb.tokens)
		if slacks {
			fl(id+".slackFirst", ma.slackFirstNow, mb.slackFirstNow)
			fl(id+".slackArrival", ma.slackArrivalNow, mb.slackArrivalNow)
		}
		if a.entry[i] != b.entry[j] {
			add("%s.entry %d vs %d", id, a.entry[i], b.entry[j])
		}
		fl(id+".entryMs", a.entryMs[i], b.entryMs[j])
		fl(id+".segS", a.segS[i], b.segS[j])
		fl(id+".segE", a.segE[i], b.segE[j])
		fl(id+".physP", a.physP[i], b.physP[j])
		fl(id+".physConst", a.physConst[i], b.physConst[j])
		fl(id+".physA0", a.physA0[i], b.physA0[j])
		fl(id+".physTail", a.physTail[i], b.physTail[j])
		ra, rb := a.rows[i], b.rows[j]
		if ra.from != rb.from || len(ra.s) != len(rb.s) {
			add("%s.row from %d/%d len %d/%d", id, ra.from, rb.from, len(ra.s), len(rb.s))
			continue
		}
		for k := range ra.s {
			fl(fmt.Sprintf("%s.row[%d].sw", id, k), ra.s[k].sw, rb.s[k].sw)
			fl(fmt.Sprintf("%s.row[%d].tmid", id, k), ra.s[k].tmid, rb.s[k].tmid)
		}
		if a.fast != nil && b.fast != nil {
			fl(id+".R", a.fast.r[i], b.fast.r[j])
		}
	}
	if a.fast != nil && b.fast != nil {
		fl("fast.nB", a.fast.nB, b.fast.nB)
		fl("fast.kvB", a.fast.kvB, b.fast.kvB)
		fl("fast.fB", a.fast.fB, b.fast.fB)
		if len(a.fast.sufKv) != len(b.fast.sufKv) {
			add("sufKv len")
		} else {
			for k := range a.fast.sufKv {
				fl(fmt.Sprintf("sufKv[%d]", k), a.fast.sufKv[k], b.fast.sufKv[k])
				fl(fmt.Sprintf("sufPhys[%d]", k), a.fast.sufPhys[k], b.fast.sufPhys[k])
			}
		}
	}
	return out
}

// trajVerdictDiffsApprox is trajVerdictDiff with float fields compared by
// trajClose.
func trajVerdictDiffsApprox(a, b *trajVerdict) []trajFieldDiff {
	var out []trajFieldDiff
	for _, d := range trajVerdictDiff(a, b) {
		x, ex := strconv.ParseFloat(d.slow, 64)
		y, ey := strconv.ParseFloat(d.fast, 64)
		if ex == nil && ey == nil && d.field != "judgedResidents" && d.field != "unachievable" &&
			d.field != "unachievableResidents" && d.field != "lateExcluded" && trajClose(x, y) {
			continue
		}
		out = append(out, d)
	}
	return out
}

func cloneMember(m *trajMember) *trajMember {
	c := *m
	return &c
}

// randomInFlight is a request placed since the status, as trajInputFor's
// in-flight branch makes it.
func randomInFlight(rng *rand.Rand, profs []*classProfile, id string) *trajMember {
	budgets := []float64{25, 33, 50, 75, 100, math.Inf(1), 0}
	m := &trajMember{id: id, count: 1, nominalMs: budgets[rng.Intn(len(budgets))],
		promptKv: float64(1 + rng.Intn(12000)), dispatchedMs: int64(1000 + rng.Intn(100)),
		privKnown: true, slackFirstNow: 0, slackArrivalNow: -1000 + 8000*rng.Float64()}
	m.tier = int(m.nominalMs)
	if rng.Intn(4) == 0 {
		m.oracle = 1 + rng.Intn(3000)
	} else {
		m.prof = profs[rng.Intn(len(profs))]
	}
	m.privPrompt = m.promptKv * rng.Float64()
	trajMakeInFlight(m, &liveRequest{chargedPrefill: m.privPrompt})
	switch rng.Intn(5) {
	case 0:
		// A placement of several chunks.
		m.tokens = float64(8192 + rng.Intn(30000))
		m.promptKv = m.tokens + float64(rng.Intn(1000))
		m.privPrompt = m.tokens
	case 1:
		// Its first token reported: decoding, its KV after the status
		// (trajInputFor's trajReportedInFlight branch).
		m.queued, m.exact, m.tokens = false, false, 0
		m.j = 1 + rng.Intn(500)
		m.kvAfterStatus = true
		m.slackFirstNow = -500 + 3000*rng.Float64()
	}
	return m
}

// Appending in-flight requests onto a base built at a status (promote for one
// still queued, appendDecoding for one whose first token has been reported)
// gives the trajectory a rebuild with those requests would give, on random
// instances of every resident kind, and the fast judgment on the promoted
// base gives the slow judgment's verdict on it bit for bit and the rebuilt
// base's verdict up to the order of additions.
func TestTrajPromoteEqualsRebuild(t *testing.T) {
	profs := trajFastProfiles(t)
	nCases := 1500
	if testing.Short() {
		nCases = 300
	}
	counts := map[string]int{}
	for seed := 0; seed < nCases; seed++ {
		rng := rand.New(rand.NewSource(int64(1_000_000 + seed)))
		n := []int{0, 1, 3, 10, 40, 120}[seed%6]
		c := randomTrajFastCase(rng, profs, n)
		base := buildTrajectory(c.in, nil, c.g)
		base.fast = newTrajFastBase(base)
		var placed []*trajMember
		for k := 0; k < 1+rng.Intn(3); k++ {
			placed = append(placed, randomInFlight(rng, profs, fmt.Sprintf("p%d", k)))
		}
		promoted := base
		for _, m := range placed {
			promoted = promoted.appendMember(cloneMember(m))
		}

		// The rebuild: the same input with the placements after every other
		// member that is not anonymous.
		var members, anon []*trajMember
		for _, m := range c.in.members {
			if m.anon {
				anon = append(anon, cloneMember(m))
			} else {
				members = append(members, cloneMember(m))
			}
		}
		for _, m := range placed {
			members = append(members, cloneMember(m))
		}
		in2 := *c.in
		in2.members = append(members, anon...)
		for i, m := range in2.members {
			m.idx = i
		}
		fresh := buildTrajectory(&in2, nil, c.g)
		fresh.fast = newTrajFastBase(fresh)

		if d := trajDiffs(promoted, fresh); len(d) > 0 {
			t.Fatalf("seed %d (members %d, placed %d, chunk %.0f, pending %.0f, grid %v): %v",
				seed, n, len(placed), c.in.chunk, c.in.pending, c.g, d)
		}

		// The fast judgment on the promoted base: bit-identical to the slow
		// one on it, and within float noise of the rebuilt base's.
		vp, _, ok := judgeFast(promoted.fast, c.q(), c.prm)
		require.True(t, ok)
		vs := judgeTrajectory(promoted, promoted.withArrival(c.q()), c.prm)
		if d := trajVerdictDiff(&vs, &vp); len(d) > 0 {
			t.Fatalf("seed %d: fast on the promoted base differs from slow on it: %+v", seed, d)
		}
		vr, _, _ := judgeFast(fresh.fast, c.q(), c.prm)
		if d := trajVerdictDiffsApprox(&vr, &vp); len(d) > 0 {
			t.Fatalf("seed %d: promoted verdict differs from the rebuilt one: %+v", seed, d)
		}

		if len(promoted.classes) > len(base.classes) {
			counts["newClass"]++
		}
		for _, m := range placed {
			if !m.queued {
				counts["decodingAppended"]++
				break
			}
		}
		if len(promoted.cells) > len(base.cells) {
			counts["cellsGrew"]++
		}
		if len(promoted.steps) > len(base.steps) {
			counts["stepsGrew"]++
		}
		if len(base.steps) > 0 && math.Mod(base.totalTokens, c.in.chunk) != 0 {
			counts["partialLastChunk"]++
		}
		if vp.failN {
			counts["failN"]++
		}
		if vp.feasible {
			counts["feasible"]++
		}
		if promoted.unpredictable {
			counts["unpredictable"]++
		}
	}
	t.Logf("%d random cases; coverage %v", nCases, counts)
	for _, name := range []string{"newClass", "cellsGrew", "stepsGrew", "partialLastChunk", "failN", "feasible",
		"unpredictable", "decodingAppended"} {
		assert.Positive(t, counts[name], "no random case reached %s", name)
	}
}

// statusTestPolicy is a deciding slack-now policy with the fast judgment and
// the given base refresh.
func statusTestPolicy(t testing.TB, refresh string, mutate func(*fluidserveConfig)) *fluidserveDispatchPolicy {
	return fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
		c.trajectory = true
		c.trajSlack = trajSlackNow
		c.trajPace = trajPaceNow
		c.trajDeadline = trajDeadlineArrival
		c.trajFast = trajFastOn
		c.trajBaseRefresh = refresh
		c.gateUtil = 1.0
		c.affinityMetric = affinityMetricCount
		if mutate != nil {
			mutate(c)
		}
	})
}

// counterWhere is the value of one counter series.
func counterWhere(t testing.TB, name string, labels map[string]string) float64 {
	t.Helper()
	fams, err := metrics.Registry().Gather()
	require.NoError(t, err)
	sum := 0.0
	for _, f := range fams {
		if f.GetName() != name {
			continue
		}
	next:
		for _, m := range f.GetMetric() {
			got := map[string]string{}
			for _, l := range m.GetLabel() {
				got[l.GetName()] = l.GetValue()
			}
			for k, v := range labels {
				if got[k] != v {
					continue next
				}
			}
			sum += m.GetCounter().GetValue()
		}
	}
	return sum
}

// Through trajInputFor: a base built at a status, then a flux of the same
// status with two more placements (registry records in flight in the CMS
// local account), promoted, equals the trajectory trajInputFor + buildTrajectory
// make from that flux. Counted as one build (first) and two promotions; a new
// status rebuilds (status) and a new instance count rebuilds (instances).
func TestTrajStatusPromotionMatchesTrajInputFor(t *testing.T) {
	resetProgressForTest(t)
	const now = int64(200_000)
	p := statusTestPolicy(t, trajBaseRefreshStatus, nil)
	inst := fmt.Sprintf("promo-%d", time.Now().UnixNano())
	mk := func(step int64, extra ...liveRequest) *instanceFlux {
		live := []liveRequest{
			liveWithBudget("d1", 50, 1200, 40, true, false, 5000, 300, 2000),
			liveWithBudget("d2", 100, 3000, 400, true, false, 10000, 1500, 4000),
			liveWithBudget("w1", 50, 900, 0, false, true, 5000, 0, 1500),
			liveWithBudget("a1", 100, 5000, 0, false, false, 10000, 0, 6000),
			liveWithBudget("x1", 50, 2000, 0, false, false, 5000, 0, 2500),
		}
		live = append(live, extra...)
		f := progressFlux(live...)
		f.id = inst
		f.stepID, f.statusTsMs, f.instances = step, now-300, 2
		f.enginePending, f.engineRunningPending = 7000, 5000
		f.blockSize = 16
		f.kvPhysical = 40_000
		f.inflight = map[string]bool{"x1": true}
		f.localPending = 2000 + 700 // x1's prompt + one request this registry does not know
		f.nEngine, f.kvEngine = 5, 1200+40+3000+400+5000+800
		for _, r := range extra {
			f.inflight[r.id] = true
			f.localPending += float64(r.promptTokens)
		}
		for i := range f.live {
			f.live[i].dispatchedMs = int64(i)
		}
		return f
	}
	x2 := liveWithBudget("x2", 25, 4000, 0, false, false, 3000, 0, 2900)
	x2.chargedPrefill = 3500.5
	x3 := liveWithBudget("x3", 100, 20_000, 0, false, false, 10000, 0, 9000)
	x3.chargedPrefill = 19_000

	builds0 := counterWhere(t, "scheduler_fluidserve_traj_base_builds_total", map[string]string{"instance": inst})
	b0, _ := p.trajBaseStatus(mk(100), now)
	f1 := mk(100, x2, x3)
	b1, ids := p.trajBaseStatus(f1, now)
	require.NotSame(t, b0, b1)
	assert.Len(t, ids, len(b1.members))
	fresh := buildTrajectory(p.trajInputFor(f1, now), nil, trajDefaultGrid)
	fresh.fast = newTrajFastBase(fresh)
	assert.Empty(t, trajDiffs(b1, fresh))
	for _, id := range []string{"x2", "x3"} {
		var m *trajMember
		for _, x := range b1.members {
			if x.id == id {
				m = x
			}
		}
		require.NotNil(t, m, id)
		assert.True(t, m.queued && m.exact, "%s promoted in flight", id)
	}
	assert.Equal(t, 1.0, counterWhere(t, "scheduler_fluidserve_traj_base_builds_total",
		map[string]string{"instance": inst, "cause": "first"})-0)
	assert.Equal(t, 2.0, counterWhere(t, "scheduler_fluidserve_traj_base_promotions_total",
		map[string]string{"instance": inst}))

	// The same flux again: nothing to do.
	b1b, _ := p.trajBaseStatus(f1, now+5)
	assert.Same(t, b1, b1b)
	// A new status: rebuilt.
	b2, _ := p.trajBaseStatus(mk(101, x2, x3), now+10)
	assert.NotSame(t, b1, b2)
	assert.Equal(t, 1.0, counterWhere(t, "scheduler_fluidserve_traj_base_builds_total",
		map[string]string{"instance": inst, "cause": "status"}))
	// Another instance count: rebuilt.
	f3 := mk(101, x2, x3)
	f3.instances = 3
	b3, _ := p.trajBaseStatus(f3, now+20)
	assert.NotSame(t, b2, b3)
	assert.Equal(t, 1.0, counterWhere(t, "scheduler_fluidserve_traj_base_builds_total",
		map[string]string{"instance": inst, "cause": "instances"}))
	assert.Equal(t, builds0+3, counterWhere(t, "scheduler_fluidserve_traj_base_builds_total",
		map[string]string{"instance": inst}))
}

// The in-flight tail under report progress: a placed request whose first
// token is reported before the next status leaves the prefill queue for the
// decode batch, and one whose completion notice arrives leaves the trajectory,
// each re-derived without a rebuild, and each time the base equals what
// trajInputFor + buildTrajectory make from the same flux at the same instant.
func TestTrajStatusTailFollowsReports(t *testing.T) {
	resetProgressForTest(t)
	const now = int64(400_000)
	p := statusTestPolicy(t, trajBaseRefreshStatus, func(c *fluidserveConfig) {
		c.progressSource = progressSourceReport
	})
	inst := fmt.Sprintf("tail-%d", time.Now().UnixNano())
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("d1", now-3000, 60)}})
	mk := func(extra ...liveRequest) *instanceFlux {
		live := []liveRequest{
			liveWithBudget("d1", 50, 1200, 40, true, false, 5000, 0, 0),
			liveWithBudget("w1", 100, 900, 0, false, true, 10000, 0, 0),
			liveWithBudget("x1", 50, 2000, 0, false, false, 5000, 0, 0),
		}
		live = append(live, extra...)
		f := progressFlux(live...)
		f.id = inst
		f.stepID, f.statusTsMs, f.instances = 300, now-400, 2
		f.enginePending = 900
		f.blockSize = 16
		f.kvPhysical = 30_000
		f.inflight = map[string]bool{"x1": true}
		f.localPending = 2000
		f.nEngine, f.kvEngine = 2, 1200+60+800
		for _, r := range extra {
			f.inflight[r.id] = true
			f.localPending += float64(r.promptTokens)
		}
		for i := range f.live {
			f.live[i].dispatchedMs = now - 1000 + int64(i)
			f.live[i].chargedPrefill = float64(f.live[i].promptTokens) - 100
			f.live[i].arrivalMs = now - 1500
		}
		return f
	}
	x2 := liveWithBudget("x2", 25, 4000, 0, false, false, 3000, 0, 0)
	x3 := liveWithBudget("x3", 100, 9000, 0, false, false, 10000, 0, 0)
	// check compares the status-mode base of flux f with the rebuild from
	// fTrue: the same flux, or (after a completion) the flux as it truly is.
	check := func(f, fTrue *instanceFlux, at int64, what string) *trajectory {
		t.Helper()
		b, ids := p.trajBaseStatus(f, at)
		require.Len(t, ids, len(b.members))
		for i, m := range b.members {
			require.Equal(t, m.id, ids[i])
		}
		fresh := buildTrajectory(p.trajInputFor(fTrue, at), nil, trajDefaultGrid)
		fresh.fast = newTrajFastBase(fresh)
		assert.Empty(t, trajDiffsOpt(b, fresh, false), what)
		// The slacks the decision reads: the refresh at this instant equals
		// the rebuild's.
		lv := p.trajLiveFor(f, b, ids, at)
		defer trajLiveRelease(lv)
		for i, m := range b.members {
			for _, fm := range fresh.members {
				if fm.id == m.id {
					assert.False(t, lv.done[i], what)
					assert.Equal(t, fm.slackFirstNow, lv.first[i], "%s: %s rule-2b slack", what, m.id)
					assert.Equal(t, fm.slackArrivalNow, lv.arrival[i], "%s: %s rule-2a slack", what, m.id)
				}
			}
		}
		return b
	}
	member := func(b *trajectory, id string) *trajMember {
		for _, m := range b.members {
			if m.id == id {
				return m
			}
		}
		return nil
	}
	rebuilds := func() float64 {
		return counterWhere(t, "scheduler_fluidserve_traj_base_tail_rebuilds_total", map[string]string{"instance": inst})
	}

	f0 := mk()
	check(f0, f0, now, "at the build")
	f1 := mk(x2, x3)
	b := check(f1, f1, now+5, "two placements appended")
	assert.True(t, member(b, "x2").queued && member(b, "x3").queued)
	assert.Equal(t, 0.0, rebuilds())

	// x1 (in flight at the build) and x2 (placed since) get their first token.
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("x1", now+10, 3),
		report("x2", now+12, 1)}})
	b = check(f1, f1, now+20, "x1 and x2 started")
	for _, id := range []string{"x1", "x2"} {
		m := member(b, id)
		require.NotNil(t, m, id)
		assert.False(t, m.queued, "%s left the queue", id)
		assert.True(t, m.kvAfterStatus, id)
	}
	assert.True(t, member(b, "x3").queued, "x3 still queued")
	assert.Equal(t, 1.0, rebuilds())

	// x2 completes. The status mode drops it; a rebuild from the same flux
	// would keep its whole prompt queued as an unknown in-flight request
	// (the CMS local account still lists it until the next status), so the
	// reference is the flux without that stale entry.
	CompleteRequest("x2")
	fTrue := mk(x2, x3)
	delete(fTrue.inflight, "x2")
	fTrue.localPending -= float64(x2.promptTokens)
	b = check(f1, fTrue, now+30, "x2 completed")
	assert.Nil(t, member(b, "x2"))
	assert.Equal(t, 2.0, rebuilds())

	// Nothing changed: the same base.
	b2, _ := p.trajBaseStatus(f1, now+40)
	assert.Same(t, b, b2)
	assert.Equal(t, 1.0, counterWhere(t, "scheduler_fluidserve_traj_base_builds_total",
		map[string]string{"instance": inst}), "one build in all")
}

// Research ticket B8 between statuses: a resident whose completion notice
// arrives after the base was built stops being judged at the next decision,
// without a rebuild, and its slack is re-read at the decision instant from
// its progress report.
func TestTrajStatusCompletionBetweenStatusesStopsBlocking(t *testing.T) {
	for _, refresh := range []string{trajBaseRefreshEvent, trajBaseRefreshStatus} {
		t.Run(refresh, func(t *testing.T) {
			resetProgressForTest(t)
			const now = int64(300_000)
			p := statusTestPolicy(t, refresh, func(c *fluidserveConfig) {
				c.progressSource = progressSourceReport
				c.trajDeadline = trajDeadlineFirst
			})
			// d decodes 10 tokens after a first token at now - 500 with a
			// 50 ms budget: slack 0 now, so any prefill q adds fails
			// judgment N's prefill condition for it.
			ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("d", now-500, 10)}})
			f := progressFlux(liveWithBudget("d", 50, 1000, 10, true, false, 5000, 0, 0))
			f.id = "b8-" + refresh
			f.stepID, f.statusTsMs, f.instances = 7, now-100, 1
			f.kvPhysical = 2000
			f.kvCapacity = 600_000
			prm := trajParams{slack: trajSlackNow, deadline: trajDeadlineFirst, pace: trajPaceNow,
				ttftMs: 60_000, prefillRaw: 6000}
			newQ := func() *trajMember {
				q := arrivalMember("q", 100, 6000, 0, 6000)
				q.prof = testLengths().forTier(100)
				return q
			}
			judge := func(at int64) (trajVerdict, *trajectory) {
				base, lv := p.trajDecisionBase(f, at)
				defer trajLiveRelease(lv)
				fb := base.fast
				require.NotNil(t, fb)
				v, _, ok := judgeFastLive(fb, newQ(), prm, lv)
				require.True(t, ok)
				// The slow path on the same refresh agrees bit for bit.
				view := base.withLive(lv)
				vs := judgeTrajectory(view, view.withArrival(newQ()), prm)
				require.Empty(t, trajVerdictDiff(&vs, &v))
				if lv != nil {
					for i, m := range base.members {
						if m.id == "d" && !lv.done[i] {
							assert.InDelta(t, float64(now-at), lv.first[i], 1e-9,
								"slack re-read at the decision instant")
						}
					}
				}
				return v, base
			}
			v, b1 := judge(now)
			require.True(t, v.failN, "the resident at zero slack refuses q's prefill")
			assert.Equal(t, "d", v.bindN)
			assert.Equal(t, 1, v.judgedResidents)

			CompleteRequest("d")
			v2, b2 := judge(now + 10)
			assert.False(t, v2.failN, "a completed resident no longer refuses arrivals")
			assert.Equal(t, 0, v2.judgedResidents)
			if refresh == trajBaseRefreshStatus {
				assert.Same(t, b1, b2, "status mode: no rebuild between statuses")
			} else {
				assert.NotSame(t, b1, b2, "event mode: the completion changed the tracker and rebuilt")
			}
		})
	}
}

// addLocalAccount records a placement in the view's CMS local account, as the
// CMS does on dispatch: in flight until a status shows it.
func addLocalAccount(v *instanceViewScheduling, id string, prompt int) {
	if v.cmsView.RequestLocalAccount == nil {
		v.cmsView.RequestLocalAccount = map[string]*cms.RequestLocalAccount{}
	}
	v.cmsView.RequestLocalAccount[id] = &cms.RequestLocalAccount{NumTokens: int32(prompt),
		NumUncomputedTokens: int32(prompt)}
	v.cmsView.NumUncomputedTokensInflightDispatchPrefillRequests += int32(prompt)
}

// Through the whole decision path (registry, flux, selector): with placements
// between statuses and one new status, the event and status refreshes route
// the same requests to the same instances; the status refresh builds once
// per instance and status and promotes each placement, the event refresh
// builds after every placement.
func TestTrajStatusDecisionPath(t *testing.T) {
	resetProgressForTest(t)
	chosen := map[string][]string{}
	builds := map[string]float64{}
	promotions := map[string]float64{}
	// Simulated time, the same in both runs: the decisions read the clock
	// (waits, slacks), so wall-clock time would make the two runs differ.
	simMs := int64(2_000_000_000)
	t.Cleanup(func() { clock.Set(nil) })
	for _, refresh := range []string{trajBaseRefreshEvent, trajBaseRefreshStatus} {
		simMs = 2_000_000_000
		clock.Set(func() time.Time { return time.UnixMilli(simMs) })
		p := statusTestPolicy(t, refresh, nil)
		now := nowMillis()
		tag := fmt.Sprintf("%s-%d", refresh, time.Now().UnixNano())
		ids := []string{"X" + tag, "Y" + tag, "Z" + tag}
		views := map[string]*instanceViewScheduling{
			ids[0]: fsView(fsViewOpts{id: ids[0], decodeReqs: 5, decodeTokens: 5420, usedGpu: 6000, stepID: 5000,
				pendingPre: 3000}),
			ids[1]: fsView(fsViewOpts{id: ids[1], decodeReqs: 14, decodeTokens: 14140, usedGpu: 15000, stepID: 5000}),
			ids[2]: fsView(fsViewOpts{id: ids[2], decodeReqs: 2, decodeTokens: 2000, usedGpu: 2500, stepID: 5000,
				pendingPre: 20000}),
		}
		fill(p, ids[0], 50, 1000, 1, 5000-381, now)
		fill(p, ids[0], 100, 1000, 4, 4989, now)
		fill(p, ids[1], 50, 1000, 10, 4989, now)
		fill(p, ids[1], 100, 1000, 4, 4989, now)
		fill(p, ids[2], 25, 4000, 2, 4999, now)
		b0, pr0 := 0.0, 0.0
		for _, id := range ids {
			b0 += counterWhere(t, "scheduler_fluidserve_traj_base_builds_total", map[string]string{"instance": id})
			pr0 += counterWhere(t, "scheduler_fluidserve_traj_base_promotions_total", map[string]string{"instance": id})
		}
		for i, tier := range []int{50, 100, 25, 50, 100, 50, 25, 100, 50, 50} {
			if i == 5 {
				// A new status on every instance.
				for _, v := range views {
					v.cmsView.Status.StepId++
				}
			}
			simMs += 5
			prompt := 500 + 700*i
			rid := fmt.Sprintf("q%d-%s", i, tag)
			got := decide(p, fsRequest(rid, tier, 5000, prompt), views)
			id := ""
			if got != nil {
				id = got.GetInstanceId()
				addLocalAccount(views[id], rid, prompt)
			}
			chosen[refresh] = append(chosen[refresh], id[:min(1, len(id))])
		}
		for _, id := range ids {
			builds[refresh] += counterWhere(t, "scheduler_fluidserve_traj_base_builds_total",
				map[string]string{"instance": id})
			promotions[refresh] += counterWhere(t, "scheduler_fluidserve_traj_base_promotions_total",
				map[string]string{"instance": id})
		}
		builds[refresh] -= b0
		promotions[refresh] -= pr0
	}
	t.Logf("choices %v builds %v promotions %v", chosen, builds, promotions)
	assert.Equal(t, chosen[trajBaseRefreshEvent], chosen[trajBaseRefreshStatus])
	placed := 0
	for _, c := range chosen[trajBaseRefreshStatus] {
		if c != "" {
			placed++
		}
	}
	require.Positive(t, placed)
	assert.Positive(t, builds[trajBaseRefreshStatus])
	assert.LessOrEqual(t, builds[trajBaseRefreshStatus], 6.0, "at most three instances x two statuses")
	assert.Equal(t, 0.0, promotions[trajBaseRefreshEvent])
	assert.Positive(t, promotions[trajBaseRefreshStatus])
	assert.Greater(t, builds[trajBaseRefreshEvent], builds[trajBaseRefreshStatus])
}

func TestTrajBaseRefreshConfigIsValidated(t *testing.T) {
	c := fluidserveConfig{}
	require.NoError(t, normaliseTrajConfig(&c))
	assert.Equal(t, trajBaseRefreshEvent, c.trajBaseRefresh, "event by default")
	ok := fluidserveConfig{trajBaseRefresh: trajBaseRefreshStatus, trajFast: trajFastOn, trajSlack: trajSlackNow,
		trajPace: trajPaceNow}
	assert.NoError(t, normaliseTrajConfig(&ok))
	ok = fluidserveConfig{trajBaseRefresh: trajBaseRefreshStatus, trajFast: trajFastVerify, trajSlack: trajSlackNow,
		trajPace: trajPaceNow}
	assert.NoError(t, normaliseTrajConfig(&ok))
	for _, bad := range []fluidserveConfig{
		{trajBaseRefresh: "sometimes"},
		{trajBaseRefresh: trajBaseRefreshStatus, trajFast: trajFastOff, trajSlack: trajSlackNow, trajPace: trajPaceNow},
		{trajBaseRefresh: trajBaseRefreshStatus, trajSlack: trajSlackNow, trajPace: trajPaceNow},
		{trajBaseRefresh: trajBaseRefreshStatus, trajFast: trajFastOn, trajSlack: trajSlackMerged,
			trajPace: trajPaceNow},
		{trajBaseRefresh: trajBaseRefreshStatus, trajFast: trajFastOn},
	} {
		b := bad
		assert.Error(t, normaliseTrajConfig(&b), "%+v", bad)
	}
}

// --- benchmark -----------------------------------------------------------------

// BenchmarkTrajDecisionPath runs the whole decision path (registry, flux,
// selector, trajectory judgment) on I instances with n decoding residents
// each, under simulated time: 200 decisions per second (one op = one
// decision, each placed), one engine status per instance every 500 ms
// (staggered), and a progress report for every resident every 100 ms (the
// tokens its class's per-token budget allows in 100 ms, so residents stay on
// pace and the instances keep admitting). Each placement completes the oldest resident on its instance,
// so the resident count stays near n. Reports ns per decision, and per
// decision the base builds, placements appended (promotions), tail
// re-derivations and the share of decisions that placed the request; logs
// the candidates' refusals by judgment.
func BenchmarkTrajDecisionPath(b *testing.B) {
	for _, sz := range []struct{ inst, n int }{{8, 300}, {32, 1000}} {
		for _, refresh := range []string{trajBaseRefreshEvent, trajBaseRefreshStatus} {
			b.Run(fmt.Sprintf("I=%d,n=%d,refresh=%s", sz.inst, sz.n, refresh), func(b *testing.B) {
				benchTrajDecisionPath(b, sz.inst, sz.n, refresh)
			})
		}
	}
}

func benchTrajDecisionPath(b *testing.B, nInst, n int, refresh string) {
	globalResidency.reset()
	globalProgress.reset()
	b.Cleanup(func() {
		globalResidency.reset()
		globalProgress.reset()
		clock.Set(nil)
	})
	simMs := int64(1_000_000_000)
	clock.Set(func() time.Time { return time.UnixMilli(simMs) })
	p := statusTestPolicy(b, refresh, func(c *fluidserveConfig) {
		c.progressSource = progressSourceReport
	})
	p.registry.exactResidency = true
	p.registry.exactProgress = true
	p.registry.progressReport = true
	rng := rand.New(rand.NewSource(int64(nInst*100000 + n)))
	tag := fmt.Sprintf("%s-%d", refresh, time.Now().UnixNano())
	tiers := []int{50, 100, 25}
	type resident struct {
		id    string
		first int64
		tok   int64
		tier  int
	}
	residents := make([][]resident, nInst)
	views := map[string]*instanceViewScheduling{}
	ids := make([]string, nInst)
	step := make([]int32, nInst)
	for i := 0; i < nInst; i++ {
		ids[i] = fmt.Sprintf("I%d-%s", i, tag)
		step[i] = 10_000
		views[ids[i]] = fsView(fsViewOpts{id: ids[i], decodeReqs: int32(n), decodeTokens: int32(n * 1500),
			usedGpu: int32(n * 1200), totalGpu: int32(n * 4000), stepID: step[i]})
		for k := 0; k < n; k++ {
			id := fmt.Sprintf("%s-r%d", ids[i], k)
			tier := tiers[k%3]
			p.registry.noteArrival(id, 0, simMs-20_000)
			p.registry.onDispatch(ids[i], id, tier, 500+rng.Intn(2000), 8192, 9_000, simMs-20_000, 0,
				float64(500+rng.Intn(1500)), 0)
			p.registry.noteTtftBudget(ids[i], id, 5000)
			Residency().Place(id, ids[i], tier)
			first := simMs - 20_000 + int64(200+rng.Intn(800))        // dispatched 20 s ago
			tok := (simMs-first)/int64(tier) + int64(40+rng.Intn(80)) // on pace, 1 to 12 s ahead
			residents[i] = append(residents[i], resident{id, first, tok, tier})
		}
	}
	const decisionMs, reportMs, statusMs = 5, 100, 500
	reportAll := func() {
		var reps []types.ProgressReport
		for i := range residents {
			for k := range residents[i] {
				r := &residents[i][k]
				if r.first > simMs {
					continue
				}
				// On pace: one report interval's worth of tokens at the
				// class's per-token budget.
				r.tok += int64(reportMs / r.tier)
				reps = append(reps, types.ProgressReport{Id: r.id, FirstTokenMs: r.first, Tokens: r.tok})
			}
		}
		ApplyProgress(&types.ProgressNotice{Reports: reps})
	}
	reportAll()
	refusal0 := map[string]float64{}
	for _, j := range []string{"N", "C", "D", "stock", "unpredictable"} {
		refusal0[j] = counterWhere(b, "scheduler_fluidserve_traj_refusals_total", map[string]string{"judgment": j})
	}
	placed := 0
	builds0 := counterWhere(b, "scheduler_fluidserve_traj_base_builds_total", nil)
	prom0 := counterWhere(b, "scheduler_fluidserve_traj_base_promotions_total", nil)
	tail0 := counterWhere(b, "scheduler_fluidserve_traj_base_tail_rebuilds_total", nil)
	b.ResetTimer()
	for op := 0; op < b.N; op++ {
		simMs += decisionMs
		b.StopTimer()
		if simMs%reportMs < decisionMs {
			reportAll()
		}
		for i := range ids {
			// Instance i's statuses at offsets i x 500 / I within each 500 ms.
			if (simMs+int64(i*statusMs/nInst))%statusMs < decisionMs {
				views[ids[i]].cmsView.Status.StepId += 25
				views[ids[i]].cmsView.Status.TimestampMs = simMs
				views[ids[i]].cmsView.RequestLocalAccount = nil
				views[ids[i]].cmsView.NumUncomputedTokensInflightDispatchPrefillRequests = 0
			}
		}
		rid := fmt.Sprintf("q%d-%s", op, tag)
		tier := tiers[op%3]
		prompt := 300 + rng.Intn(3000)
		p.registry.noteArrival(rid, 0, simMs)
		req := fsRequest(rid, tier, 5000, prompt)
		b.StartTimer()
		got := decide(p, req, views)
		b.StopTimer()
		if got != nil {
			placed++
			k := 0
			for k = range ids {
				if ids[k] == got.GetInstanceId() {
					break
				}
			}
			addLocalAccount(views[ids[k]], rid, prompt)
			Residency().Place(rid, ids[k], tier)
			// The oldest resident there completes; the placement replaces it.
			if len(residents[k]) > 0 {
				CompleteRequest(residents[k][0].id)
				residents[k] = residents[k][1:]
			}
			residents[k] = append(residents[k], resident{rid, simMs + 300, 1, tier})
		}
		b.StartTimer()
	}
	b.StopTimer()
	builds := counterWhere(b, "scheduler_fluidserve_traj_base_builds_total", nil) - builds0
	prom := counterWhere(b, "scheduler_fluidserve_traj_base_promotions_total", nil) - prom0
	b.ReportMetric(builds/float64(b.N), "builds/decision")
	b.ReportMetric(prom/float64(b.N), "promotions/decision")
	b.ReportMetric((counterWhere(b, "scheduler_fluidserve_traj_base_tail_rebuilds_total", nil)-tail0)/float64(b.N),
		"tailrebuilds/decision")
	b.ReportMetric(float64(placed)/float64(b.N), "placed/decision")
	ref := map[string]float64{}
	for j, v := range refusal0 {
		ref[j] = counterWhere(b, "scheduler_fluidserve_traj_refusals_total", map[string]string{"judgment": j}) - v
	}
	binds := map[string]float64{}
	for _, k := range []string{"decoding", "queued_unstarted", "preempted", "q"} {
		for _, c := range []string{"prefill", "pace"} {
			binds[k+"/"+c] = counterWhere(b, "scheduler_fluidserve_traj_n_bind_total",
				map[string]string{"kind": k, "cond": c})
		}
	}
	b.Logf("%d decisions, %d placed; candidate refusals by judgment %v; judgment N bound by (cumulative) %v",
		b.N, placed, ref, binds)
}
