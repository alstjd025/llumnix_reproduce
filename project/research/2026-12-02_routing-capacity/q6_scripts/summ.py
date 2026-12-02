import json, numpy as np
CL=["chat","dr","swe"]
def load(fn): return json.load(open(fn))
def perclass_window(d):
    print(" win | " + " | ".join(f"{c} arr rej%" for c in CL))
    for w in range(13):
        row=[]
        for c in range(3):
            a=d["arr"].get(f"{c},{w}",0); r=d["rej"].get(f"{c},{w}",0)
            row.append(f"{a:6d} {100*r/max(a,1):5.1f}")
        print(f" {w:2d}  | "+" | ".join(row))
    for c in range(3):
        a=sum(v for k,v in d["arr"].items() if k.startswith(f"{c},")); r=sum(v for k,v in d["rej"].items() if k.startswith(f"{c},"))
        print(CL[c],"total arr",a,"rej",r,f"{100*r/a:.2f}%")
def comp(d,label):
    rs=np.array(d["rs"]); kv=np.array(d["kvs"]); nr=np.array(d["nroute"])
    print("==",label,"KV token-seconds by class (1e9) total:",(kv.sum(axis=(0,1))/1e9).round(2),"req-seconds (1e6):",(rs.sum(axis=(0,1))/1e6).round(3), "routed:",nr.sum(axis=(0,1)).astype(int))
    print(" per-instance KV-share by class whole run (chat/dr/swe %) and KV token-s 1e9")
    for i in range(8):
        k=kv[i].sum(0); print(f"  inst{i}: "+" / ".join(f"{100*x/k.sum():5.1f}" for x in k)+f"  tot {k.sum()/1e9:.2f}")
    print(" per window: number of instances whose KV-time share of dominant class >=90%; avg classes present(>5%)")
    for w in range(13):
        s=[];dom=[]
        for i in range(8):
            k=kv[i,w]; 
            if k.sum()==0: s.append("  -  "); continue
            f=k/k.sum(); j=f.argmax(); s.append(f"{CL[j][:2]}{int(100*f[j]):3d}")
        print(f"  w{w:2d}: "+" ".join(s))
for fn,l in [("sim_sim09v62.json","v62 (판정5 켬)"),("sim_sim09no5.json","no5 (판정5 끔)"),("poly_261121_2246_exp174hr1_polyservept75_shift62.json","Poly r1"),("poly_261122_0242_exp174hr2_polyservept75_shift62.json","Poly r2")]:
    d=load(fn); print("########",l); perclass_window(d); comp(d,l)
    if "reasons" in d: print(" reasons:",d["reasons"] if isinstance(d["reasons"],list) else sorted(d["reasons"].items(),key=lambda x:-x[1])[:12])
