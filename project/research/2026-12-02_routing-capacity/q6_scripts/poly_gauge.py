import json, sys, re, collections
import numpy as np
run=sys.argv[1]; D=f"/NHNHOME/nxclab_results_overflow/{run}"; W=300.0; NW=14
port={}
pm=re.compile(r'instanceID=(\d+), metadata=.*api_server_port:(\d+)')
for line in open(f"{D}/server_metrics/scheduler_dispatch.log"):
    if 'refreshInstanceMetadata' in line:
        m=pm.search(line)
        if m: port[m.group(1)]=int(m.group(2))-8000
import pandas as pd
t0=pd.read_csv(f"{D}/metrics.csv",usecols=["agent","start_time"]).query("agent=='request'").start_time.min()
acc=collections.defaultdict(lambda: np.zeros((8,NW)))
cnt=np.zeros((8,NW))
for line in open(f"{D}/server_metrics/scheduler.jsonl"):
    d=json.loads(line)
    if not d.get("ok"): continue
    w=int((d["t"]-t0)//W)
    if w<0 or w>=NW: continue
    for k,v in d.items():
        if '|' not in k: continue
        name,lab=k.split('|',1)
        iid=re.search(r'instance_id=(\d+)',lab)
        if not iid or iid.group(1) not in port: continue
        i=port[iid.group(1)]
        acc[name][i,w]+=v
        if name=="instance_cms_running_requests": cnt[i,w]+=1
out={n:(a/np.maximum(cnt,1)).tolist() for n,a in acc.items()}
json.dump(out,open(f"pg_{run}.json","w")); print("done")
