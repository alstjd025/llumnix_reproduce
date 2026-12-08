import pickle, sys, numpy as np, bisect
from collections import defaultdict
S='/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/concerns-and-surprises'
CL=['chat','deepresearch','swe']
for tag in sys.argv[1:]:
    R=pickle.load(open(f'{S}/req_{tag}.pkl','rb'))['reqs']; T=pickle.load(open(f'{S}/truth_{tag}.pkl','rb'))['snaps']
    routed=[r for r in R.values() if r['decision']=='route']
    # separation by routing, 3-min windows
    W=180e6; cnt=defaultdict(lambda: defaultdict(int))
    for r in routed: cnt[(int(r['dec']//W),r['inst'])][r['cls']]+=1
    all3=0; tot=0; pur=[]
    for k,v in cnt.items():
        n=sum(v.values()); tot+=1
        if all(v.get(c,0)>0 for c in CL): all3+=1
        pur.append(max(v.values())/n)
    print('=====',tag)
    print(f' routing, 3-min windows x instance: {tot} cells, all 3 classes routed in {100*all3/tot:.1f}%, max-class share mean {np.mean(pur):.3f}')
    # per class: how many instances got that class per window (spread)
    for c in CL:
        spread=[]; 
        for w in set(k[0] for k in cnt):
            spread.append(sum(1 for i in range(4) if cnt[(w,i)].get(c,0)>0))
        print(f'   {c}: instances receiving it per 3-min window mean {np.mean(spread):.2f}; share of class routed to its top instance per window mean ', end='')
        sh=[]
        for w in set(k[0] for k in cnt):
            v=[cnt[(w,i)].get(c,0) for i in range(4)]
            if sum(v)>0: sh.append(max(v)/sum(v))
        print(f'{np.mean(sh):.3f}')
    # empty-instance routing (C16): instance with 0 requests in the last truth snapshot before decision
    idx=defaultdict(list)
    for s in T: idx[s['inst']].append(s)
    times={i:[s['t'] for s in idx[i]] for i in idx}
    emp=defaultdict(int); nrt=defaultdict(int)
    for r in routed:
        i=r['inst']; j=bisect.bisect_right(times[i],r['dec'])-1
        if j<0: continue
        s=idx[i][j]; nrt[r['cls']]+=1
        if sum(s['st'].values())==0: emp[r['cls']]+=1
    print(' routed to an instance empty at the last truth snapshot:',{c:(emp[c],nrt[c]) for c in CL})
    # C15 oscillation: 500 ms bins, open = instance got >=1 route; only bins with unmet demand (a request that was pended spans the bin)
    B=500e3; nb=int(3700e6//B)+1
    got=np.zeros((4,nb),bool); demand=np.zeros(nb+2,int)
    for r in routed: got[r['inst'],int(r['dec']//B)]=True
    for r in R.values():
        if r['offers'] and r['offers']>1:
            a=int(r['arr']//B); b=int(r['dec']//B)
            demand[a]+=1; demand[b+1]-=1
    dem=np.cumsum(demand)[:nb]>0
    print(f' bins with pended demand: {dem.sum()} of {nb} ({100*dem.mean():.1f}%)')
    for i in range(4):
        g=got[i][dem]; sw=np.sum(g[1:]!=g[:-1]); 
        # run lengths of closed
        runs=[]; k=0
        for x in g:
            if not x: k+=1
            elif k: runs.append(k); k=0
        print(f'   inst{i}: open (>=1 route) in {100*g.mean():.1f}% of demand bins; open/closed switches {sw} = {sw/(dem.sum()*B/60e6):.1f}/min of demand time; closed run median {np.median(runs) if runs else 0:.0f} bins, p90 {np.percentile(runs,90) if runs else 0:.0f}')
