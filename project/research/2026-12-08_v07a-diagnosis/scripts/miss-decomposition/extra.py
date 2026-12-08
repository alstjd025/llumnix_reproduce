import pickle, sys, json, numpy as np, pandas as pd
D="/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/miss-decomposition"
B={"chat":(5000.,50.),"deepresearch":(10000.,100.),"swe":(7000.,75.)}
for tag in ["sim10d1","sim10d0"]:
    c=pickle.load(open(f"{D}/client_{tag}.pkl","rb")); df,offs=c["df"],c["offs"]
    R=pd.read_pickle(f"{D}/decomp_{tag}.pkl"); M=R[~R.ok].copy()
    tb=M.cls.map(lambda x:B[x][1])
    print(tag,"missed",len(M),"pace_mean>TBT",int((M.pace_mean>tb).sum()),"pace_mean>0.9TBT",int((M.pace_mean>0.9*tb).sum()))
    for cl,S in M.groupby("cls"):
        t=B[cl][1]; print("  ",cl,"pace_mean quartiles",np.nanpercentile(S.pace_mean,[25,50,75]).round(1),"/TBT",t, " n_pregap>0", int((S.n_pregap>0).sum()))
    # cf: pace gaps at 0.6*TBT (v0.62-like), stalls kept
    resc=0; resc2=0; n=0
    for _,r in M.iterrows():
        o=offs.get(r.rid)
        if o is None: continue
        ttft,tbt=B[r.cls]; o=o.astype(float); g=np.diff(o)
        st=g>2*tbt
        g2=g.copy(); g2[~st]=np.minimum(g2[~st],0.6*tbt)
        oo=np.concatenate([[o[0]],o[0]+np.cumsum(g2)]); idx=np.arange(len(oo))
        resc+= (len(oo)-(oo>ttft+idx*tbt).sum())>=0.95*len(oo)
        n+=1
    print("  cf pace gaps->min(gap,0.6*TBT), stalls kept: rescued",resc,"/",n)
    # lateness ~ admit time vs run phase
for tag in ["sim10d1","sim10d0","sim10sr2"]:
    last=None
    for l in open(f"/NHNHOME/nxclab_simreplay/sim10_truth/metrics_{tag}_sim06_k1.jsonl"): last=l
    m=json.loads(last)["metrics"]
    ks=[k for k in m if "late_excluded" in k or "traj_decisions_total" in k or "traj_base_uses" in k]
    print(tag,{k:m[k] for k in sorted(ks)})
