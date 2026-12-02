import re, sys, json
import numpy as np
tag=sys.argv[1]; W=300.0; NW=14
pi=re.compile(r'"instance_id":"inst(\d+)"'); pu=re.compile(r'"num_used_gpu_tokens":(\d+)'); pt=re.compile(r'"num_total_gpu_tokens":(\d+)')
pw=re.compile(r'"num_waiting_requests":(\d+)'); pr=re.compile(r'"num_running_requests":(\d+)'); ptu=re.compile(r'"t_us":(\d+)')
last={}; acc=np.zeros((8,NW,4))  # time-weighted used/total, waiting, running, time
with open(f"/NHNHOME/nxclab_simreplay/out/exp178hr1_v061_8b_status_{tag}.jsonl") as f:
    for line in f:
        m=pi.search(line)
        if not m: continue
        i=int(m.group(1)); t=int(ptu.search(line).group(1))/1e6
        u=int(pu.search(line).group(1))/int(pt.search(line).group(1))
        wq=int(pw.search(line).group(1)); rr=int(pr.search(line).group(1))
        if i in last:
            t0,u0,w0,r0=last[i]; dt=t-t0
            if dt>0:
                w=min(int(t0//W),NW-1)
                acc[i,w]+= [u0*dt,w0*dt,r0*dt,dt]
        last[i]=(t,u,wq,rr)
json.dump(acc.tolist(),open(f"st_{tag}.json","w")); print("done")
