import pickle, sys, numpy as np
S='/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/concerns-and-surprises'
for tag in sys.argv[1:]:
    R=pickle.load(open(f'{S}/req_{tag}.pkl','rb'))['reqs']
    print('=====',tag)
    for c in ['chat','deepresearch','swe']:
        rs=[r for r in R.values() if r['cls']==c]
        rej=[r for r in rs if r['decision']=='reject']; rej1=[r for r in rej if r['offers']==1]
        pr=[r for r in rs if r['decision']=='route' and r['offers']>1 and r['ok'] is not None and not r['cutoff']]
        npd=[r for r in rs if r['decision']=='route' and r['offers']==1 and r['ok'] is not None and not r['cutoff']]
        wr=np.array([(r['dec']-r['arr'])/1e3 for r in rej]) if rej else np.array([0])
        wp=np.array([(r['dec']-r['arr'])/1e3 for r in pr]) if pr else np.array([0])
        print(f' {c}: arrivals {len(rs)}; rejected {len(rej)} (at first decision {len(rej1)}), wait before rejection p50 {np.median(wr):.0f} ms; routed after pending {len(pr)} fail {sum(1 for r in pr if not r["ok"])} ({100*sum(1 for r in pr if not r["ok"])/max(1,len(pr)):.1f}%), wait p50 {np.median(wp):.0f} ms; routed at first decision {len(npd)} fail {sum(1 for r in npd if not r["ok"])} ({100*sum(1 for r in npd if not r["ok"])/max(1,len(npd)):.1f}%); max offers {max(r["offers"] for r in rs)}')
