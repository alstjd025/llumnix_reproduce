import json,sys,pickle,collections
tag=sys.argv[1]
rows={r[0]:r for r in pickle.load(open(f'{sys.path[0]}/rows_{tag}.pkl','rb'))}
B={'chat':50,'deepresearch':100,'swe':75}
A=collections.defaultdict(lambda: collections.defaultdict(float))
life=collections.defaultdict(lambda:[0,0])
for l in open(f'/NHNHOME/nxclab_simreplay/out/sim06_k1_policy_{tag}.jsonl'):
  if not l.startswith('{"kind":"request"'): continue
  d=json.loads(l); r=rows.get(d['id'])
  if r is None: continue
  c=d['class']; TB=B[c]; itl=[x/1000 for x in d['itl_us']]
  w=int(r[3]//300); life[(c,w)][0]+=(sum(itl)+d['ttft_us']/1000)/1000; life[(c,w)][1]+=1
  k=(c,'pass' if r[4] else 'fail'); a=A[k]; a['n']+=1
  le=[g for g in itl if g<=TB]; mid=[g for g in itl if TB<g<=2*TB]; lo=[g for g in itl if g>2*TB]
  a['pure_mean']+= sum(le)/len(le) if le else 0
  a['recover']+= sum(TB-g for g in le); a['mid_x']+=sum(g-TB for g in mid); a['long_x']+=sum(g-TB for g in lo)
for k in sorted(A):
  a=A[k]; n=a['n']; print(tag,k,'n',int(n),'mean gap<=TBT %.1f'%(a['pure_mean']/n),'recovered(ms/req) %.0f'%(a['recover']/n),'excess in (TBT,2TBT] %.0f'%(a['mid_x']/n),'excess >2TBT %.0f'%(a['long_x']/n))
for c in B:
  print(tag,c,'mean lifetime s per 5min window:',' '.join('%d:%.1f'%(w*5,life[(c,w)][0]/life[(c,w)][1]) for w in range(12) if life[(c,w)][1]))
