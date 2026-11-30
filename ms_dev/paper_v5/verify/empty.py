import json,sys,collections
f=sys.argv[1]
tot=0; empty=0; emptyduty=0; dutyvals=[]; emptypred=[]
for line in open(f):
    d=json.loads(line)['metrics']
    live={}; duty={}; pred={}
    for k,v in d.items():
        if k.startswith('scheduler_fluidserve_live_requests|'): live[k.split('instance=')[1]]=v
        elif k.startswith('scheduler_fluidserve_prefill_duty|'): duty[k.split('instance=')[1]]=v
        elif k.startswith('scheduler_fluidserve_predicted_step_ms|'): pred[k.split('instance=')[1]]=v
    for i,n in live.items():
        tot+=1
        if n==0:
            empty+=1
            dv=duty.get(i)
            if dv and dv>0: emptyduty+=1; dutyvals.append(dv)
            if i in pred: emptypred.append(pred[i])
dutyvals.sort(); emptypred.sort()
q=lambda a,p: a[int(p*(len(a)-1))] if a else None
print(f.split('/')[-1],'instance-samples',tot,'empty',empty,'empty with duty>0',emptyduty,'duty p50/p90/max',q(dutyvals,.5),q(dutyvals,.9),q(dutyvals,1),'pred_step on empty p50/p90/max',q(emptypred,.5),q(emptypred,.9),q(emptypred,1))
