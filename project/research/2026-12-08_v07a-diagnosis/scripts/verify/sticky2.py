import json,re,sys,collections
tag=sys.argv[1]
rec={}
rx=re.compile(r'"kind":"request","id":"([^"]+)","class":"([^"]+)","arrival_us":(\d+),"decision":"([^"]+)","decided_us":(-?\d+)')
rxi=re.compile(r'"inst":(-?\d+)')
for l in open(f'/NHNHOME/nxclab_simreplay/out/sim06_k1_policy_{tag}.jsonl'):
  m=rx.match(l,1)
  if not m: continue
  if m.group(4)!='route': continue
  mi=rxi.search(l[:400]); rec[m.group(1)]=(m.group(2),int(m.group(5)),int(mi.group(1)))
ses=collections.defaultdict(list); ex=[]
for l in open(f'/NHNHOME/nxclab_simreplay/sim_results/261123_2138_sim06k1_fsxdual62_shift__sim_{tag}/request_ids.jsonl'):
  d=json.loads(l); rid=d['request_id'].replace('cmpl-','')
  if rid not in rec: continue
  c,t,i=rec[rid]; task=d['task_id']
  if len(ex)<6 and c!='deepresearch': ex.append((c,task))
  if c=='chat':
    m=re.match(r'(sg-\d+)-t(\d+)__',task); key=m.group(1); order=int(m.group(2))
  elif c=='swe':
    m=re.match(r'(.*)__call(\d+)',task); 
    if not m: continue
    key=m.group(1); order=int(m.group(2))
  else: continue
  ses[(c,key)].append((order,t,i))
print(ex)
for c in ['chat','swe']:
  s1=s2=n=0; inv=0
  for k,v in ses.items():
    if k[0]!=c: continue
    a=sorted(v); b=sorted(v,key=lambda x:x[1])
    if [x[0] for x in a]!=[x[0] for x in b]: inv+=1
    for x,y in zip(a,a[1:]): n+=1; s1+= x[2]==y[2]
    for x,y in zip(b,b[1:]): s2+= x[2]==y[2]
  print(tag,c,'pairs',n,'same(by turn)',s1,round(100*s1/n,1),'same(by time)',s2,round(100*s2/n,1),'sessions with order!=time',inv)
