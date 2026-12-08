#!/usr/bin/env python3
"""Gap-level view: distribution of inter-token gaps for all served requests (by class),
for missed requests: when they first became late, admissions to their instance before/after,
share of stall time after first-late, prefill presence on the instance during stalls."""
import pickle, sys, bisect, collections
import numpy as np, pandas as pd
D = "/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/miss-decomposition"
tag = sys.argv[1]
B = {"chat": (5000.0, 50.0), "deepresearch": (10000.0, 100.0), "swe": (7000.0, 75.0)}
c = pickle.load(open(f"{D}/client_{tag}.pkl", "rb")); df, offs = c["df"], c["offs"]
t = pickle.load(open(f"{D}/truth_{tag}.pkl", "rb")); treq, its = t["req"], t["inst_ts"]
R = pd.read_pickle(f"{D}/decomp_{tag}.pkl")
for col in ["cf_ttft", "cf_pre", "cf_stall", "cf_pace", "cf_stall_pre", "cf_ttft_pre", "cf_all_but_pace"]:
    if col in R:
        M = R[~R.ok]
        print(tag, col, "rescues", int(M[col].astype(bool).sum()), "/", len(M))
served = df[(~df.cutoff) & (~df.rejected)]
# all routes per instance (window only) sorted by decided_us
routes = {i: np.sort(served[served.inst == i].decided_us.dropna().values) for i in range(4)}
its_t = {i: np.array([x[0] for x in its[i]]) for i in its}
its_pf = {i: np.array([x[2] for x in its[i]]) for i in its}   # running_prefill count
its_unc = {i: np.array([x[8] for x in its[i]]) for i in its}
its_dec = {i: np.array([x[1] for x in its[i]]) for i in its}
its_wait = {i: np.array([x[3] + x[4] for x in its[i]]) for i in its}
rows = []
gap_hist = collections.Counter()
srv = served.set_index("rid")
for rid, o in offs.items():
    if rid not in srv.index: continue
    r = srv.loc[rid]
    if r.ok or r.n == 0: continue
    ttft, tbt = B[r.cls]
    o = o.astype(np.float64); n = len(o); idx = np.arange(n)
    L = o - (ttft + idx * tbt)
    ft_abs = r.decided_us + r.eng_ttft_us
    abs_t = ft_abs + (o - o[0]) * 1000
    g = np.diff(o)
    fl = int(np.argmax(L > 0))
    t_late = abs_t[fl]
    inst = int(r.inst)
    rt = routes[inst]
    a0 = bisect.bisect_right(rt, r.decided_us); a1 = bisect.bisect_right(rt, t_late); a2 = bisect.bisect_right(rt, abs_t[-1])
    st = g > 2 * tbt
    stall_after = g[st & (np.arange(len(g)) >= fl - 1)].sum() if fl > 0 else g[st].sum()
    # instance state at stall midpoints
    mids = (abs_t[:-1][st] + abs_t[1:][st]) / 2
    k = np.clip(np.searchsorted(its_t[inst], mids) - 1, 0, len(its_t[inst]) - 1)
    for x in g[st]:
        gap_hist[int(x // 100) * 100] += 1
    rows.append(dict(rid=rid, cls=r.cls, inst=inst, n=n, admit_to_late_s=(t_late - r.decided_us) / 1e6,
                     life_s=(abs_t[-1] - r.decided_us) / 1e6, late_idx_frac=fl / n,
                     routes_before_late=a1 - a0, routes_after_late=a2 - a1,
                     stall_total=g[st].sum(), stall_after_late=stall_after,
                     pf_at_stall=float((its_pf[inst][k] > 0).mean()) if len(k) else np.nan,
                     unc_at_stall=float(its_unc[inst][k].mean()) if len(k) else np.nan,
                     dec_at_stall=float(its_dec[inst][k].mean()) if len(k) else np.nan,
                     nstall=int(st.sum()), med_stall=float(np.median(g[st])) if st.any() else 0,
                     slack_budget=ttft + (n - 1) * tbt - (o[-1]), decode_nonstall=g[~st].sum(),
                     allowance=ttft + (n - 1) * tbt))
X = pd.DataFrame(rows)
X.to_pickle(f"{D}/stalls_{tag}.pkl")
print(f"== {tag} missed analysed {len(X)}")
for cl, S in [("all", X)] + list(X.groupby("cls")):
    print(f"-- {cl} n={len(S)}")
    print("  median admit->first-late s %.1f, median life s %.1f, median frac of tokens before late %.2f" % (S.admit_to_late_s.median(), S.life_s.median(), S.late_idx_frac.median()))
    print("  routes to same instance: median before late %d, after late %d (sum before %d, after %d)" % (S.routes_before_late.median(), S.routes_after_late.median(), S.routes_before_late.sum(), S.routes_after_late.sum()))
    print("  stall total ms median %.0f, stall after late / stall total (sum) %.3f" % (S.stall_total.median(), S.stall_after_late.sum() / S.stall_total.sum()))
    print("  stalls: median count %.0f, median stall gap ms %.0f, frac of stall midpoints with running_prefill on inst (mean) %.3f, mean uncomputed prompt tokens %.0f, mean decoding reqs %.1f" % (
        S.nstall.median(), S.med_stall.median(), S.pf_at_stall.mean(), S.unc_at_stall.mean(), S.dec_at_stall.mean()))
    print("  allowance (TTFT+(n-1)TBT) median ms %.0f; non-stall decode time median %.0f; stall total median %.0f" % (S.allowance.median(), S.decode_nonstall.median(), S.stall_total.median()))
print("stall gap histogram (100ms bins, count):", sorted(gap_hist.items())[:25])
