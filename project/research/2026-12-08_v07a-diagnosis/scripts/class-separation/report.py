import json,sys
C=['chat','deepresearch','swe']
for tag in sys.argv[2:]:
    o=json.load(open(f"{sys.argv[1]}/compose_{tag}.json"))
    print('==',tag,'states',o['states'])
    for i in ['0','1','2','3']:
        n=o['nsnap'][i]
        k=[o['ncls'].get(f"{i}:{x}",0) for x in range(4)]
        pr=[o['present'].get(f"{i}:{c}",0) for c in C]
        print(f" inst{i} snaps={n} classes-present 0/1/2/3 = {k} ({' / '.join(f'{v/n*100:.1f}' for v in k)} %)  present chat/dr/swe % = {' / '.join(f'{v/n*100:.1f}' for v in pr)}  purity count={o['pur_count_mean'][i]:.3f} kv={o['pur_kv_mean'][i]:.3f}")
    # windows: dominant class share by count and kv
    ws=sorted({int(k.split(':')[0]) for k in o['win']})
    print(' window(3min): per inst share chat/dr/swe by resident count  || by KV blocks')
    for w in ws:
        row=[]
        for i in range(4):
            v=o['win'].get(f"{w}:{i}"); kv=o['winkv'].get(f"{w}:{i}")
            if not v: row.append('-'); continue
            t=sum(v.values()) or 1; tk=sum(kv.values()) or 1
            row.append('/'.join(f"{v[c]/t*100:3.0f}" for c in C)+' |'+'/'.join(f"{kv[c]/tk*100:3.0f}" for c in C)+f" n={t:4.0f}")
        print(f"  {w*3:3d}m "+'  '.join(row))
