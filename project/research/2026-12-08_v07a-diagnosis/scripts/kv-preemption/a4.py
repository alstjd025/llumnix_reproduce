import pandas as pd, numpy as np
for tag in ['sim10d1','sim10sr2']:
  r=pd.read_csv(f'recon_{tag}.csv')
  r=r[r.decided_us>60e6]
  r['stock_frac']=r.stock_tokens/r.cap_tokens
  r['D_frac']=r.exp_peak_logical/r.pool_logical          # judgment D ratio (reconstructed)
  r['D_phys']=r.exp_peak_logical*r.sharing/r.cap_tokens   # same in physical units
  r['fixed_over_exp']=r.real_fixed_peak_logical/r.exp_peak_logical
  r['total_over_exp']=r.real_total_peak_logical/r.exp_peak_logical
  r['total_over_fixed']=r.real_total_peak_logical/r.real_fixed_peak_logical
  print('=====',tag,'sampled routes',len(r))
  q=[.1,.25,.5,.75,.9,.99]
  for c in ['used_frac','stock_frac','D_frac','fixed_over_exp','total_over_exp','total_over_fixed','real_phys_peak_frac','sharing','exp_peak_step']:
    print(f' {c:18s}', r[c].quantile(q).round(4).tolist(), 'mean',round(r[c].mean(),4))
  print(' routes with used_frac>=0.95:', round((r.used_frac>=.95).mean()*100,2),'%  >=0.98:',round((r.used_frac>=.98).mean()*100,2),'%')
  print(' routes whose realised phys peak (30 s) >=0.995:', round((r.real_phys_peak_frac>=.995).mean()*100,2),'%')
  print(' exp peak at step 0/entry (peak step <=  queued steps+1):', round((r.exp_peak_step<=np.ceil(r.queued_tokens/8192)+1).mean()*100,2),'%')
  hi=r[r.used_frac>=0.95]
  if len(hi): print(' among used>=0.95: D_frac q',hi.D_frac.quantile([.5,.9]).round(4).tolist(),' stock_frac q',hi.stock_frac.quantile([.5,.9]).round(4).tolist(),' fixed/exp q',hi.fixed_over_exp.quantile([.5,.9]).round(4).tolist(), 'total/exp',hi.total_over_exp.quantile([.5,.9]).round(4).tolist(), 'n',len(hi))
