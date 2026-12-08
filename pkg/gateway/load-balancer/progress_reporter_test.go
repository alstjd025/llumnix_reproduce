package balancer

import (
	"testing"

	"llumnix/pkg/types"
)

// The batch carries, per scheduler endpoint and sorted by id, only the requests whose
// count grew since their last report (--notify-progress, research ticket C4).
func TestProgressReporterCollect(t *testing.T) {
	mk := func(id, ep string, first, tokens int64) *progressTracked {
		req := &types.RequestContext{Id: id, StreamProgress: &types.StreamProgress{}}
		req.NoteStreamOutput(0, tokens, first)
		return &progressTracked{req: req, endpoint: ep, sent: 1}
	}
	pr := &progressReporter{tracked: map[string]*progressTracked{
		"b": mk("b", "s1", 100, 5),
		"a": mk("a", "s1", 90, 3),
		"c": mk("c", "s2", 95, 1), // unchanged since its first report
	}}
	out := pr.collect()
	if len(out) != 1 || len(out["s1"]) != 2 {
		t.Fatalf("batches %v", out)
	}
	if out["s1"][0].Id != "a" || out["s1"][0].Tokens != 3 || out["s1"][0].FirstTokenMs != 90 || out["s1"][1].Id != "b" {
		t.Fatalf("batch s1 %v", out["s1"])
	}
	if again := pr.collect(); len(again) != 0 {
		t.Fatalf("nothing changed, yet %v", again)
	}
}
