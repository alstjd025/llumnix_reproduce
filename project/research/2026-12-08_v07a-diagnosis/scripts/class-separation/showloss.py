import json,sys
a=json.load(open(sys.argv[1]))
agree=0;tot=0
for r in a:
    ins=r['inst']; best=min(range(4),key=lambda i:(ins[i]['loss'],i))
    tot+=1; agree+= best==r['chosen']
    print(f"{r['cls'][:5]:5} t={r['t_s']:6.0f}s prompt={r['prompt']:6d} chosen=inst{r['chosen']} min-loss=inst{best}")
    for x in ins:
        tagc='*' if x['inst']==r['chosen'] else ' '
        print(f"   {tagc}inst{x['inst']} chat/dr/swe={x['n_chat']:3d}/{x['n_dr']:3d}/{x['n_swe']:3d} pend={x['pending']:7.0f} hit={x['hit']:6.0f} loss={x['loss']:8.1f} kv={x['kv']:8.1f} gpu={x['gpu']:8.1f} = pre {x['pre']:7.1f} + dec {x['dec']:6.1f} + gate {x['gate']:7.1f}")
print('reconstructed min-loss == chosen:',agree,'/',tot)
