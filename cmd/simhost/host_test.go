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
var arms = []string{"fluidserve_v061", "fluidserve_v07a", "fluidserve_v07a_shadow", "polyserve", "slo", "load_balance"}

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
	for now := int64(0); now <= endMs; now += 10 {
		if now%50 == 0 {
			for _, in := range insts {
				in.step++
				kept := in.running[:0]
				for _, r := range in.running {
					r.produced++
					if r.produced >= r.outLen {
						send(map[string]any{"op": "complete", "t_ms": now, "id": r.id})
						continue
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
