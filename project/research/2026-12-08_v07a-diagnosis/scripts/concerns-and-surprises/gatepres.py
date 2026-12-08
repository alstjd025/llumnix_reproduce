import pickle, sys, numpy as np
from collections import defaultdict
S='/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/concerns-and-surprises'
for tag in sys.argv[1:]:
    T=pickle.load(open(f'{S}/truth_{tag}.pkl','rb'))['snaps']
    by=defaultdict(dict)
    for s in T: by[s['t']][s['inst']]=s
    ts=sorted(t for t in by if 60e6<=t<=3600e6)
    n4=[sum(1 for i in range(4) if by[t].get(i) and by[t][i]['cls_dec'].get('chat',0)>0) for t in ts]
    h=np.bincount(n4,minlength=5)/len(ts)
    first=None
    for t in sorted(by):
        if all(by[t].get(i) and by[t][i]['cls_dec'].get('chat',0)>0 for i in range(4)): first=t; break
    print(tag,'share of snapshot instants (60..3600 s) by number of instances with a chat request decoding 0..4:',h.round(3),'; first instant all 4 had chat: %.1f s'%(first/1e6 if first else -1))
