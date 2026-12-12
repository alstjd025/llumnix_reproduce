package policy

import (
	"fmt"
	"math"
	"strconv"
	"sync/atomic"

	"k8s.io/klog/v2"

	"llumnix/pkg/metrics"
)

// The fast trajectory judgment (--fluidserve-traj-fast, research ticket C13,
// 2026-12-13).
//
// Why. The production path judges each candidate instance by deriving the
// trajectory with the arriving request q from the cached trajectory without q
// (withArrival) and then running judgeTrajectory on the pair. withArrival
// copies every cell and recomputes every member's time to its first token
// (computeTimes), and judgment N then sums each resident's row over the cells
// of the trajectory with q (mergedSumsPace). Per candidate that is
// O(residents x cells), and with 8 instances of a few hundred residents each
// the scheduler saturated at about 200 decisions per second (SIM runs on the
// 8B model, ticket C13).
//
// What. Under --fluidserve-traj-slack=slack-now (which requires the pace now)
// every quantity the verdict and the routing loss read is a function of the
// trajectory without q plus q's own contribution, and can be computed without
// building the trajectory with q:
//
//   - q is appended after every resident, so no resident's entry step, row or
//     survival changes; a resident's expected remaining tokens R_x (the r of
//     mergedSumsPace, which under the pace now reads only the cell widths and
//     the member's own row) is the same with and without q, and is summed once
//     per base trajectory (trajFastBase.r);
//   - f_now with q is the base composition's running sums plus q's term
//     (trajectory.fNow adds q last);
//   - the prefill extras change only from the step q's first tokens share with
//     the queue's last partial chunk onwards; those steps are recomputed as
//     withArrival does and the suffix sums D are refolded over all steps with
//     q, in the same order as finishSuffix, so D_q(k) is the same float;
//   - the time to a step under the pace now is k x f_now + D(0) - D(k);
//   - judgment D's peak and the routing loss's KV term need only the cells q
//     touches (its prefill cells and its decode row); the rest of the peak is a
//     suffix maximum of the base cells, precomputed per base trajectory.
//
// The result is bit-identical, not approximately equal: every floating-point
// expression is evaluated with the same operands in the same order as on the
// slow path. TestTrajFastEqualsSlow checks that with math.Float64bits on
// randomised instances; --fluidserve-traj-fast=verify checks it in a run
// (both paths computed, the slow verdict used, every differing field counted
// in scheduler_fluidserve_traj_fast_mismatch_total{field}).
//
// Not covered, and judged by the slow path: the other slack modes, and any
// decision with the decision trace on (--fluidserve-traj-trace-file reads the
// trajectory with q).

const (
	trajFastOff    = "off"
	trajFastOn     = "on"
	trajFastVerify = "verify"
)

// trajFastApplies says whether judgeFast can replace withArrival +
// judgeTrajectory for these parameters.
func trajFastApplies(prm trajParams) bool {
	return prm.slack == trajSlackNow && !prm.trace
}

// --- the survival table ------------------------------------------------------

// trajHalfTabMax bounds one class's half-step survival table (entries).
const trajHalfTabMax = 1 << 21

// survivalAtHalf is survivalAtF for the arguments the trajectory reads: a
// member's j plus the decode steps since its first decode step at a cell
// midpoint, which is always a whole or half-integer number. Those are read
// from a per-class table holding survivalAtF at every half-integer in
// [0, last grid point], computed by survivalAtF itself, so the value is the
// same float. Any other argument falls back to survivalAtF.
func survivalAtHalf(c *classProfile, x float64) float64 {
	if tab := c.halfTable(); len(tab) > 0 {
		h := x * 2
		if h >= 0 && h < float64(len(tab)) {
			if i := int(h); float64(i) == h {
				return tab[i]
			}
		}
	}
	return survivalAtF(c, x)
}

// halfTable returns the class's half-step survival table, building it on first
// use. Two goroutines may build it at once; both build the same values and
// either result is kept.
func (c *classProfile) halfTable() []float64 {
	if p := c.halfTab.Load(); p != nil {
		return *p
	}
	var tab []float64
	if len(c.Grid) > 0 && len(c.Survival) == len(c.Grid) {
		last := c.Grid[len(c.Grid)-1]
		if last >= 0 && 2*last+1 <= trajHalfTabMax {
			tab = make([]float64, 2*last+1)
			for i := range tab {
				tab[i] = survivalAtF(c, float64(i)/2)
			}
		}
	}
	if tab == nil {
		tab = []float64{}
	}
	c.halfTab.Store(&tab)
	return tab
}

// --- the per-base precomputation ---------------------------------------------

// trajFastBase is what judgeFast reads from the trajectory without q beyond
// the trajectory itself. Built once per base trajectory (trajBaseOf, under the
// slot lock, before the base is shared) and read-only afterwards.
type trajFastBase struct {
	b *trajectory
	// r[i] is member i's expected remaining tokens, mergedSumsPace's r under
	// the pace now (judged members only; 0 for the others).
	r []float64
	// nB and kvB are trajectory.fNow's running sums over the members, in its
	// order, before q's term; fB is the base trajectory's f_now.
	nB, kvB, fB float64
	// sufKv[i] and sufPhys[i] are the largest logical and private physical KV
	// over cells[i:], floored at zero with the strict comparison of the slow
	// peak loops; index len(cells) is 0.
	sufKv, sufPhys []float64
}

func newTrajFastBase(b *trajectory) *trajFastBase {
	fb := &trajFastBase{b: b, r: make([]float64, len(b.members))}
	for i, m := range b.members {
		// trajectory.fNow's accumulation, term by term.
		fb.nB += m.count
		fb.kvB += m.count*(m.promptKv+float64(m.j)) + m.constKv
		if !judged(m) {
			continue
		}
		row := b.rows[i]
		r := 0.0
		for k, s := range row.s {
			if s.sw <= 0 {
				continue
			}
			r += s.sw * float64(b.cells[row.from+k].w)
		}
		fb.r[i] = r
	}
	fb.fB = b.fNow()
	fb.sufKv, fb.sufPhys = trajSuffixPeaks(b)
	return fb
}

// trajSuffixPeaks is trajFastBase's sufKv and sufPhys of trajectory b.
func trajSuffixPeaks(b *trajectory) (sufKv, sufPhys []float64) {
	n := len(b.cells)
	sufKv = make([]float64, n+1)
	sufPhys = make([]float64, n+1)
	for i := n - 1; i >= 0; i-- {
		sufKv[i], sufPhys[i] = sufKv[i+1], sufPhys[i+1]
		if b.cells[i].kv > sufKv[i] {
			sufKv[i] = b.cells[i].kv
		}
		if b.cells[i].phys > sufPhys[i] {
			sufPhys[i] = b.cells[i].phys
		}
	}
	return sufKv, sufPhys
}

// trajFastInfo carries the few facts about the trajectory with q that the
// per-decision log line prints.
type trajFastInfo struct {
	prefillTotal float64 // D(0) with q
	steps, cells int     // len(steps), len(cells) with q
}

// trajInfoOf is trajFastInfo read from a trajectory built with q.
func trajInfoOf(tq *trajectory) trajFastInfo {
	return trajFastInfo{prefillTotal: tq.prefillTotal(), steps: len(tq.steps), cells: len(tq.cells)}
}

// judgeFast is judgeTrajectory(b, b.withArrival(q), prm) computed without the
// trajectory with q. ok is false when the parameters are outside what it
// covers (trajFastApplies) or q's prefill is not a non-negative count; the
// caller then takes the slow path.
func judgeFast(fb *trajFastBase, q *trajMember, prm trajParams) (v trajVerdict, info trajFastInfo, ok bool) {
	return judgeFastLive(fb, q, prm, nil)
}

// judgeFastLive is judgeFast with the residents' slacks and completions taken
// from lv, the decision's refresh under --fluidserve-traj-base-refresh=status
// (fluidserve_traj_status.go), when lv is not nil: a resident whose completion
// notice has arrived is not judged, and the others are judged at the slacks
// lv holds. It equals judgeTrajectory on b.withLive(lv) bit for bit. With lv
// nil it is judgeFast.
func judgeFastLive(fb *trajFastBase, q *trajMember, prm trajParams, lv *trajLive) (v trajVerdict,
	info trajFastInfo, ok bool) {
	if !trajFastApplies(prm) || !(q.tokens >= 0) || math.IsInf(q.tokens, 0) {
		return trajVerdict{}, trajFastInfo{}, false
	}
	b := fb.b
	in := b.in
	g := b.g
	q.prepare()
	unpred := b.unpredictable

	// The prefill steps with q (withArrival): steps [first, nNew) are
	// recomputed; the cells they fall in get the same extra updates in the
	// same order.
	chunk := in.chunk
	totalT := b.totalTokens + q.tokens
	nOld, nNew := len(b.steps), b.stepsFor(totalT)
	first := int(math.Floor(b.totalTokens/chunk + 1e-9))
	if first > nOld {
		first = nOld
	}
	if nNew < nOld {
		return trajVerdict{}, trajFastInfo{}, false
	}
	nCells := len(b.cells)
	var exNew, ce []float64
	ceFrom := 0
	if nNew > first {
		exNew = make([]float64, nNew-first)
		ceFrom = g.cellOf(first)
		ce = make([]float64, g.cellOf(nNew-1)-ceFrom+1)
		for i := range ce {
			if idx := ceFrom + i; idx < len(b.cells) {
				ce[i] = b.cells[idx].extra
			}
		}
		for k := first; k < nNew; k++ {
			tok := math.Min(chunk, totalT-float64(k)*chunk)
			ex, okEx := trajExtraOf(in, tok)
			if !okEx {
				unpred = true
			}
			exNew[k-first] = ex
			ci := g.cellOf(k) - ceFrom
			if k < nOld {
				ce[ci] += ex - b.steps[k].extra
				continue
			}
			if need := g.cellOf(k) + 1; need > nCells {
				nCells = need
			}
			ce[ci] += ex
		}
	}
	cellExtra := func(idx int) float64 {
		if ce != nil && idx >= ceFrom && idx-ceFrom < len(ce) {
			return ce[idx-ceFrom]
		}
		if idx < len(b.cells) {
			return b.cells[idx].extra
		}
		return 0
	}
	// finishSuffix over the steps with q.
	suf := make([]float64, nNew+1)
	for i := nNew - 1; i >= 0; i-- {
		var ex float64
		if i >= first {
			ex = exNew[i-first]
		} else {
			ex = b.steps[i].extra
		}
		suf[i] = suf[i+1] + ex
	}
	dQ := func(k int) float64 {
		if k < 0 {
			k = 0
		}
		if k >= nNew {
			return 0
		}
		return suf[k]
	}

	life := q.lifeSteps()
	end := nNew + life
	if end > trajMaxSteps {
		end = trajMaxSteps
	}
	if end > 0 {
		if need := g.cellOf(end-1) + 1; need > nCells {
			nCells = need
		}
	}

	// f_now with q (trajectory.fNow adds q after the members).
	nT := fb.nB + q.count
	kvT := fb.kvB + (q.count*(q.promptKv+float64(q.j)) + q.constKv)
	f := in.corr * (in.c0 + in.cKv*kvT + in.cN*nT)
	cellTime := func(idx int) float64 {
		_, w := g.bounds(idx)
		return float64(w)*f + cellExtra(idx)
	}
	timeToQ := func(k int) float64 {
		if k <= 0 {
			return 0
		}
		return float64(k)*f + dQ(0) - dQ(k)
	}
	qEntryMs := timeToQ(nNew)

	// q's decode row and physical KV (addArrivalPhys: contribute, then
	// physPrefill, both into the cells and into q's own sink).
	full := privatePrompt(q) + float64(q.j)
	rowFrom, rowTo := 0, -1
	var rowSw, rowTm, rowKv, rowPh []float64
	var rowSet []bool
	if life > 0 && end > nNew {
		rowFrom, rowTo = g.cellOf(nNew), g.cellOf(end-1)
		n := rowTo - rowFrom + 1
		rowSw, rowTm = make([]float64, n), make([]float64, n)
		rowKv, rowPh = make([]float64, n), make([]float64, n)
		rowSet = make([]bool, n)
		for idx := rowFrom; idx <= rowTo; idx++ {
			k0, w := g.bounds(idx)
			a, bb := k0, k0+w
			if a < nNew {
				a = nNew
			}
			if bb > end {
				bb = end
			}
			if bb <= a {
				continue
			}
			frac := float64(bb-a) / float64(w)
			tm := float64(a+bb-1)/2 - float64(nNew)
			sw := frac * q.cond(tm)
			i := idx - rowFrom
			rowSw[i], rowTm[i], rowSet[i] = sw, tm, true
			rowKv[i] = sw * (q.count*(q.promptKv+float64(q.j)+tm) + q.constKv)
			rowPh[i] = sw * (q.count*in.blk(full+tm) + in.blk(0))
		}
	}
	var pre []float64
	if nNew > 0 && full > 0 {
		segS, segE := b.totalTokens, totalT
		for idx := 0; idx < nCells; idx++ {
			k0, w := g.bounds(idx)
			if k0 >= nNew {
				break
			}
			bb := k0 + w
			if bb > nNew {
				bb = nNew
			}
			phi := 1.0
			if segE > segS {
				done := math.Min(segE, float64(bb)*chunk) - segS
				phi = math.Min(1, math.Max(0, done/(segE-segS)))
			}
			alloc := full - math.Min(full-0, full*(1-phi))
			pre = append(pre, float64(bb-k0)/float64(w)*in.blk(alloc))
		}
	}

	v = trajVerdict{firstTokenMs: qEntryMs, stepNowMs: f}
	if unpred {
		v.unpredictable = true
	}
	floor := in.corr * in.c0

	// Judgment N, the residents.
	fB := fb.fB
	for i, m := range b.members {
		if !judged(m) {
			continue
		}
		sFirst, sArrival := m.slackFirstNow, m.slackArrivalNow
		if lv != nil {
			if lv.done[i] {
				continue
			}
			sFirst, sArrival = lv.first[i], lv.arrival[i]
		}
		v.judgedResidents++
		entry := b.entry[i]
		sQ := slackAtEntryS(m, sFirst, sArrival, timeToQ(entry), prm.deadline)
		r := fb.r[i]
		dq, db := dQ(entry), b.D(entry)
		res := slackNowJudge(r, sQ, dq, db, f, m.nominalMs, floor)
		switch res.out {
		case mergedUnachievable:
			v.unachievable++
			v.unachievableResidents++
			v.unachievableTiers = append(v.unachievableTiers, m.tier)
		case mergedFail:
			if !v.failN {
				v.bindN = m.id
				v.bindNKind = trajBindKind(m)
				v.bindNCond = res.cond
			}
			v.failN = true
			tB := 0.0
			if entry > 0 {
				tB = float64(entry)*fB + b.D(0) - b.D(entry)
			}
			sB := slackAtEntryS(m, sFirst, sArrival, tB, prm.deadline)
			if rb := slackNowJudge(r, sB, db, db, fB, m.nominalMs, floor); rb.out == mergedFail {
				v.bBaseFail = true
			}
		}
	}

	// Judgment N, q.
	if judged(q) {
		sQ := slackAtEntry(b, q, qEntryMs, prm.deadline)
		r := 0.0
		for i, sw := range rowSw {
			if sw <= 0 {
				continue
			}
			_, w := g.bounds(rowFrom + i)
			r += sw * float64(w)
		}
		res := slackNowJudge(r, sQ, 0, 0, f, q.nominalMs, floor)
		switch res.out {
		case mergedUnachievable:
			v.unachievable++
			v.qUnachievable = true
			v.unachievableTiers = append(v.unachievableTiers, q.tier)
		case mergedFail:
			if !v.failN {
				v.bindN = q.id
				v.bindNKind = "q"
				v.bindNCond = res.cond
			}
			v.failN = true
		}
	}

	// C.
	if !prm.isE2E && prm.ttftMs > 0 {
		if prm.waitedMs+qEntryMs+prm.delayBoundMs > prm.ttftMs+trajEps {
			v.failC = true
		}
	}

	// D, the peaks, and the routing loss's KV term over the cells q touches.
	upto := rowTo
	if len(pre)-1 > upto {
		upto = len(pre) - 1
	}
	peakKv, peakPhys := 0.0, 0.0
	kvUse := 0.0
	for idx := 0; idx <= upto; idx++ {
		kv, phys := 0.0, 0.0
		if idx < len(b.cells) {
			kv, phys = b.cells[idx].kv, b.cells[idx].phys
		}
		qp := 0.0
		if idx >= rowFrom && idx <= rowTo && rowSet[idx-rowFrom] {
			kv += rowKv[idx-rowFrom]
			phys += rowPh[idx-rowFrom]
			qp += rowPh[idx-rowFrom]
		}
		if idx < len(pre) {
			phys += pre[idx]
			qp += pre[idx]
		}
		if kv > peakKv {
			peakKv = kv
		}
		if phys > peakPhys {
			peakPhys = phys
		}
		if in.kvCapacity > 0 && qp > 0 && idx < nCells {
			kvUse += qp * cellTime(idx) / in.kvCapacity
		}
	}
	if rest := upto + 1; rest < len(b.cells) {
		if fb.sufKv[rest] > peakKv {
			peakKv = fb.sufKv[rest]
		}
		if fb.sufPhys[rest] > peakPhys {
			peakPhys = fb.sufPhys[rest]
		}
	}
	v.peakKv = peakKv
	v.peakPhysKv = b.sharedBase + peakPhys
	v.poolKv = math.Inf(1)
	if in.kvCapacity > 0 {
		v.poolKv = in.kvCapacity
		if v.peakPhysKv > v.poolKv+trajEps {
			v.failD = true
		}
		if in.kvPhysical+b.baseTokens+prm.prefillRaw > in.kvCapacity {
			v.failStock = true
		}
	}

	v.feasible = !v.unpredictable && !v.failA && !v.failB && !v.failC && !v.failD && !v.failStock && !v.failM &&
		!v.failN

	// trajLoss.
	v.prefillUse = math.Max(0, dQ(0)-b.D(0))
	bq := q.nominalMs
	gateOK := bq > 0 && !math.IsInf(bq, 0)
	newKv := math.Max(0, prm.prefillRaw)
	v.kvUse = kvUse
	for i, sw := range rowSw {
		if sw <= 0 {
			continue
		}
		idx := rowFrom + i
		_, w := g.bounds(idx)
		fcell := cellTime(idx) / float64(w)
		wsw := sw * float64(w)
		if gateOK {
			invGate, gateCost := b.gateTerms(idx, bq)
			own := in.corr * (in.cN + in.cKv*(newKv+rowTm[i]))
			v.decodeUse += wsw * own * invGate * fcell
			v.gateUse += wsw * gateCost * fcell
		}
	}
	v.gpuUse = v.prefillUse + v.decodeUse + v.gateUse
	v.loss = math.Max(v.kvUse, v.gpuUse)

	return v, trajFastInfo{prefillTotal: dQ(0), steps: nNew, cells: nCells}, true
}

// --- verify mode ---------------------------------------------------------------

// trajFieldDiff is one verdict field on which the two paths differ.
type trajFieldDiff struct{ field, slow, fast string }

// trajVerdictDiff lists the fields of two verdicts that differ: floats by bit
// pattern, everything else by value. The trace records are not compared (the
// fast path never runs with the trace on).
func trajVerdictDiff(s, f *trajVerdict) []trajFieldDiff {
	var out []trajFieldDiff
	fl := func(name string, a, b float64) {
		if math.Float64bits(a) != math.Float64bits(b) {
			out = append(out, trajFieldDiff{name, strconv.FormatFloat(a, 'g', -1, 64),
				strconv.FormatFloat(b, 'g', -1, 64)})
		}
	}
	bo := func(name string, a, b bool) {
		if a != b {
			out = append(out, trajFieldDiff{name, strconv.FormatBool(a), strconv.FormatBool(b)})
		}
	}
	st := func(name, a, b string) {
		if a != b {
			out = append(out, trajFieldDiff{name, a, b})
		}
	}
	in := func(name string, a, b int) {
		if a != b {
			out = append(out, trajFieldDiff{name, strconv.Itoa(a), strconv.Itoa(b)})
		}
	}
	bo("feasible", s.feasible, f.feasible)
	bo("failA", s.failA, f.failA)
	bo("failB", s.failB, f.failB)
	bo("failC", s.failC, f.failC)
	bo("failD", s.failD, f.failD)
	bo("failStock", s.failStock, f.failStock)
	bo("failM", s.failM, f.failM)
	bo("failN", s.failN, f.failN)
	bo("unpredictable", s.unpredictable, f.unpredictable)
	bo("qUnachievable", s.qUnachievable, f.qUnachievable)
	bo("bBaseFail", s.bBaseFail, f.bBaseFail)
	bo("bindMBehind", s.bindMBehind, f.bindMBehind)
	st("bindN", s.bindN, f.bindN)
	st("bindNKind", s.bindNKind, f.bindNKind)
	st("bindNCond", s.bindNCond, f.bindNCond)
	st("bindM", s.bindM, f.bindM)
	st("bindMKind", s.bindMKind, f.bindMKind)
	st("bindA", s.bindA, f.bindA)
	st("bindAKind", s.bindAKind, f.bindAKind)
	st("bindB", s.bindB, f.bindB)
	in("judgedResidents", s.judgedResidents, f.judgedResidents)
	in("unachievableResidents", s.unachievableResidents, f.unachievableResidents)
	in("unachievable", s.unachievable, f.unachievable)
	in("lateExcluded", s.lateExcluded, f.lateExcluded)
	st("unachievableTiers", fmt.Sprint(s.unachievableTiers), fmt.Sprint(f.unachievableTiers))
	fl("firstTokenMs", s.firstTokenMs, f.firstTokenMs)
	fl("stepNowMs", s.stepNowMs, f.stepNowMs)
	fl("peakKv", s.peakKv, f.peakKv)
	fl("peakPhysKv", s.peakPhysKv, f.peakPhysKv)
	fl("poolKv", s.poolKv, f.poolKv)
	fl("loss", s.loss, f.loss)
	fl("kvUse", s.kvUse, f.kvUse)
	fl("gpuUse", s.gpuUse, f.gpuUse)
	fl("prefillUse", s.prefillUse, f.prefillUse)
	fl("decodeUse", s.decodeUse, f.decodeUse)
	fl("gateUse", s.gateUse, f.gateUse)
	return out
}

// trajFastWarned bounds the verify mode's warning lines per process.
var trajFastWarned atomic.Int64

const trajFastWarnMax = 20

// trajFastCompare counts and logs the fields on which the fast verdict differs
// from the slow one (--fluidserve-traj-fast=verify).
func trajFastCompare(slow, fast *trajVerdict, requestID, instance string) {
	metrics.Counter("scheduler_fluidserve_traj_fast_verified_total", metrics.Labels{}).Inc()
	diffs := trajVerdictDiff(slow, fast)
	for _, d := range diffs {
		metrics.Counter("scheduler_fluidserve_traj_fast_mismatch_total",
			metrics.Labels{{Name: "field", Value: d.field}}).Inc()
	}
	if len(diffs) > 0 && trajFastWarned.Add(1) <= trajFastWarnMax {
		klog.Warningf("FluidServe traj fast path differs from the slow path for request %s on %s: %+v",
			requestID, instance, diffs)
	}
}
