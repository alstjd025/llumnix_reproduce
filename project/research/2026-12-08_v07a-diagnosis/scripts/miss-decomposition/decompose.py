#!/usr/bin/env python3
import pickle, sys, bisect, collections, json
import numpy as np, pandas as pd
D = "/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/miss-decomposition"
tag = sys.argv[1]
STALL_MULT = float(sys.argv[2]) if len(sys.argv) > 2 else 2.0
B = {"chat": (5000.0, 50.0), "deepresearch": (10000.0, 100.0), "swe": (7000.0, 75.0)}
c = pickle.load(open(f"{D}/client_{tag}.pkl", "rb")); df, offs = c["df"], c["offs"]
t = pickle.load(open(f"{D}/truth_{tag}.pkl", "rb")); treq, its = t["req"], t["inst_ts"]
live = df[~df.cutoff]; served = live[~live.rejected].copy()
print(f"== {tag}: served(admitted denominator) {len(served)}, missed {int((~served.ok).sum())}")

def episodes(e):
    """preemption episode windows (start_us, end_us) and whether before first token"""
    eps = []; segs = e["segs"]; prev_pre = segs[0][2]
    if prev_pre > 0:
        eps.append([segs[0][0] - 500000, None])
    for k in range(1, len(segs)):
        ts, st, pre = segs[k]
        if pre > prev_pre:
            eps.append([segs[k - 1][0] if k > 0 else ts - 500000, None])
            # actually preemption happened in (sample before ts, ts]; use ts-500ms
            eps[-1][0] = ts - 500000
        if st == "decoding" and eps and eps[-1][1] is None:
            eps[-1][1] = ts
        prev_pre = pre
    for ep in eps:
        if ep[1] is None:
            ep[1] = e["last_t"] + 500000
    return eps

def state_time(e):
    tt = collections.Counter(); segs = e["segs"]
    for k in range(len(segs)):
        end = segs[k + 1][0] if k + 1 < len(segs) else e["last_t"] + 500000
        tt[segs[k][1]] += (end - segs[k][0]) / 1000.0
    return tt

def ladder_ok(o, ttft, tbt):
    idx = np.arange(len(o)); late = (o > ttft + idx * tbt).sum()
    return (len(o) - late) >= 0.95 * len(o)

rows = []
align = []
for _, r in served.iterrows():
    cls = r.cls; ttft, tbt = B[cls]
    e = treq.get(r.rid)
    pre = e["maxpre"] if e else 0
    rec = dict(rid=r.rid, cls=cls, inst=r.inst, ok=r.ok, n=r.n, preempted=pre > 0, npre=pre,
               ttft_ms=r.get("ttft_ms"), mean_tbt=r.get("mean_tbt"), rel=r.rel,
               pend_ms=(r.decided_us - r.arrival_us) / 1000 if r.decided_us == r.decided_us and r.decided_us is not None else np.nan,
               decided_us=r.decided_us, out_tokens=r.out_tokens, in_tokens=r.in_tokens)
    if e:
        st = state_time(e)
        rec.update(t_wait=st["waiting"], t_transit=st["in_transit"], t_preempted=st["preempted"])
    if not r.ok and r.rid in offs and r.n > 0:
        o = offs[r.rid].astype(np.float64); n = len(o)
        ft_abs = r.decided_us + r.eng_ttft_us  # engine first-token time, sim clock
        if e and treq[r.rid]["segs"]:
            pass
        abs_t = ft_abs + (o - o[0]) * 1000.0
        eps = episodes(e) if e else []
        g = np.diff(o)
        cat = np.zeros(len(g), dtype=np.int8)  # 0 pace, 1 stall, 2 preempt
        for j in range(len(g)):
            a, b = abs_t[j], abs_t[j + 1]
            if any(a < ep[1] and b > ep[0] for ep in eps):
                cat[j] = 2
            elif g[j] > STALL_MULT * tbt:
                cat[j] = 1
        pre_before_first = any(ep[0] < ft_abs for ep in eps)
        idx = np.arange(n); L = o - (ttft + idx * tbt)
        ks = int(np.argmax(L))
        ex = g - tbt
        e0 = o[0] - ttft
        sub = ex[:ks]; cs = cat[:ks]
        rec.update(e0=e0, Lmax=L[ks], ex_pace=float(sub[cs == 0].sum()), ex_stall=float(sub[cs == 1].sum()),
                   ex_pre=float(sub[cs == 2].sum()), n_stall=int((cat == 1).sum()), n_pregap=int((cat == 2).sum()),
                   max_gap=float(g.max()) if len(g) else 0.0, pre_before_first=pre_before_first,
                   pace_mean=float(g[cat == 0].mean()) if (cat == 0).any() else np.nan,
                   stall_ms_total=float(g[cat == 1].sum()), pre_ms_total=float(g[cat == 2].sum()),
                   ft_engine_after_decide_ms=r.eng_ttft_us / 1000.0)
        # counterfactuals
        def rebuild(o0, gg):
            return np.concatenate([[o0], o0 + np.cumsum(gg)]) if len(gg) else np.array([o0])
        o0f = min(o[0], ttft)
        gT = g.copy()
        rec["cf_ttft"] = ladder_ok(rebuild(o0f, g), ttft, tbt)
        gp = g.copy(); gp[cat == 2] = np.minimum(gp[cat == 2], tbt); rec["cf_pre"] = ladder_ok(rebuild(o[0], gp), ttft, tbt)
        gs = g.copy(); gs[cat == 1] = np.minimum(gs[cat == 1], tbt); rec["cf_stall"] = ladder_ok(rebuild(o[0], gs), ttft, tbt)
        gq = g.copy(); gq[cat == 0] = np.minimum(gq[cat == 0], tbt); rec["cf_pace"] = ladder_ok(rebuild(o[0], gq), ttft, tbt)
        gsp = gs.copy(); gsp[cat == 2] = np.minimum(gsp[cat == 2], tbt); rec["cf_stall_pre"] = ladder_ok(rebuild(o[0], gsp), ttft, tbt)
        rec["cf_ttft_pre"] = ladder_ok(rebuild(o0f, gp), ttft, tbt)
        rec["cf_all_but_pace"] = ladder_ok(rebuild(o0f, gsp), ttft, tbt)
        if e:
            first_tr = [s for s in e["segs"] if True]
    rows.append(rec)
R = pd.DataFrame(rows)
R.to_pickle(f"{D}/decomp_{tag}.pkl")
M = R[~R.ok]
def pct(a, b): return f"{a}/{b} ({100*a/max(b,1):.1f}%)"
for cl in ["all", "chat", "swe", "deepresearch"]:
    S = R if cl == "all" else R[R.cls == cl]; Mm = S[~S.ok]
    print(f"-- {cl}: served {len(S)} missed {len(Mm)} admitted% {100*S.ok.mean():.2f}")
    if len(Mm) == 0: continue
    ttft = B["chat"][0] if cl == "all" else B[cl][0]
    print("  preempted among missed", pct(int(Mm.preempted.sum()), len(Mm)), "; preempted among passed", pct(int(S[S.ok].preempted.sum()), int(S.ok.sum())))
    print("  miss rate if preempted", pct(int((~S[S.preempted].ok).sum()), int(S.preempted.sum())), "; if not preempted", pct(int((~S[~S.preempted].ok).sum()), int((~S.preempted).sum())))
    lt = Mm.e0 > 0
    print("  first token late (TTFT>budget) among missed", pct(int(lt.sum()), len(Mm)))
    for k in ["cf_ttft", "cf_pre", "cf_stall", "cf_pace", "cf_stall_pre", "cf_ttft_pre", "cf_all_but_pace"]:
        print(f"  rescued by {k}", pct(int(Mm[k].sum()), len(Mm)))
    tb = Mm.cls.map(lambda x: B[x][1]); tt = Mm.cls.map(lambda x: B[x][0])
    both = (Mm.ttft_ms <= tt) & (Mm.mean_tbt <= tb)
    print("  missed with TTFT<=budget AND mean TBT<=budget", pct(int(both.sum()), len(Mm)))
    print("  missed with mean TBT<=budget", pct(int((Mm.mean_tbt <= tb).sum()), len(Mm)))
    print("  worst-point lateness decomposition (mean ms): e0 %.0f, pace %.0f, stall %.0f, preempt %.0f, Lmax %.0f" % (
        Mm.e0.clip(lower=0).mean(), Mm.ex_pace.mean(), Mm.ex_stall.mean(), Mm.ex_pre.mean(), Mm.Lmax.mean()))
    print("  median pace gap (non-stall non-preempt) ms %.1f; median n_stall %.0f; median max_gap %.0f; median stall total ms %.0f" % (
        Mm.pace_mean.median(), Mm.n_stall.median(), Mm.max_gap.median(), Mm.stall_ms_total.median()))
    print("  median pend wait missed %.0f passed %.0f ms; mean engine wait(waiting state) missed %.0f passed %.0f ms" % (
        Mm.pend_ms.median(), S[S.ok].pend_ms.median(), Mm.t_wait.mean(), S[S.ok].t_wait.mean()))
    print("  missed by instance", Mm.inst.value_counts().sort_index().to_dict(), " served by instance", S.inst.value_counts().sort_index().to_dict())
    # primary cause assignment
def primary(x):
    if x.cf_ttft and x.e0 > 0: return "TTFT"
    if x.cf_pre: return "preemption"
    if x.cf_stall: return "stall(no preempt)"
    if x.cf_pace: return "steady pace"
    if x.cf_stall_pre: return "stall+preempt"
    if x.cf_all_but_pace: return "TTFT+stall+preempt"
    return "mixed incl. pace"
M = M.assign(primary=M.apply(primary, axis=1))
print("primary cause (single-fix order TTFT>preempt>stall>pace):")
print(pd.crosstab(M.primary, M.cls, margins=True))
# time profile of misses (5 min bins)
R["bin"] = (R.rel // 300).astype(int)
print("miss rate per 5-min bin:", {int(b): round(100 * (1 - g.ok.mean()), 1) for b, g in R.groupby("bin")})
