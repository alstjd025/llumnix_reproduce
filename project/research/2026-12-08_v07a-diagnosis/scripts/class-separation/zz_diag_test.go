package policy

// Diagnostic only (class-separation investigation, 2026-12-08). Lives outside the worktree and is
// added with `go test -overlay`; it reconstructs instances from BLIS truth snapshots and prints the
// v0.7-alpha routing loss terms per instance using the real trajectory code.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"testing"
)

type dMem struct {
	C      string  `json:"c"`
	Nom    float64 `json:"nom"`
	Tier   int     `json:"tier"`
	St     string  `json:"st"`
	Prompt int     `json:"prompt"`
	Tok    int     `json:"tok"`
	Eo     int     `json:"eo"`
	Pend   float64 `json:"pend"`
	Pre    int     `json:"pre"`
	Ft     int64   `json:"ft"`
}
type dInst struct {
	Used, Cap float64
	Mem       []dMem `json:"mem"`
}
type dCase struct {
	ID      string             `json:"id"`
	Cls     string             `json:"cls"`
	Nominal float64            `json:"nominal"`
	Tier    int                `json:"tier"`
	T       int64              `json:"t_us"`
	Chosen  int                `json:"chosen"`
	Prompt  int                `json:"prompt"`
	Out     int                `json:"out"`
	Hit     map[string]float64 `json:"hit"`
	Inst    []dInst            `json:"inst"`
}

func diagPre(tok float64) float64 {
	// prefill_step_law of the 70B profile (1024: 80.15, 4096: 264.24, 8192: 519.69 ms), linear between points
	xs := []float64{0, 1024, 4096, 8192}
	ys := []float64{16.36, 80.149, 264.238, 519.689}
	for i := 1; i < len(xs); i++ {
		if tok <= xs[i] {
			return ys[i-1] + (ys[i]-ys[i-1])*(tok-xs[i-1])/(xs[i]-xs[i-1])
		}
	}
	return ys[3] + (ys[3]-ys[2])*(tok-8192)/4096
}

func TestDiagLoss(t *testing.T) {
	path := os.Getenv("DIAG_CASES")
	if path == "" {
		t.Skip()
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cases []dCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	_, lengths, err := readFluidserveProfile(os.Getenv("DIAG_PROFILE"))
	if err != nil {
		t.Fatal(err)
	}
	hitMode := os.Getenv("DIAG_HIT") // "est" or "zero"
	out := []map[string]any{}
	for _, cs := range cases {
		row := map[string]any{"id": cs.ID, "cls": cs.Cls, "t_s": float64(cs.T) / 1e6, "chosen": cs.Chosen, "prompt": cs.Prompt}
		insts := []map[string]any{}
		for i, ins := range cs.Inst {
			var ms []*trajMember
			pending := 0.0
			n := map[string]int{}
			for k, m := range ins.Mem {
				n[m.C]++
				prof := lengths.forTier(m.Tier)
				id := fmt.Sprintf("r%d", k)
				switch {
				case m.St == "decoding" || (m.St == "running_prefill" && m.Ft >= 0 && m.Pre == 0):
					dm := decodingMember(id, m.Nom, math.Inf(1), m.Prompt, m.Tok, 0)
					dm.prof = prof
					ms = append(ms, dm)
				default:
					w := m.Pend
					if m.St == "in_transit" || w <= 0 {
						w = float64(m.Prompt)
					}
					qm := queuedMember(id, m.Nom, m.Prompt, 0, 0)
					qm.prof = prof
					qm.weight = w
					if m.Pre > 0 || m.Ft >= 0 {
						qm.started, qm.j = true, m.Eo
					}
					ms = append(ms, qm)
					pending += w
				}
			}
			in := &trajInput{c0: 16.361197197677694, cKv: 1.2821553120779696e-05, cN: 0.07642859370237294, corr: 1,
				preMs: diagPre, chunk: 8192, pending: pending, kvCapacity: ins.Cap, kvPhysical: ins.Used, sharing: 1}
			in.members = ms
			for k, m := range ms {
				m.idx = k
			}
			hit := 0.0
			if hitMode == "est" {
				hit = cs.Hit[fmt.Sprint(i)]
			}
			raw := math.Max(0, float64(cs.Prompt)-hit)
			q := arrivalMember("q", cs.Nominal, cs.Prompt, 0, math.Max(1, math.Ceil(raw)))
			q.tier = cs.Tier
			q.prof = lengths.forTier(cs.Tier)
			base := buildTrajectory(in, nil, trajDefaultGrid)
			tq := base.withArrival(q)
			v := trajVerdict{}
			trajLoss(base, tq, trajParams{prefillRaw: raw}, &v)
			insts = append(insts, map[string]any{"inst": i, "n_chat": n["chat"], "n_dr": n["deepresearch"], "n_swe": n["swe"],
				"pending": pending, "kv_used": ins.Used, "hit": hit, "loss": v.loss, "kv": v.kvUse, "gpu": v.gpuUse, "pre": v.prefillUse,
				"dec": v.decodeUse, "gate": v.gateUse, "qEntryMs": tq.qEntryMs})
		}
		row["inst"] = insts
		out = append(out, row)
	}
	b, _ := json.Marshal(out)
	if err := os.WriteFile(os.Getenv("DIAG_OUT"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}
