package policy

import (
	"math"
	"sort"
	"sync"

	"llumnix/pkg/metrics"
)

// --fluidserve-traj-base-refresh=status (research ticket C13, 2026-12-13): the
// trajectory without the arriving request is rebuilt once per engine status
// of the instance, not once per placement and progress report.
//
// Why. Profiled on the 8B model with eight instances (slack-now, before the
// fast judgment), 87 % of the policy's decision time was the base trajectory
// (trajBaseOf: buildTrajectory and trajInputFor), and the garbage collector
// spent about as much CPU again on what the builds allocated. The base was
// rebuilt on almost every decision for every instance, for two reasons: under
// --fluidserve-progress-source=report any progress report anywhere (a first
// token, a token count, a completion: hundreds per second) changed the
// tracker's GLOBAL version and dropped every instance's cached base; and every
// placement made a new flux (the flux cache key includes the registry's
// dispatch version), hence a new trajSlot and a new build. A build costs about
// 1.6, 5.3 and 13 ms at 100, 300 and 1,000 residents, so a fleet deciding 200
// times a second saturated the decision lock.
//
// What. The trajectory has a slow-changing part and a fast-changing part.
//
//   - Slow (the core): who of the requests the engine status covers is queued
//     and where, each one's entry step, decode row and survival, the expected
//     logical and physical KV curves, the per-class alive table, the anonymous
//     remainder, the step-time coefficients. Rebuilt (trajInputFor and
//     buildTrajectory, the event mode's build) only when the instance's
//     engine status changes (StepId or status timestamp), when the instance
//     count changes, or on first use.
//   - The in-flight tail: the requests dispatched since the status (in flight
//     at the build, and every placement since). The queue order puts them
//     after everything the engine holds, so each is appended to the core
//     exactly as a rebuild would place it (trajectory.promote: what
//     withArrival and judgeFast compute for an arriving request, made
//     permanent). Their state changes within one status interval -- a
//     placement's first token typically arrives before the next status -- so
//     at each decision the tail is checked against the progress and residency
//     trackers (one lock acquisition each for the whole tail), and when a tail
//     request's first token has been reported (it leaves the queue for the
//     decode batch, as trajInputFor's trajReportedInFlight branch reads it) or
//     its completion notice has arrived (it leaves the trajectory), the tail
//     is re-derived on the core (trajReplay; scheduler_fluidserve_traj_base_
//     tail_rebuilds_total{instance}).
//   - Fast: each judged resident's slack and whether its completion notice has
//     arrived are re-read at every decision (trajLiveFor), under one lock
//     acquisition of each tracker, and handed to the fast judgment
//     (judgeFastLive) without touching the shared trajectory.
//
// Rebuild work then follows the status rate (about two per second per
// instance) and not the arrival or decision rate; per decision the work is
// O(residents) for the refresh plus the fast judgment's O(residents + the
// arriving request's cells x classes), plus O(tail x cells x classes) when the
// tail changed.
//
// What is stale between two statuses, at most one status interval (0.5 s):
//
//   - for a request the status covers (not in the tail): its structural kind
//     (queued, preempted, at the engine, decoding), entry step, decode row
//     (its survival from the j it had at the build) and KV, and its share of
//     the engine's queued-prefill figure. A request waiting at the status
//     whose first token is reported after it stays queued until the next
//     status. A queued request that has not started has slack 0 at its first
//     token under rule 2b by definition, so its judgment does not depend on
//     the refresh anyway;
//   - a completed request the status covers is not judged, but its decode
//     load and KV stay in the curves (and in f_now) until the next rebuild,
//     the conservative direction;
//   - a started tail request keeps the j its first report carried;
//   - the step-time coefficients (the per-instance latency correction) are
//     read at the build.
//
// One difference from a rebuild that is not staleness: a completed tail
// request leaves the trajectory, while a rebuild from the same flux would
// keep its whole prompt queued as an in-flight request the registry does not
// know, because the CMS local account lists it until the next status
// (trajInputFor's "rest" of the local account).
//
// The slacks themselves are not stale: they are recomputed at the decision
// instant (report mode: from the reported first-token time and token count,
// as trajProgressOf does; estimate mode: the registry's values of the current
// flux, as trajInputFor would read them).

const (
	trajBaseRefreshEvent  = "event"
	trajBaseRefreshStatus = "status"
)

// trajBaseState is one instance's base trajectory under the status mode.
//
// The base is kept in two parts. core is built at the status from every
// resident except the in-flight ones (dispatched since the status, which the
// engine's figures do not contain), and tail lists the in-flight requests in
// dispatch order: those in flight at the build and those placed since. base
// is core with the tail appended (trajReplay), each tail request as a rebuild
// would place it now: queued at its exact prefill tokens while no first token
// has been reported, decoding (outside the queue, its KV appearing after the
// status) once one has, absent once its completion notice has arrived. These
// are the requests whose state changes fastest between two statuses (a
// placement's first token typically arrives within one status interval), and
// the queue order puts them last, so re-deriving them costs only the tail.
type trajBaseState struct {
	mu sync.Mutex
	// base is core with the tail appended. A change replaces it with a new
	// trajectory (copy on write for everything a concurrent reader can see),
	// so a decision may keep reading the pointer it got.
	base *trajectory
	// ids is base's member ids in member order (aligned with base.members;
	// the anonymous member's id included).
	ids []string
	// core and coreIDs: the trajectory of the last build without the tail.
	core    *trajectory
	coreIDs []string
	tail    []trajTailEntry
	// have: every request id of the live view at the build and every request
	// added to the tail since (not to be added again).
	have map[string]bool
	// The engine status and instance count base was built at, and when.
	stepID, statusTsMs int64
	instances          int
	buildMs            int64
	// lastFlux is the flux whose live view was last scanned for placements;
	// a flux is immutable once built, so it is scanned once.
	lastFlux *instanceFlux
}

// The state of one tail request.
const (
	trajTailQueued  = iota // no first token reported: queued in flight
	trajTailStarted        // first token reported: decoding, KV after the status
	trajTailDone           // completion notice arrived: not a member
)

// trajTailEntry is one in-flight request of the tail.
type trajTailEntry struct {
	r     liveRequest
	state int
	// pg is the request's progress as read when its state last changed: for a
	// started request its j and slacks (the slacks are re-read at every
	// decision anyway, trajLiveFor; j stays as of that read until the next
	// status, like every decoding resident's).
	pg trajProgress
}

// trajStateOf returns the instance's status-mode state, creating it on first
// use.
func (p *fluidserveDispatchPolicy) trajStateOf(id string) *trajBaseState {
	p.trajStMu.Lock()
	defer p.trajStMu.Unlock()
	if p.trajSt == nil {
		p.trajSt = map[string]*trajBaseState{}
	}
	st := p.trajSt[id]
	if st == nil {
		st = &trajBaseState{}
		p.trajSt[id] = st
	}
	return st
}

// trajDecisionBase is the base trajectory a decision judges one candidate
// against, and under the status mode the decision's refresh of the residents'
// slacks and completions (nil under the event mode). The caller releases lv
// with trajLiveRelease once the candidate is judged.
func (p *fluidserveDispatchPolicy) trajDecisionBase(f *instanceFlux, nowMs int64) (*trajectory, *trajLive) {
	if p.cfg.trajBaseRefresh != trajBaseRefreshStatus {
		return p.trajBaseOf(f, nowMs), nil
	}
	base, ids := p.trajBaseStatus(f, nowMs)
	return base, p.trajLiveFor(f, base, ids, nowMs)
}

// trajBaseStatus returns the instance's base trajectory under the status
// mode, rebuilding it, appending placements to it or re-deriving its tail as
// needed, with its member ids in order.
func (p *fluidserveDispatchPolicy) trajBaseStatus(f *instanceFlux, nowMs int64) (*trajectory, []string) {
	st := p.trajStateOf(f.id)
	st.mu.Lock()
	defer st.mu.Unlock()
	cause := ""
	switch {
	case st.base == nil:
		cause = "first"
	case f.statusTsMs < st.statusTsMs || (f.statusTsMs == st.statusTsMs && f.stepID < st.stepID):
		// A flux from an older status than the base (a decision that started
		// before the newer status was read): the base is newer than anything
		// it could add, so it is used as it is.
		p.trajNoteBaseUse(f.id, nowMs, st.buildMs)
		n := len(st.base.members)
		return st.base, st.ids[:n:n]
	case f.stepID != st.stepID || f.statusTsMs != st.statusTsMs:
		cause = "status"
	case f.instances != st.instances:
		cause = "instances"
	}
	if cause != "" {
		p.trajBuildStatusBase(st, f, nowMs, cause)
	} else {
		p.trajNoteBaseUse(f.id, nowMs, st.buildMs)
		appended := 0
		inOrder := true
		if st.lastFlux != f {
			st.lastFlux = f
			appended, inOrder = p.trajAddPlacements(st, f, nowMs)
		}
		changed := p.trajTailUpdate(st, f.id, nowMs)
		switch {
		case changed || !inOrder:
			p.trajReplay(st)
			trajCounter("scheduler_fluidserve_traj_base_tail_rebuilds_total", "instance", f.id).Inc()
		case appended > 0:
			// New placements behind every member, none started: appended
			// to the base as it is.
			for _, e := range st.tail[len(st.tail)-appended:] {
				if e.state == trajTailDone {
					continue
				}
				st.base = st.base.appendMember(p.trajTailMember(&e))
				st.ids = append(st.ids, e.r.id)
			}
		}
	}
	n := len(st.base.members)
	return st.base, st.ids[:n:n]
}

// trajBuildStatusBase rebuilds st at f's status: the core from every member
// trajInputFor makes except the in-flight ones, and the tail from those.
func (p *fluidserveDispatchPolicy) trajBuildStatusBase(st *trajBaseState, f *instanceFlux, nowMs int64,
	cause string) {
	in := p.trajInputFor(f, nowMs)
	tailIDs := map[string]bool{}
	core := in.members[:0:0]
	for _, m := range in.members {
		if !m.anon && f.inflight[m.id] {
			tailIDs[m.id] = true
			continue
		}
		core = append(core, m)
	}
	in.members = core
	for i, m := range in.members {
		m.idx = i
	}
	st.core = p.trajBuildFrom(f, in, cause)
	st.coreIDs = make([]string, len(st.core.members))
	for i, m := range st.core.members {
		st.coreIDs[i] = m.id
	}
	st.have = make(map[string]bool, len(f.live))
	st.tail = st.tail[:0:0]
	for i := range f.live {
		r := &f.live[i]
		// A request trajInputFor left out (completion notice already
		// arrived) is never added later either.
		st.have[r.id] = true
		if tailIDs[r.id] {
			st.tail = append(st.tail, trajTailEntry{r: *r})
		}
	}
	trajSortTail(st.tail)
	p.trajTailInit(st.tail, f.id, nowMs)
	p.trajTailUpdate(st, f.id, nowMs)
	p.trajReplay(st)
	st.stepID, st.statusTsMs, st.instances, st.buildMs = f.stepID, f.statusTsMs, f.instances, nowMs
	st.lastFlux = f
	// The gauges and the forecast record read the base as a rebuild would
	// make it (with the in-flight requests).
	trajBuildGauges(f.id, st.base)
	p.trajForecastNote(f, st.base)
}

// trajSortTail orders tail requests as trajInputFor orders in-flight members:
// dispatch time, then id.
func trajSortTail(tail []trajTailEntry) {
	sort.SliceStable(tail, func(a, b int) bool {
		if tail[a].r.dispatchedMs != tail[b].r.dispatchedMs {
			return tail[a].r.dispatchedMs < tail[b].r.dispatchedMs
		}
		return tail[a].r.id < tail[b].r.id
	})
}

// trajTailInit sets each new tail entry's queued progress (trajProgressWith
// on its current record, as trajInputFor reads it).
func (p *fluidserveDispatchPolicy) trajTailInit(tail []trajTailEntry, instance string, nowMs int64) {
	if len(tail) == 0 {
		return
	}
	ids := make([]string, len(tail))
	for k := range tail {
		ids[k] = tail[k].r.id
	}
	recs := make([]progressRecord, len(ids))
	recOK := make([]bool, len(ids))
	have := Progress().getMany(ids, recs, recOK) > 0
	tally := &trajTally{}
	defer tally.flush()
	for k := range tail {
		tail[k].state = trajTailQueued
		tail[k].pg = p.trajProgressWith(instance, &tail[k].r, nowMs, have, recs[k], recOK[k], tally)
	}
}

// trajTailUpdate moves tail requests whose completion notice has arrived to
// done, and, under --fluidserve-progress-source=report, those whose first
// token has been reported from queued to started (reading their progress
// then). Reports whether any state changed. One acquisition of each tracker's
// lock for the whole tail.
func (p *fluidserveDispatchPolicy) trajTailUpdate(st *trajBaseState, instance string, nowMs int64) bool {
	if len(st.tail) == 0 {
		return false
	}
	ids := make([]string, len(st.tail))
	for k := range st.tail {
		ids[k] = st.tail[k].r.id
	}
	completed := make([]bool, len(ids))
	Residency().CompletedMany(ids, completed)
	report := p.cfg.progressSource == progressSourceReport
	var recs []progressRecord
	var recOK []bool
	have := false
	if report {
		recs = make([]progressRecord, len(ids))
		recOK = make([]bool, len(ids))
		have = Progress().getMany(ids, recs, recOK) > 0
	}
	changed := false
	var tally *trajTally
	for k := range st.tail {
		e := &st.tail[k]
		if e.state == trajTailDone {
			continue
		}
		if completed[k] {
			e.state = trajTailDone
			changed = true
			continue
		}
		if e.state == trajTailQueued && have && recOK[k] && recs[k].firstTokenMs > 0 {
			if tally == nil {
				tally = &trajTally{}
				defer tally.flush()
			}
			e.pg = p.trajProgressWith(instance, &e.r, nowMs, have, recs[k], recOK[k], tally)
			e.state = trajTailStarted
			changed = true
		}
	}
	return changed
}

// trajTailMember is the trajectory member of one tail request in its current
// state (not done): trajInputFor's in-flight branch when queued, its
// trajReportedInFlight branch (decoding, KV after the status) when started.
func (p *fluidserveDispatchPolicy) trajTailMember(e *trajTailEntry) *trajMember {
	m := p.trajMemberOf(&e.r, e.pg)
	if e.state == trajTailStarted {
		m.kvAfterStatus = true
		return m
	}
	trajMakeInFlight(m, &e.r)
	return m
}

// trajReplay sets st.base to st.core with every tail request that is not done
// appended in tail order.
func (p *fluidserveDispatchPolicy) trajReplay(st *trajBaseState) {
	b := st.core
	ids := make([]string, len(st.coreIDs), len(st.coreIDs)+len(st.tail))
	copy(ids, st.coreIDs)
	for k := range st.tail {
		e := &st.tail[k]
		if e.state == trajTailDone {
			continue
		}
		b = b.appendMember(p.trajTailMember(e))
		ids = append(ids, e.r.id)
	}
	st.base, st.ids = b, ids
}

// trajNoteBaseUse records one use of a cached base and its age, as the event
// mode does (scheduler_fluidserve_traj_base_{uses,age_ms}_total{instance}).
func (p *fluidserveDispatchPolicy) trajNoteBaseUse(id string, nowMs, buildMs int64) {
	trajCounter("scheduler_fluidserve_traj_base_uses_total", "instance", id).Inc()
	if age := nowMs - buildMs; age > 0 {
		trajCounter("scheduler_fluidserve_traj_base_age_ms_total", "instance", id).Add(int(age))
	}
}

// trajAddPlacements adds to the tail every request of f's live view that st
// has not seen, in dispatch order: the placements made on the instance since
// the base was built (scheduler_fluidserve_traj_base_promotions_total
// {instance}). Returns how many were added and whether they all sort after
// the existing tail (otherwise the base must be replayed).
func (p *fluidserveDispatchPolicy) trajAddPlacements(st *trajBaseState, f *instanceFlux, nowMs int64) (int, bool) {
	var placed []trajTailEntry
	for i := range f.live {
		if !st.have[f.live[i].id] {
			st.have[f.live[i].id] = true
			placed = append(placed, trajTailEntry{r: f.live[i]})
		}
	}
	if len(placed) == 0 {
		return 0, true
	}
	trajSortTail(placed)
	p.trajTailInit(placed, f.id, nowMs)
	inOrder := true
	if n := len(st.tail); n > 0 {
		last, first := st.tail[n-1].r, placed[0].r
		if first.dispatchedMs < last.dispatchedMs || (first.dispatchedMs == last.dispatchedMs && first.id < last.id) {
			inOrder = false
		}
	}
	st.tail = append(st.tail, placed...)
	if !inOrder {
		trajSortTail(st.tail)
	}
	trajCounter("scheduler_fluidserve_traj_base_promotions_total", "instance", f.id).Add(len(placed))
	return len(placed), inOrder
}

// appendMember is promote for an in-flight queued member and appendDecoding
// for a decoding one.
func (b *trajectory) appendMember(m *trajMember) *trajectory {
	if m.queued {
		return b.promote(m)
	}
	return b.appendDecoding(m)
}

// appendDecoding returns the trajectory b with m appended as a decoding
// member (entry step 0, not in the prefill queue): a tail request whose first
// token has been reported. As buildTrajectory reads such a member
// (trajReportedInFlight: kvAfterStatus, so not part of the engine's physical
// figure and not subtracted from it): its row from step 0 with physical base
// private prompt + j, its class's alive column, the times and the fast
// precomputation. The steps and the suffix sums are b's (m adds no prefill).
// Copy on write as promote.
func (b *trajectory) appendDecoding(m *trajMember) *trajectory {
	m.prepare()
	i := len(b.members)
	m.idx = i
	t := &trajectory{
		in: b.in, g: b.g,
		members:       append(b.members, m),
		baseTokens:    b.baseTokens,
		totalTokens:   b.totalTokens,
		unpredictable: b.unpredictable,
		sharedBase:    b.sharedBase,
		classes:       b.classes, notAlive: b.notAlive,
		steps: b.steps, suffix: b.suffix,
	}
	life := m.lifeSteps()
	end := life
	if end > trajMaxSteps {
		end = trajMaxSteps
	}
	t.cells = append([]trajCell(nil), b.cells...)
	t.ensureCells(end)
	priv := privatePrompt(m)
	t.entry = append(b.entry, 0)
	t.segS = append(b.segS, 0)
	t.segE = append(b.segE, 0)
	t.physP = append(b.physP, priv)
	t.physConst = append(b.physConst, 0)
	t.physA0 = append(b.physA0, 0)
	t.physTail = append(b.physTail, 0)
	t.rows = append(b.rows, t.contribute(m, 0, life, priv+float64(m.j), 0, nil))
	t.addClassOf(b, i)
	t.computeTimes()
	if b.fast != nil {
		t.fast = b.fast.promoted(t, i)
	}
	return t
}

// addClassOf updates t's alive table (inherited from b) for member i, the
// member appended last (buildClasses): its class column multiplied by its
// probability of not being alive, after every other member's, with a new
// column when its budget is a new class. The table is copied.
func (t *trajectory) addClassOf(b *trajectory, i int) {
	m := t.members[i]
	if m.anon || !(m.nominalMs > 0) || math.IsInf(m.nominalMs, 0) {
		return
	}
	nc := len(b.classes)
	c := sort.SearchFloat64s(b.classes, m.nominalMs)
	ncNew := nc
	if c == nc || b.classes[c] != m.nominalMs {
		ncNew = nc + 1
		t.classes = make([]float64, 0, ncNew)
		t.classes = append(t.classes, b.classes[:c]...)
		t.classes = append(t.classes, m.nominalMs)
		t.classes = append(t.classes, b.classes[c:]...)
	}
	t.notAlive = make([]float64, len(t.cells)*ncNew)
	for k := range t.notAlive {
		t.notAlive[k] = 1
	}
	if nc > 0 {
		oldCells := len(b.notAlive) / nc
		for idx := 0; idx < oldCells && idx < len(t.cells); idx++ {
			for oc := 0; oc < nc; oc++ {
				to := oc
				if ncNew > nc && oc >= c {
					to = oc + 1
				}
				t.notAlive[idx*ncNew+to] = b.notAlive[idx*nc+oc]
			}
		}
	}
	t.mulNotAlive(i, c, ncNew)
}

// promote returns the trajectory b (without q) with m appended to the prefill
// queue as an in-flight member after every member b holds: m.queued, m.exact,
// m.j = 0, prefill tokens m.tokens (trajMakeInFlight). It is the trajectory
// buildTrajectory would build from b's input with m added after the other
// in-flight members, up to the order of floating-point additions:
//
//   - the queue: m's segment is [b.totalTokens, b.totalTokens + tokens), its
//     entry step stepsFor of the segment's end; the prefill steps from the
//     one m's first tokens share with the queue's last partial chunk onwards
//     are recomputed as withArrival does, with the same per-cell extra
//     updates (a rebuild sums each cell's extras afresh, so the cells' extras
//     can differ in the last bits);
//   - m's decode row, logical KV and physical KV (contribute and physPrefill
//     with a0 = 0 and tail = full, which is buildPhysical's reading of an
//     exact queued member: it holds no KV at the status, so the shared base
//     and the anonymous remainder's share are unchanged);
//   - the per-class alive table: m's class column multiplied by m's
//     probability of not being alive, cell by cell, after every other member's
//     (the rebuild's order, since m is the last member that is not
//     anonymous), with a new column when m's budget is a new class;
//   - the cell and entry times and the prefill suffix sums (computeTimes,
//     finishSuffix);
//   - the fast judgment's precomputation: the residents' R_x are unchanged
//     (m is behind all of them), m's R is appended, its terms are added to
//     f_now's running sums after every other member's, and the suffix peaks
//     are recomputed.
//
// One deviation in member ORDER: a rebuild puts the anonymous remainder after
// every queued member and a started tail request (appendDecoding) among the
// decoding members, while the base appends the tail after the anonymous
// member in dispatch order. The anonymous member is never judged and never in
// the alive table; the order among judged members decides only which member
// a refusal names first (bindN), not the verdict; the sums over all members
// (f_now, the cells' n, kv, phys, the alive products) add the same terms in a
// different order.
//
// Copy on write: the cells, steps, alive table, times and suffix are new
// slices; the per-member slices are appended to, which is safe because a
// state promotes only its latest base (under its lock), so no other
// trajectory has elements past b's lengths in the same backing arrays, and
// readers of b never read past them.
func (b *trajectory) promote(m *trajMember) *trajectory {
	m.prepare()
	in := b.in
	i := len(b.members)
	m.idx = i
	tok := math.Max(0, m.tokens)
	t := &trajectory{
		in: b.in, g: b.g,
		members:       append(b.members, m),
		baseTokens:    b.baseTokens + tok,
		unpredictable: b.unpredictable,
		sharedBase:    b.sharedBase,
		classes:       b.classes, notAlive: b.notAlive,
	}
	t.totalTokens = t.baseTokens
	segS := b.totalTokens
	segE := segS + tok
	entry := t.stepsFor(segE)

	// The prefill steps, as withArrival.
	t.cells = append([]trajCell(nil), b.cells...)
	t.steps = append([]trajStep(nil), b.steps...)
	chunk := in.chunk
	nOld, nNew := len(b.steps), t.stepsFor(t.totalTokens)
	first := int(math.Floor(b.totalTokens/chunk + 1e-9))
	if first > nOld {
		first = nOld
	}
	for k := first; k < nNew; k++ {
		stepTok := math.Min(chunk, t.totalTokens-float64(k)*chunk)
		ex := t.extraFor(stepTok)
		if k < nOld {
			t.cells[t.g.cellOf(k)].extra += ex - t.steps[k].extra
			t.steps[k] = trajStep{tokens: stepTok, extra: ex}
			continue
		}
		t.steps = append(t.steps, trajStep{tokens: stepTok, extra: ex})
		t.ensureCells(k + 1)
		c := &t.cells[t.g.cellOf(k)]
		c.np++
		c.extra += ex
	}
	life := m.lifeSteps()
	end := entry + life
	if end > trajMaxSteps {
		end = trajMaxSteps
	}
	t.ensureCells(end)

	// m's physical parameters (buildPhysical for an exact queued member), its
	// decode row and its KV.
	priv := privatePrompt(m)
	full := priv + float64(m.j)
	t.entry = append(b.entry, entry)
	t.segS = append(b.segS, segS)
	t.segE = append(b.segE, segE)
	t.physP = append(b.physP, priv)
	t.physConst = append(b.physConst, 0)
	t.physA0 = append(b.physA0, 0)
	t.physTail = append(b.physTail, full)
	t.rows = append(b.rows, t.contribute(m, entry, life, full, 0, nil))
	t.physPrefill(segS, segE, full, 0, full, entry, nil)

	// The alive table (buildClasses).
	t.addClassOf(b, i)

	t.computeTimes()
	t.finishSuffix()
	if b.fast != nil {
		t.fast = b.fast.promoted(t, i)
	}
	return t
}

// promoted is the fast judgment's precomputation of t, which is fb.b with
// member i appended (trajectory.promote).
func (fb *trajFastBase) promoted(t *trajectory, i int) *trajFastBase {
	m := t.members[i]
	in := t.in
	nb := &trajFastBase{b: t}
	// trajectory.fNow's accumulation, m's term after every other member's.
	nb.nB = fb.nB + m.count
	nb.kvB = fb.kvB + (m.count*(m.promptKv+float64(m.j)) + m.constKv)
	r := 0.0
	if judged(m) {
		row := t.rows[i]
		for k, s := range row.s {
			if s.sw <= 0 {
				continue
			}
			r += s.sw * float64(t.cells[row.from+k].w)
		}
	}
	nb.r = append(fb.r, r)
	nb.fB = in.corr * (in.c0 + in.cKv*nb.kvB + in.cN*nb.nB)
	nb.sufKv, nb.sufPhys = trajSuffixPeaks(t)
	return nb
}

// --- the decision's refresh ----------------------------------------------------

// trajLive is one decision's refresh of a base trajectory's members, aligned
// with base.members: first and arrival are each member's slacks now (rule 2b
// and rule 2a), done whether its completion notice has arrived (such a
// member is not judged).
type trajLive struct {
	first, arrival []float64
	done           []bool
	// Scratch for the bulk progress read.
	recs  []progressRecord
	recOK []bool
}

var trajLivePool = sync.Pool{New: func() any { return &trajLive{} }}

func trajLiveGet(n int) *trajLive {
	lv := trajLivePool.Get().(*trajLive)
	if cap(lv.first) < n {
		lv.first = make([]float64, n)
		lv.arrival = make([]float64, n)
		lv.done = make([]bool, n)
		lv.recs = make([]progressRecord, n)
		lv.recOK = make([]bool, n)
	}
	lv.first, lv.arrival, lv.done = lv.first[:n], lv.arrival[:n], lv.done[:n]
	lv.recs, lv.recOK = lv.recs[:n], lv.recOK[:n]
	return lv
}

// trajLiveRelease returns lv to the pool; nil is ignored. lv must not be read
// afterwards (the verify mode's copy, withLive, holds values, not lv).
func trajLiveRelease(lv *trajLive) {
	if lv != nil {
		trajLivePool.Put(lv)
	}
}

// trajLiveFor reads, at nowMs, every member's slacks and completion (ids are
// base.members' ids in order), with one acquisition of each tracker's lock.
//
// The slacks are what trajInputFor would give the member if the base were
// rebuilt now with the member kept in its place:
//
//   - report mode with reports flowing: from the member's progress record,
//     reportedSlacks with the reported first-token time and token count when a
//     first token has been reported, otherwise the unstarted reading (0 under
//     rule 2b, what is left of arrival + TTFT under rule 2a) -- the
//     expressions of trajProgressWith on the member's absolute quantities;
//   - estimate mode, or report mode before any report: the registry's values
//     in the current flux's live view (the flux is rebuilt at every placement
//     and status, so these are as fresh as the event mode's), or the build's
//     values for a member the live view no longer holds.
//
// The anonymous member and members without the registry's quantities keep
// their build values (never judged, or tests).
func (p *fluidserveDispatchPolicy) trajLiveFor(f *instanceFlux, base *trajectory, ids []string,
	nowMs int64) *trajLive {
	n := len(base.members)
	lv := trajLiveGet(n)
	Residency().CompletedMany(ids, lv.done)
	have := false
	if p.cfg.progressSource == progressSourceReport {
		have = Progress().getMany(ids, lv.recs, lv.recOK) > 0
	}
	var idx map[string]int
	if !have {
		idx = trajLiveIndexOf(f)
	}
	for i, m := range base.members {
		lv.first[i], lv.arrival[i] = m.slackFirstNow, m.slackArrivalNow
		if m.anon || !m.hasLive {
			continue
		}
		if have {
			if lv.recOK[i] && lv.recs[i].firstTokenMs > 0 {
				j := int(lv.recs[i].tokens)
				if j < 1 {
					j = 1
				}
				lv.first[i], lv.arrival[i] = reportedSlacksOf(m.lvE2E, m.lvArrivalMs, m.lvTtftMs, m.lvPerTokMs,
					lv.recs[i].firstTokenMs, j, nowMs)
			} else {
				lv.first[i], lv.arrival[i] = unstartedSlacks(m.lvE2E, m.lvArrivalMs, m.lvTtftMs, nowMs)
			}
			continue
		}
		if k, ok := idx[m.id]; ok {
			r := &f.live[k]
			lv.first[i], lv.arrival[i] = r.slackDecodeMs, r.slackLadderMs
		}
	}
	return lv
}

// trajLiveIndexOf maps each request id of the flux's live view to its index,
// built once per flux.
func trajLiveIndexOf(f *instanceFlux) map[string]int {
	slot := trajSlotOf(f)
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.liveIdx == nil {
		slot.liveIdx = make(map[string]int, len(f.live))
		for i := range f.live {
			slot.liveIdx[f.live[i].id] = i
		}
	}
	return slot.liveIdx
}

// withLive is the trajectory b with lv applied to its members, for the slow
// judgment (judgeTrajectory) and the verify mode: a member whose slacks
// differ from lv's gets a copy holding lv's, and a member whose completion
// notice has arrived a copy that is not judged (nominal budget 0). Everything
// else is shared with b. judgeTrajectory on it equals judgeFastLive with lv.
// With lv nil it is b.
func (b *trajectory) withLive(lv *trajLive) *trajectory {
	if lv == nil {
		return b
	}
	t := *b
	t.fast = nil
	t.members = make([]*trajMember, len(b.members))
	for i, m := range b.members {
		sf, sa := lv.first[i], lv.arrival[i]
		if !lv.done[i] && math.Float64bits(sf) == math.Float64bits(m.slackFirstNow) &&
			math.Float64bits(sa) == math.Float64bits(m.slackArrivalNow) {
			t.members[i] = m
			continue
		}
		c := *m
		c.slackFirstNow, c.slackArrivalNow = sf, sa
		if lv.done[i] {
			c.nominalMs = 0
		}
		t.members[i] = &c
	}
	return &t
}

// --- metric handles -------------------------------------------------------------

// trajMetricKey names one metric series by name and up to three labels.
type trajMetricKey struct{ name, n1, v1, n2, v2, n3, v3 string }

// The per-candidate series of the trajectory path, resolved once each
// (research ticket C13: metrics.Counter and metrics.Gauge flatten the labels
// into a string and consult the cardinality limiter on every call, which was
// 15 % of a status-refresh decision). The handles are the ones those calls
// return, so the series are the same.
var (
	trajMetricMu sync.RWMutex
	trajCounters = map[trajMetricKey]*metrics.CounterValue{}
	trajGauges   = map[trajMetricKey]*metrics.GaugeValue{}
)

func trajMetricKeyOf(name string, kv []string) trajMetricKey {
	k := trajMetricKey{name: name}
	if len(kv) >= 2 {
		k.n1, k.v1 = kv[0], kv[1]
	}
	if len(kv) >= 4 {
		k.n2, k.v2 = kv[2], kv[3]
	}
	if len(kv) >= 6 {
		k.n3, k.v3 = kv[4], kv[5]
	}
	return k
}

func (k trajMetricKey) labels() metrics.Labels {
	lbl := metrics.Labels{}
	for _, p := range [][2]string{{k.n1, k.v1}, {k.n2, k.v2}, {k.n3, k.v3}} {
		if p[0] != "" {
			lbl = append(lbl, metrics.Label{Name: p[0], Value: p[1]})
		}
	}
	return lbl
}

// trajCounter is metrics.Counter(name, labels) with labels given as up to
// three name, value pairs, resolved once per series.
func trajCounter(name string, kv ...string) *metrics.CounterValue {
	k := trajMetricKeyOf(name, kv)
	trajMetricMu.RLock()
	c, ok := trajCounters[k]
	trajMetricMu.RUnlock()
	if ok {
		return c
	}
	c = metrics.Counter(name, k.labels())
	trajMetricMu.Lock()
	trajCounters[k] = c
	trajMetricMu.Unlock()
	return c
}

// trajGauge is trajCounter for a gauge.
func trajGauge(name string, kv ...string) *metrics.GaugeValue {
	k := trajMetricKeyOf(name, kv)
	trajMetricMu.RLock()
	g, ok := trajGauges[k]
	trajMetricMu.RUnlock()
	if ok {
		return g
	}
	g = metrics.Gauge(name, k.labels())
	trajMetricMu.Lock()
	trajGauges[k] = g
	trajMetricMu.Unlock()
	return g
}
