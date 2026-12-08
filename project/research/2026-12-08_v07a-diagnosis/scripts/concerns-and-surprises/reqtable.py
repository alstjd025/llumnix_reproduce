# Build a per-request table for one tag: policy log (no arrays kept) + ladder95 verdicts.
import json, sys, csv, pickle
tag = sys.argv[1]
S = '/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/concerns-and-surprises'
run = f'/NHNHOME/nxclab_simreplay/sim_results/261123_2138_sim06k1_fsxdual62_shift__sim_{tag}'
id2task = {}
with open(run + '/request_ids.jsonl') as f:
    for l in f:
        d = json.loads(l); id2task[d['request_id'].replace('cmpl-', '')] = (d['task_id'], d['start_time'])
verd = {}
with open(f'{S}/verdicts/261123_2138_sim06k1_fsxdual62_shift__sim_{tag}.csv') as f:
    for r in csv.DictReader(f):
        verd[r['task_id']] = r
reqs = {}; inst_lines = []
with open(f'/NHNHOME/nxclab_simreplay/out/sim06_k1_policy_{tag}.jsonl') as f:
    for l in f:
        d = json.loads(l)
        if d.get('kind') != 'request':
            inst_lines.append(d); continue
        itl = d.get('itl_us') or []
        t = id2task.get(d['id'], (None, None))
        v = verd.get(t[0]) if t[0] else None
        reqs[d['id']] = dict(cls=d['class'], arr=d['arrival_us'], dec=d['decided_us'], decision=d['decision'],
            offers=d.get('offers'), inst=d.get('inst'), ttft=d.get('ttft_us'), ntok=len(itl) + (1 if d.get('ttft_set') else 0),
            maxitl=max(itl) if itl else 0, sumitl=sum(itl), task=t[0],
            ok=(v['ladder_ok'] == 'True') if v else None, nlate=int(v['n_late']) if v else None,
            vtok=int(v['n_tokens']) if v and v['n_tokens'] else None,
            cutoff=(v['cutoff'] == 'True') if v else None, rejected=(v['rejected'] == 'True') if v else None)
pickle.dump(dict(reqs=reqs, inst=inst_lines), open(f'{S}/req_{tag}.pkl', 'wb'))
print(tag, len(reqs), inst_lines)
