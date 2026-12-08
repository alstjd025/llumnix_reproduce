import json, pickle, sys, numpy as np
from collections import defaultdict
S='/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/concerns-and-surprises'
B={'chat':(5000,50),'deepresearch':(10000,100),'swe':(7000,75)}
CL=['chat','deepresearch','swe']
tag=sys.argv[1]
R=pickle.load(open(f'{S}/req_{tag}.pkl','rb'))['reqs']
snaps=[]   # per (t,inst) compact
preempt=defaultdict(int); firstseen={}
late_since={}  # request -> first t it was truly late while decoding
with open(f'/NHNHOME/nxclab_simreplay/sim10_truth/truth_{tag}_sim06_k1.jsonl') as f:
    for l in f:
        d=json.loads(l); t=d['t_us']; inst=d['inst']
        rq=d['requests']
        st=defaultdict(int); cls_any=defaultdict(int); cls_dec=defaultdict(int)
        late=defaultdict(int); slacks=defaultdict(list); wq=0; wtok=0
        for r in rq:
            m=R.get(r['id']); c=m['cls'] if m else 'unk'
            st[r['state']]+=1; cls_any[c]+=1
            if r['preemptions']>preempt[r['id']]: preempt[r['id']]=r['preemptions']
            if r['state']=='decoding':
                cls_dec[c]+=1
                if m:
                    tt,tb=B[c]
                    s=(m['arr']/1000+tt+r['tokens']*tb)-t/1000
                    slacks[c].append(s)
                    if s<0:
                        late[c]+=1
                        if r['id'] not in late_since: late_since[r['id']]=(t,r['tokens'])
            if r['state'] in ('waiting','preempted','running_prefill','in_transit'):
                wq+=1; wtok+=max(0,r['num_prompt']-r['num_computed'])
        kvu=1-d['kv_free_blocks']/max(1,d['kv_total_blocks'])
        snaps.append(dict(t=t,inst=inst,st=dict(st),cls_any=dict(cls_any),cls_dec=dict(cls_dec),late=dict(late),
            slack_p10={c:float(np.percentile(v,10)) for c,v in slacks.items()},
            slack_p50={c:float(np.percentile(v,50)) for c,v in slacks.items()},kvu=kvu,wq=wq,wtok=wtok))
pickle.dump(dict(snaps=snaps,preempt=dict(preempt),late_since=late_since),open(f'{S}/truth_{tag}.pkl','wb'))
print('done',tag,len(snaps))
