import pickle, sys, numpy as np
S='/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/diag/concerns-and-surprises'
B={'chat':(5000,50),'deepresearch':(10000,100),'swe':(7000,75)}
for tag in sys.argv[1:]:
    R=pickle.load(open(f'{S}/req_{tag}.pkl','rb'))['reqs']
    print('=====',tag)
    adm=[r for r in R.values() if r['decision']=='route' and r['ok'] is not None and not r['cutoff']]
    for c in ['chat','deepresearch','swe','all']:
        a=[r for r in adm if c=='all' or r['cls']==c]
        f=[r for r in a if not r['ok']]
        ttftlate=[r for r in f if (r['dec']-r['arr']+r['ttft'])/1000>B[r['cls']][0]]
        waits=np.array([(r['dec']-r['arr'])/1000 for r in a]); wf=np.array([(r['dec']-r['arr'])/1000 for r in f]) if f else np.array([0])
        print(f"{c:13s} admitted {len(a)} fail {len(f)} ({100*len(f)/max(1,len(a)):.2f}%) firsttoken-late among fails {len(ttftlate)}; wait p50 all {np.median(waits):.0f}ms fails {np.median(wf):.0f}ms; pended(offers>1) among fails {sum(1 for r in f if r['offers']>1)} among adm {sum(1 for r in a if r['offers']>1)}")
        if f:
            fr=np.array([r['nlate']/max(1,r['vtok']) for r in f]); print('   late-token share in failures p25/50/75', np.percentile(fr,[25,50,75]).round(3))
