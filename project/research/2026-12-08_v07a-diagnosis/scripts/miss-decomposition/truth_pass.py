#!/usr/bin/env python3
"""Stream a BLIS truth log once. Per request: instance, state run-length segments
[(t_us, state, preemptions)], max preemptions. Per instance per sample: counts by state,
kv_free, uncomputed prompt tokens of running_prefill/waiting/preempted requests."""
import json, sys, pickle, collections
tag = sys.argv[1]
src = f"/NHNHOME/nxclab_simreplay/sim10_truth/truth_{tag}_sim06_k1.jsonl"
out = sys.argv[2]
req = {}   # id -> dict(inst, segs=[(t,state,pre)], maxpre)
inst_ts = collections.defaultdict(list)  # inst -> list of tuples
with open(src) as f:
    for line in f:
        d = json.loads(line)
        t = d["t_us"]; i = d["inst"]
        cnt = collections.Counter(); unc = 0; kvreq = 0
        for r in d["requests"]:
            st = r["state"]; cnt[st] += 1
            if st in ("running_prefill", "waiting", "preempted"):
                unc += max(0, r["num_tokens"] - r["num_computed"])
            kvreq += r["kv_blocks"]
            rid = r["id"]
            e = req.get(rid)
            pre = r["preemptions"]
            # recompute after preemption is reported as running_prefill with preemptions>0
            if e is None:
                req[rid] = e = {"inst": i, "segs": [(t, st, pre)], "maxpre": pre, "first_t": t, "last_t": t}
            else:
                if e["segs"][-1][1] != st or e["segs"][-1][2] != pre:
                    e["segs"].append((t, st, pre))
                e["maxpre"] = max(e["maxpre"], pre); e["last_t"] = t
                if e["inst"] != i:
                    e["inst_changed"] = True
        inst_ts[i].append((t, cnt["decoding"], cnt["running_prefill"], cnt["waiting"], cnt["preempted"],
                           cnt["in_transit"], d["kv_free_blocks"], d["kv_total_blocks"], unc))
pickle.dump({"req": req, "inst_ts": dict(inst_ts)}, open(out, "wb"))
print(tag, "requests", len(req), "samples", {k: len(v) for k, v in inst_ts.items()})
