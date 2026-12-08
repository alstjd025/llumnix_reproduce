import json,sys,csv
tag=sys.argv[1]; out=sys.argv[2]
B={'chat':(5000e3,50e3),'deepresearch':(10000e3,100e3),'swe':(7000e3,75e3)}
w=csv.writer(open(f'{out}/preq_{tag}.csv','w')); w.writerow(['id','class','arrival_us','decided_us','inst','decision','ntok','ontime_frac','ok95','first_tok_abs','end_abs','first_late_abs','max_itl_us'])
inst_lines=[]
with open(f'/NHNHOME/nxclab_simreplay/out/sim06_k1_policy_{tag}.jsonl') as f:
  for l in f:
    d=json.loads(l)
    if d['kind']!='request': inst_lines.append(d); continue
    if d['decision']!='route':
      w.writerow([d['id'],d['class'],d['arrival_us'],d['decided_us'],-1,d['decision'],0,'','','','','','']); continue
    T,G=B[d['class']]; a=d['arrival_us']; t=d['decided_us']+d['ttft_us']
    itl=d['itl_us'] or []
    ont=0; n=1+len(itl); fl=''; mx=max(itl) if itl else 0
    if t<=a+T: ont+=1
    else: fl=t
    for i,g in enumerate(itl,1):
      t+=g
      if t<=a+T+i*G: ont+=1
      elif fl=='': fl=t
    w.writerow([d['id'],d['class'],a,d['decided_us'],d['inst'],'route',n,ont/n,int(ont>=0.95*n),d['decided_us']+d['ttft_us'],t,fl,mx])
json.dump(inst_lines,open(f'{out}/inst_{tag}.json','w'))
