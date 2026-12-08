# For each routed decision, compare chosen instance with the per-instance state at the last truth snapshot (+routes since)
import json,sys,collections
tag=sys.argv[1]; D=sys.argv[2]
C=['chat','deepresearch','swe']
cls={}; routes=[]
for l in open(f"{D}/req_{tag}.tsv"):
    p=l.rstrip('\n').split('\t'); cls[p[0]]=p[1]
    if p[3]=='route' and p[6]!='': routes.append((int(p[4]),p[1],int(p[6]),p[0]))
routes.sort()
st=collections.Counter(); ri=0
snap={}  # inst -> (counts per class, total, kvused)
def proc(upto):
    global ri
    while ri<len(routes) and routes[ri][0]<upto:
        dt,c,inst,rid=routes[ri]; ri+=1
        if len(snap)<4: continue
        cnt=[snap[i][0] for i in range(4)]
        same=[cnt[i][c] for i in range(4)]
        tot=[sum(cnt[i].values()) for i in range(4)]
        kv=[snap[i][1] for i in range(4)]
        st[(c,'n')]+=1
        mx=max(same)
        if same[inst]==mx: st[(c,'argmax_same')]+=1
        if mx>0 and same[inst]==0: st[(c,'zero_same_while_other_has')]+=1
        if same[inst]==0 and tot[inst]==0: st[(c,'to_empty')]+=1
        if tot[inst]==min(tot): st[(c,'argmin_total')]+=1
        if kv[inst]==min(kv): st[(c,'argmin_kv')]+=1
        if c!='chat' and cnt[inst]['chat']>0: st[(c,'joins_chat_inst')]+=1
        if c!='chat' and any(cnt[i]['chat']==0 for i in range(4)): st[(c,'chatfree_exists')]+=1
        if c!='chat' and any(cnt[i]['chat']==0 for i in range(4)) and cnt[inst]['chat']>0: st[(c,'joins_chat_though_chatfree_exists')]+=1
        if c=='chat' and cnt[inst]['chat']==0: st[(c,'chat_to_chatfree')]+=1
        if c=='chat' and cnt[inst]['chat']==0 and tot[inst]>0: st[(c,'chat_to_chatfree_nonempty')]+=1
        # update so later decisions in the same interval see it
        cnt[inst][c]+=1
cur_t=None; buf={}
with open(f"/NHNHOME/nxclab_simreplay/sim10_truth/truth_{tag}_sim06_k1.jsonl") as f:
    for l in f:
        d=json.loads(l)
        if d['t_us']!=cur_t:
            if cur_t is not None:
                snap.clear(); snap.update(buf); buf={}
            proc(d['t_us']+500000 if False else d['t_us'])  # decisions before this new snapshot use previous snap
            cur_t=d['t_us']
        cnt=collections.Counter()
        for r in d['requests']:
            cnt[cls.get(r['id'],'?')]+=1   # include in_transit: the policy registry counts routed-not-completed
        buf[d['inst']]=(cnt,d['kv_total_blocks']-d['kv_free_blocks'])
snap.clear(); snap.update(buf); proc(1<<62)
res={}
for c in C:
    n=st[(c,'n')]
    res[c]={k:(st[(c,k)],round(st[(c,k)]/n*100,1)) for (cc,k) in list(st) if cc==c}
print(tag); 
for c in C: print(' ',c,res[c])
