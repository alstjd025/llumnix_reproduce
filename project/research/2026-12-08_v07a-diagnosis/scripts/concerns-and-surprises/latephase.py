import json, pickle, sys, numpy as np
S='/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/concerns-and-surprises'
B={'chat':(5000,50),'deepresearch':(10000,100),'swe':(7000,75)}
tag=sys.argv[1]
R=pickle.load(open(f'{S}/req_{tag}.pkl','rb'))['reqs']
acc={}
OFF=65.0  # ms: client first chunk is ~65 ms after decided+ttft (checked on one request)
with open(f'/NHNHOME/nxclab_simreplay/out/sim06_k1_policy_{tag}.jsonl') as f:
    for l in f:
        if '"kind":"request"' not in l[:30]: continue
        d=json.loads(l)
        if d['decision']!='route': continue
        r=R[d['id']]
        if r['ok'] is None or r['cutoff'] or r['cls']=='deepresearch': continue
        c=r['cls']; tt,tb=B[c]
        itl=np.array(d.get('itl_us') or [],float)/1000
        t0=(r['dec']-r['arr']+r['ttft'])/1000+OFF
        times=np.concatenate([[t0],t0+np.cumsum(itl)])
        dl=tt+tb*np.arange(len(times))
        slack=dl-times
        late=np.where(slack<0)[0]
        k=late[0] if len(late) else len(times)
        big=itl>2*tb
        ex=np.clip(itl-tb,0,None)*big
        key=(c,'ok' if r['ok'] else 'fail')
        a=acc.setdefault(key,dict(n=0,nl=0,exb=0.,exa=0.,decb=[],deca=[],kfrac=[],minslack=[]))
        a['n']+=1
        if len(late): a['nl']+=1
        a['exb']+=ex[:max(0,k-1)].sum(); a['exa']+=ex[max(0,k-1):].sum()
        sm=itl[:max(0,k-1)][~big[:max(0,k-1)]]; sa=itl[max(0,k-1):][~big[max(0,k-1):]]
        if len(sm): a['decb'].append(sm.mean())
        if len(sa): a['deca'].append(sa.mean())
        a['kfrac'].append(k/len(times)); a['minslack'].append(slack[:20].min() if len(slack) else 0)
for k,a in sorted(acc.items()):
    print(tag,k,'n',a['n'],'ever-late',a['nl'],
      '| prefill-gap excess before first late token %.2f s/req, after %.2f s/req'%(a['exb']/a['n'],a['exa']/a['n']),
      '| decode-gap mean before %.1f ms, after %.1f ms'%(np.mean(a['decb']) if a['decb'] else 0,np.mean(a['deca']) if a['deca'] else 0),
      '| first-late position (fraction of tokens) p50 %.2f'%np.median(a['kfrac']))
