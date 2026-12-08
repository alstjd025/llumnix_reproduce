import pickle, sys, numpy as np, re, json
from collections import defaultdict
S='/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/concerns-and-surprises'
P=json.load(open('/home/nxclab/llumnix_reproduce/deploy/profiling/llama31-70b-b200-tp2/fluidserve.json'))['classes']
prof={c['name']:c for c in P}
for tag in sys.argv[1:]:
    R=pickle.load(open(f'{S}/req_{tag}.pkl','rb'))['reqs']
    print('=====',tag)
    for c in ['chat','deepresearch','swe']:
        L=np.array([r['ntok'] for r in R.values() if r['cls']==c and r['decision']=='route' and r['ntok']>0])
        pc=prof[c]; g=np.array(pc['grid']); s=np.array(pc['survival']); last=g[np.where(s>0)[0][-1]]
        print(f' {c}: trace output tokens mean {L.mean():.0f} p50 {np.median(L):.0f} p90 {np.percentile(L,90):.0f} p99 {np.percentile(L,99):.0f} max {L.max()} (profile mean {pc["mean"]:.0f} p50 {pc["p50"]:.0f} p90 {pc["p90"]:.0f} p99 {pc["p99"]:.0f}); last grid point with survival>0 = {last}; requests longer: {np.sum(L>last)} of {len(L)}')
    # session stickiness: consecutive routed calls of one session on the same instance
    sess=defaultdict(list)
    for r in R.values():
        if r['decision']!='route' or not r['task']: continue
        t=r['task']
        m=re.match(r'(sg-\d+)-t(\d+)__',t)
        if m: key=('chat',m.group(1)); order=int(m.group(2))
        else:
            m=re.match(r'(.*)__call(\d+)__',t)
            if not m: continue
            key=(r['cls'],m.group(1)); order=int(m.group(2))
        sess[key].append((order,r['inst']))
    for c in ['chat','deepresearch','swe']:
        same=tot=0
        for k,v in sess.items():
            if k[0]!=c: continue
            v.sort()
            for a,b in zip(v,v[1:]): tot+=1; same+= a[1]==b[1]
        print(f'  {c}: consecutive routed calls of one session on the same instance {same} of {tot} ({100*same/max(1,tot):.1f}%)')
