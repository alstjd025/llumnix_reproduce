import json,sys,csv
tag=sys.argv[1]; out=sys.argv[2]
src=f'/NHNHOME/nxclab_simreplay/sim10_truth/truth_{tag}_sim06_k1.jsonl'
prev={}  # (inst,id)-> (preemptions, state, num_computed, kv_blocks, num_tokens)
reqinfo={}
tsw=csv.writer(open(f'{out}/ts_{tag}.csv','w')); tsw.writerow(['t_us','inst','total','free','nreq','n_dec','n_rp','n_wait','n_pre','n_transit','sum_kv_blocks','sum_logical','sum_prompt','new_pre'])
evw=csv.writer(open(f'{out}/pre_{tag}.csv','w')); evw.writerow(['t_us','inst','id','prev_state','prev_computed','prev_kv_blocks','prev_num_tokens','num_prompt','engine_out','now_state','now_computed','npre'])
with open(src) as f:
  for l in f:
    d=json.loads(l); inst=d['inst']; t=d['t_us']
    c={'decoding':0,'running_prefill':0,'waiting':0,'preempted':0,'in_transit':0}
    skv=0; slog=0; sp=0; newp=0
    for r in d['requests']:
      c[r['state']]=c.get(r['state'],0)+1
      skv+=r['kv_blocks']; slog+=r['num_computed']; sp+=r['num_prompt']
      k=(inst,r['id']); p=prev.get(k)
      if r['id'] not in reqinfo: reqinfo[r['id']]=(inst,t,r['num_prompt'])
      if p is not None and r['preemptions']>p[0]:
        n=r['preemptions']-p[0]; newp+=n
        evw.writerow([t,inst,r['id'],p[1],p[2],p[3],p[4],r['num_prompt'],r['engine_out'],r['state'],r['num_computed'],n])
      elif p is None and r['preemptions']>0:
        evw.writerow([t,inst,r['id'],'unseen',-1,-1,-1,r['num_prompt'],r['engine_out'],r['state'],r['num_computed'],r['preemptions']]); newp+=r['preemptions']
      prev[k]=(r['preemptions'],r['state'],r['num_computed'],r['kv_blocks'],r['num_tokens'])
    tsw.writerow([t,inst,d['kv_total_blocks'],d['kv_free_blocks'],len(d['requests']),c['decoding'],c['running_prefill'],c['waiting'],c['preempted'],c['in_transit'],skv,slog,sp,newp])
w=csv.writer(open(f'{out}/reqinfo_{tag}.csv','w')); w.writerow(['id','inst','first_t','num_prompt'])
for k,v in reqinfo.items(): w.writerow([k,*v])
