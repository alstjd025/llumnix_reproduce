import pandas as pd, numpy as np
for tag in ['sim10d1','sim10sr2']:
  ts=pd.read_csv(f'ts_{tag}.csv'); pr=pd.read_csv(f'pre_{tag}.csv')
  ts['used']=(ts.total-ts.free)/ts.total
  print('=====',tag,'snapshots',len(ts),'preempt events',len(pr),'sum npre',pr.npre.sum())
  print(pr.groupby('inst').npre.sum().to_dict())
  act=ts[ts.nreq>0]
  for th in [0.9,0.95,0.98,0.99,0.995]:
    print(f' frac snapshots used>={th}:', round((act.used>=th).mean()*100,2),'% of',len(act), ' per inst', act.groupby('inst').apply(lambda g: round((g.used>=th).mean()*100,1)).to_dict())
  print(' used quantiles', act.used.quantile([.5,.9,.99]).round(4).to_dict())
  # time distribution of preemptions in 5-min bins
  pr['min5']=(pr.t_us//300e6).astype(int)
  print(' preempt by 5min bin', pr.groupby('min5').npre.sum().to_dict())
  print(' prev_state', pr.prev_state.value_counts().to_dict())
  print(' now_state', pr.now_state.value_counts().to_dict())
  # usage at the snapshot before the event
  ts2=ts.set_index(['inst','t_us'])
  u=[]
  for _,r in pr.iterrows():
    prev=(r.inst, r.t_us-500000)
    u.append(ts2.used.get(prev,np.nan))
  pr['used_prev']=u
  print(' used at previous snapshot before event q:',pr.used_prev.quantile([0,.05,.25,.5,.75]).round(4).to_dict())
  print(' prev_computed (tokens recomputed) q:', pr.prev_computed.quantile([.25,.5,.75,.9]).to_dict(), 'sum', pr.prev_computed.clip(lower=0).sum())
  pr.to_csv(f'pre2_{tag}.csv',index=False)
