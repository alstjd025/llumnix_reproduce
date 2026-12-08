package policy

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"llumnix/pkg/types"
)

// The final chunk of a scheduled prompt is invisible to the engine status; the
// trajectory must still charge it (step-forecast investigation 2026-12-08).
func TestTrajLastChunk(t *testing.T) {
	assert.InDelta(t, 3000.0, trajLastChunk(3000, 8192), 1e-9)
	assert.InDelta(t, 8192.0, trajLastChunk(8192, 8192), 1e-9)
	assert.InDelta(t, 1808.0, trajLastChunk(10000, 8192), 1e-9)
	assert.InDelta(t, 0.0, trajLastChunk(0, 8192), 1e-9)
}

func TestTrajHiddenPrefillChargesTheInFlightChunk(t *testing.T) {
	// One request decoding, one at the engine whose whole 4,000-token prompt is
	// scheduled: the engine reports no running prefill at all.
	mk := func() *trajInput {
		at := queuedMember("a", 100, 4000, 50, 1)
		at.atEngine = true
		return trajTestInput(0, decodingMember("d", 50, 1000, 700, 10, 40), at)
	}
	before := buildTrajectory(mk(), nil, trajDefaultGrid)
	in := mk()
	trajHiddenPrefill(in, trajLastChunk(4000, in.chunk))
	after := buildTrajectory(in, nil, trajDefaultGrid)
	assert.InDelta(t, 0.0, before.prefillTotal(), 1e-9)
	// t_pre(4000) - c0 = 0.055 x 4000 = 220 ms, in step 0.
	assert.InDelta(t, 220.0, after.prefillTotal(), 1e-6)
	assert.InDelta(t, before.timeTo(5)+220, after.timeTo(5), 1)
	// A figure that already covers the member is left as it is.
	in2 := mk()
	in2.pending, in2.pendingRunning = 5000, 5000
	trajHiddenPrefill(in2, 4000)
	assert.InDelta(t, 5000.0, in2.pendingRunning, 1e-9)
	// Bounded by two batches in flight.
	in3 := mk()
	trajHiddenPrefill(in3, 50000)
	assert.InDelta(t, 2*8192.0, in3.pendingRunning, 1e-9)
	assert.InDelta(t, 2*8192.0, in3.pending, 1e-9)
}

// Report mode, through trajInputFor: a request at the engine with no first-token
// report and no running-prefill figure (its whole prompt is in a scheduled
// batch) is charged its final chunk at the charged prefill, in step 0.
func TestTrajectoryInputChargesHiddenFinalChunk(t *testing.T) {
	resetProgressForTest(t)
	const now = int64(100_000)
	p := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) {
		c.trajectory = true
		c.progressSource = progressSourceReport
	})
	ApplyProgress(&types.ProgressNotice{Reports: []types.ProgressReport{report("d1", now-2000, 30)}})
	at := liveWithBudget("a1", 100, 6000, 0, false, false, 10_000, 9000, 9000)
	at.chargedPrefill = 2500 // 3,500 tokens of the prompt predicted cached
	f := progressFlux(liveWithBudget("d1", 50, 1000, 50, true, false, 5000, 900, 2900), at)
	f.nEngine++
	f.kvEngine += 6000 // the status counts a1 as a running decode with its whole prompt
	in := p.trajInputFor(f, now)
	assert.InDelta(t, 2500.0, in.pendingRunning, 1e-9)
	assert.InDelta(t, 2500.0, in.pending, 1e-9)
	tr := buildTrajectory(in, nil, trajDefaultGrid)
	assert.Equal(t, 1, tr.entry[memberByID(in, "a1").idx], "a1 decodes after the step carrying its chunk")
	assert.Greater(t, tr.prefillTotal(), 0.0)

	// The estimate mode is unchanged: the engine figure stays authoritative.
	resetProgressForTest(t)
	pe := fsPolicy(t, "25:decode:75,50:decode,100:decode", func(c *fluidserveConfig) { c.trajectory = true })
	in = pe.trajInputFor(f, now)
	assert.InDelta(t, 0.0, in.pendingRunning, 1e-9)
}
