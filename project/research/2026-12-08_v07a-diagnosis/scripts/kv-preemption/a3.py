import pandas as pd, numpy as np, bisect
tag='sim10d1'
ts=pd.read_csv(f'ts_{tag}.csv'); ts['u']=(ts.total-ts.free)/ts.total
p=pd.read_csv(f'preq_{tag}.csv'); r=p[p.decision=='route']
ri=pd.read_csv(f'reqinfo_{tag}.csv'); r=r.merge(ri[['id','num_prompt']],on='id')
pr=pd.read_csv(f'pre_{tag}.csv')
# collapse into episodes: per inst, first snapshot with new preemptions after >=5 s without
ep=[]
for i,g in pr.groupby('inst'):
  last=-1e18
  for t,n in g.groupby('t_us').npre.sum().items():
    if t-last>5e6: ep.append([i,t,0]); 
    ep[-1][2]+=n; last=t
ep=pd.DataFrame(ep,columns=['inst','t','npre'])
print('episodes',len(ep),'npre dist',ep.npre.describe().round(1).to_dict())
rows=[]
for _,e in ep.iterrows():
  g=ts[ts.inst==e.inst].set_index('t_us')
  def u(dt): return g.u.get(e.t+dt,np.nan)
  rr=r[(r.inst==e.inst)]
  a5=rr[(rr.decided_us>e.t-5e6)&(rr.decided_us<=e.t)]
  a1=rr[(rr.decided_us>e.t-1e6)&(rr.decided_us<=e.t)]
  ndec=g.n_dec.get(e.t-500000,np.nan)
  rows.append(dict(inst=e.inst,t=e.t,npre=e.npre,u_m10=u(-10e6),u_m5=u(-5e6),u_m2=u(-2e6),u_m1=u(-1e6),u_m05=u(-0.5e6),
    adm5=len(a5),adm5_prompt=a5.num_prompt.sum(),adm1=len(a1),adm1_prompt=a1.num_prompt.sum(),ndec=ndec,
    cls5=a5['class'].value_counts().to_dict()))
R=pd.DataFrame(rows)
print(R[['u_m10','u_m5','u_m2','u_m1','u_m05']].describe(percentiles=[.1,.5,.9]).round(4))
print(R[['adm5','adm5_prompt','adm1','adm1_prompt','ndec','npre']].describe(percentiles=[.1,.5,.9]).round(0))
print('episodes with >=1 admission in prior 1 s:',(R.adm1>0).sum(),'/',len(R), ' prior 5 s:',(R.adm5>0).sum())
# growth vs admitted prompt in 5 s: growth tokens ~= ndec * steps(5s); steps per sec ~ 1000/45
R['growth5']=R.ndec*5000/45
print('median growth5 tokens (ndec x 111 steps)',R.growth5.median(),' median admitted prompt tokens 5s',R.adm5_prompt.median(), ' pool 584928')
R.to_csv('episodes_d1.csv',index=False)
