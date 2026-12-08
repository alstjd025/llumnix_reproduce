#!/usr/bin/env python3
"""Per request of one run: scorer-identical ladder95 verdict (deadline_ladder_attainment.py),
plus features. Full chunk offsets kept only for missed admitted requests."""
import json, os, sys, pickle
import numpy as np, pandas as pd
os.environ.setdefault("FS_SWE_TBT_MS", "75"); os.environ.setdefault("FS_SWE_TTFT_S", "7")
sys.path.insert(0, "/home/nxclab/llumnix_reproduce/Agent_applications/agent_motivation_experiment/analysis_scripts/request_level")
from exp22_fluidserve import WARMUP_S, DRAIN_S, class_of, truthy, SLO_RULES  # noqa
BUDGETS = {c: (r["ttft"], r["tbt"]) for c, r in SLO_RULES.items() if "tbt" in r}
tag, out = sys.argv[1], sys.argv[2]
run = f"/NHNHOME/nxclab_simreplay/sim_results/261123_2138_sim06k1_fsxdual62_shift__sim_{tag}"
m = pd.read_csv(os.path.join(run, "metrics.csv"), low_memory=False)
m = m[m["agent"] != "job_summary"].copy()
t0 = m["start_time"].min(); m["rel"] = m["start_time"] - t0
end = min(m["end_time"].max() - t0, m["rel"].max())
m = m[(m["rel"] >= WARMUP_S) & (m["rel"] < end - DRAIN_S)].copy()
m["class"] = m["task_id"].map(class_of)
m["rejected"] = truthy(m, "is_rejected")
m["errored"] = truthy(m, "is_error") | truthy(m, "is_timeout")
m["cutoff"] = truthy(m, "is_server_terminated") & ~m["rejected"] & ~m["errored"]
keys = set(zip(m["task_id"], m["call_index"], m["iteration"]))
# task -> request id
tid2rid = {}
with open(os.path.join(run, "request_ids.jsonl")) as f:
    for l in f:
        r = json.loads(l); tid2rid[r["task_id"]] = r["request_id"].replace("cmpl-", "")
# policy log fields
pol = {}
with open(f"/NHNHOME/nxclab_simreplay/out/sim06_k1_policy_{tag}.jsonl") as f:
    for l in f:
        if '"kind":"request"' not in l[:20]:
            continue
        r = json.loads(l)
        if r["decision"] != "route":
            continue
        pol[r["id"]] = (r["arrival_us"], r["decided_us"], r["inst"], r["ttft_us"], r.get("offers"))
feat = {}; offs = {}
with open(os.path.join(run, "tbt_events.jsonl")) as f:
    for line in f:
        if '"agent": "request"' not in line:
            continue
        r = json.loads(line)
        k = (r.get("task_id"), r.get("call_index"), r.get("iteration"))
        if k not in keys:
            continue
        cls = class_of(k[0])
        if cls not in BUDGETS:
            continue
        ttft_s, tbt_ms = BUDGETS[cls]
        ev = r.get("chunk_events") or []
        n = len(ev)
        if n == 0:
            feat[k] = dict(n=0, late=0, ok=False); continue
        o = np.array([c.get("arrival_offset_ms", np.inf) if c.get("arrival_offset_ms") is not None else np.inf for c in ev], dtype=np.float64)
        idx = np.array([c["chunk_idx"] for c in ev], dtype=np.float64)
        L = o - (ttft_s * 1000.0 + idx * tbt_ms)
        late = int((L > 0).sum())
        ok = (n - late) >= 0.95 * n
        gaps = np.diff(o) if n > 1 else np.array([0.0])
        mean_tbt = (o[-1] - o[0]) / (n - 1) if n > 1 else 0.0
        feat[k] = dict(n=n, late=late, ok=ok, ttft_ms=o[0], mean_tbt=mean_tbt,
                       max_gap=float(gaps.max()), maxL=float(L.max()), firstlate=int(np.argmax(L > 0)) if late else -1,
                       p99_gap=float(np.percentile(gaps, 99)) if n > 1 else 0.0)
        if not ok:
            offs[k] = o.astype(np.float32)
rows = []
for _, x in m.iterrows():
    k = (x["task_id"], x["call_index"], x["iteration"])
    f_ = feat.get(k, dict(n=0, late=0, ok=False))
    rid = tid2rid.get(x["task_id"])
    p = pol.get(rid) if rid else None
    rows.append(dict(task_id=x["task_id"], cls=x["class"], rel=x["rel"], rejected=bool(x["rejected"]), errored=bool(x["errored"]),
                     cutoff=bool(x["cutoff"]), rid=rid, arrival_us=p[0] if p else None, decided_us=p[1] if p else None,
                     inst=p[2] if p else None, eng_ttft_us=p[3] if p else None, offers=p[4] if p else None,
                     out_tokens=x.get("output_tokens"), in_tokens=x.get("input_tokens"), **f_))
df = pd.DataFrame(rows)
pickle.dump({"df": df, "offs": {tid2rid.get(k[0]): v for k, v in offs.items()}}, open(out, "wb"))
live = df[~df.cutoff]; served = live[~live.rejected]
print(tag, "n", len(live), "admitted%", 100 * served.ok.mean(), "missed", int((~served.ok).sum()), "served", len(served))
for c in BUDGETS:
    s = served[served.cls == c]
    print(" ", c, "served", len(s), "missed", int((~s.ok).sum()), "admitted%", 100 * s.ok.mean())
