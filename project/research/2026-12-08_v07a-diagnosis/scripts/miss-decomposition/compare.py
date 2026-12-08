#!/usr/bin/env python3
"""Run-level comparison: instance occupancy from truth log, and inter-token gap distribution for
all routed requests from the policy log (itl_us), by class."""
import pickle, sys, json, collections
import numpy as np, pandas as pd
D = "/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/miss-decomposition"
tag = sys.argv[1]
TBT = {"chat": 50.0, "deepresearch": 100.0, "swe": 75.0}
t = pickle.load(open(f"{D}/truth_{tag}.pkl", "rb"))
print(f"== {tag}")
for i, ts in sorted(t["inst_ts"].items()):
    a = np.array(ts, dtype=float)
    a = a[(a[:, 0] >= 60e6) & (a[:, 0] <= 3600e6)]
    print(f" inst{i}: mean decoding {a[:,1].mean():.1f} (p90 {np.percentile(a[:,1],90):.0f}), frac samples running_prefill>0 {(a[:,2]>0).mean():.3f}, "
          f"frac waiting/preempted>0 {((a[:,3]+a[:,4])>0).mean():.3f}, mean uncomputed prompt {a[:,8].mean():.0f}, "
          f"mean KV used frac {1-(a[:,6]/a[:,7]).mean():.3f}, frac KV used>0.97 {((1-a[:,6]/a[:,7])>0.97).mean():.3f}")
# gaps
st = collections.defaultdict(lambda: dict(n=0, s=0.0, over=0, over_s=0.0, over2=0, reqs=0, gt_budget=0))
hist = collections.defaultdict(collections.Counter)
with open(f"/NHNHOME/nxclab_simreplay/out/sim06_k1_policy_{tag}.jsonl") as f:
    for l in f:
        if not l.startswith('{"kind":"request"') or '"decision":"route"' not in l:
            continue
        r = json.loads(l)
        if not (60e6 <= r["arrival_us"] <= 3580e6): continue
        g = np.array(r["itl_us"] or [], dtype=float) / 1000
        if len(g) == 0: continue
        c = r["class"]; b = TBT[c]; s = st[c]
        s["n"] += len(g); s["s"] += g.sum(); o = g > 2 * b
        s["over"] += int(o.sum()); s["over_s"] += g[o].sum(); s["reqs"] += 1
        s["gt_budget"] += int(g.mean() > b)
        for x in g: hist[c][min(int(x // 25) * 25, 600)] += 1
for c, s in st.items():
    print(f" {c}: routed reqs {s['reqs']}, gaps {s['n']}, mean gap {s['s']/s['n']:.1f} ms, gaps>2xTBT {s['over']} ({100*s['over']/s['n']:.2f}%), "
          f"time share in those gaps {100*s['over_s']/s['s']:.1f}%, requests with mean gap>TBT {s['gt_budget']} ({100*s['gt_budget']/s['reqs']:.1f}%)")
    h = hist[c]; tot = sum(h.values())
    print("   gap hist (25ms bins, % of gaps):", {k: round(100 * v / tot, 2) for k, v in sorted(h.items())})
