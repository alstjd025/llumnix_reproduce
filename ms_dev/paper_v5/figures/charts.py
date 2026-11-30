# Builds the inline SVG charts for the FluidServe revision pitch page. Values are copied from project/evidence.md (sections 5.9a, 10-13) on 2026-11-24.
import json, html

def rtop(x, y, w, h, r=4):
    # bar with rounded top corners, anchored to the baseline at y+h
    r = min(r, w / 2, h)
    return (f"M{x:.1f},{y+h:.1f} L{x:.1f},{y+r:.1f} Q{x:.1f},{y:.1f} {x+r:.1f},{y:.1f} "
            f"L{x+w-r:.1f},{y:.1f} Q{x+w:.1f},{y:.1f} {x+w:.1f},{y+r:.1f} L{x+w:.1f},{y+h:.1f} Z")

CLS = {"FluidServe": "fs", "PolyServe": "ps", "llm-d": "b3", "Llumnix SLO": "b4"}

def overview():
    W, H = 720, 330; X0, X1, YT, YB = 52, 706, 30, 280
    y = lambda v: YB - (YB - YT) * v / 100
    groups = [("8B 표준 budget", [("FluidServe", 89.18, "2회 88.83 / 89.53"), ("PolyServe", 77.95, "2회 77.77 / 78.12")], (90, 94)),
              ("8B 절반 budget", [("FluidServe", 87.43, "1회"), ("PolyServe", 74.88, "2회 74.07 / 75.70")], (88, 91)),
              ("70B 표준 budget", [("FluidServe", 84.58, "2회 84.82 / 84.33"), ("PolyServe", 53.80, "2회 53.84 / 53.76"),
                                   ("llm-d", 56.76, "2회 54.99 / 58.52"), ("Llumnix SLO", 43.58, "2회, 처리 중 요청 기준 판정을 켠 수정판")], None)]
    bw, gap, ggap = 46, 2, 70
    total = sum(len(g[1]) * (bw + gap) - gap for g in groups) + ggap * (len(groups) - 1)
    x = X0 + (X1 - X0 - total) / 2
    out = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="세 조건에서 모든 도착 기준 성공률. FluidServe가 세 조건 모두 가장 높다: 8B 표준 89.2 대 PolyServe 78.0, 8B 절반 87.4 대 74.9, 70B 84.6 대 PolyServe 53.8, llm-d 56.8, Llumnix SLO 43.6">']
    for v in (0, 25, 50, 75, 100):
        out.append(f'<line class="grid" x1="{X0}" x2="{X1}" y1="{y(v):.1f}" y2="{y(v):.1f}"/><text class="tick" x="{X0-8}" y="{y(v)+4:.1f}" text-anchor="end">{v}</text>')
    for name, bars, bound in groups:
        gw = len(bars) * (bw + gap) - gap
        if bound:
            out.append(f'<rect class="bound" x="{x-8:.1f}" y="{y(bound[1]):.1f}" width="{gw+16:.1f}" height="{y(bound[0])-y(bound[1]):.1f}"><title>오프라인 상한 {bound[0]}~{bound[1]} (Little의 법칙으로 계산)</title></rect>')
            out.append(f'<text class="blabel" x="{x+gw+12:.1f}" y="{y(bound[1])-4:.1f}">상한 {bound[0]}~{bound[1]}</text>')
        for i, (sysn, v, note) in enumerate(bars):
            bx = x + i * (bw + gap)
            out.append(f'<path class="{CLS[sysn]}" d="{rtop(bx, y(v), bw, YB - y(v))}"><title>{sysn} · {name}: {v:.2f} ({note})</title></path>')
            out.append(f'<text class="val" x="{bx+bw/2:.1f}" y="{y(v)-6:.1f}" text-anchor="middle">{v:.1f}</text>')
        out.append(f'<text class="cat" x="{x+gw/2:.1f}" y="{YB+22}" text-anchor="middle">{name}</text>')
        x += gw + ggap
    out.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
    out.append(f'<text class="tick" x="{X0-40}" y="{YT-14}">SLO 달성률, 도착 기준 (%)</text></svg>')
    return "\n".join(out)

def scatter():
    W, H = 720, 380; X0, X1, YT, YB = 64, 700, 28, 322
    x = lambda v: X0 + (X1 - X0) * v / 50
    y = lambda v: YB - (YB - YT) * (v - 40) / 60
    pts = [("PolyServe", "8B 표준", 21.29, 99.13, "c"), ("PolyServe", "8B 절반", 22.62, 96.84, "s"), ("PolyServe", "70B", 17.93, 65.71, "t"),
           ("FluidServe", "8B 표준", 9.75, 99.04, "c"), ("FluidServe", "8B 절반", 12.28, 99.80, "s"), ("FluidServe", "70B", 15.22, 99.96, "t"),
           ("llm-d", "70B", 42.44, 98.71, "t"), ("Llumnix SLO", "70B", 15.3, 51.62, "t")]
    out = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="거절률과 admitted의 관계. FluidServe는 세 조건 모두 왼쪽 위(거절 적고 받은 요청은 지킴)에 있다. PolyServe는 8B에서 거절이 많고 70B에서는 받은 요청의 34 %를 놓친다. llm-d는 거절이 많고, Llumnix SLO는 거절도 많고 받은 요청도 놓친다.">']
    for v in (40, 55, 70, 85, 100):
        out.append(f'<line class="grid" x1="{X0}" x2="{X1}" y1="{y(v):.1f}" y2="{y(v):.1f}"/><text class="tick" x="{X0-8}" y="{y(v)+4:.1f}" text-anchor="end">{v}</text>')
    for v in (0, 10, 20, 30, 40, 50):
        out.append(f'<text class="tick" x="{x(v):.1f}" y="{YB+18}" text-anchor="middle">{v}</text>')
    out.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
    # PolyServe -> FluidServe within each condition
    for cond in ("8B 표준", "8B 절반", "70B"):
        a = [p for p in pts if p[0] == "PolyServe" and p[1] == cond][0]; b = [p for p in pts if p[0] == "FluidServe" and p[1] == cond][0]
        out.append(f'<line class="link" x1="{x(a[2]):.1f}" y1="{y(a[3]):.1f}" x2="{x(b[2]):.1f}" y2="{y(b[3]):.1f}"/>')
    lab = {("PolyServe", "8B 표준"): (10, 16, "start"), ("PolyServe", "8B 절반"): (10, 18, "start"), ("PolyServe", "70B"): (12, 4, "start"),
           ("FluidServe", "8B 표준"): (-10, 18, "end"), ("FluidServe", "8B 절반"): (-4, -14, "end"), ("FluidServe", "70B"): (10, -12, "start"),
           ("llm-d", "70B"): (-12, 18, "end"), ("Llumnix SLO", "70B"): (12, 4, "start")}
    for s, cond, rx, ad, shp in pts:
        cx, cy = x(rx), y(ad); c = CLS[s]; t = f"<title>{s} · {cond}: 거절률 {rx:.2f} %, admitted {ad:.2f}</title>"
        if shp == "c": m = f'<circle class="{c} ring" cx="{cx:.1f}" cy="{cy:.1f}" r="6.5">{t}</circle>'
        elif shp == "s": m = f'<rect class="{c} ring" x="{cx-6:.1f}" y="{cy-6:.1f}" width="12" height="12" rx="2">{t}</rect>'
        else: m = f'<path class="{c} ring" d="M{cx:.1f},{cy-7.5:.1f} L{cx+7.5:.1f},{cy+5.5:.1f} L{cx-7.5:.1f},{cy+5.5:.1f} Z">{t}</path>'
        out.append(m)
        dx, dy, anc = lab[(s, cond)]
        out.append(f'<text class="plabel" x="{cx+dx:.1f}" y="{cy+dy:.1f}" text-anchor="{anc}">{s} {cond}</text>')
    out.append(f'<text class="tick" x="{(X0+X1)/2:.0f}" y="{YB+40}" text-anchor="middle">거절률 (%)</text>')
    out.append(f'<text class="tick" x="{X0-44}" y="{YT-12}">admitted SLO 달성률 (%)</text></svg>')
    return "\n".join(out)

def perclass():
    W, H = 720, 300; YT, YB = 34, 250
    y = lambda v: YB - (YB - YT) * v / 100
    panels = [("8B 표준", {"chat": (97.62, 85.99), "deepresearch": (59.67, 52.52), "swe": (95.44, 79.49)}),
              ("8B 절반", {"chat": (96.8, 81.3), "deepresearch": (58.1, 45.9), "swe": (89.0, 90.2)}),
              ("70B 표준", {"chat": (96.62, 52.01), "deepresearch": (52.13, 42.92), "swe": (77.67, 80.68)})]
    out = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="클래스별 모든 도착 기준 성공률. chat은 세 조건 모두 FluidServe가 크게 높다. deepresearch는 두 정책 모두 낮고 FluidServe가 7~12점 높다. swe는 8B 표준에서 FluidServe가 높고 8B 절반과 70B에서는 비슷하다.">']
    pw = 216; px0 = 46; bw = 26; gap = 2; cg = 16
    for v in (0, 50, 100):
        out.append(f'<text class="tick" x="{px0-8}" y="{y(v)+4:.1f}" text-anchor="end">{v}</text>')
    for k, (pn, d) in enumerate(panels):
        ox = px0 + k * (pw + 14)
        for v in (0, 25, 50, 75, 100):
            out.append(f'<line class="grid" x1="{ox}" x2="{ox+pw}" y1="{y(v):.1f}" y2="{y(v):.1f}"/>')
        out.append(f'<text class="cat" x="{ox+pw/2:.1f}" y="{YT-14}" text-anchor="middle">{pn}</text>')
        gx = ox + (pw - (3 * (2 * bw + gap) + 2 * cg)) / 2
        for cls, (fv, pv) in d.items():
            for i, (s, v) in enumerate((("FluidServe", fv), ("PolyServe", pv))):
                bx = gx + i * (bw + gap)
                out.append(f'<path class="{CLS[s]}" d="{rtop(bx, y(v), bw, YB-y(v))}"><title>{s} · {pn} · {cls}: {v:.2f}</title></path>')
                out.append(f'<text class="val sm" x="{bx+bw/2:.1f}" y="{y(v)-4:.1f}" text-anchor="middle">{v:.0f}</text>')
            short = {"chat": "chat", "deepresearch": "deep­research", "swe": "swe"}[cls]
            out.append(f'<text class="tick" x="{gx+bw+gap/2:.1f}" y="{YB+16}" text-anchor="middle">{"dr" if cls=="deepresearch" else cls}</text>')
            gx += 2 * bw + gap + cg
        out.append(f'<line class="axis" x1="{ox}" x2="{ox+pw}" y1="{YB}" y2="{YB}"/>')
    out.append(f'<text class="tick" x="{px0}" y="{YB+38}">dr = deepresearch. 값은 모든 도착 기준 성공률(%), 2회인 구성은 평균.</text></svg>')
    return "\n".join(out)

def goodput():
    W, H = 720, 190; X0, X1, YT = 150, 690, 22
    lo, hi = 0.9, 1.4
    x = lambda v: X0 + (X1 - X0) * (v - lo) / (hi - lo)
    rows = [("8B 표준 budget", 84162 / 74226, "84,162 대 74,226 tok/s"), ("8B 절반 budget", 81883 / 69936, "81,883 대 69,936 tok/s"), ("70B 표준 budget", 11682 / 8674, "11,682 대 8,674 tok/s")]
    out = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="마감 안에 나간 토큰 수(token goodput)의 PolyServe 대비 배수. 8B 표준 1.13배, 8B 절반 1.17배, 70B 1.35배.">']
    for v in (0.9, 1.0, 1.1, 1.2, 1.3, 1.4):
        out.append(f'<line class="{"axis" if v==1.0 else "grid"}" x1="{x(v):.1f}" x2="{x(v):.1f}" y1="{YT-6}" y2="{YT+3*42}"/><text class="tick" x="{x(v):.1f}" y="{YT+3*42+18}" text-anchor="middle">{v:.1f}×</text>')
    for i, (n, r, note) in enumerate(rows):
        yy = YT + i * 42 + 6
        out.append(f'<text class="cat" x="{X0-12}" y="{yy+17}" text-anchor="end">{n}</text>')
        out.append(f'<rect class="fs" x="{x(1.0):.1f}" y="{yy}" width="{x(r)-x(1.0):.1f}" height="24" rx="3"><title>FluidServe ÷ PolyServe · {n}: {r:.3f}× ({note})</title></rect>')
        out.append(f'<text class="val" x="{x(r)+8:.1f}" y="{yy+17}">{r:.2f}×</text>')
    out.append(f'<text class="tick" x="{x(1.0)+4:.1f}" y="{YT-10}">PolyServe = 1.0×</text></svg>')
    return "\n".join(out)

if __name__ == "__main__":
    json.dump({"overview": overview(), "scatter": scatter(), "perclass": perclass(), "goodput": goodput()}, open("/home/nxclab/scratch/pitch/charts.json", "w"), ensure_ascii=False)
    print("ok")
