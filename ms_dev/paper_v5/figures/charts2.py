# Background charts for the FluidServe introduction page: step-time law (profiles), output-length survival (8B profile), class mix of the hour trace.
import json, sys
sys.path.insert(0, "/home/nxclab/scratch/pitch")
from charts import rtop
P = "/home/nxclab/llumnix_reproduce/deploy/profiling"

def stepcurve():
    a = json.load(open(f"{P}/llama31-8b-b200-tp1/fluidserve.json"))["decode_step_law"]
    b = json.load(open(f"{P}/llama31-70b-b200-tp2/fluidserve.json"))["decode_step_law"]
    KVR = 2000  # assumed KV tokens per decoding request (explanatory)
    f8 = lambda n: a["c0_ms"] + a["c_n_ms_per_request"] * n + a["c_kv_ms_per_token"] * KVR * n
    f70 = lambda n: b["c0_ms"] + b["c_n_ms_per_request"] * n + b["c_kv_ms_per_token"] * KVR * n
    W, H = 720, 330; X0, X1, YT, YB = 58, 640, 26, 280
    nmax, ymax = 800, 100
    x = lambda n: X0 + (X1 - X0) * n / nmax
    y = lambda v: YB - (YB - YT) * v / ymax
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="decode step 시간은 batch에 든 요청 수가 늘수록 길어진다. 70B는 빈 인스턴스도 16.4 ms이고 요청 약 330개에서 50 ms에 닿는다. 8B는 4.3 ms에서 시작해, 50 ms에 닿기 전에 KV 메모리가 먼저 찬다.">']
    for v in (0, 25, 50, 75, 100):
        o.append(f'<line class="grid" x1="{X0}" x2="{X1}" y1="{y(v):.1f}" y2="{y(v):.1f}"/><text class="tick" x="{X0-8}" y="{y(v)+4:.1f}" text-anchor="end">{v}</text>')
    for n in (0, 200, 400, 600, 800):
        o.append(f'<text class="tick" x="{x(n):.1f}" y="{YB+18}" text-anchor="middle">{n}</text>')
    o.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
    for v, lab in ((50, "chat 토큰당 budget 50 ms (표준)"), (25, "25 ms (절반 budget)")):
        o.append(f'<line class="budget" x1="{X0}" x2="{X1}" y1="{y(v):.1f}" y2="{y(v):.1f}"/><text class="blabel2" x="{X1+6}" y="{y(v)+4:.1f}">{lab.split(" (")[0] if v==50 else lab}</text>')
    o.append(f'<text class="blabel2" x="{X1+6}" y="{y(50)+18:.1f}">(표준)</text>')
    # 8B line until KV pool is full
    pool = 1037648; nfull = pool / KVR
    pts = " ".join(f"{x(n):.1f},{y(f8(n)):.1f}" for n in range(0, int(nfull) + 1, 10))
    o.append(f'<polyline class="l8" points="{pts}"/>')
    pts2 = " ".join(f"{x(n):.1f},{y(f8(n)):.1f}" for n in range(int(nfull), nmax + 1, 10))
    o.append(f'<polyline class="l8 dash" points="{pts2}"/>')
    o.append(f'<circle class="m8" cx="{x(nfull):.1f}" cy="{y(f8(nfull)):.1f}" r="5"><title>8B: KV pool(1,037,648 토큰)이 가득 차는 지점, 요청 약 {nfull:.0f}개, step {f8(nfull):.1f} ms</title></circle>')
    o.append(f'<text class="plabel" x="{x(nfull)+8:.1f}" y="{y(f8(nfull))+18:.1f}">8B: 여기서 KV 메모리가 다 찬다 ({f8(nfull):.0f} ms)</text>')
    pts3 = " ".join(f"{x(n):.1f},{y(f70(n)):.1f}" for n in range(0, nmax + 1, 10) if f70(n) <= ymax)
    o.append(f'<polyline class="l70" points="{pts3}"/>')
    n50 = (50 - b["c0_ms"]) / (b["c_n_ms_per_request"] + b["c_kv_ms_per_token"] * KVR)
    o.append(f'<circle class="m70" cx="{x(n50):.1f}" cy="{y(50):.1f}" r="5"><title>70B: step이 50 ms에 닿는 지점, 요청 약 {n50:.0f}개</title></circle>')
    o.append(f'<text class="plabel" x="{x(n50)-8:.1f}" y="{y(50)-10:.1f}" text-anchor="end">70B: 요청 약 {n50:.0f}개에서 50 ms</text>')
    o.append(f'<text class="lab70" x="{x(60):.1f}" y="{y(f70(60))-8:.1f}">70B (TP2)</text><text class="lab8" x="{x(60):.1f}" y="{y(f8(60))-8:.1f}">8B</text>')
    o.append(f'<text class="tick" x="{(X0+X1)/2:.0f}" y="{YB+40}" text-anchor="middle">decode 중인 요청 수 (요청 하나가 KV 2,000 토큰을 쥔다고 가정)</text>')
    o.append(f'<text class="tick" x="{X0-46}" y="{YT-12}">decode step 하나의 시간 (ms)</text></svg>')
    return "\n".join(o), round(nfull), round(f8(nfull), 1), round(n50)

def survival():
    d = json.load(open(f"{P}/llama31-8b-b200-tp1/fluidserve.json"))["classes"]
    W, H = 720, 310; X0, X1, YT, YB = 58, 690, 22, 262
    xmax = 2200
    x = lambda v: X0 + (X1 - X0) * min(v, xmax) / xmax
    y = lambda v: YB - (YB - YT) * v
    cls = {"chat": "c1", "deepresearch": "c3", "swe": "c2"}
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="클래스별 출력 길이의 생존함수. chat은 짧은 요청이 많지만 1,000 토큰을 넘는 요청도 3 % 있다. deepresearch는 거의 모두 600 토큰을 넘고 평균 1,094 토큰이다. swe는 평균 464 토큰으로 좁게 모여 있다.">']
    for v in (0, .25, .5, .75, 1):
        o.append(f'<line class="grid" x1="{X0}" x2="{X1}" y1="{y(v):.1f}" y2="{y(v):.1f}"/><text class="tick" x="{X0-8}" y="{y(v)+4:.1f}" text-anchor="end">{int(v*100)}%</text>')
    for v in (0, 500, 1000, 1500, 2000):
        o.append(f'<text class="tick" x="{x(v):.1f}" y="{YB+18}" text-anchor="middle">{v}</text>')
    o.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
    labpos = {"chat": (300, None), "deepresearch": (1250, None), "swe": (620, None)}
    for c in d:
        g, s = c["grid"], c["survival"]
        pts = " ".join(f"{x(gi):.1f},{y(si):.1f}" for gi, si in zip(g, s) if gi <= xmax)
        o.append(f'<polyline class="{cls[c["name"]]}" points="{pts}"><title>{c["name"]}: 평균 {c["mean"]:.0f}, 중앙값 {c["p50"]:.0f}, p90 {c["p90"]:.0f}, p99 {c["p99"]:.0f}, 최대 {c["max"]:.0f} 토큰 (요청 {c["n"]:,}개)</title></polyline>')
        lx = labpos[c["name"]][0]
        import bisect
        i = min(range(len(g)), key=lambda k: abs(g[k] - lx))
        o.append(f'<text class="plabel" x="{x(g[i])+8:.1f}" y="{y(s[i])-6:.1f}">{c["name"]} (평균 {c["mean"]:.0f})</text>')
    o.append(f'<text class="tick" x="{(X0+X1)/2:.0f}" y="{YB+40}" text-anchor="middle">출력 토큰 수 x</text>')
    o.append(f'<text class="tick" x="{X0-46}" y="{YT-8}">S(x): 출력이 x 토큰보다 길 확률</text></svg>')
    return "\n".join(o)

def mix():
    segs = [("0~15분", 93.0, 4.7, 2.3), ("15~30분", 33.3, 33.3, 33.4), ("30~45분", 76.9, 15.4, 7.7), ("45~60분", 60.0, 30.0, 10.0)]
    W, H = 720, 200; X0, X1, YT = 92, 690, 14
    x = lambda v: X0 + (X1 - X0) * v / 100
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="한 시간 trace의 15분 구간별 클래스 구성. chat 비율이 93 %, 33 %, 77 %, 60 %로 바뀐다.">']
    for i, (n, c, d, s) in enumerate(segs):
        yy = YT + i * 40; acc = 0
        o.append(f'<text class="cat" x="{X0-10}" y="{yy+19}" text-anchor="end">{n}</text>')
        for v, k, nm in ((c, "c1", "chat"), (d, "c3f", "deepresearch"), (s, "c2f", "swe")):
            w = x(acc + v) - x(acc) - (2 if acc + v < 100 else 0)
            o.append(f'<rect class="{k}" x="{x(acc):.1f}" y="{yy}" width="{w:.1f}" height="28"><title>{n} {nm} {v} %</title></rect>')
            if v >= 8: o.append(f'<text class="inbar" x="{x(acc)+6:.1f}" y="{yy+19}">{nm} {v:.0f}%</text>')
            acc += v
    o.append("</svg>")
    return "\n".join(o)

if __name__ == "__main__":
    sc, nfull, sfull, n50 = stepcurve()
    c = json.load(open("/home/nxclab/scratch/pitch/charts.json"))
    c.update({"stepcurve": sc, "survival": survival(), "mix": mix()})
    json.dump(c, open("/home/nxclab/scratch/pitch/charts.json", "w"), ensure_ascii=False)
    print(nfull, sfull, n50)
