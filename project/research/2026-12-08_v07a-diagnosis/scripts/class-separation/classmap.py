# extract id->class, decision, inst, arrival, decided from policy log (streamed); writes tsv
import json,sys,re
src,dst=sys.argv[1:3]
rx=re.compile(r'"kind":"request","id":"([^"]+)","class":"([^"]+)","arrival_us":(\d+),"decision":"([^"]+)","decided_us":(-?\d+)(?:,"offers":(\d+))?(?:,"inst":(-?\d+))?')
n=0
with open(src) as f, open(dst,'w') as o:
    for l in f:
        m=rx.match(l)
        if not m:
            if l.startswith('{"kind":"request"'):
                d=json.loads(l); o.write(f"{d['id']}\t{d['class']}\t{d.get('arrival_us')}\t{d.get('decision')}\t{d.get('decided_us')}\t{d.get('offers','')}\t{d.get('inst','')}\n")
            continue
        o.write('\t'.join(x if x is not None else '' for x in m.groups())+'\n'); n+=1
print(n)
