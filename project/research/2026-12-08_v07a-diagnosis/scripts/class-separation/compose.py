# per-instance class composition from BLIS truth log, 3-minute windows
import json,sys,collections
tag=sys.argv[1]; D=sys.argv[2]
cls={}
for l in open(f"{D}/req_{tag}.tsv"):
    p=l.rstrip('\n').split('\t'); cls[p[0]]=p[1]
C=['chat','deepresearch','swe']
W=180_000_000
nsnap=collections.Counter()           # inst -> snapshots
ncls=collections.Counter()            # (inst, k classes present) -> snapshots
present=collections.Counter()         # (inst, class) -> snapshots present
win=collections.defaultdict(lambda: collections.defaultdict(float))  # (w,inst)-> class-> count sum; kv sum
winkv=collections.defaultdict(lambda: collections.defaultdict(float))
winn=collections.Counter()
pur_c=collections.defaultdict(list); pur_k=collections.defaultdict(list)
states=collections.Counter()
with open(f"/NHNHOME/nxclab_simreplay/sim10_truth/truth_{tag}_sim06_k1.jsonl") as f:
    for l in f:
        d=json.loads(l); i=d['inst']; t=d['t_us']
        cnt=collections.Counter(); kv=collections.Counter()
        for r in d['requests']:
            states[r['state']]+=1
            if r['state']=='in_transit': continue
            c=cls.get(r['id'],'?'); cnt[c]+=1; kv[c]+=r['kv_blocks']
        if t<60_000_000 or t>3_600_000_000: pass
        nsnap[i]+=1
        k=sum(1 for c in C if cnt[c]>0); ncls[(i,k)]+=1
        for c in C:
            if cnt[c]>0: present[(i,c)]+=1
        w=t//W; winn[(w,i)]+=1
        for c in C: win[(w,i)][c]+=cnt[c]; winkv[(w,i)][c]+=kv[c]
        tot=sum(cnt.values())
        if tot>0:
            pur_c[i].append(max(cnt.values())/tot)
            tk=sum(kv.values())
            if tk>0: pur_k[i].append(max(kv.values())/tk)
out={'tag':tag,'states':states,'nsnap':nsnap,'ncls':{f"{i}:{k}":v for (i,k),v in ncls.items()},
     'present':{f"{i}:{c}":v for (i,c),v in present.items()},
     'pur_count_mean':{i:sum(v)/len(v) for i,v in pur_c.items()},'pur_kv_mean':{i:sum(v)/len(v) for i,v in pur_k.items()},
     'win':{f"{w}:{i}":{c:win[(w,i)][c]/winn[(w,i)] for c in C} for (w,i) in winn},
     'winkv':{f"{w}:{i}":{c:winkv[(w,i)][c]/winn[(w,i)] for c in C} for (w,i) in winn}}
json.dump(out,open(f"{D}/compose_{tag}.json",'w'),default=dict)
print('done',tag)
