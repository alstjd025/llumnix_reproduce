import pickle, sys, numpy as np
from collections import defaultdict
S='/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/concerns-and-surprises'
CL=['chat','deepresearch','swe']
for tag in sys.argv[1:]:
    T=pickle.load(open(f'{S}/truth_{tag}.pkl','rb')); R=pickle.load(open(f'{S}/req_{tag}.pkl','rb'))['reqs']
    sn=[s for s in T['snaps'] if 60e6<=s['t']<=3600e6]
    print('=====',tag,'snapshots (60s..3600s, 4 inst)',len(sn))
    for i in range(4):
        si=[s for s in sn if s['inst']==i]
        n=len(si)
        dec=np.array([s['st'].get('decoding',0) for s in si]); wq=np.array([s['wq'] for s in si])
        all3=sum(1 for s in si if all(s['cls_any'].get(c,0)>0 for c in CL))
        all3d=sum(1 for s in si if all(s['cls_dec'].get(c,0)>0 for c in CL))
        share={c:np.sum([s['cls_dec'].get(c,0) for s in si])/max(1,dec.sum()) for c in CL}
        chatpres=sum(1 for s in si if s['cls_dec'].get('chat',0)>0)
        kvu=np.array([s['kvu'] for s in si])
        latefrac={c:np.sum([s['late'].get(c,0) for s in si])/max(1,np.sum([s['cls_dec'].get(c,0) for s in si])) for c in CL}
        print(f" inst{i}: decoding mean {dec.mean():.1f}; queued(waiting/preempted/prefill/transit) mean {wq.mean():.1f}; all 3 classes present (any state) {100*all3/n:.1f}% of snapshots, all 3 decoding {100*all3d/n:.1f}%; chat decoding present {100*chatpres/n:.1f}%")
        print("    decode-share by class "+' '.join(f'{c}={100*share[c]:.1f}%' for c in CL)+f"; KV used mean {kvu.mean():.3f}, >0.95 {100*np.mean(kvu>0.95):.1f}%, >0.98 {100*np.mean(kvu>0.98):.1f}%")
        print("    decoding residents truly late (slack<0 vs arrival+TTFT+tokens*TBT) "+' '.join(f'{c}={100*latefrac[c]:.1f}%' for c in CL))
    # overall
    tot=defaultdict(int); late=defaultdict(int)
    for s in sn:
        for c in CL: tot[c]+=s['cls_dec'].get(c,0); late[c]+=s['late'].get(c,0)
    print(' ALL: truly-late share of decoding residents', {c:round(100*late[c]/max(1,tot[c]),1) for c in CL}, 'mean decoding residents per instance-snapshot', round(sum(tot.values())/len(sn),1))
    # preemptions per class
    pc=defaultdict(int); pr=defaultdict(int)
    for rid,k in T['preempt'].items():
        c=R[rid]['cls'] if rid in R else 'unk'; pc[c]+=k; pr[c]+=1 if k>0 else 0
    print(' preemptions by class (events from truth max per request)',dict(pc),' requests preempted',dict(pr))
    # failing admitted & preempted
    fp=sum(1 for rid,k in T['preempt'].items() if k>0 and rid in R and R[rid]['ok']==False)
    print(' preempted requests that failed ladder95:',fp,'of',sum(1 for k in T['preempt'].values() if k>0))
    # late_since vs fail
    ls=T['late_since']; fails=[rid for rid,r in R.items() if r['decision']=='route' and r['ok']==False and not r['cutoff']]
    have=[rid for rid in fails if rid in ls]
    print(' failed admitted that were observed truly late while decoding:',len(have),'of',len(fails))
    if have:
        tok=np.array([ls[rid][1] for rid in have]); print('   tokens produced when first seen late p25/50/75',np.percentile(tok,[25,50,75]))
