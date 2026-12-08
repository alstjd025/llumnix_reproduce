# verify: engine-side ladder95 per routed request from policy log; gap decomposition. streamed.
import json,sys,collections,pickle
tag=sys.argv[1]
P=f'/NHNHOME/nxclab_simreplay/out/sim06_k1_policy_{tag}.jsonl'
B={'chat':(5000,50),'deepresearch':(10000,100),'swe':(7000,75)}
agg=collections.defaultdict(lambda: collections.defaultdict(float))
hist=collections.defaultdict(lambda: collections.Counter())
rows=[]
with open(P) as f:
  for l in f:
    if not l.startswith('{"kind":"request"'): continue
    d=json.loads(l)
    if d.get('decision')!='route' or not d.get('ttft_set'): continue
    a=d['arrival_us']/1e6
    if a<60 or a>3580: continue
    c=d['class']; T,TB=B[c]
    itl=[x/1000 for x in d['itl_us']]
    first=(d['decided_us']-d['arrival_us']+d['ttft_us'])/1000
    t=first; N=len(itl)+1; ontime=1 if t<=T else 0; firstlate=None if t<=T else 0
    lb=la=0.0; nlong=0; basesum=0; basen=0; mid=0
    for i,g in enumerate(itl,1):
      t+=g
      late = t> T+i*TB
      if late and firstlate is None: firstlate=i
      if not late: ontime+=1
      if g>2*TB:
        nlong+=1
        if firstlate is None: lb+=g-TB
        else: la+=g-TB
      else:
        basesum+=g; basen+=1
        if g>TB: mid+=1
      hist[c][min(int(g//(TB/2)),12)]+=1
    ok= ontime>=0.95*N
    k=(c,'pass' if ok else 'fail')
    A=agg[k]; A['n']+=1; A['nlong']+=nlong; A['xlong_before']+=lb; A['xlong_after']+=la
    A['base_mean_sum']+=(basesum/basen if basen else 0); A['mid']+=mid; A['gaps']+=len(itl)
    A['ttft']+=first; A['waited']+=(d['decided_us']-d['arrival_us'])/1000
    A['totexcess']+=sum(itl)-(N-1)*TB
    A['first_late_frac']+= (firstlate/N if firstlate is not None else 0)
    rows.append((d['id'],c,d['inst'],a,ok,nlong,lb,la,(basesum/basen if basen else 0),first,N,firstlate))
for k in sorted(agg):
  A=agg[k]; n=A['n']
  print(tag,k,'n=%d'%n, 'nlong/req=%.1f'%(A['nlong']/n),'xlong_before_ms/req=%.0f'%(A['xlong_before']/n),'xlong_after/req=%.0f'%(A['xlong_after']/n),
        'base_mean=%.1f'%(A['base_mean_sum']/n),'mid(TB<g<=2TB)/gaps=%.3f'%(A['mid']/max(A['gaps'],1)),'ttft=%.0f'%(A['ttft']/n),'waited=%.0f'%(A['waited']/n),'totexcess/req=%.0f'%(A['totexcess']/n))
for c in hist:
  tot=sum(hist[c].values()); print(tag,c,'gap hist in TB/2 bins:',' '.join('%d:%.3f'%(b,hist[c][b]/tot) for b in range(13)))
nf=sum(1 for r in rows if not r[4]); print(tag,'routed in window',len(rows),'fail',nf)
pickle.dump(rows,open(f'/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/verify/rows_{tag}.pkl','wb'))
