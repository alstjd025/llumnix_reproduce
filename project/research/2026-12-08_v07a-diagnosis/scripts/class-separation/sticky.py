import json,collections,re,sys
D=sys.argv[1]
def key(task,c):
    t=re.sub(r'__r\d+$','',task)
    if c=='chat': return re.sub(r'-t\d+$','',t)
    if c=='swe': return re.sub(r'__call\d+$','',t)
    return t
for tag in sys.argv[2:]:
    rec={}
    for l in open(f"{D}/req_{tag}.tsv"):
        p=l.rstrip('\n').split('\t')
        rec[p[0]]=(p[1],int(p[4]),p[3],p[6])
    ses=collections.defaultdict(list)
    for l in open(f"/NHNHOME/nxclab_simreplay/sim_results/261123_2138_sim06k1_fsxdual62_shift__sim_{tag}/request_ids.jsonl"):
        d=json.loads(l); rid=d['request_id'].replace('cmpl-','')
        if rid not in rec: continue
        c,t,dec,inst=rec[rid]
        if dec!='route': continue
        ses[(c,key(d['task_id'],c))].append((t,inst))
    st=collections.Counter()
    for (c,k),v in ses.items():
        v.sort(); st[(c,'sessions')]+=1; st[(c,'calls')]+=len(v)
        for a,b in zip(v,v[1:]):
            st[(c,'pairs')]+=1
            if a[1]==b[1]: st[(c,'same')]+=1
    print(tag,{c:(st[(c,'sessions')],st[(c,'calls')],st[(c,'pairs')],st[(c,'same')], round(100*st[(c,'same')]/max(1,st[(c,'pairs')]),1)) for c in ['chat','deepresearch','swe']})
