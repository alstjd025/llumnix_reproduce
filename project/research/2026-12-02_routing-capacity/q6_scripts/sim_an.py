import gzip, json, sys, re, collections
import numpy as np
tag = sys.argv[1]; W = 300.0
S="/home/nxclab/scratch/simreplay/exp178hr1_v061_8b"
req={}
for line in gzip.open(f"{S}/requests.jsonl.gz","rt"):
    r=json.loads(line)
    rid = r["request_id"] if isinstance(r["request_id"], str) else f"task:{r['task_id']}"
    req[rid]=(r["prompt_tokens"], r.get("prefix_hit_same_instance") or 0)
NW=14
arr=collections.Counter(); rej=collections.Counter(); reasons=collections.Counter()
rs=np.zeros((8,NW,3)); kvs=np.zeros((8,NW,3)); nroute=np.zeros((8,NW,3))
C={"chat":0,"deepresearch":1,"swe":2}
inst_rec=[]
def integ(a,b,s,t1,e,P,O):
    # integral of KV(t) over [a,b]
    tot=0.0
    lo,hi=max(a,s),min(b,t1)
    if hi>lo: tot+=P*(hi-lo)
    lo,hi=max(a,t1),min(b,e)
    if hi>lo and e>t1:
        f=lambda t: P*t+O*(t-t1)**2/(2*(e-t1))
        tot+=f(hi)-f(lo)
    return tot
with open(f"/NHNHOME/nxclab_simreplay/out/exp178hr1_v061_8b_policy_{tag}.jsonl") as f:
    for line in f:
        if line.startswith('{"kind":"request"'):
            i=line.find(',"itl_us"')
            head=json.loads(line[:i]+'}')
            c=C[head["class"]]; w=int(head["arrival_us"]/1e6//W); w=min(w,NW-1)
            arr[(c,w)]+=1
            if head["decision"]!="route":
                rej[(c,w)]+=1; reasons[(head["class"],head["decision"],head.get("reason",""))]+=1
                continue
            # tail part
            j=line.find(',"chunk_itl_us"')
            itl=json.loads(line[i+len(',"itl_us":'):j])
            k=line.find(',"chunk_tokens":'); k2=line.find(',"state"')
            ct=json.loads(line[k+len(',"chunk_tokens":'):k2])
            s=head["decided_us"]/1e6; t1=s+head["ttft_us"]/1e6
            e=t1+(sum(itl)/1e6 if itl else 0)
            O=sum(ct) if ct else 0
            P,_=req[head["id"]]
            inst=head["inst"]
            nroute[inst,min(int(s//W),NW-1),c]+=1
            for ww in range(int(s//W), min(int(e//W),NW-1)+1):
                a,b=ww*W,(ww+1)*W
                ov=max(0,min(b,e)-max(a,s))
                rs[inst,ww,c]+=ov
                kvs[inst,ww,c]+=integ(a,b,s,t1,e,P,O)
        elif '"kind":"instance"' in line:
            inst_rec.append(json.loads(line))
out=dict(tag=tag,arr={f"{c},{w}":v for (c,w),v in arr.items()},rej={f"{c},{w}":v for (c,w),v in rej.items()},
 reasons={"|".join(k):v for k,v in reasons.items()},rs=rs.tolist(),kvs=kvs.tolist(),nroute=nroute.tolist(),inst=inst_rec)
json.dump(out,open(f"sim_{tag}.json","w"))
print("done",tag)
