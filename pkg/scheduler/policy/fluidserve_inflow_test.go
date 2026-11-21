package policy

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// EXP-173 candidate A: the inflow term for the memory test (--fluidserve-inflow-memory).

func inflowFlux() *instanceFlux {
	return &instanceFlux{
		id: "i1", chunk: 8192, meanStep: 30,
		gateAllowance: 100.0, tightestAllowance: 100.0,
		capKv: 4e6, capMem: 1.0e6, kvLogical: 9.0e5, nDecode: 100,
		proj: 9.0e5, stepID: 1000,
	}
}

func inflowReq() *fluidserveRequest {
	return &fluidserveRequest{
		id: "r", tier: 100, ttftSloMs: 10000, promptTokens: 20000,
		expectedToks: 800, nominalMs: 100,
	}
}

func TestInflowMemoryOffIsV06(t *testing.T) {
	// Off by default: nothing is recorded, nothing is charged, and every field of
	// the candidate equals the one computed on the same state by a policy that has
	// never heard of the flag.
	off := fsPolicy(t, "25:e2e:30000,50:decode,100:decode", func(c *fluidserveConfig) {})
	assert.False(t, off.cfg.inflowMemory)
	off.noteInflow("i1", 999, 500_000)
	assert.InDelta(t, 0.0, off.inflowOver("i1", 1000, 100), 1e-9,
		"with the flag off nothing is recorded and nothing is charged")

	f := inflowFlux()
	c := off.evaluate(f, nil, inflowReq())
	assert.True(t, c.feasible, "900k + 20.8k fits under the 1.0M memory ceiling")
	assert.InDelta(t, 0.0, f.memInflow, 1e-9)
}

func TestInflowMemoryWindowIsHEngineSteps(t *testing.T) {
	p := fsPolicy(t, "25:e2e:30000,50:decode,100:decode", func(c *fluidserveConfig) {
		c.inflowMemory = true
	})
	h := int64(p.cfg.horizonSteps)
	assert.Greater(t, h, int64(0))
	// One 1,000-token placement per step id for 3h steps.
	for s := int64(1); s <= 3*h; s++ {
		p.noteInflow("i1", s, 1000)
	}
	assert.InDelta(t, float64(h)*1000, p.inflowOver("i1", 3*h, h), 1e-6,
		"the window holds exactly the placements of the last h step ids")
	// Pruning is exact: older entries are gone and do not come back.
	assert.Len(t, p.inflowLog["i1"], int(h))
	assert.InDelta(t, 0.0, p.inflowOver("i1", 5*h, h), 1e-9,
		"h steps after the last placement the window is empty")
	// A restarted engine counts its steps from zero again; entries recorded at a
	// higher step id describe work it does not hold.
	p.noteInflow("i1", 10*h, 7000)
	assert.InDelta(t, 0.0, p.inflowOver("i1", 5, h), 1e-9)
	assert.Len(t, p.inflowLog["i1"], 0)
	// Instances are independent.
	p.noteInflow("i2", 10, 3000)
	assert.InDelta(t, 3000.0, p.inflowOver("i2", 10, h), 1e-9)
	assert.InDelta(t, 0.0, p.inflowOver("i1", 10, h), 1e-9)
}

func TestInflowMemoryReachesOnlyTheMemoryTest(t *testing.T) {
	// The same state with and without 90k tokens of inflow: the memory test
	// refuses, everything the pace model, the ranking and the headroom compute is
	// unchanged.
	off := fsPolicy(t, "25:e2e:30000,50:decode,100:decode", func(c *fluidserveConfig) {})
	on := fsPolicy(t, "25:e2e:30000,50:decode,100:decode", func(c *fluidserveConfig) {
		c.inflowMemory = true
	})
	fOff, fOn := inflowFlux(), inflowFlux()
	fOn.memInflow = 90_000
	cOff := off.evaluate(fOff, nil, inflowReq())
	cOn := on.evaluate(fOn, nil, inflowReq())

	assert.True(t, cOff.feasible)
	assert.False(t, cOn.feasible, "900k + 90k inflow + 20.8k exceeds the 1.0M ceiling")
	assert.Contains(t, infeasibleReasons(&cOn), "memory")
	assert.InDelta(t, cOff.meanAfter, cOn.meanAfter, 1e-9, "the pace model does not see the inflow")
	assert.InDelta(t, cOff.headroomAfter, cOn.headroomAfter, 1e-9, "nor does the headroom")
	assert.InDelta(t, cOff.room, cOn.room, 1e-9, "nor does the ranking")
	assert.InDelta(t, fOff.proj, fOn.proj, 1e-9, "and the projection itself is untouched")

	// buildFlux path: commit records the placement against the flux step id, and
	// the next flux built at a step inside the window carries it.
	on.noteInflow("i1", 1000, 12_345)
	assert.InDelta(t, 12_345.0, on.inflowOver("i1", 1050, int64(on.cfg.horizonSteps)), 1e-9)
}
