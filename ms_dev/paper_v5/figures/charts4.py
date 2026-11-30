# Figures for paper v3: Little's-law opportunity (KV held vs KV token-steps/s) and per-class lifetime usage. Sources: idea1124/reports/data.md line 3 (232/243/244 M/s), evidence.md §10.1 (KV means), drop.md line 4 (c, a per class from the 8B standard v0.6 r1 log).
import json, sys
sys.path.insert(0, "/home/nxclab/scratch/pitch")
from charts import rtop

def two_panel(title_l, title_r, rows, lmax, rmax, lfmt, rfmt, aria, lticks, rticks, cls):
    W, H = 720, 250
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="{aria}">']
    panels = [(20, 340, title_l, 1, lmax, lfmt, lticks), (380, 700, title_r, 2, rmax, rfmt, rticks)]
    for X0, X1, t, idx, vmax, fmt, ticks in panels:
        LX = X0 + 150
        o.append(f'<text class="cat" x="{X0}" y="18">{t}</text>')
        for tv in ticks:
            xx = LX + (X1 - LX) * tv / vmax
            o.append(f'<line class="grid" x1="{xx:.1f}" x2="{xx:.1f}" y1="30" y2="{30+len(rows)*48}"/><text class="tick" x="{xx:.1f}" y="{46+len(rows)*48}" text-anchor="middle">{fmt(tv)}</text>')
        for i, r in enumerate(rows):
            yy = 38 + i * 48; v = r[idx]
            o.append(f'<text class="plabel" x="{LX-10}" y="{yy+19}" text-anchor="end">{r[0]}</text>')
            w = (X1 - LX) * v / vmax
            o.append(f'<rect class="{cls[i]}" x="{LX}" y="{yy}" width="{w:.1f}" height="26" rx="3"><title>{r[0]}: {fmt(v)}</title></rect>')
            o.append(f'<text class="val" x="{LX+w+6:.1f}" y="{yy+18}">{fmt(v)}</text>')
    o.append("</svg>")
    return "\n".join(o)

def little():
    rows = [("PolyServe", 0.50, 232), ("미래 해제 예측 admission", 0.815, 244), ("예측 admission + KV 문턱", 0.80, 243)]
    return two_panel("쥔 KV (pool 대비 평균)", "처리한 KV token-step (M / 초)", rows, 1.0, 300,
                     lambda v: f"{v:.2f}" if v <= 1 else f"{v:.0f}", lambda v: f"{v:.0f}",
                     "세 정책이 쥔 KV는 0.50에서 0.815까지 1.6배 차이 나지만, 1초에 처리한 KV token-step은 232~244 M으로 거의 같다.",
                     [0, 0.25, 0.5, 0.75, 1.0], [0, 100, 200, 300], ["ps", "b3", "b4"])

def classusage():
    rows = [("chat", 0.44, 23), ("coding agent", 0.94, 39), ("deep research", 4.37, 102)]
    return two_panel("요청 하나의 일생 KV × 시간 c (M token-step)", "요청 하나의 일생 GPU 시간 a (ms)", rows, 5, 120,
                     lambda v: f"{v:.2f}", lambda v: f"{v:.0f}",
                     "요청 하나가 일생 동안 쓰는 자원. KV × 시간은 chat 0.44 M, coding agent 0.94 M, deep research 4.37 M으로 약 10배, GPU 시간은 23, 39, 102 ms로 약 4.4배 차이 난다.",
                     [0, 1, 2, 3, 4, 5], [0, 40, 80, 120], ["k1", "k2", "k3"])

c = json.load(open("/home/nxclab/scratch/pitch/charts_all.json"))
c.update({"new:little": little(), "new:classusage": classusage()})
json.dump(c, open("/home/nxclab/scratch/pitch/charts_all.json", "w"), ensure_ascii=False)
print("ok")
