import sys,json,gzip,re,collections
k=sys.argv[1]
req={}
for l in gzip.open(f'/home/nxclab/scratch/simreplay/sim06_{k}/requests.jsonl.gz','rt'):
    d=json.loads(l)
    t=d['task_id']; m=re.search(r'__call(\d+)',t)
    if d['class'] in ('swe','deepresearch','chat'):
        sess=re.sub(r'__call\d+','',t) if m else t
        call=int(m.group(1)) if m else None
        req[d['request_id']]=(d['class'],sess,call,d['prompt_tokens'])
rx=re.compile(rb'"id":"([^"]+)".*?"decision":"(\w+)".*?(?:"inst":(\d+))?')
out={}
with open(f'/NHNHOME/nxclab_simreplay/out/sim06_{k}_policy_v62.jsonl','rb') as f:
    for line in f:
        h=line[:600]
        if not h.startswith(b'{"kind":"request"'): continue
        mi=re.search(rb'"id":"([^"]+)"',h); md=re.search(rb'"decision":"(\w+)"',h); mn=re.search(rb'"inst":(\d+)',h)
        out[mi.group(1).decode()]=(md.group(1).decode(), int(mn.group(1)) if mn else None)
# group by session
by=collections.defaultdict(dict)
for rid,(cls,sess,call,pt) in req.items():
    if call is None or rid not in out: continue
    by[(cls,sess)][call]=(out[rid],pt)
res=collections.defaultdict(lambda:[0,0,0,0,0])  # cls: [pairs prev routed, same inst, cur routed of those, cur shed after prev routed, sum prompt]
for (cls,sess),calls in by.items():
    for c,((dec,inst),pt) in calls.items():
        p=calls.get(c-1)
        if not p: continue
        (pdec,pinst),_=p
        if pdec!='route': continue
        r=res[cls]; r[0]+=1
        if dec=='route':
            r[2]+=1
            if inst==pinst: r[1]+=1
        else: r[3]+=1
        r[4]+=pt
for cls,(n,same,routed,shed,ps) in sorted(res.items()):
    print(k,cls,'pairs',n,'routed',routed,'same_inst_of_routed %.3f'%(same/max(1,routed)),'shed_after_routed_prev %.3f'%(shed/max(1,n)),'mean prompt %.0f'%(ps/max(1,n)))
