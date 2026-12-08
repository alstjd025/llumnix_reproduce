import json,re,sys,collections
tag=sys.argv[1]
cls={}
rx=re.compile(r'"id":"([^"]+)","class":"([^"]+)"')
for l in open(f'/NHNHOME/nxclab_simreplay/out/sim06_k1_policy_{tag}.jsonl'):
  m=rx.search(l,0,200)
  if m: cls[m.group(1)]=m.group(2)
U=collections.defaultdict(list); dec=collections.defaultdict(list)
chatdec=collections.defaultdict(lambda: collections.Counter())  # inst -> class -> decoding count sum
present=collections.Counter(); nsamp=collections.Counter()
cur={}; tsamps=collections.defaultdict(dict)
pre=collections.defaultdict(int)
for l in open(f'/NHNHOME/nxclab_simreplay/sim10_truth/truth_{tag}_sim06_k1.jsonl'):
  d=json.loads(l); t=d['t_us']/1e6
  for r in d['requests']:
    if r.get('preemptions',0)>pre[r['id']]: pre[r['id']]=r['preemptions']
  if t<60 or t>3600: continue
  i=d['inst']; u=1-d['kv_free_blocks']/max(d['kv_total_blocks'],1)
  U[i].append(u)
  cc=collections.Counter(cls.get(r['id'].replace('cmpl-',''),'?') for r in d['requests'] if r['state']=='decoding')
  dec[i].append(sum(cc.values()))
  for k,v in cc.items(): chatdec[i][k]+=v
  nsamp[i]+=1
  if all(cc.get(k,0)>0 for k in ('chat','deepresearch','swe')): present[i]+=1
  tsamps[d['t_us']][i]=cc.get('chat',0)
for i in sorted(U):
  u=U[i]; n=len(u)
  tot=sum(chatdec[i].values())
  print(tag,'inst',i,'samples',n,'u>=0.95 %.4f'%(sum(x>=0.95 for x in u)/n),'u>=0.99 %.4f'%(sum(x>=0.99 for x in u)/n),'mean decoding %.1f'%(sum(dec[i])/n),
    'decode-req share chat/dr/swe %.3f/%.3f/%.3f'%tuple(chatdec[i][k]/tot for k in ('chat','deepresearch','swe')),'all3 present %.3f'%(present[i]/n),'unknown ids',chatdec[i]['?'])
allU=[x for i in U for x in U[i]]; print(tag,'ALL u>=0.95 %.4f of %d'%(sum(x>=0.95 for x in allU)/len(allU),len(allU)))
full=[v for v in tsamps.values() if len(v)==4]
print(tag,'samples(time) with chat decoding on all 4 inst %.3f; with >=1 inst without chat %.3f; n=%d'%(sum(all(x>0 for x in v.values()) for v in full)/len(full), sum(any(x==0 for x in v.values()) for v in full)/len(full),len(full)))
pc=collections.Counter(); 
for k,v in pre.items():
  if v>0: pc[cls.get(k.replace('cmpl-',''),'?')]+=1
print(tag,'preempted unique requests by class',dict(pc),'sum of max preemptions',sum(pre.values()))
