import pandas as pd, numpy as np
for tag in ['sim10d1','sim10sr2']:
  p=pd.read_csv(f'preq_{tag}.csv'); r=p[p.decision=='route'].copy()
  pr=pd.read_csv(f'pre_{tag}.csv')
  ids=set(pr.id)
  r['preempted']=r.id.isin(ids)
  # trim like scorer: warmup 60s, drain 20s (approx: arrival >= 60s)
  print('=====',tag,'routed',len(r),'preempted unique',len(ids))
  print(' fail95 total',int((r.ok95==0).sum()),'; fail among preempted',int((r.preempted&(r.ok95==0)).sum()),'of',int(r.preempted.sum()))
  print(' preempted by class', r[r.preempted]['class'].value_counts().to_dict(), ' fail by class', r[r.ok95==0]['class'].value_counts().to_dict())
  # per 5-min bin: failures and preemptions
  r['b']=(r.arrival_us//300e6).astype(int); pr['b']=(pr.t_us//300e6).astype(int)
  tb=pd.DataFrame({'routed':r.groupby('b').size(),'fail':r.groupby('b').ok95.apply(lambda s:(s==0).sum()),'preempt':pr.groupby('b').npre.sum()}).fillna(0).astype(int)
  print(tb.T.to_string())
