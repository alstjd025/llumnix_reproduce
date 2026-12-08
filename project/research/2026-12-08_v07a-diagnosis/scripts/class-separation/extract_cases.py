# Build reconstruction cases: per sampled routed decision, the truth state of all 4 instances at the last
# snapshot at or before the decision, q's prompt/output, and an approximate per-instance prefix hit.
import json,sys,random,re,csv,collections
tag=sys.argv[1]; D=sys.argv[2]; per=int(sys.argv[3])
RUN=f"/NHNHOME/nxclab_simreplay/sim_results/261123_2138_sim06k1_fsxdual62_shift__sim_{tag}"
NOM={'chat':50,'swe':75,'deepresearch':100}; TIER={'chat':50,'swe':25,'deepresearch':100}
rec={}
for l in open(f"{D}/req_{tag}.tsv"):
    p=l.rstrip('\n').split('\t'); rec[p[0]]=dict(cls=p[1],arr=int(p[2]),dec=p[3],t=int(p[4]),inst=p[6])
task={}
for l in open(f"{RUN}/request_ids.jsonl"):
    d=json.loads(l); task[d['request_id'].replace('cmpl-','')]=d['task_id']
io={}
with open(f"{RUN}/metrics.csv") as f:
    for r in csv.DictReader(f):
        try: io[r['task_id']]=(int(r['input_tokens']),int(r['output_tokens'] or 0))
        except: pass
def skey(t,c):
    t=re.sub(r'__r\d+$','',t)
    if c=='chat': return re.sub(r'-t\d+$','',t)
    if c=='swe': return re.sub(r'__call\d+$','',t)
    return t
# previous routed call of same session: instance and its prompt+output (prefix-hit proxy)
ses=collections.defaultdict(list)
for rid,r in rec.items():
    if r['dec']=='route' and rid in task: ses[skey(task[rid],r['cls'])].append((r['t'],rid))
prev={}
for k,v in ses.items():
    v.sort()
    for a,b in zip(v,v[1:]):
        pa=io.get(task[a[1]]); prev[b[1]]=(rec[a[1]]['inst'], (pa[0]+pa[1]) if pa else 0, a[0])
random.seed(7)
pool=collections.defaultdict(list)
for rid,r in rec.items():
    if r['dec']=='route' and 900e6<=r['t']<=3500e6 and rid in task and task[rid] in io: pool[r['cls']].append(rid)
sel=[]
for c in ['chat','deepresearch','swe']: sel+=random.sample(sorted(pool[c]),per)
need=sorted(sel,key=lambda x:rec[x]['t'])
cases=[]; ni=0; snap={}; cur=None; buf={}
def flush(upto):
    global ni
    while ni<len(need) and rec[need[ni]]['t']<upto:
        rid=need[ni]; r=rec[rid]; ni+=1
        pin,pout=io[task[rid]]
        pv=prev.get(rid)
        hits={}
        for i in range(4):
            hits[str(i)]=min(pin, pv[1]) if (pv and pv[0]==str(i)) else 0
        cases.append(dict(id=rid,cls=r['cls'],nominal=NOM[r['cls']],tier=TIER[r['cls']],t_us=r['t'],chosen=int(r['inst']),
            prompt=pin,out=pout,hit=hits,prev_gap_s=((r['t']-pv[2])/1e6 if pv else None),snap_t=cur,inst=[snap[i] for i in range(4)]))
with open(f"/NHNHOME/nxclab_simreplay/sim10_truth/truth_{tag}_sim06_k1.jsonl") as f:
    for l in f:
        d=json.loads(l)
        if d['t_us']!=cur:
            if cur is not None: snap=buf; buf={}
            flush(d['t_us']); 
            if ni>=len(need): break
            cur=d['t_us']
        mem=[]
        for q in d['requests']:
            c=rec.get(q['id'],{}).get('cls')
            if c is None: continue
            mem.append(dict(c=c,nom=NOM[c],tier=TIER[c],st=q['state'],prompt=q['num_prompt'],tok=q['tokens'],eo=q['engine_out'],
                pend=max(0,q['num_tokens']-q['num_computed']) if q['state']!='decoding' else 0,pre=q['preemptions'],ft=q['first_token_us']))
        buf[d['inst']]=dict(used=(d['kv_total_blocks']-d['kv_free_blocks'])*16,cap=d['kv_total_blocks']*16,mem=mem)
json.dump(cases,open(f"{D}/cases_{tag}.json",'w'))
print(len(cases))
