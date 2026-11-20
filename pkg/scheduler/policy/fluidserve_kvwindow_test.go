package policy

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The window starts at the configured memory safety, so before any event it
// admits exactly what v0.6 admits.
func TestKvWindowStartsAtTheMemorySafety(t *testing.T) {
	c := newKvWindowController(0, 0)
	assert.InDelta(t, fsMemorySafety, c.window("a"), 1e-12)
	assert.InDelta(t, 0.7, c.beta, 1e-12)
	c = newKvWindowController(0.5, 0.9)
	assert.InDelta(t, 0.9, c.window("a"), 1e-12)
	assert.InDelta(t, 0.5, c.beta, 1e-12)
}

// A preemption cuts the window by beta from the smaller of the window and the
// occupancy the memory test saw (FlightSize, RFC 5681), and further
// preemptions are ignored until the residents at the cut have completed.
func TestKvWindowCutsOncePerTurnover(t *testing.T) {
	c := newKvWindowController(0.7, 0.95)
	u := kvWindowUpdate{preempted: 3, residents: 10, kvLogical: 900, poolLog: 1000, proj: 800}
	w, cut, _ := c.update("a", u)
	require.True(t, cut)
	assert.InDelta(t, 0.7*0.8, w, 1e-9) // proj/pool = 0.8 < 0.95

	// More preemptions during recovery: no second cut.
	w, cut, _ = c.update("a", kvWindowUpdate{preempted: 5, completed: 4, residents: 10,
		kvLogical: 900, poolLog: 1000, proj: 800})
	assert.False(t, cut)
	assert.InDelta(t, 0.56, w, 1e-9)

	// Six more completions end recovery (10 residents at the cut); a loss in
	// the same update is acted on.
	w, cut, _ = c.update("a", kvWindowUpdate{preempted: 1, completed: 6, residents: 10,
		kvLogical: 500, poolLog: 1000, proj: 700})
	assert.True(t, cut)
	assert.InDelta(t, 0.7*0.56, w, 1e-9) // window smaller than proj/pool now
}

// The window grows only while it is what refuses candidates, by one resident's
// KV per turnover, and never past the whole pool.
func TestKvWindowGrowsOnlyWhenInUse(t *testing.T) {
	c := newKvWindowController(0.7, 0.5)
	// Not limited: completions do not grow it.
	w, _, grew := c.update("a", kvWindowUpdate{completed: 5, residents: 10, kvLogical: 400, poolLog: 1000, proj: 400})
	assert.False(t, grew)
	assert.InDelta(t, 0.5, w, 1e-12)

	// Limited: 5 completions of 10 residents, one resident = 40/1000 of the
	// pool, so +0.04 * 5/10.
	c.noteLimited("a")
	w, _, grew = c.update("a", kvWindowUpdate{completed: 5, residents: 10, kvLogical: 400, poolLog: 1000, proj: 400})
	assert.True(t, grew)
	assert.InDelta(t, 0.52, w, 1e-9)

	// The flag is consumed by the increase.
	w, _, grew = c.update("a", kvWindowUpdate{completed: 5, residents: 10, kvLogical: 400, poolLog: 1000, proj: 400})
	assert.False(t, grew)
	assert.InDelta(t, 0.52, w, 1e-9)

	// Capped at the whole pool.
	c2 := newKvWindowController(0.7, 0.99)
	c2.noteLimited("b")
	w, _, _ = c2.update("b", kvWindowUpdate{completed: 10, residents: 2, kvLogical: 400, poolLog: 1000, proj: 400})
	assert.InDelta(t, 1.0, w, 1e-12)
}

// No increase during recovery, even when limited.
func TestKvWindowDoesNotGrowDuringRecovery(t *testing.T) {
	c := newKvWindowController(0.5, 0.9)
	_, cut, _ := c.update("a", kvWindowUpdate{preempted: 1, residents: 4, kvLogical: 800, poolLog: 1000, proj: 900})
	require.True(t, cut)
	c.noteLimited("a")
	w, _, grew := c.update("a", kvWindowUpdate{completed: 3, residents: 4, kvLogical: 800, poolLog: 1000, proj: 900})
	assert.False(t, grew)
	assert.InDelta(t, 0.45, w, 1e-9)
}

// The floor is one resident's KV (the one-segment minimum window).
func TestKvWindowFloorIsOneResident(t *testing.T) {
	s := &kvWindowState{w: 0.05}
	w, cut, _ := s.apply(0.5, kvWindowUpdate{preempted: 1, residents: 2, kvLogical: 200, poolLog: 1000, proj: 50})
	require.True(t, cut)
	assert.InDelta(t, 0.1, w, 1e-9) // 0.5*0.05 = 0.025 < 200/2/1000
}

// The registry reports a preemption when a resident that has been seen running
// on two statuses comes back in the waiting queue, and not when a request
// queued for its first prefill is seen waiting.
func TestRegistryDetectsPreemptionOfARunningResident(t *testing.T) {
	res := Residency()
	res.reset()
	defer res.reset()
	r := testRegistry(t)
	r.exactProgress = true
	// Exact residency, so the engine's running count does not trim records.
	r.exactResidency = true
	now := int64(1_000_000)
	r.onDispatch("e0", "fresh", 50, 1000, 8192, 1000, now, 0, 0, 0)
	r.onDispatch("e0", "runner", 50, 1000, 8192, 1000, now, 0, 0, 0)

	// fresh is queued from the start; runner is running.
	r.noteWaiting("e0", []string{"cmpl-fresh-0"})
	r.reconcile("e0", 1, 1010, now+500)
	r.reconcile("e0", 1, 1020, now+1000)
	pre, _, _ := r.takeWindowEvents("e0")
	assert.Equal(t, 0, pre, "a request waiting for its first prefill is not a preemption")

	// runner is put back in the waiting queue.
	r.noteWaiting("e0", []string{"cmpl-fresh-0", "cmpl-runner-0"})
	r.reconcile("e0", 0, 1030, now+1500)
	pre, _, _ = r.takeWindowEvents("e0")
	assert.Equal(t, 1, pre)

	// Staying in the queue is the same preemption, not a new one.
	r.reconcile("e0", 0, 1040, now+2000)
	pre, _, _ = r.takeWindowEvents("e0")
	assert.Equal(t, 0, pre)

	// Seen only once out of the queue (e.g. still in transit) and then
	// waiting: not counted.
	r.onDispatch("e0", "transit", 50, 1000, 8192, 1040, now+2000, 0, 0, 0)
	r.noteWaiting("e0", nil)
	r.reconcile("e0", 2, 1050, now+2500)
	r.noteWaiting("e0", []string{"cmpl-transit-0"})
	r.reconcile("e0", 2, 1060, now+3000)
	pre, _, _ = r.takeWindowEvents("e0")
	assert.Equal(t, 0, pre)
}

// Completions announced by the gateway are counted for the window.
func TestRegistryCountsCompletionsForTheWindow(t *testing.T) {
	res := Residency()
	res.reset()
	defer res.reset()
	r := testRegistry(t)
	r.exactResidency = true
	now := int64(1_000_000)
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("q%d", i)
		res.Place(id, "e0", 50)
		r.onDispatch("e0", id, 50, 100, 8192, 1000, now, 0, 0, 0)
	}
	res.Complete("q0")
	res.Complete("q2")
	r.reconcile("e0", 1, 1100, now+1000)
	_, _, done := r.takeWindowEvents("e0")
	assert.Equal(t, 2, done)
	_, _, done = r.takeWindowEvents("e0")
	assert.Equal(t, 0, done)
}

// A request whose first token is first seen after its first-token budget is
// counted as a late first token for the ttftmiss signal; one on time is not.
func TestRegistryCountsLateFirstTokens(t *testing.T) {
	r := testRegistry(t)
	now := int64(1_000_000)
	r.noteArrival("late", 100, now)
	r.onDispatch("e0", "late", 50, 100, 8192, 1000, now, 0, 0, 0)
	r.noteTtftBudget("e0", "late", 5000)
	r.noteArrival("ok", 100, now)
	r.onDispatch("e0", "ok", 50, 100, 8192, 1000, now, 0, 0, 0)
	r.noteTtftBudget("e0", "ok", 10000)
	r.reconcile("e0", -1, 1010, now+6000)
	_, late, _ := r.takeWindowEvents("e0")
	assert.Equal(t, 1, late)
}

// Off (the default), capMem is the v0.6 value whatever the registry saw; on,
// a preemption lowers capMem on that instance only.
func TestKvWindowFlagChangesCapMemOnlyWhenOn(t *testing.T) {
	build := func(on bool) *fluidserveDispatchPolicy {
		p := fsPolicy(t, "50:decode", func(c *fluidserveConfig) { c.kvWindow = on })
		p.registry.exactProgress = true
		if on {
			p.kvWindow = newKvWindowController(0, effectiveMemorySafety(p.cfg))
		}
		return p
	}
	for _, on := range []bool{false, true} {
		p := build(on)
		now := int64(1_000_000)
		p.registry.onDispatch("a", "x", 50, 1000, 8192, 1000, now, 0, 0, 0)
		mk := func(step int32) *instanceViewScheduling {
			return fsView(fsViewOpts{id: "a", decodeReqs: 1, decodeTokens: 300000,
				usedGpu: 300000, totalGpu: 600000, stepID: step})
		}
		p.registry.noteWaiting("a", nil)
		p.buildFlux(mk(1010), now+500, 1)
		p.buildFlux(mk(1020), now+1000, 1)
		// buildFlux calls noteWaiting itself with the view's (empty) list, so
		// the preemption is injected into the waiting set and reconciled
		// directly, then the next build applies it.
		p.registry.mu.Lock()
		p.registry.waitingNow["a"] = map[string]struct{}{"x": {}}
		p.registry.mu.Unlock()
		p.registry.reconcile("a", 0, 1030, now+1500)
		f := p.buildFlux(mk(1040), now+2000, 1)
		require.NotNil(t, f)
		if !on {
			assert.InDelta(t, 600000*0.95, f.capMem, 1)
		} else {
			assert.Less(t, f.capMem, 600000*0.95*0.71)
		}
	}
}
