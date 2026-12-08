import json, sys, numpy as np
tag=sys.argv[1]; r=[]
with open(f'/NHNHOME/nxclab_simreplay/sim10_truth/truth_{tag}_sim06_k1.jsonl') as f:
    for i,l in enumerate(f):
        if i%8: continue   # every second snapshot round
        d=json.loads(l); used=d['kv_total_blocks']-d['kv_free_blocks']
        if used<1000: continue
        logical=sum(x['kv_blocks'] for x in d['requests'])
        r.append((logical/used, used/d['kv_total_blocks']))
r=np.array(r); hi=r[r[:,1]>0.9]
print(tag,'samples',len(r),'logical/physical blocks p10/50/90',np.percentile(r[:,0],[10,50,90]).round(2),'| when KV>0.9:',len(hi),np.percentile(hi[:,0],[10,50,90]).round(2) if len(hi) else '')
