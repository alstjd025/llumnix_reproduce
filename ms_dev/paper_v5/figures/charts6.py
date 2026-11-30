# Figures for paper v5 (requested in v5_final.html comments). Values: evidence.md §10.1, §11.1, §12.1, §13.1-13.3, §15, §4.2, §4.9a; EXP-168 (Llumnix SLO modified); profiles; paper_figures/length_refinement_distribution.csv.
import json, math, sys
sys.path.insert(0, "/home/nxclab/scratch/pitch")
from charts import rtop
C = {"FluidServe": "fs", "PolyServe": "ps", "llm-d": "b3", "Llumnix SLO": "b4"}

def axis_y(o, X0, X1, y, ticks, fmt=lambda v: str(v)):
    for v in ticks:
        o.append(f'<line class="grid" x1="{X0}" x2="{X1}" y1="{y(v):.1f}" y2="{y(v):.1f}"/><text class="tick" x="{X0-6}" y="{y(v)+4:.1f}" text-anchor="end">{fmt(v)}</text>')

def marker(cls, cx, cy, shape, title, hollow=False):
    c = f"hollow-{cls}" if hollow else f"{cls} ring"
    t = f"<title>{title}</title>"
    if shape == "c": return f'<circle class="{c}" cx="{cx:.1f}" cy="{cy:.1f}" r="5.5">{t}</circle>'
    if shape == "s": return f'<rect class="{c}" x="{cx-5:.1f}" y="{cy-5:.1f}" width="10" height="10" rx="1.5">{t}</rect>'
    if shape == "d": return f'<path class="{c}" d="M{cx:.1f},{cy-7:.1f} L{cx+7:.1f},{cy:.1f} L{cx:.1f},{cy+7:.1f} L{cx-7:.1f},{cy:.1f} Z">{t}</path>'
    return f'<path class="{c}" d="M{cx:.1f},{cy-6.5:.1f} L{cx+6.5:.1f},{cy+5:.1f} L{cx-6.5:.1f},{cy+5:.1f} Z">{t}</path>'

def scatter_panel(o, X0, X1, YT, YB, pts, title, xr=(0, 90), yr=(0, 100), xt=(0, 30, 60, 90), yt=(0, 25, 50, 75, 100), ylab=True):
    x = lambda v: X0 + (X1 - X0) * (v - xr[0]) / (xr[1] - xr[0])
    y = lambda v: YB - (YB - YT) * (v - yr[0]) / (yr[1] - yr[0])
    o.append(f'<text class="cat" x="{(X0+X1)/2:.0f}" y="{YT-10}" text-anchor="middle">{title}</text>')
    axis_y(o, X0, X1, y, yt if ylab else yt, (lambda v: str(v)) if ylab else (lambda v: ""))
    for v in xt: o.append(f'<text class="tick" x="{x(v):.1f}" y="{YB+15}" text-anchor="middle">{v}</text>')
    o.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
    for sysn, rx, ad, shp, note in pts:
        o.append(marker(C[sysn], x(rx), y(ad), shp, f"{sysn} {note}: 거절률 {rx} %, admitted {ad} %"))

def fig1():
    W, H = 720, 360
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="(a) 섞인 trace, (b) 클래스 하나 trace에서 시스템별 거절률과 admitted SLO 달성률. 점 하나가 run 하나.">']
    a = [("PolyServe", 21.43, 99.07, "c", "8B"), ("PolyServe", 21.14, 99.18, "c", "8B"), ("FluidServe", 9.88, 98.79, "c", "8B"), ("FluidServe", 9.61, 99.28, "c", "8B"),
         ("PolyServe", 18.01, 65.83, "t", "70B"), ("PolyServe", 17.85, 65.60, "t", "70B"), ("llm-d", 44.2, 98.72, "t", "70B"), ("llm-d", 40.6, 98.69, "t", "70B"),
         ("Llumnix SLO", 15.3, 51.62, "t", "70B (2회 평균)"), ("FluidServe", 14.97, 99.97, "t", "70B"), ("FluidServe", 15.47, 99.95, "t", "70B")]
    scatter_panel(o, 50, 250, 40, 300, a, "(a) 섞인 trace", xr=(0, 50), xt=(0, 25, 50))
    b = {"대화만": [("PolyServe", 31.0, 29.65), ("PolyServe", 31.7, 28.52), ("llm-d", 38.9, 99.28), ("llm-d", 38.0, 99.67), ("Llumnix SLO", 31.4, 31.46), ("Llumnix SLO", 31.3, 31.22), ("FluidServe", 27.90, 99.90), ("FluidServe", 27.39, 99.93)],
         "coding agent만": [("PolyServe", 57.9, 99.72), ("PolyServe", 57.8, 99.83), ("llm-d", 54.9, 89.72), ("llm-d", 54.1, 97.56), ("Llumnix SLO", 44.8, 4.85), ("Llumnix SLO", 44.8, 4.82), ("FluidServe", 34.38, 99.80), ("FluidServe", 34.55, 99.74)],
         "자료 조사만": [("PolyServe", 68.2, 100.0), ("PolyServe", 68.3, 100.0), ("llm-d", 86.3, 86.50), ("llm-d", 78.9, 86.91), ("Llumnix SLO", 51.3, 0.97), ("Llumnix SLO", 51.3, 0.93), ("FluidServe", 54.85, 97.78), ("FluidServe", 55.20, 97.44)]}
    shp = {"대화만": "c", "coding agent만": "s", "자료 조사만": "d"}
    for k, (name, pts) in enumerate(b.items()):
        X0 = 300 + k * 140
        scatter_panel(o, X0, X0 + 115, 40, 300, [(s, r, a_, shp[name], name) for s, r, a_ in pts], f"(b) {name}", xr=(20, 90), xt=(20, 55, 90), ylab=(k == 0))
    o.append(f'<text class="tick" x="360" y="335" text-anchor="middle">거절률 (%)</text>')
    o.append(f'<text class="tick" x="10" y="24">admitted SLO 달성률 (%)</text></svg>')
    return "\n".join(o)

def bars(groups, systems, ymax, ylabel, W=720, H=330, X0=56, X1=706, YT=36, YB=268, fmt=lambda v: f"{v:.1f}", seps=(), yticks=None, vlabel=True, sub=None):
    # groups: [(name, {sys: [values]})]
    y = lambda v: YB - (YB - YT) * v / ymax
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="{ylabel}">']
    axis_y(o, X0, X1, y, yticks or [round(ymax * i / 4) for i in range(5)], lambda v: f"{v:,}")
    n = len(groups); gw = (X1 - X0) / n
    for gi, (gname, d) in enumerate(groups):
        present = [s for s in systems if s in d]
        bw = min(26, (gw - 18) / max(1, len(present)) - 2)
        x0 = X0 + gi * gw + (gw - len(present) * (bw + 2)) / 2
        for si, s in enumerate(present):
            vals = d[s]; v = sum(vals) / len(vals); bx = x0 + si * (bw + 2)
            o.append(f'<path class="{C[s]}" d="{rtop(bx, y(v), bw, YB - y(v), 3)}"><title>{gname} · {s}: {" / ".join(fmt(a) for a in vals)}</title></path>')
            if len(vals) > 1:
                for a in vals: o.append(f'<circle cx="{bx+bw/2:.1f}" cy="{y(a):.1f}" r="2.4" fill="var(--fg)" stroke="var(--ring)" stroke-width="1"/>')
            if vlabel: o.append(f'<text class="val sm" x="{bx+bw/2:.1f}" y="{y(max(vals))-5:.1f}" text-anchor="middle">{fmt(v)}</text>')
        o.append(f'<text class="cat" x="{X0+gi*gw+gw/2:.1f}" y="{YB+17}" text-anchor="middle" font-size="12">{gname}</text>')
        if sub and gname in sub: o.append(f'<text class="tick" x="{X0+gi*gw+gw/2:.1f}" y="{YB+32}" text-anchor="middle" font-size="10.5">{sub[gname]}</text>')
    for si in seps:
        xx = X0 + si * gw
        o.append(f'<line class="budget" x1="{xx:.1f}" x2="{xx:.1f}" y1="{YT-10}" y2="{YB+36}"/>')
    o.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
    o.append(f'<text class="tick" x="{X0-46}" y="{YT-16}">{ylabel}</text></svg>')
    return "\n".join(o)

SYS = ["FluidServe", "PolyServe", "llm-d", "Llumnix SLO"]
def overview():
    g = [("70B 섞임", {"FluidServe": [84.82, 84.33], "PolyServe": [53.84, 53.76], "llm-d": [54.99, 58.52], "Llumnix SLO": [43.58]}),
         ("8B 섞임", {"FluidServe": [88.83, 89.53], "PolyServe": [77.77, 78.12]}),
         ("8B 섞임, 절반 budget", {"FluidServe": [87.43], "PolyServe": [74.07, 75.70]}),
         ("대화만", {"FluidServe": [71.95, 72.48], "PolyServe": [20.43, 19.44], "llm-d": [60.60, 61.77], "Llumnix SLO": [21.55, 21.41]}),
         ("coding agent만", {"FluidServe": [65.34, 65.13], "PolyServe": [41.98, 42.12], "llm-d": [40.36, 44.70], "Llumnix SLO": [2.66, 2.64]}),
         ("자료 조사만", {"FluidServe": [43.87, 43.37], "PolyServe": [31.72, 31.60], "llm-d": [11.83, 18.29], "Llumnix SLO": [0.47, 0.45]})]
    return bars(g, SYS, 100, "SLO 달성률, 도착 기준 (%)", seps=(2, 3), yticks=[0, 25, 50, 75, 100], sub={"70B 섞임": "70B × 4", "8B 섞임": "8B × 8", "8B 섞임, 절반 budget": "8B × 8", "대화만": "70B × 4", "coding agent만": "70B × 4", "자료 조사만": "70B × 4"})

def goodput():
    a = bars([("8B 섞임", {"FluidServe": [83980, 84344], "PolyServe": [74194, 74257]}), ("8B 섞임, 절반 budget", {"FluidServe": [81883], "PolyServe": [69451, 70421]})],
             SYS, 90000, "마감 안 출력 토큰 (tok/s)", W=260, X0=62, X1=250, fmt=lambda v: f"{v/1000:.1f}k", seps=(1,), yticks=[0, 30000, 60000, 90000])
    b = bars([("70B 섞임", {"FluidServe": [11722, 11641], "PolyServe": [8666, 8682], "llm-d": [8950], "Llumnix SLO": [7773]}),
              ("대화만", {"FluidServe": [20859, 20935], "PolyServe": [7975], "llm-d": [17973, 18265], "Llumnix SLO": [7652]}),
              ("coding agent만", {"FluidServe": [9031, 9009], "PolyServe": [5688], "llm-d": [5922, 6158], "Llumnix SLO": [389]}),
              ("자료 조사만", {"FluidServe": [11866, 11764], "PolyServe": [8391], "llm-d": [3578, 5516], "Llumnix SLO": [5294]})],
             SYS, 24000, "마감 안 출력 토큰 (tok/s), 70B × 4", W=460, X0=62, X1=450, fmt=lambda v: f"{v/1000:.1f}k", seps=(1,), yticks=[0, 8000, 16000, 24000])
    return f'<div style="display:flex;gap:8px;min-width:720px"><div style="flex:0 0 260px">{a}</div><div style="flex:1">{b}</div></div>'

def perclass():
    def g(cond, d): return [(f"{cond} {c}", {s: [v[i]] for s, v in d.items()}) for i, c in enumerate(["대화", "coding agent", "자료 조사"])]
    G = g("8B", {"FluidServe": [97.62, 95.44, 59.67], "PolyServe": [85.99, 79.49, 52.52]}) + \
        g("8B 절반", {"FluidServe": [96.8, 89.0, 58.1], "PolyServe": [81.3, 90.2, 45.9]}) + \
        g("70B", {"FluidServe": [96.62, 77.67, 52.13], "PolyServe": [52.01, 80.68, 42.92], "llm-d": [55.74, 45.96, 66.43], "Llumnix SLO": [37.48, 40.97, 63.73]})
    G = [(n.split(" ", 1)[1] if True else n, d) for n, d in G]
    svg = bars(G, SYS, 100, "클래스별 SLO 달성률, 도착 기준 (%)", W=720, X0=50, X1=710, seps=(3, 6), yticks=[0, 25, 50, 75, 100], fmt=lambda v: f"{v:.0f}")
    svg = svg.replace("</svg>", '<text class="cat" x="160" y="306" text-anchor="middle">8B × 8, 표준 budget</text><text class="cat" x="380" y="306" text-anchor="middle">8B × 8, 절반 budget</text><text class="cat" x="600" y="306" text-anchor="middle">70B × 4</text></svg>')
    return svg

def two_halves():
    g = [("8B: PolyServe", {"PolyServe": [77.77, 78.12]}), ("8B: 미리 빼기 + 넘침으로 켜는 문턱", {"Llumnix SLO": [83.60, 84.28]}), ("8B: GPU 시간 문턱만", {"llm-d": [76.47]}), ("8B: FluidServe", {"FluidServe": [88.83, 89.53]}),
         ("70B: PolyServe", {"PolyServe": [53.84, 53.76]}), ("70B: 문턱 없음", {"llm-d": [80.69, 81.47]}), ("70B: FluidServe", {"FluidServe": [84.82, 84.33]})]
    adm = ["99.07 / 99.18", "95.80 / 96.00", "99.86", "98.79 / 99.28", "65.83 / 65.60", "99.92 / 99.93", "99.97 / 99.95"]
    sub = {gname: "admitted " + a for (gname, _), a in zip(g, adm)}
    names = {gname: gname.split(": ")[1] for gname, _ in g}
    svg = bars([(names[n], d) for n, d in g], SYS, 100, "SLO 달성률, 도착 기준 (%)", W=720, X0=50, X1=710, seps=(4,), yticks=[0, 25, 50, 75, 100], sub={names[k]: v for k, v in sub.items()})
    svg = svg.replace("</svg>", '<text class="cat" x="245" y="320" text-anchor="middle">Llama-3.1-8B × 8 (표준 budget)</text><text class="cat" x="575" y="320" text-anchor="middle">Llama-3.1-70B × 4</text></svg>').replace('viewBox="0 0 720 330"', 'viewBox="0 0 720 330"')
    return svg

def ladder():
    left = bars([("넘침으로 켬", {"llm-d": [70.85]}), ("GPU 시간 문턱만", {"llm-d": [76.47]}), ("받지 못한 요청으로 KV 문턱", {"llm-d": [88.41, 88.64]}), ("FluidServe (다른 세션)", {"FluidServe": [88.83, 89.53]})],
                SYS, 100, "SLO 달성률, 도착 기준 (%)", W=400, X0=50, X1=390, yticks=[0, 25, 50, 75, 100],
                sub={"넘침으로 켬": "admitted 99.83", "GPU 시간 문턱만": "99.86", "받지 못한 요청으로 KV 문턱": "99.68 / 99.75", "FluidServe (다른 세션)": "98.79 / 99.28"})
    y = lambda v: 268 - (268 - 36) * v / 100
    left = left.replace("</svg>", f'<line class="budget" x1="50" x2="390" y1="{y(77.95):.1f}" y2="{y(77.95):.1f}"/><text class="blabel2" x="388" y="{y(77.95)-4:.1f}" text-anchor="end">PolyServe 77.95</text></svg>')
    o = ['<svg viewBox="0 0 310 330" role="img" aria-label="엔진 KV 사용률 대 거절률">']
    X0, X1, YT, YB = 50, 300, 36, 268
    x = lambda v: X0 + (X1 - X0) * (v - 0.4) / 0.5
    yy = lambda v: YB - (YB - YT) * v / 30
    axis_y(o, X0, X1, yy, [0, 10, 20, 30])
    for v in (0.4, 0.6, 0.8): o.append(f'<text class="tick" x="{x(v):.1f}" y="{YB+15}" text-anchor="middle">{v:.1f}</text>')
    o.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
    P = [("llm-d", 0.809, 28.90, "넘침으로 켬"), ("llm-d", 0.795, 23.27, "GPU 시간 문턱만"), ("llm-d", 0.738, 11.14, "KV 문턱"), ("llm-d", 0.742, 10.97, "KV 문턱"),
         ("FluidServe", 0.735, 9.88, "FluidServe"), ("FluidServe", 0.732, 9.61, "FluidServe"), ("PolyServe", 0.496, 21.43, "PolyServe"), ("PolyServe", 0.495, 21.14, "PolyServe")]
    for s, kv, rj, lab in P: o.append(marker(C[s], x(kv), yy(rj), "c", f"{lab}: KV {kv}, 거절률 {rj} %"))
    o.append(f'<text class="tick" x="{(X0+X1)/2:.0f}" y="{YB+34}" text-anchor="middle">엔진 KV 사용률 (시간 평균)</text><text class="tick" x="8" y="20">거절률 (%)</text></svg>')
    return f'<div style="display:flex;gap:8px;min-width:720px"><div style="flex:0 0 400px">{left}</div><div style="flex:1">{"".join(o)}</div></div>'

def classusage():
    vals = [("대화", 478000, "k1"), ("coding agent", 3220000, "k2"), ("자료 조사", 4720000, "k3")]
    W, H, X0, X1, YT, YB = 720, 260, 120, 690, 20, 200
    lo, hi = 5, 7
    x = lambda v: X0 + (X1 - X0) * (math.log10(v) - lo) / (hi - lo)
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="SLO 클래스별 요청 하나의 수명 KV × 시간: 대화 47.8만, coding agent 322만, 자료 조사 472만 token × step.">']
    for e, lab in ((5, "10만"), (6, "100만"), (7, "1,000만")):
        o.append(f'<line class="grid" x1="{x(10**e):.1f}" x2="{x(10**e):.1f}" y1="{YT}" y2="{YB}"/><text class="tick" x="{x(10**e):.1f}" y="{YB+16}" text-anchor="middle">{lab}</text>')
    for i, (n, v, k) in enumerate(vals):
        yy = YT + 10 + i * 58
        o.append(f'<text class="cat" x="{X0-10}" y="{yy+22}" text-anchor="end">{n}</text><rect class="{k}" x="{X0}" y="{yy}" width="{x(v)-X0:.1f}" height="34" rx="3"><title>{n}: {v:,}</title></rect><text class="val" x="{x(v)+6:.1f}" y="{yy+22}">{v/10000:,.1f}만</text>')
    o.append(f'<text class="tick" x="{(X0+X1)/2:.0f}" y="{YB+38}" text-anchor="middle">요청 하나의 수명 KV × 시간 (token × step, 로그 눈금)</text></svg>')
    return "\n".join(o)

def stepcurve():
    P = "/home/nxclab/llumnix_reproduce/deploy/profiling"
    a = json.load(open(f"{P}/llama31-8b-b200-tp1/fluidserve.json"))["decode_step_law"]
    b = json.load(open(f"{P}/llama31-70b-b200-tp2/fluidserve.json"))["decode_step_law"]
    f = lambda L, kv: (lambda n: L["c0_ms"] + L["c_n_ms_per_request"] * n + L["c_kv_ms_per_token"] * kv * n)
    W, H, X0, X1, YT, YB = 720, 330, 56, 640, 24, 278
    nmax, ymax = 600, 110
    x = lambda n: X0 + (X1 - X0) * n / nmax
    y = lambda v: YB - (YB - YT) * v / ymax
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="decode 중인 요청 수에 따른 step 시간, 8B와 70B, 요청당 KV 2,000과 5,000 토큰.">']
    axis_y(o, X0, X1, y, [0, 25, 50, 75, 100])
    for n in (0, 150, 300, 450, 600): o.append(f'<text class="tick" x="{x(n):.1f}" y="{YB+16}" text-anchor="middle">{n}</text>')
    o.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
    for v in (25, 50, 100):
        o.append(f'<line class="budget" x1="{X0}" x2="{X1}" y1="{y(v):.1f}" y2="{y(v):.1f}"/><text class="blabel2" x="{X1+6}" y="{y(v)+4:.1f}">budget {v} ms</text>')
    for L, cls, nm in ((a, "l8", "8B"), (b, "l70", "70B")):
        for kv, dash in ((2000, ""), (5000, " dash")):
            g = f(L, kv); pts = " ".join(f"{x(n):.1f},{y(g(n)):.1f}" for n in range(0, nmax + 1, 10) if g(n) <= ymax)
            o.append(f'<polyline class="{cls}{dash}" points="{pts}"><title>{nm}, 요청당 KV {kv:,} 토큰</title></polyline>')
            last = [n for n in range(0, nmax + 1, 10) if g(n) <= ymax][-1]
            o.append(f'<text class="plabel" x="{x(last)+4:.1f}" y="{y(g(last))-4:.1f}" font-size="11">{nm}, KV {kv//1000}k</text>')
    pool = 584928
    for kv in (2000, 5000):
        n = pool / kv; v = f(b, kv)(n)
        o.append(f'<circle class="m70" cx="{x(n):.1f}" cy="{y(v):.1f}" r="4.5"><title>70B KV pool(584,928 토큰)이 차는 지점: 요청당 {kv:,} 토큰이면 약 {n:.0f}개, {v:.1f} ms</title></circle>')
    o.append(f'<text class="tick" x="{(X0+X1)/2:.0f}" y="{YB+38}" text-anchor="middle">decode 중인 요청 수</text><text class="tick" x="8" y="16">step 시간 (ms)</text></svg>')
    return "\n".join(o)

def survival_c():
    rows = [("대화", 61, 384, 757, 12.41, "k1"), ("coding agent", 301, 489, 654.6, 2.18, "k2"), ("자료 조사", 700, 969, 1241, 1.77, "k3")]
    W, H, X0, X1, YT = 340, 230, 100, 330, 20
    x = lambda v: X0 + (X1 - X0) * v / 1400
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="(c) 클래스별 출력 길이의 10, 50, 90번째 백분위수.">', '<text class="cat" x="215" y="14" text-anchor="middle">(c) 출력 길이 분포</text>']
    for v in (0, 700, 1400): o.append(f'<line class="grid" x1="{x(v):.1f}" x2="{x(v):.1f}" y1="{YT+6}" y2="{YT+170}"/><text class="tick" x="{x(v):.1f}" y="{YT+186}" text-anchor="middle">{v}</text>')
    for i, (n, p10, p50, p90, r, k) in enumerate(rows):
        yy = YT + 30 + i * 52
        o.append(f'<text class="cat" x="{X0-8}" y="{yy+5}" text-anchor="end" font-size="12">{n}</text>')
        o.append(f'<line x1="{x(p10):.1f}" x2="{x(p90):.1f}" y1="{yy}" y2="{yy}" stroke="var(--{"k1" if k=="k1" else k})" stroke-width="6" stroke-linecap="round"><title>{n}: p10 {p10}, p50 {p50}, p90 {p90}, p90/p10 {r}</title></line>')
        o.append(f'<circle cx="{x(p50):.1f}" cy="{yy}" r="5" fill="var(--fg)" stroke="var(--ring)" stroke-width="1.5"/><text class="tick" x="{x(p90)+6:.1f}" y="{yy+4}" font-size="10.5">p90/p10 {r}</text>')
    o.append(f'<text class="tick" x="215" y="{YT+204}" text-anchor="middle">출력 길이 (토큰): 막대 p10~p90, 점 p50</text></svg>')
    return "\n".join(o)

def future_peak():
    o = ['<svg viewBox="0 0 370 230" role="img" aria-label="(a)(b) 재계산 전 자리">']
    for i, t in enumerate(["(a) 기대 KV 합 K(t)의 변화", "(b) K(t) 최댓값이 지금인 순간 비율"]):
        X0 = 10 + i * 180
        o.append(f'<rect x="{X0}" y="24" width="168" height="180" fill="none" stroke="var(--muted)" stroke-dasharray="5 4"/><text class="cat" x="{X0+84}" y="16" text-anchor="middle" font-size="11.5">{t}</text><text class="tick" x="{X0+84}" y="110" text-anchor="middle">재계산 전</text><text class="tick" x="{X0+84}" y="128" text-anchor="middle">(데이터 없음)</text>')
    o.append("</svg>")
    return "\n".join(o)

def fig5():
    return f'<div style="display:flex;gap:8px;min-width:720px"><div style="flex:0 0 370px">{future_peak()}</div><div style="flex:1">{survival_c()}</div></div>'

def structure():
    return '''<svg class="dg" viewBox="0 0 720 300" role="img" aria-label="FluidServe의 정보 흐름: 엔진 상태는 한계로, 받지 못한 요청의 수요는 부족도와 문턱 변수로, 클래스 분포의 기대 사용량은 문턱과 정렬에만 들어간다.">
<defs><marker id="a5" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto"><path d="M0,0 L10,5 L0,10 z" fill="currentColor"/></marker></defs>
<g style="color:var(--muted)">
<rect x="10" y="120" width="110" height="46"/><text x="65" y="140" text-anchor="middle">gateway의</text><text x="65" y="157" text-anchor="middle">도착·대기 요청</text>
<line x1="120" y1="143" x2="150" y2="143" marker-end="url(#a5)"/>
<rect class="hd" x="152" y="40" width="200" height="206"/><text x="252" y="60" text-anchor="middle">인스턴스마다</text>
<rect x="165" y="72" width="174" height="64"/><text x="252" y="90" text-anchor="middle">한계 (feasibility)</text><text class="sub" x="252" y="108" text-anchor="middle">메모리 · 토큰 간격 ·</text><text class="sub" x="252" y="124" text-anchor="middle">처리 중 요청 보호 · 첫 토큰</text>
<line x1="252" y1="136" x2="252" y2="152" marker-end="url(#a5)"/>
<rect x="165" y="154" width="174" height="44"/><text x="252" y="172" text-anchor="middle">문턱 (selection)</text><text class="sub" x="252" y="189" text-anchor="middle">λᵢ·c + μᵢ·a ≤ 1</text>
<line x1="252" y1="198" x2="252" y2="214" marker-end="url(#a5)"/>
<text class="sub" x="252" y="232" text-anchor="middle">정렬 → 인스턴스 선택 / pend / 거절</text>
<rect x="430" y="40" width="280" height="56"/><text x="570" y="62" text-anchor="middle">엔진 상태 보고 (지금)</text><text class="sub" x="570" y="80" text-anchor="middle">물리 KV · 대기 prompt · batch · step 시간</text>
<line x1="430" y1="80" x2="341" y2="100" marker-end="url(#a5)"/>
<rect x="430" y="122" width="280" height="56"/><text x="570" y="144" text-anchor="middle">받지 못한 요청의 수요</text><text class="sub" x="570" y="162" text-anchor="middle">그 판정 하나 때문에만 → 부족도 uᵢ, sᵢ → λᵢ, μᵢ</text>
<line x1="430" y1="160" x2="341" y2="172" marker-end="url(#a5)"/>
<rect x="430" y="204" width="280" height="56" stroke-dasharray="5 4"/><text x="570" y="226" text-anchor="middle">클래스 출력 길이 분포 (기대값)</text><text class="sub" x="570" y="244" text-anchor="middle">→ 수명 사용량 c, a</text>
<path d="M430,232 C380,232 380,186 341,184" stroke-dasharray="5 4" marker-end="url(#a5)"/>
<text class="sub" x="570" y="282" text-anchor="middle">예측(점선)은 한계로 들어가지 않고 문턱과 정렬에만 쓰입니다</text>
</g></svg>'''

c = json.load(open("/home/nxclab/scratch/pitch/charts_all.json"))
f1 = fig1()
c.update({"new:opposite_errors_v5": f1, "new:homog_v5": "", "new:overview_v5": overview(), "new:goodput_v5": goodput(), "new:perclass_v5": perclass(),
          "new:two_halves": two_halves(), "new:ladder": ladder(), "new:classusage_v5": classusage(), "new:stepcurve_v5": stepcurve(),
          "new:future_peak": fig5(), "new:survival_v5": "", "new:structure_v5": structure()})
json.dump(c, open("/home/nxclab/scratch/pitch/charts_all.json", "w"), ensure_ascii=False)
print("ok")
