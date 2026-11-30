# Homogeneous (single-class) figure: rejection vs admitted per baseline, three single-class one-hour traces on 70B x4 (EXP-165, EXP-164; 2-run means).
import json
def homog():
    W, H = 720, 330
    data = {
      "대화만 (도착 2.5배)": [("FluidServe", 27.645, 99.915, "fs"), ("PolyServe", 31.33, 29.09, "ps"), ("Llumnix SLO*", 31.35, 31.34, "b4"), ("llm-d", 38.45, 99.47, "b3"), ("미래 해제 예측", 31.75, 99.94, "d")],
      "coding agent만": [("FluidServe", 34.465, 99.77, "fs"), ("PolyServe", 57.81, 99.78, "ps"), ("Llumnix SLO*", 44.76, 4.83, "b4"), ("llm-d", 54.5, 93.64, "b3"), ("미래 해제 예측", 44.60, 97.68, "d")],
      "자료 조사만": [("FluidServe", 55.025, 97.61, "fs"), ("PolyServe", 68.26, 100.0, "ps"), ("Llumnix SLO*", 51.31, 0.95, "b4"), ("llm-d", 82.6, 86.70, "b3"), ("미래 해제 예측", 60.60, 97.35, "d")],
    }
    o = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="클래스 하나만 있는 세 trace에서 FluidServe와 기준선들의 거절률과 admitted. PolyServe는 chat만에서 admitted 29로 너무 많이 받고, coding agent만과 deep research만에서는 거절 58~68 %로 너무 적게 받는다. Llumnix SLO는 세 trace 모두 admitted 1~31로 너무 많이 받는다. llm-d는 거절이 가장 많고 deep research만에서는 admitted도 87이다.">']
    pw, gap, X00, YT, YB = 210, 22, 50, 34, 262
    for k, (name, pts) in enumerate(data.items()):
        X0 = X00 + k * (pw + gap); X1 = X0 + pw
        x = lambda v, X0=X0, X1=X1: X0 + (X1 - X0) * (v - 20) / 70
        y = lambda v: YB - (YB - YT) * v / 100
        o.append(f'<text class="cat" x="{(X0+X1)/2:.0f}" y="18" text-anchor="middle">{name}</text>')
        for v in (0, 50, 100):
            o.append(f'<line class="grid" x1="{X0}" x2="{X1}" y1="{y(v):.1f}" y2="{y(v):.1f}"/>')
            if k == 0: o.append(f'<text class="tick" x="{X0-8}" y="{y(v)+4:.1f}" text-anchor="end">{v}</text>')
        for v in (20, 55, 90):
            o.append(f'<text class="tick" x="{x(v):.1f}" y="{YB+16}" text-anchor="middle">{v}</text>')
        o.append(f'<line class="axis" x1="{X0}" x2="{X1}" y1="{YB}" y2="{YB}"/>')
        for lab, rx, ad, c in pts:
            cx, cy = x(rx), y(ad)
            t = f"<title>{name} · {lab}: 거절률 {rx} %, admitted {ad}</title>"
            if c == "d": o.append(f'<rect class="hollow-b3" x="{cx-6:.1f}" y="{cy-6:.1f}" width="12" height="12" rx="2">{t}</rect>')
            else: o.append(f'<circle class="{c} ring" cx="{cx:.1f}" cy="{cy:.1f}" r="6.5">{t}</circle>')
        # direct labels for the two extreme failures
    o.append(f'<text class="tick" x="{X00 + (3*pw+2*gap)/2:.0f}" y="{YB+38}" text-anchor="middle">가로: 거절률 (%) · 세로: admitted SLO 달성률 (%)</text>')
    o.append(f'<text class="tick" x="{X00}" y="{YB+58}">* Llumnix SLO는 이 실험에서 처리 중 요청의 budget까지 보도록 고친 변형입니다. ■ 미래 해제 예측 = 앞으로 풀릴 KV를 미리 세는 판정(대표 구현).</text></svg>')
    return "\n".join(o)
c = json.load(open("/home/nxclab/scratch/pitch/charts_all.json"))
c["new:homog"] = homog()
json.dump(c, open("/home/nxclab/scratch/pitch/charts_all.json", "w"), ensure_ascii=False)
print("ok")
