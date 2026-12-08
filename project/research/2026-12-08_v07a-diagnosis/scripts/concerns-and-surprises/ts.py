import json, pickle, sys, numpy as np
S='/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/concerns-and-surprises'
tag=sys.argv[1]; W=300e6
rows=[]
for l in open(f'/NHNHOME/nxclab_simreplay/sim10_truth/metrics_{tag}_sim06_k1.jsonl'):
    d=json.loads(l); m=d['metrics']
    g=lambda p: sum(v for k,v in m.items() if k.startswith(p))
    rows.append((d['t_us'],g('scheduler_fluidserve_traj_decisions_total'),g('scheduler_fluidserve_traj_late_excluded_total'),
      g('scheduler_fluidserve_traj_feasible_instances_sum_total'),g('scheduler_fluidserve_decisions_total|decision=pend'),g('scheduler_fluidserve_decisions_total|decision=shed'),g('scheduler_fluidserve_decisions_total|decision=route'),
      g('scheduler_fluidserve_traj_refusals_total|judgment=A'),g('scheduler_fluidserve_traj_refusals_total|judgment=D'),g('scheduler_fluidserve_traj_refusals_total|judgment=stock')))
rows=np.array(rows,dtype=float)
T=pickle.load(open(f'{S}/truth_{tag}.pkl','rb'))['snaps']
R=pickle.load(open(f'{S}/req_{tag}.pkl','rb'))['reqs']
print(tag,'window(min) | late/eval feasible/decision | route pend shed | A D stock refusals | truth: chat late% swe late% KV>0.95% decoding/inst | admitted fail% (by arrival)')
for w0 in np.arange(0,3700e6,W):
    a=rows[np.searchsorted(rows[:,0],w0)-1] if w0>0 else rows[0]*0; i1=min(len(rows)-1,np.searchsorted(rows[:,0],w0+W)-1); b=rows[i1]
    dd=b-a; dec=max(1,dd[1])
    sn=[s for s in T if w0<=s['t']<w0+W]
    if not sn: continue
    ch=sum(s['cls_dec'].get('chat',0) for s in sn); cl=sum(s['late'].get('chat',0) for s in sn)
    sw=sum(s['cls_dec'].get('swe',0) for s in sn); sl=sum(s['late'].get('swe',0) for s in sn)
    kv=np.mean([s['kvu']>0.95 for s in sn]); nd=np.mean([s['st'].get('decoding',0) for s in sn])
    adm=[r for r in R.values() if w0<=r['arr']<w0+W and r['decision']=='route' and r['ok'] is not None and not r['cutoff']]
    fr=100*sum(1 for r in adm if not r['ok'])/max(1,len(adm))
    print(f"{w0/60e6:4.0f}-{(w0+W)/60e6:3.0f} | {dd[2]/(4*dec):6.1f} {dd[3]/dec:4.2f} | {dd[6]:6.0f} {dd[4]:6.0f} {dd[5]:5.0f} | {dd[7]:6.0f} {dd[8]:5.0f} {dd[9]:6.0f} | {100*cl/max(1,ch):5.1f} {100*sl/max(1,sw):5.1f} {100*kv:5.1f} {nd:5.0f} | {fr:5.1f}")
