import json,sys
f=open(sys.argv[1])
for i,l in enumerate(f):
    if i<50: continue
    d=json.loads(l)
    ks=sorted(k for k in d['metrics'] if any(s in k for s in sys.argv[2].split(',')))
    for k in ks[:60]: print(k, d['metrics'][k])
    print(len(d['metrics']),'keys total', d['t_us'])
    break
