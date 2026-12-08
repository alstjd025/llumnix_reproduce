import json, pickle, sys, numpy as np
S='/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/concerns-and-surprises'
B={'chat':(5000,50),'deepresearch':(10000,100),'swe':(7000,75)}
tag=sys.argv[1]
R=pickle.load(open(f'{S}/req_{tag}.pkl','rb'))['reqs']
acc={}
with open(f'/NHNHOME/nxclab_simreplay/out/sim06_k1_policy_{tag}.jsonl') as f:
    for l in f:
        if '"kind":"request"' not in l[:30]: continue
        d=json.loads(l)
        if d['decision']!='route': continue
        r=R[d['id']]
        if r['ok'] is None or r['cutoff']: continue
        c=r['cls']; tbt=B[c][1]*1000
        itl=np.array(d.get('itl_us') or [],dtype=float)
        if len(itl)==0: continue
        big=itl>2*tbt
        key=(c,'ok' if r['ok'] else 'fail')
        a=acc.setdefault(key,dict(n=0,tok=0,sum=0.,sumbig=0.,nbig=0,sumsmall=0.,nsmall=0,mean_small=[],ex_big=0.,ex_small=0.,ttft_slack=[]))
        a['n']+=1; a['tok']+=len(itl); a['sum']+=itl.sum()
        a['sumbig']+=itl[big].sum(); a['nbig']+=big.sum(); a['sumsmall']+=itl[~big].sum(); a['nsmall']+=(~big).sum()
        a['ex_big']+=np.clip(itl[big]-tbt,0,None).sum(); a['ex_small']+=(itl[~big]-tbt).sum()
        if (~big).sum()>0: a['mean_small'].append(itl[~big].mean()/1000)
        a['ttft_slack'].append(B[c][0]-((r['dec']-r['arr']+r['ttft'])/1000))
for k in sorted(acc):
    a=acc[k]
    print(tag,k,'n',a['n'],'mean itl ms %.1f'%(a['sum']/a['tok']/1000),
      '| gaps>2xTBT: share of tokens %.3f, mean %.0f ms, excess over TBT %.1f s/request'%(a['nbig']/a['tok'],a['sumbig']/max(1,a['nbig'])/1000,a['ex_big']/a['n']/1e6),
      '| other gaps mean %.1f ms, net (gap-TBT) %.1f s/request'%(a['sumsmall']/max(1,a['nsmall'])/1000,a['ex_small']/a['n']/1e6),
      '| per-request mean small gap p50/p90 %.1f/%.1f'%tuple(np.percentile(a['mean_small'],[50,90])),
      '| slack after first token p50 %.0f ms'%np.median(a['ttft_slack']))
