import re, sys, json, collections
import numpy as np, pandas as pd
run=sys.argv[1]; D=f"/NHNHOME/nxclab_results_overflow/{run}"; W=300.0; NW=14
port={}; disp={}
pd_=re.compile(r'\[Schedule\] dispatch request (\S+) to neutral instance (\d+) for prefill')
pm=re.compile(r'instanceID=(\d+), metadata=.*api_server_port:(\d+)')
for line in open(f"{D}/server_metrics/scheduler_dispatch.log"):
    m=pd_.search(line)
    if m: disp[m.group(1)]=m.group(2); continue
    m=pm.search(line)
    if m: port[m.group(1)]=int(m.group(2))-8000
m=pd.read_csv(f"{D}/metrics.csv",usecols=["task_id","agent","start_time","end_time","first_token_latency","input_tokens","output_tokens","is_rejected","rejection_reason","success"])
m=m[m.agent=="request"].copy()
rid=pd.read_json(f"{D}/request_ids.jsonl",lines=True); rid["uuid"]=rid.request_id.str.replace("cmpl-","",n=1)
m=m.merge(rid[["task_id","uuid"]],on="task_id",how="left")
m["cls"]=m.task_id.map(lambda t:0 if t.startswith("sg-") else 1 if t.startswith("sa-") else 2)
m["inst"]=m.uuid.map(lambda u: port.get(disp.get(u),-1) if isinstance(u,str) else -1)
t0=m.start_time.min(); m["s"]=m.start_time-t0; m["e"]=m.end_time-t0
m["w"]=np.minimum((m.s//W).astype(int),NW-1)
rejected=m.is_rejected.astype(str).str.lower().eq("true")
out={"n":len(m),"rejected":int(rejected.sum()),"routed_no_inst":int(((~rejected)&(m.inst<0)).sum()),
     "reasons":m[rejected].groupby(["cls","rejection_reason"]).size().reset_index().values.tolist()}
arr=m.groupby(["cls","w"]).size(); rj=m[rejected].groupby(["cls","w"]).size()
out["arr"]={f"{c},{w}":int(v) for (c,w),v in arr.items()}; out["rej"]={f"{c},{w}":int(v) for (c,w),v in rj.items()}
rs=np.zeros((8,NW,3)); kvs=np.zeros((8,NW,3)); nr=np.zeros((8,NW,3))
r=m[(~rejected)&(m.inst>=0)]
for s,e,ft,P,O,c,i in zip(r.s,r.e,r.first_token_latency.fillna(0),r.input_tokens,r.output_tokens.fillna(0),r.cls,r.inst):
    t1=s+ft; nr[i,min(int(s//W),NW-1),c]+=1
    for ww in range(int(s//W),min(int(e//W),NW-1)+1):
        a,b=ww*W,(ww+1)*W; ov=max(0,min(b,e)-max(a,s)); rs[i,ww,c]+=ov
        tot=0.0; lo,hi=max(a,s),min(b,t1)
        if hi>lo: tot+=P*(hi-lo)
        lo,hi=max(a,t1),min(b,e)
        if hi>lo and e>t1:
            f=lambda t:P*t+O*(t-t1)**2/(2*(e-t1)); tot+=f(hi)-f(lo)
        kvs[i,ww,c]+=tot
out.update(rs=rs.tolist(),kvs=kvs.tolist(),nroute=nr.tolist())
json.dump(out,open(f"poly_{run}.json","w"),default=str); print("done",out["n"],out["rejected"],out["routed_no_inst"])
