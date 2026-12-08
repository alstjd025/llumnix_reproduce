# Reconstruct, for sampled routed decisions, (1) the v0.7-alpha judgment-D style expected-KV peak of the
# instance's admitted set + q (survival-weighted, no future arrivals), from the BLIS truth snapshot just
# before the decision, (2) the stock test quantity, and (3) the realised peaks: of the same fixed set, and of
# the whole instance, over the next W seconds. Approximation of the policy's computation, not bit-exact.
import json,sys,csv,bisect,math
import numpy as np, pandas as pd
tag=sys.argv[1]; out=sys.argv[2]; EVERY=int(sys.argv[3]); W=int(sys.argv[4])  # W snapshots (500 ms each)
prof=json.load(open('/home/nxclab/llumnix_reproduce/deploy/profiling/llama31-70b-b200-tp2/fluidserve.json'))
P={c['name']:(np.array(c['grid'],float),np.array(c['survival'],float)) for c in prof['classes']}
def surv(cls,j):
  g,s=P[cls]; return np.interp(j,g,s)
preq=pd.read_csv(f'{out}/preq_{tag}.csv'); preq=preq[preq.decision=='route']
cls=dict(zip(preq.id,preq['class'])); dec=preq[['id','inst','decided_us','class']].sort_values('decided_us')
ri=pd.read_csv(f'{out}/reqinfo_{tag}.csv'); prompt=dict(zip(ri.id,ri.num_prompt))
# load truth
snaps={i:[] for i in range(4)}   # per inst list of (t, total, free, reqs list)
series={}   # (inst,id) -> dict snapidx->kv_blocks
with open(f'/NHNHOME/nxclab_simreplay/sim10_truth/truth_{tag}_sim06_k1.jsonl') as f:
  for l in f:
    d=json.loads(l); i=d['inst']; si=len(snaps[i])
    rs=[(r['id'],r['state'],r['kv_blocks'],r['num_prompt'],r['num_computed'],r['engine_out']) for r in d['requests']]
    snaps[i].append((d['t_us'],d['kv_total_blocks'],d['kv_free_blocks'],rs))
    for r in rs: series.setdefault((i,r[0]),{})[si]=r[2]
times={i:[s[0] for s in snaps[i]] for i in range(4)}
GR=np.arange(0,8192)  # steps
w=csv.writer(open(f'{out}/recon_{tag}.csv','w'))
w.writerow(['id','class','inst','decided_us','snap_t','used_frac','sharing','stock_tokens','cap_tokens','exp_peak_logical','pool_logical','exp_peak_step','kv0_logical','queued_tokens','n_members','real_fixed_peak_logical','real_total_peak_logical','real_phys_peak_frac','preempt_next_W'])
dl=dec.values.tolist()
for n,(rid,inst,tdec,c) in enumerate(dl):
  if n%EVERY: continue
  inst=int(inst); k=bisect.bisect_right(times[inst],tdec)-1
  if k<0: continue
  t0,tot,free,rs=snaps[inst][k]
  phys=(tot-free)*16; sumkv=sum(r[2] for r in rs)*16
  sharing=min(1,phys/sumkv) if sumkv>16000 and phys>16000 else 1.0
  # members: snapshot requests + routed to inst after snapshot and before this decision + q
  mem=[]  # (cls, prompt, j, queued, uncomputed)
  ids=set()
  for (i_,st,kvb,npmt,ncomp,eo) in rs:
    cl=cls.get(i_); 
    if cl is None: continue
    ids.add(i_)
    if st=='decoding': mem.append((cl,npmt,eo,False,0))
    else: mem.append((cl,npmt,max(0,eo),True,max(0,npmt+max(0,eo)-ncomp)))
  lo=bisect.bisect_right(dec.decided_us.values, t0)
  later=[]
  for (i2,inst2,t2,c2) in dl[lo:n]:
    if int(inst2)==inst and t2<=tdec and i2 not in ids: mem.append((c2,prompt.get(i2,0),0,True,prompt.get(i2,0))); later.append(i2)
  mem.append((c,prompt.get(rid,0),0,True,prompt.get(rid,0)))
  # expected KV on step grid
  ekv=np.zeros(len(GR)); pos=0.0; kv0=0.0; qtok=0.0
  for (cl,p,j,qd,unc) in mem:
    if qd:
      pos+=unc; entry=int(math.ceil(pos/8192-1e-9)); qtok+=unc
    else:
      entry=0; kv0+=p+j
    sj=surv(cl,j)
    if sj<=1e-9: continue
    t=np.arange(0,len(GR)-entry)
    S=surv(cl,j+t)/sj
    ekv[entry:]+=S*(p+j+t)
  pk=int(ekv.argmax()); epk=float(ekv[pk])
  stock=phys+qtok   # physical used + all uncomputed (incl. q, without prefix hit)
  # realised
  fixed=np.zeros(W); total=np.zeros(W); physs=np.zeros(W)
  setids=[r[0] for r in rs]+later+[rid]
  for x in setids:
    sr=series.get((inst,x))
    if not sr: continue
    for s in range(k,min(k+W,len(snaps[inst]))):
      v=sr.get(s)
      if v: fixed[s-k]+=v*16
  for s in range(k,min(k+W,len(snaps[inst]))):
    tt,tot2,fr2,rs2=snaps[inst][s]; total[s-k]=sum(r[2] for r in rs2)*16; physs[s-k]=(tot2-fr2)/tot2
  w.writerow([rid,c,inst,tdec,t0,round((tot-free)/tot,5),round(sharing,4),int(stock),tot*16,int(epk),int(tot*16/sharing),pk,int(kv0),int(qtok),len(mem),int(fixed.max()),int(total.max()),round(physs.max(),5),''])
