package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"testing"

	"k8s.io/klog/v2"

	"llumnix/pkg/scheduler/policy"
)

func TestMain(m *testing.M) {
	klog.InitFlags(nil)
	_ = flag.Set("logtostderr", "false")
	klog.SetOutput(io.Discard)
	os.Exit(m.Run())
}

const profilingDir = "../../deploy/profiling/llama31-70b-b200-tp2"

// arms are the deployed configurations the simulator has to run. Each one must
// construct, produce decisions on the synthetic scenario, and produce the same
// decisions twice.
var arms = []string{"fluidserve_v061", "fluidserve_v07a", "fluidserve_v07a_shadow", "fluidserve_v07a_slacknow", "polyserve", "slo", "load_balance"}

func newTestHost(t *testing.T, arm string, seed int64) *host {
	t.Helper()
	cfg, o, err := parseArgs([]string{
		"@testdata/" + arm + ".args",
		"--sim-profiling-dir", profilingDir,
		"--sim-seed", fmt.Sprint(seed),
	})
	if err != nil {
		t.Fatalf("parse %s: %v", arm, err)
	}
	h, err := newHost(cfg, o.epochMs, o.pullPhaseMs, o.seed)
	if err != nil {
		t.Fatalf("host %s: %v", arm, err)
	}
	return h
}

// The synthetic scenario: two instances, three request classes, and a minimal
// engine and gateway model, both written against the protocol the way the
// simulator side would be.
//
// Engine: every 50 ms each instance takes one step; every running request
// produces one token; a request that reaches its output length finishes and
// the gateway sends /complete. After every step the instance writes a status.
//
// Gateway: a request is scheduled on arrival; "wait" re-asks after 500 ms (the
// FluidServe arm's --wait-scheduling-retry-interval) until 35 s; "reject" and
// "error" end the request; "route" places it on the named instance.
type simReq struct {
	id        string
	tokens    []uint32
	ttft, tpt int
	outLen    int
	arrive    int64
	nextTry   int64
	produced  int
	instance  string
}

type simInstance struct {
	id      string
	step    int32
	running []*simReq
	placed  []string // ids placed since the last status
}

func runScenario(t *testing.T, h *host) []string {
	t.Helper()
	return runScenarioWith(t, h, false)
}

// runScenarioWith runs the scenario; with progress, the gateway model also
// sends the progress op as the gateway's --notify-progress does: a request's
// report at its first token, and every 100 ms the requests whose token count
// changed since their last report.
func runScenarioWith(t *testing.T, h *host, progress bool) []string {
	t.Helper()
	var log []string
	send := func(msg map[string]any) reply {
		b, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		r := h.handle(b)
		if r.OK != nil && !*r.OK {
			t.Fatalf("message %s: %s", b, r.Error)
		}
		return r
	}

	insts := []*simInstance{{id: "inst-a"}, {id: "inst-b"}}
	meta := []map[string]any{}
	for _, in := range insts {
		meta = append(meta, map[string]any{"id": in.id, "metadata": map[string]any{
			"max_num_batched_tokens": 8192, "block_size": 16, "tensor_parallel_size": 2}})
	}
	send(map[string]any{"op": "instances", "t_ms": 0, "instances": meta})

	classes := []struct{ ttft, tpot, prompt, out int }{
		{5000, 50, 700, 120},    // chat
		{10000, 100, 3000, 300}, // deep research
		{7000, 25, 5000, 60},    // swe
	}
	var pending []*simReq
	byInst := map[string]*simInstance{}
	for _, in := range insts {
		byInst[in.id] = in
	}
	const endMs, arrivalEvery = 20_000, 40
	n := 0
	firstMs := map[string]int64{} // first-token time per request (progress)
	sent := map[string]int{}      // tokens in the last report per request
	var active []*simReq          // requests with a first token, not completed
	for now := int64(0); now <= endMs; now += 10 {
		if now%50 == 0 {
			for _, in := range insts {
				in.step++
				kept := in.running[:0]
				for _, r := range in.running {
					r.produced++
					if r.produced >= r.outLen {
						send(map[string]any{"op": "complete", "t_ms": now, "id": r.id})
						delete(firstMs, r.id)
						continue
					}
					if progress && r.produced == 1 {
						firstMs[r.id] = now
						sent[r.id] = 1
						active = append(active, r)
						send(map[string]any{"op": "progress", "t_ms": now, "reports": []map[string]any{
							{"id": r.id, "first_token_ms": now, "tokens": 1}}})
					}
					kept = append(kept, r)
				}
				in.running = kept
				used, decodeToks := 0, 0
				for _, r := range in.running {
					used += len(r.tokens) + r.produced
					decodeToks += len(r.tokens) + r.produced
				}
				send(map[string]any{"op": "status", "t_ms": now, "id": in.id, "status": map[string]any{
					"step_id":                                  in.step,
					"num_total_gpu_tokens":                     400_000,
					"num_used_gpu_tokens":                      used,
					"num_running_requests":                     len(in.running),
					"scheduler_running_to_decode_requests_num": len(in.running),
					"scheduler_running_to_decode_tokens_num":   decodeToks,
					"recent_waiting_requests":                  in.placed,
					"step_duration":                            30.0,
				}})
				in.placed = nil
			}
		}
		if progress && now%100 == 0 {
			var reps []map[string]any
			still := active[:0]
			for _, r := range active {
				ft, ok := firstMs[r.id]
				if !ok {
					continue // completed
				}
				still = append(still, r)
				if r.produced > sent[r.id] {
					reps = append(reps, map[string]any{"id": r.id, "first_token_ms": ft, "tokens": r.produced})
					sent[r.id] = r.produced
				}
			}
			active = still
			if len(reps) > 0 {
				send(map[string]any{"op": "progress", "t_ms": now, "reports": reps})
			}
		}
		if now%arrivalEvery == 0 && now < endMs-5000 {
			c := classes[n%len(classes)]
			toks := make([]uint32, c.prompt+(n%7)*13)
			for i := range toks {
				toks[i] = uint32((i*31 + n%5) % 32000)
			}
			pending = append(pending, &simReq{id: fmt.Sprintf("r%04d", n), tokens: toks,
				ttft: c.ttft, tpt: c.tpot, outLen: c.out, arrive: now, nextTry: now})
			n++
		}
		still := pending[:0]
		for _, r := range pending {
			if r.nextTry > now {
				still = append(still, r)
				continue
			}
			rep := send(map[string]any{"op": "schedule", "t_ms": now, "request": map[string]any{
				"id": r.id, "prompt_token_ids": r.tokens, "ttft_slo_ms": r.ttft, "tpot_slo_ms": r.tpt}})
			log = append(log, fmt.Sprintf("%d %s %s %s", now, r.id, rep.Decision, rep.Instance))
			switch rep.Decision {
			case "route":
				in, ok := byInst[rep.Instance]
				if !ok {
					t.Fatalf("route to unknown instance %q", rep.Instance)
				}
				r.instance = rep.Instance
				in.running = append(in.running, r)
				in.placed = append(in.placed, r.id)
			case "wait":
				if now-r.arrive < 35_000 {
					r.nextTry = now + 500
					still = append(still, r)
				}
			case "reject", "error":
			default:
				t.Fatalf("unexpected decision %+v", rep)
			}
		}
		pending = still
	}
	return log
}

func countDecisions(log []string) map[string]int {
	out := map[string]int{}
	for _, l := range log {
		out[strings.Fields(l)[2]]++
	}
	return out
}

func TestScenarioProducesDeterministicDecisions(t *testing.T) {
	for _, arm := range arms {
		t.Run(arm, func(t *testing.T) {
			first := runScenario(t, newTestHost(t, arm, 7))
			second := runScenario(t, newTestHost(t, arm, 7))
			counts := countDecisions(first)
			if counts["route"] == 0 {
				t.Fatalf("no request was routed: %v", counts)
			}
			if counts["error"] > 0 {
				t.Fatalf("%d scheduling calls ended in an error: %v", counts["error"], counts)
			}
			for i := 0; i < len(first) && i < len(second); i++ {
				if first[i] != second[i] {
					t.Fatalf("runs diverge at call %d: %q vs %q", i, first[i], second[i])
				}
			}
			if len(first) != len(second) {
				t.Fatalf("run lengths differ: %d vs %d", len(first), len(second))
			}
			perInst := map[string]int{}
			for _, l := range first {
				f := strings.Fields(l)
				if f[2] == "route" {
					perInst[f[3]]++
				}
			}
			keys := make([]string, 0, len(perInst))
			for k := range perInst {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			t.Logf("%s: %d calls, decisions %v, routes per instance %v", arm, len(first), counts, perInst)
		})
	}
}

// Before the first CMS pull the policy has no instance views, so a schedule
// call is answered "wait" rather than routed on state it has not seen.
func TestNothingIsRoutedBeforeTheFirstPull(t *testing.T) {
	h := newTestHost(t, "fluidserve_v061", 1)
	for _, line := range []string{
		`{"op":"instances","t_ms":0,"instances":[{"id":"x","metadata":{"max_num_batched_tokens":8192}}]}`,
		`{"op":"status","t_ms":10,"id":"x","status":{"step_id":1,"num_total_gpu_tokens":400000}}`,
	} {
		if r := h.handle([]byte(line)); r.OK == nil || !*r.OK {
			t.Fatalf("%s: %+v", line, r)
		}
	}
	req := `{"op":"schedule","t_ms":%d,"request":{"id":"q","prompt_token_ids":[1,2,3],"ttft_slo_ms":5000,"tpot_slo_ms":50}}`
	if r := h.handle([]byte(fmt.Sprintf(req, 499))); r.Decision != "wait" {
		t.Fatalf("before the 500 ms pull: %+v, want wait", r)
	}
	if r := h.handle([]byte(fmt.Sprintf(req, 500))); r.Decision != "route" || r.Instance != "x" {
		t.Fatalf("after the 500 ms pull: %+v, want route to x", r)
	}
}

func TestTimeMustNotGoBackwards(t *testing.T) {
	h := newTestHost(t, "load_balance", 1)
	if r := h.handle([]byte(`{"op":"tick","t_ms":100}`)); r.OK == nil || !*r.OK {
		t.Fatalf("%+v", r)
	}
	if r := h.handle([]byte(`{"op":"tick","t_ms":99}`)); r.OK == nil || *r.OK {
		t.Fatalf("a message stamped before the current time was accepted: %+v", r)
	}
}

// The v0.7-alpha shadow arm computes the trajectory judgments on every call and
// must still decide exactly as the v0.62 arm does, call for call; the
// trajectory arm must answer every call without an error.
func TestTrajectoryShadowArmDecidesLikeV062(t *testing.T) {
	v062 := runScenario(t, newTestHost(t, "fluidserve_v061", 7))
	shadow := runScenario(t, newTestHost(t, "fluidserve_v07a_shadow", 7))
	if len(v062) != len(shadow) {
		t.Fatalf("run lengths differ: %d vs %d", len(v062), len(shadow))
	}
	for i := range v062 {
		if v062[i] != shadow[i] {
			t.Fatalf("shadow changed a decision at call %d: %q vs %q", i, v062[i], shadow[i])
		}
	}
	m, err := fluidserveMetrics()
	if err != nil {
		t.Fatal(err)
	}
	agree := 0.0
	for k, v := range m {
		if strings.HasPrefix(k, "scheduler_fluidserve_traj_shadow_agreement_total") {
			agree += v
		}
	}
	if agree == 0 {
		t.Fatalf("the shadow recorded no agreement sample")
	}
	traj := countDecisions(runScenario(t, newTestHost(t, "fluidserve_v07a", 7)))
	t.Logf("v0.62 %v, trajectory %v, shadow agreement samples %.0f", countDecisions(v062), traj, agree)
}

// The progress op is what the scheduler's /progress handler does
// (policy.ApplyProgress): first_token_ms arrives in simulated ms and is shifted
// by the host's epoch like every other simulated time; complete drops the
// record; a report without an id or with a negative field is an error, and an
// unknown op still is.
func TestProgressOpRecordsReports(t *testing.T) {
	h := newTestHost(t, "fluidserve_v07a_report", 1)
	ok := func(line string) {
		t.Helper()
		if r := h.handle([]byte(line)); r.OK == nil || !*r.OK {
			t.Fatalf("%s: %+v", line, r)
		}
	}
	bad := func(line string) {
		t.Helper()
		if r := h.handle([]byte(line)); r.OK == nil || *r.OK {
			t.Fatalf("%s was accepted: %+v", line, r)
		}
	}
	ok(`{"op":"progress","t_ms":100,"reports":[{"id":"a","first_token_ms":90,"tokens":1},{"id":"b","first_token_ms":95,"tokens":3}]}`)
	ft, n, found := policy.ProgressOf("a")
	if !found || ft != 90+h.epochMs || n != 1 {
		t.Fatalf("a: first %d tokens %d found %v; want first %d tokens 1", ft, n, found, 90+h.epochMs)
	}
	ok(`{"op":"progress","t_ms":200,"reports":[{"id":"a","first_token_ms":90,"tokens":4}]}`)
	if _, n, _ := policy.ProgressOf("a"); n != 4 {
		t.Fatalf("a: tokens %d, want 4", n)
	}
	ok(`{"op":"progress","t_ms":200,"reports":[]}`)
	ok(`{"op":"complete","t_ms":300,"id":"a"}`)
	if _, _, found := policy.ProgressOf("a"); found {
		t.Fatalf("complete did not drop the progress record")
	}
	if _, _, found := policy.ProgressOf("b"); !found {
		t.Fatalf("b was dropped")
	}
	bad(`{"op":"progress","t_ms":300,"reports":[{"first_token_ms":90,"tokens":1}]}`)
	bad(`{"op":"progress","t_ms":300,"reports":[{"id":"c","first_token_ms":-1,"tokens":1}]}`)
	bad(`{"op":"progress","t_ms":300,"reports":[{"id":"c","first_token_ms":1,"tokens":-1}]}`)
	bad(`{"op":"progress","t_ms":299,"reports":[]}`) // time went backwards
	bad(`{"op":"no-such-op","t_ms":400}`)
}

// With progress reports flowing, the shadow arm reading them still decides
// exactly as v0.62 (with and without reports), and the deciding arm that reads
// them answers every call without an error.
func TestProgressReportsKeepTheV062Decisions(t *testing.T) {
	v062 := runScenario(t, newTestHost(t, "fluidserve_v061", 7))
	for _, tc := range []struct {
		arm      string
		progress bool
	}{{"fluidserve_v061", true}, {"fluidserve_v07a_shadow", true}, {"fluidserve_v07a_shadow_report", true},
		{"fluidserve_v07a_shadow_report", false}} {
		got := runScenarioWith(t, newTestHost(t, tc.arm, 7), tc.progress)
		if len(got) != len(v062) {
			t.Fatalf("%s (progress %v): run lengths differ: %d vs %d", tc.arm, tc.progress, len(got), len(v062))
		}
		for i := range got {
			if got[i] != v062[i] {
				t.Fatalf("%s (progress %v): decision changed at call %d: %q vs %q", tc.arm, tc.progress, i, got[i], v062[i])
			}
		}
	}
	m, err := fluidserveMetrics()
	if err != nil {
		t.Fatal(err)
	}
	var classSamples float64
	for k, v := range m {
		if strings.HasPrefix(k, "scheduler_fluidserve_traj_progress_class_total") {
			classSamples += v
		}
	}
	if classSamples == 0 {
		t.Fatalf("the estimate-versus-report comparison recorded nothing")
	}
	first := runScenarioWith(t, newTestHost(t, "fluidserve_v07a_report", 7), true)
	second := runScenarioWith(t, newTestHost(t, "fluidserve_v07a_report", 7), true)
	c := countDecisions(first)
	if c["error"] > 0 || c["route"] == 0 {
		t.Fatalf("report arm: %v", c)
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("report arm is not deterministic at call %d", i)
		}
	}
	est := countDecisions(runScenarioWith(t, newTestHost(t, "fluidserve_v07a", 7), true))
	t.Logf("v0.62 %v; trajectory on the estimate %v; trajectory on reports %v", countDecisions(v062), est, c)
}

func newTestHostArgs(t *testing.T, arm string, seed int64, extra ...string) *host {
	t.Helper()
	args := append([]string{
		"@testdata/" + arm + ".args",
		"--sim-profiling-dir", profilingDir,
		"--sim-seed", fmt.Sprint(seed),
	}, extra...)
	cfg, o, err := parseArgs(args)
	if err != nil {
		t.Fatalf("parse %s: %v", arm, err)
	}
	h, err := newHost(cfg, o.epochMs, o.pullPhaseMs, o.seed)
	if err != nil {
		t.Fatalf("host %s: %v", arm, err)
	}
	return h
}

// The decision trace (--fluidserve-traj-trace-file) is observability only:
// with it on, the deciding merged-cap arm under pace now and the slack-now arm
// make exactly the decisions they make with it off, and every line carries
// the documented fields.
func TestTrajectoryTraceKeepsTheDecisions(t *testing.T) {
	for _, tc := range []struct {
		arm   string
		extra []string
	}{
		{"fluidserve_v07a_merged_cap", []string{"--fluidserve-traj-pace", "now"}},
		{"fluidserve_v07a_slacknow", nil},
	} {
		off := runScenarioWith(t, newTestHostArgs(t, tc.arm, 7, tc.extra...), true)
		path := t.TempDir() + "/trace.jsonl"
		on := runScenarioWith(t, newTestHostArgs(t, tc.arm, 7,
			append(append([]string{}, tc.extra...), "--fluidserve-traj-trace-file", path)...), true)
		policy.FlushTrajTraces()
		if len(on) != len(off) {
			t.Fatalf("%s: run lengths differ: %d vs %d", tc.arm, len(on), len(off))
		}
		for i := range on {
			if on[i] != off[i] {
				t.Fatalf("%s: the trace changed a decision at call %d: %q vs %q", tc.arm, i, on[i], off[i])
			}
		}
		c := countDecisions(off)
		if c["error"] > 0 || c["route"] == 0 {
			t.Fatalf("%s: %v", tc.arm, c)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		withTight := 0
		for _, l := range lines {
			var m map[string]any
			if err := json.Unmarshal([]byte(l), &m); err != nil {
				t.Fatalf("%s: bad line %q: %v", tc.arm, l, err)
			}
			for _, k := range []string{"t_ms", "q", "q_tier", "q_prefill", "instance", "mode", "slack", "pace",
				"feasible", "failed", "f_now_ms", "first_token_ms", "n_judged", "n_excluded", "tightest"} {
				if _, ok := m[k]; !ok {
					t.Fatalf("%s: line without %s: %s", tc.arm, k, l)
				}
			}
			if m["tightest"] != nil {
				withTight++
			}
		}
		if withTight == 0 {
			t.Fatalf("%s: no line has a tightest member", tc.arm)
		}
		t.Logf("%s: %d calls %v, %d trace lines (%d with a judged member)", tc.arm, len(off), c, len(lines), withTight)
	}
}
