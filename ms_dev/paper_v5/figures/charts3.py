# New figures requested by the paper drafts (draft_main_v2.html, draft_alt_intro.html). Values: evidence.md §10.1, §12.1, §13.1-13.3, §4.9a and EXP-177 record lines 104/105/128/130/157/205.
import json, sys
sys.path.insert(0, "/home/nxclab/scratch/pitch")
from charts import rtop

def fig1_same_admitted():
    W, H = 720, 380; X0, X1, YT, YB = 64, 690, 24, 316
    x = lambda v: X0 + (X1 - X0) * (v - 0.45) / 0.40
    y = lambda v: YB - (YB - YT) * (v - 65) / 27
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="같은 세션의 세 구성은 받은 요청의 99.7~99.9 %를 지키고 KV를 거의 다 채웠지만, 모든 도착 기준 성공률은 70.9, 76.5, 88.4~88.6으로 18점 가까이 차이 난다.">']
    for v in (65, 70, 75, 80, 85, 90):
        o.append(f'<line class="grid" x1="{X0}" x2="{X1}" y1="{y(v):.1f}" y2="{y(v):.1f}"/><text class="tick" x="{X0-8}" y="{y(v)+4:.1f}" text-anchor="end">{v}</text>')
    for v in (0.45, 0.55, 0.65, 0.75, 0.85):
        o.append(f'<text class="tick" x="{x(v):.1f}" y="{YB+18}" text-anchor="middle">{v:.2f}</text>')
    o.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
    pts = [  # (label, kv list, all list, cls, hollow, label lines, dx, dy, anchor)
        ("넘침 신호 (1회)", [0.809], [70.85], "b3", False, "admitted 99.83 · 거절 28.9 % · KV p90 0.998", 10, 4, "start"),
        ("GPU 시간 쪽 문턱만 (1회)", [0.795], [76.47], "b3", False, "admitted 99.86 · 거절 23.3 % · KV p90 0.994", -12, -14, "end"),
        ("KV × 시간 쪽 문턱만 (2회)", [0.738, 0.742], [88.41, 88.64], "b3", False, "admitted 99.68 / 99.75 · 거절 11.1 % · KV p90 0.990", -12, 28, "end"),
        ("FluidServe (다른 세션, 2회)", [0.735, 0.732], [88.83, 89.53], "fs", True, "admitted 98.79 / 99.28 · 거절 9.7 %", -12, -20, "end"),
        ("PolyServe (다른 세션, 2회)", [0.496, 0.495], [77.77, 78.12], "ps", True, "admitted 99.07 / 99.18 · 거절 21.3 %", 12, -14, "start"),
    ]
    for lab, kvs, alls, c, hollow, sub, dx, dy, anc in pts:
        if len(kvs) == 2:
            o.append(f'<line class="link" x1="{x(kvs[0]):.1f}" y1="{y(alls[0]):.1f}" x2="{x(kvs[1]):.1f}" y2="{y(alls[1]):.1f}"/>')
        for kv, a in zip(kvs, alls):
            cls = f'{c} ring' if not hollow else f'hollow-{c}'
            o.append(f'<circle class="{cls}" cx="{x(kv):.1f}" cy="{y(a):.1f}" r="6.5"><title>{lab}: KV 평균 {kv}, 모든 도착 {a} ({sub})</title></circle>')
        cx, cy = x(sum(kvs)/len(kvs)), y(sum(alls)/len(alls))
        o.append(f'<text class="plabel" x="{cx+dx:.1f}" y="{cy+dy:.1f}" text-anchor="{anc}">{lab}</text>')
        o.append(f'<text class="tick" x="{cx+dx:.1f}" y="{cy+dy+14:.1f}" text-anchor="{anc}">{sub}</text>')
    o.append(f'<text class="tick" x="{(X0+X1)/2:.0f}" y="{YB+40}" text-anchor="middle">KV 사용률 평균</text>')
    o.append(f'<text class="tick" x="{X0-50}" y="{YT-10}">SLO 달성률, 도착 기준 (%)</text></svg>')
    return "\n".join(o)

def fig4_censoring():
    W, H = 720, 340
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="왼쪽: 문턱 판정 하나만으로 막힌 평가 수(로그 축). 넘침 신호에 예측 메모리 판정은 150만~170만, 지금 상태 메모리 판정은 1.7만, 받지 못한 요청 신호는 401만. 오른쪽: 클래스별 거절률.">']
    import math
    # left panel
    L0, L1, YT, YB = 70, 330, 30, 250
    lo, hi = 3, 7
    y = lambda v: YB - (YB - YT) * (math.log10(v) - lo) / (hi - lo)
    for e in range(lo, hi + 1):
        lab = {3: "1천", 4: "1만", 5: "10만", 6: "100만", 7: "1,000만"}[e]
        o.append(f'<line class="grid" x1="{L0}" x2="{L1}" y1="{y(10**e):.1f}" y2="{y(10**e):.1f}"/><text class="tick" x="{L0-8}" y="{y(10**e)+4:.1f}" text-anchor="end">{lab}</text>')
    bars = [("(i)", [1527255, 1719652], "예측 메모리 판정 + 넘침 신호, 2회"), ("(ii)", [16726], "지금 논리 KV + 넘침 신호, 1회"), ("(iii)", [4011935], "지금 물리 KV + 받지 못한 요청 신호, r1")]
    bw = 56; gx = L0 + 22
    for name, vals, desc in bars:
        v = sum(vals) / len(vals)
        o.append(f'<path class="b3" d="{rtop(gx, y(v), bw, YB - y(v))}"><title>{name} {desc}: {" / ".join(f"{a:,}" for a in vals)}</title></path>')
        o.append(f'<text class="val sm" x="{gx+bw/2:.1f}" y="{y(v)-6:.1f}" text-anchor="middle">{" / ".join(f"{a/1e4:,.0f}만" if a>=1e5 else f"{a:,}" for a in vals)}</text>')
        o.append(f'<text class="cat" x="{gx+bw/2:.1f}" y="{YB+18}" text-anchor="middle">{name}</text>')
        gx += bw + 30
    o.append(f'<line class="axis" x1="{L0}" x2="{L1}" y1="{YB}" y2="{YB}"/>')
    o.append(f'<text class="tick" x="{L0-40}" y="{YT-14}">문턱 판정 하나만으로 막힌 평가 수 (로그 축)</text>')
    # right panel
    R0, R1 = 400, 700
    yr = lambda v: YB - (YB - YT) * v / 60
    for v in (0, 20, 40, 60):
        o.append(f'<line class="grid" x1="{R0}" x2="{R1}" y1="{yr(v):.1f}" y2="{yr(v):.1f}"/><text class="tick" x="{R0-8}" y="{yr(v)+4:.1f}" text-anchor="end">{v}</text>')
    groups = [("(i)", (5.06, 36.18, 9.39), "83.94", "95.90"), ("(ii)", (25.18, 28.31, 48.47), "70.85", "99.83"), ("(iii)", (2.47, 40.30, 6.13), "88.53", "99.72")]
    bw2 = 22; gx = R0 + 18
    for name, vals, al, ad in groups:
        for i, (v, k) in enumerate(zip(vals, ("k1", "k3", "k2"))):
            bx = gx + i * (bw2 + 2)
            o.append(f'<path class="{k}" d="{rtop(bx, yr(v), bw2, YB - yr(v))}"><title>{name} {("chat","deep research","coding agent")[i]} 거절률 {v} %</title></path>')
            o.append(f'<text class="val sm" x="{bx+bw2/2:.1f}" y="{yr(v)-4:.1f}" text-anchor="middle">{v:.0f}</text>')
        cxm = gx + (3 * bw2 + 4) / 2
        o.append(f'<text class="cat" x="{cxm:.1f}" y="{YB+18}" text-anchor="middle">{name}</text>')
        o.append(f'<text class="tick" x="{cxm:.1f}" y="{YB+34}" text-anchor="middle">모든 도착 {al}</text>')
        o.append(f'<text class="tick" x="{cxm:.1f}" y="{YB+48}" text-anchor="middle">admitted {ad}</text>')
        gx += 3 * bw2 + 4 + 28
    o.append(f'<line class="axis" x1="{R0}" x2="{R1}" y1="{YB}" y2="{YB}"/>')
    o.append(f'<text class="tick" x="{R0-30}" y="{YT-14}">클래스별 거절률 (%)</text></svg>')
    return "\n".join(o)

def unit_by_condition():
    W, H = 720, 350; X0, X1, YT, YB = 52, 706, 40, 270
    y = lambda v: YB - (YB - YT) * v / 100
    o = ['<svg viewBox="0 0 720 350" role="img" aria-label="8B 표준 budget에서는 KV × 시간 쪽 문턱이 있는 구성이 88~89, GPU 시간 쪽만 둔 구성이 76.5. 8B 절반 budget에서는 GPU 시간 쪽만 87.3, 두 문턱 87.4로 같다.">',
         '<defs><pattern id="hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="6" stroke="var(--ring)" stroke-width="2"/></pattern></defs>']
    for v in (0, 25, 50, 75, 100):
        o.append(f'<line class="grid" x1="{X0}" x2="{X1}" y1="{y(v):.1f}" y2="{y(v):.1f}"/><text class="tick" x="{X0-8}" y="{y(v)+4:.1f}" text-anchor="end">{v}</text>')
    groups = [("8B 표준 budget", "먼저 한계: KV 메모리", 77.95,
               [("GPU 시간 쪽만", "b3", [76.47], "admitted 99.86 · 거절 23.3 %"), ("KV × 시간 쪽만", "b4", [88.41, 88.64], "admitted 99.7 · 거절 11.1 %"), ("두 문턱 (FluidServe)", "fs", [88.83, 89.53], "admitted 99.0 · 거절 9.7 %")]),
              ("8B 절반 budget", "먼저 한계: GPU 시간", 74.88,
               [("GPU 시간 쪽만", "b3", [87.28], "admitted 99.78 · 거절 12.4 %"), ("KV × 시간 쪽만", "b4", None, "측정 없음"), ("두 문턱 (FluidServe)", "fs", [87.43], "admitted 99.80 · 거절 12.3 %")])]
    bw, gap, ggap = 64, 6, 110
    gwid = 3 * bw + 2 * gap
    x = X0 + (X1 - X0 - 2 * gwid - ggap) / 2
    for gname, bind, ps, bars in groups:
        o.append(f'<line class="budget" x1="{x-10:.1f}" x2="{x+gwid+10:.1f}" y1="{y(ps):.1f}" y2="{y(ps):.1f}"><title>PolyServe {ps} (2회)</title></line>')
        o.append(f'<text class="blabel2" x="{x+gwid+12:.1f}" y="{y(ps)+4:.1f}">PolyServe {ps}</text>')
        for i, (bn, c, vals, sub) in enumerate(bars):
            bx = x + i * (bw + gap)
            if vals is None:
                o.append(f'<rect x="{bx:.1f}" y="{y(60):.1f}" width="{bw}" height="{YB-y(60):.1f}" fill="none" stroke="var(--muted)" stroke-dasharray="4 3"/>')
                o.append(f'<text class="tick" x="{bx+bw/2:.1f}" y="{y(30):.1f}" text-anchor="middle">측정 없음</text>')
            else:
                v = sum(vals) / len(vals)
                o.append(f'<path class="{c}" d="{rtop(bx, y(v), bw, YB - y(v))}"><title>{gname} · {bn}: {" / ".join(str(a) for a in vals)} ({sub})</title></path>')
                if len(vals) == 1:
                    o.append(f'<path d="{rtop(bx, y(v), bw, YB - y(v))}" fill="url(#hatch)" opacity="0.5"/>')
                else:
                    for a in vals:
                        o.append(f'<circle cx="{bx+bw/2:.1f}" cy="{y(a):.1f}" r="3" fill="var(--fg)" stroke="var(--ring)" stroke-width="1.5"/>')
                o.append(f'<text class="val" x="{bx+bw/2:.1f}" y="{y(max(vals))-8:.1f}" text-anchor="middle">{v:.1f}</text>')
            o.append(f'<text class="tick" x="{bx+bw/2:.1f}" y="{YB+16}" text-anchor="middle" font-size="11">{bn.split(" (")[0]}</text>')
        o.append(f'<text class="cat" x="{x+gwid/2:.1f}" y="{YB+38}" text-anchor="middle">{gname}</text>')
        o.append(f'<text class="blabel" x="{x+gwid/2:.1f}" y="{YT-16}" text-anchor="middle">{bind}</text>')
        x += gwid + ggap
    o.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
    o.append(f'<text class="tick" x="{X0}" y="{YB+60}">빗금 = 1회 측정, 점 = 2회 측정의 각 값. 두 budget은 채점 규칙이 달라 묶음 사이의 값을 직접 비교하지 않습니다.</text></svg>')
    return "\n".join(o)

def opposite_errors():
    W, H = 720, 400; X0, X1, YT, YB = 64, 700, 28, 330
    x = lambda v: X0 + (X1 - X0) * v / 50
    y = lambda v: YB - (YB - YT) * (v - 40) / 60
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="PolyServe는 8B에서 거절이 많고(오른쪽), 70B에서는 받은 요청을 지키지 못한다(아래). llm-d는 거절이 많다. FluidServe는 세 조건 모두 왼쪽 위에 있다.">']
    o.append(f'<rect x="{x(30):.1f}" y="{y(100):.1f}" width="{x(50)-x(30):.1f}" height="{y(90)-y(100):.1f}" fill="var(--g2)" opacity="0.25"/><text class="blabel2" x="{x(49):.1f}" y="{y(91)-4:.1f}" text-anchor="end">너무 적게 받음 (거절이 많음)</text>')
    o.append(f'<rect x="{X0}" y="{y(80):.1f}" width="{X1-X0}" height="{y(40)-y(80):.1f}" fill="var(--g2)" opacity="0.18"/><text class="blabel2" x="{X1-6}" y="{y(42):.1f}" text-anchor="end">너무 많이 받음 (받은 요청이 마감을 놓침)</text>')
    for v in (40, 55, 70, 85, 100):
        o.append(f'<line class="grid" x1="{X0}" x2="{X1}" y1="{y(v):.1f}" y2="{y(v):.1f}"/><text class="tick" x="{X0-8}" y="{y(v)+4:.1f}" text-anchor="end">{v}</text>')
    for v in (0, 10, 20, 30, 40, 50):
        o.append(f'<text class="tick" x="{x(v):.1f}" y="{YB+18}" text-anchor="middle">{v}</text>')
    o.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
    P = [("PolyServe", "8B 표준", 21.29, 99.13, "c", "KV 0.50", (10, 18, "start")), ("PolyServe", "8B 절반", 22.62, 96.84, "s", "KV 0.44", (10, 22, "start")),
         ("PolyServe", "70B", 17.93, 65.71, "t", "KV 0.42 · chat admitted 54.96", (12, 4, "start")),
         ("llm-d", "70B", 42.4, 98.7, "th", "다른 세션", (-12, 20, "end")),
         ("Llumnix SLO", "70B", 15.3, 51.62, "tl", "수정판", (12, 4, "start")),
         ("FluidServe", "8B 표준", 9.75, 99.04, "c", "KV 0.73", (-10, 20, "end")), ("FluidServe", "8B 절반", 12.28, 99.80, "s", "KV 0.49", (-6, -16, "end")),
         ("FluidServe", "70B", 15.22, 99.96, "t", "KV 0.41", (10, -14, "start"))]
    for cond in ("8B 표준", "8B 절반", "70B"):
        a = [p for p in P if p[0] == "PolyServe" and p[1] == cond][0]; b = [p for p in P if p[0] == "FluidServe" and p[1] == cond][0]
        o.append(f'<line class="link" x1="{x(a[2]):.1f}" y1="{y(a[3]):.1f}" x2="{x(b[2]):.1f}" y2="{y(b[3]):.1f}"/>')
    cmap = {"PolyServe": "ps", "FluidServe": "fs", "llm-d": "b3", "Llumnix SLO": "b4"}
    for s, cond, rx, ad, shp, note, (dx, dy, anc) in P:
        cx, cy = x(rx), y(ad); c = cmap[s]; t = f"<title>{s} · {cond}: 거절률 {rx} %, admitted {ad} ({note})</title>"
        if shp == "c": m = f'<circle class="{c} ring" cx="{cx:.1f}" cy="{cy:.1f}" r="6.5">{t}</circle>'
        elif shp == "s": m = f'<rect class="{c} ring" x="{cx-6:.1f}" y="{cy-6:.1f}" width="12" height="12" rx="2">{t}</rect>'
        elif shp == "tl": m = f'<path class="b4 ring" d="M{cx:.1f},{cy-7.5:.1f} L{cx+7.5:.1f},{cy+5.5:.1f} L{cx-7.5:.1f},{cy+5.5:.1f} Z">{t}</path>'
        elif shp == "th": m = f'<path class="hollow-b3" d="M{cx:.1f},{cy-7.5:.1f} L{cx+7.5:.1f},{cy+5.5:.1f} L{cx-7.5:.1f},{cy+5.5:.1f} Z">{t}</path>'
        else: m = f'<path class="{c} ring" d="M{cx:.1f},{cy-7.5:.1f} L{cx+7.5:.1f},{cy+5.5:.1f} L{cx-7.5:.1f},{cy+5.5:.1f} Z">{t}</path>'
        o.append(m)
        o.append(f'<text class="plabel" x="{cx+dx:.1f}" y="{cy+dy:.1f}" text-anchor="{anc}">{s} {cond}</text><text class="tick" x="{cx+dx:.1f}" y="{cy+dy+13:.1f}" text-anchor="{anc}" font-size="10.5">{note}</text>')
    o.append(f'<text class="tick" x="{(X0+X1)/2:.0f}" y="{YB+40}" text-anchor="middle">거절률 (%)</text>')
    o.append(f'<text class="tick" x="{X0-44}" y="{YT-12}">admitted SLO 달성률 (%)</text></svg>')
    return "\n".join(o)

c = json.load(open("/home/nxclab/scratch/pitch/charts.json"))
c.update({"new:fig1_same_admitted": fig1_same_admitted(), "new:fig4_censoring": fig4_censoring(),
          "new:fig5_unit_by_condition": unit_by_condition(), "new:unit_by_condition": unit_by_condition(), "new:opposite_errors": opposite_errors()})
t2 = open("/home/nxclab/scratch/pitch/template2.html").read()
import re
svgs = re.findall(r'<svg class="dg".*?</svg>', t2, re.S)
c["lifecycle"], c["structure"] = svgs[0], svgs[2]
json.dump(c, open("/home/nxclab/scratch/pitch/charts_all.json", "w"), ensure_ascii=False)
print("ok", sorted(c))
