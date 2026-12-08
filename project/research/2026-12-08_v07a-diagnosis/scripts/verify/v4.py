import json,sys
tag=sys.argv[1]
K=['scheduler_fluidserve_traj_feasible_instances_sum_total','scheduler_fluidserve_traj_decisions_total|mode=decide,outcome=some_feasible',
 'scheduler_fluidserve_traj_decisions_total|mode=decide,outcome=none_feasible','scheduler_fluidserve_topshare_total|outcome=passed_over','scheduler_fluidserve_decisions_total|decision=route','scheduler_fluidserve_traj_late_excluded_total','scheduler_fluidserve_flux_evaluations_total|level=candidate']
snap={}
for l in open(f'/NHNHOME/nxclab_simreplay/sim10_truth/metrics_{tag}_sim06_k1.jsonl'):
  d=json.loads(l); w=int(d['t_us']/1e6//300)
  snap[w]=[d['metrics'].get(k,0) for k in K]
prev=[0]*len(K)
for w in sorted(snap):
  v=snap[w]; dd=[a-b for a,b in zip(v,prev)]; prev=v
  sf=dd[1] or 1
  print(tag,'%2d-%2dmin'%(w*5,w*5+5),'feasible/some_feasible %.2f'%(dd[0]/sf),'none_feasible share %.2f'%(dd[2]/max(1,dd[1]+dd[2])),'passed_over/route %.2f'%(dd[3]/max(1,dd[4])),'late/eval %.1f'%(dd[5]/max(1,dd[6])))
