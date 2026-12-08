import json,re,sys,collections,pickle,statistics as st
tag=sys.argv[1]
cls={}
rx=re.compile(r'"id":"([^"]+)","class":"([^"]+)"')
for l in open(f'/NHNHOME/nxclab_simreplay/out/sim06_k1_policy_{tag}.jsonl'):
  m=rx.search(l,0,200)
  if m: cls[m.group(1)]=m.group(2)
W=300
acc=collections.defaultdict(lambda: collections.defaultdict(lambda: collections.Counter()))
ut=collections.defaultdict(lambda:[0,0]); dn=collections.defaultdict(lambda:[0,0])
for l in open(f'/NHNHOME/nxclab_simreplay/sim10_truth/truth_{tag}_sim06_k1.jsonl'):
  d=json.loads(l); t=d['t_us']/1e6
  w=int(t//W); i=d['inst']
  cc=collections.Counter(cls.get(r['id'],'?') for r in d['requests'] if r['state']=='decoding')
  for k,v in cc.items(): acc[w][i][k]+=v
  u=1-d['kv_free_blocks']/max(d['kv_total_blocks'],1); ut[w][0]+=u>=0.95; ut[w][1]+=1
  dn[w][0]+=sum(cc.values()); dn[w][1]+=1
rows=pickle.load(open(f'{sys.path[0]}/rows_{tag}.pkl','rb'))
fw=collections.Counter(); nw=collections.Counter()
for r in rows:
  w=int(r[3]//W); nw[w]+=1; fw[w]+= (not r[4])
for w in sorted(acc):
  sh=[acc[w][i]['chat']/max(1,sum(acc[w][i].values())) for i in range(4)]
  print(tag,'%2d-%2dmin'%(w*5,w*5+5),'chat share per inst',' '.join('%.2f'%x for x in sh),'std %.2f'%st.pstdev(sh),
   'dec/inst %.0f'%(dn[w][0]/max(1,dn[w][1])),'u95 %.2f'%(ut[w][0]/max(1,ut[w][1])),'fail %d/%d'%(fw[w],nw[w]))
