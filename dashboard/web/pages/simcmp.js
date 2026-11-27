// 실측 vs 시뮬레이션. 왼쪽이 실측 run, 오른쪽이 같은 trace를 BLIS로 재현한 시뮬레이션 run이다.
// 같은 행의 두 그래프는 세로축 범위가 같고, 모든 시간축 그래프는 같은 group이라 확대·커서가 함께 움직인다.
import { api, esc, fmt, badge } from "../lib/util.js";
import { timeLines, timeBars, cdf, ENGINE_COLORS } from "../lib/charts.js";
import { chartBox, drawOutcomeTime, CLASS_COLORS } from "../lib/runviews.js";

const G = "simcmp";
const SIDE = `display:grid;grid-template-columns:1fr 1fr;gap:12px;align-items:start`;

export async function render(el, { name }) {
  el.innerHTML = `<h1>실측 vs 시뮬레이션</h1><div id="b" class="muted">불러오는 중…</div>`;
  const body = el.querySelector("#b");
  const c = await api(`/simcompare?sim=${encodeURIComponent(name)}`);
  const real = c.real, sim = c.sim, m = c.manifest || {};
  body.className = "";
  body.innerHTML = `
    <div class="panel" style="border-left:4px solid #e15759">
      <b>오른쪽은 시뮬레이션입니다 (BLIS, 실측 아님).</b> 실제 Llumnix 정책 코드가 시뮬레이터 안에서 결정을 내리고, 엔진은 BLIS의 vLLM 모델과
      보정한 step 시간 식으로 돌았습니다. 시뮬레이션에 없는 값(스케줄러 CMS 값, prefix cache 적중률, FluidServe 내부 값)은 오른쪽에 그리지 않습니다.
      <div class="note" style="margin-top:6px">step 시간 식 <span class="mono">${esc((m.step_model || "").split("/").pop())}</span> ·
        scenario <span class="mono">${esc(m.scenario || "")}</span> · 인스턴스 ${esc(m.num_instances ?? "")}대 ·
        BLIS <span class="mono">${esc(m.blis_commit || "")}</span> (md5 ${esc((m.blis_md5 || "").slice(0, 8))}) ·
        정책 host md5 ${esc((m.simhost_md5 || "").slice(0, 8))} · 만든 시각 ${esc(m.created || "")}</div></div>
    <div style="${SIDE};margin-top:10px">
      <div class="panel"><div class="muted">실측</div><a class="mono" href="#/run/${encodeURIComponent(real)}">${esc(real)}</a>
        <div class="note">판정에 쓴 실측 반복: ${c.repeats.map(r => `<a class="mono" href="#/run/${encodeURIComponent(r)}">${esc(r)}</a>`).join(", ") || "없음"}
        ${c.skipped.length ? "<br>뺀 것: " + c.skipped.map(s => esc(s.name + " (" + s.why + ")")).join(", ") : ""}</div></div>
      <div class="panel"><div>${badge("warn", "SIM")} 시뮬레이션</div><a class="mono" href="#/run/${encodeURIComponent(sim)}">${esc(sim)}</a>
        ${c.other_sims.length > 1 ? `<div class="note">같은 실측 run의 다른 시뮬레이션: ${c.other_sims.filter(s => s !== sim).map(s =>
          `<a class="mono" href="#/simcmp/${encodeURIComponent(s)}">${esc(s.split("__sim_")[1])}</a>`).join(", ")}</div>` : ""}</div>
    </div>
    ${c.seeds.length > 1 ? `<div class="panel" style="margin-top:10px">시드 ${c.seeds.length}개 앙상블(step 시간 흔들림, SIM-05). 표는 시드 전부의 평균과 범위로 판정하고, 아래 그래프는 이 시드(<span class="mono">${esc(sim.split("__sim_")[1])}</span>)를 그립니다. 다른 시드:
      ${c.seeds.filter(s => s !== sim).map(s => `<a class="mono" href="#/simcmp/${encodeURIComponent(s)}">${esc(s.split("__sim_")[1])}</a>`).join(", ")}</div>` : ""}
    <h2>지표마다 판정 <span class="muted" style="font-weight:400;font-size:12px">— |시뮬 − 실측 평균| &gt; max(문턱, 실측 반복 범위, 시뮬 시드 범위)이면 다름.
      문턱: ${c.hour_trace ? "한 시간 trace" : "정적 도착률"} — 모든 도착·거절률 ${c.hour_trace ? 4 : 2}점, admitted 1점, goodput 5 %</span></h2>
    <div class="panel scroll" id="tbl"></div>
    <h2>시간에 따른 결과 <span class="muted" style="font-weight:400;font-size:12px">— 왼쪽 실측, 오른쪽 시뮬. 도착 시각 10초 단위를 1분 이동 창으로 묶은 값</span></h2>
    <div style="${SIDE}"><div><div class="muted">실측</div><div id="top-r"></div></div><div><div>${badge("warn", "SIM")} 시뮬레이션</div><div id="top-s"></div></div></div>
    <h2>엔진 <span class="muted" style="font-weight:400;font-size:12px">— 선 하나가 인스턴스 하나(포트). 시뮬의 값은 시뮬레이터의 인스턴스 상태와 토큰 시각에서 만든 것</span></h2>
    <div id="eng"></div>
    <h2>인스턴스별 클래스 구성 <span class="muted" style="font-weight:400;font-size:12px">— 그 순간 각 인스턴스에서 처리 중인 요청 수</span></h2>
    <div id="occ"></div>
    <h2>스케줄러 결정 <span class="muted" style="font-weight:400;font-size:12px">— FluidServe는 결정 줄(route·shed), 다른 정책은 routing만</span></h2>
    <div id="dec"></div>
    <h2>지연 분포 <span class="muted" style="font-weight:400;font-size:12px">— 실선 실측, 점선 시뮬. 받은 요청만</span></h2>
    <div class="grid g2" id="lat"></div>`;
  body.querySelector("#tbl").innerHTML = table(c.rows);

  const get = (n, p) => api(`/runs/${encodeURIComponent(n)}${p}`).catch(() => null);
  const [sr, ss, lr, ls] = await Promise.all([get(real, "/series"), get(sim, "/series"), get(real, "/latency"), get(sim, "/latency")]);
  drawOutcomeTime(body.querySelector("#top-r"), lr);
  drawOutcomeTime(body.querySelector("#top-s"), ls);
  engines(body.querySelector("#eng"), sr, ss);
  occupancy(body.querySelector("#occ"), sr, ss);
  decisions(body.querySelector("#dec"), sr, ss);
  latency(body.querySelector("#lat"), lr, ls);
}

function table(rows) {
  const v = (x, u) => x == null ? "—" : (u === "%" ? fmt(x, 0) : fmt(x, 2));
  let last = null;
  return `<table><tr><th>클래스</th><th>지표</th><th class="num">실측 (반복)</th><th class="num">실측 평균</th><th class="num">시뮬 (시드 평균, 범위)</th>
    <th class="num">차이</th><th class="num">문턱</th><th>판정</th></tr>` + rows.map(r => {
    const g = r.group !== last ? (r.group || "전체") : ""; last = r.group;
    const d = r.diff == null ? "—" : (r.diff > 0 ? "+" : "") + fmt(r.diff, 1) + (r.unit === "%" ? " %" : "");
    const sr = (r.sim_seeds || []).length > 1 ? `<div class="muted" style="font-size:11px">${v(Math.min(...r.sim_seeds), r.unit)} ~ ${v(Math.max(...r.sim_seeds), r.unit)}</div>` : "";
    return `<tr><td>${esc(g)}</td><td>${esc(r.metric)}${r.wide ? ` ${badge("warn", "시뮬 범위 넓음")}` : ""}</td><td class="num">${r.real.map(x => v(x, r.unit)).join(" / ")}</td>
      <td class="num">${v(r.mean, r.unit)}</td><td class="num"><b>${v(r.sim, r.unit)}</b>${sr}</td><td class="num">${d}</td>
      <td class="num">${r.threshold == null ? "—" : fmt(r.threshold, 1) + (r.unit === "%" ? " %" : "")}</td>
      <td>${r.verdict ? badge(r.verdict === "같음" ? "ok" : "fail", r.verdict) : "—"}</td></tr>`;
  }).join("") + `</table>`;
}

// 한 행 = 같은 지표의 실측(왼쪽)과 시뮬(오른쪽). 세로축 최대를 둘 중 큰 값으로 맞춘다.
function pair(parent, key, title, yname, mk, opts = {}) {
  const row = document.createElement("div");
  row.style.cssText = SIDE + ";margin-bottom:12px";
  parent.appendChild(row);
  const L = document.createElement("div"), R = document.createElement("div");
  row.append(L, R);
  const [a, b] = mk;
  const mx = Math.max(0, ...[...(a || []), ...(b || [])].flatMap(s => (s.y || []).filter(x => x != null && isFinite(x))));
  const ymax = opts.ymax ?? (mx > 0 ? Math.ceil(mx * 1.05) : undefined);
  for (const [box, ser, side] of [[L, a, "실측"], [R, b, "SIM"]]) {
    if (!ser || !ser.length || ser.every(s => !(s.y || []).some(x => x != null))) {
      box.innerHTML = `<div class="panel muted" style="height:100%">${side}: ${opts.missing?.[side] || "값이 없습니다"}</div>`; continue;
    }
    timeLines(chartBox(box, opts.cls || "", key + side), { title: `${side === "SIM" ? "[SIM] " : ""}${title}`, yname, series: ser, group: G,
      ymax, stack: !!opts.stack, marks: opts.marks || [] });
  }
}

function engines(el, sr, ss) {
  if (!sr?.engines && !ss?.engines) { el.innerHTML = `<div class="panel muted">server_metrics가 없습니다</div>`; return; }
  const ser = (d, k) => d?.engines ? Object.keys(d.engines).map((p, i) => ({ name: p, t: d.engines[p].t, y: d.engines[p][k], color: ENGINE_COLORS[i % ENGINE_COLORS.length] })) : null;
  const P = (k, t, y, o) => pair(el, k, t, y, [ser(sr, k), ser(ss, k)], o);
  P("kv_pct", "KV cache 사용률", "%", { ymax: 100 });
  P("running", "running 요청 수", "요청");
  P("waiting", "waiting 요청 수 (엔진 큐)", "요청");
  P("gen_tok_per_s", "생성 토큰 (5초 이동평균)", "tok/s");
  P("itl_ms", "토큰 사이 시간, 엔진 보고값 (30초 창 평균)", "ms", { marks: [{ y: 50, label: "chat 50" }, { y: 75, label: "swe 75" }, { y: 100, label: "deepresearch 100" }] });
  P("preempt_per_s", "preemption (5초 이동평균)", "회/s", { missing: { SIM: "시뮬레이션에서 preemption이 있었으면 시각별 값은 없습니다(총합만 manifest에)" } });
  const gw = d => d?.gateway ? [{ name: "처리 중", t: d.gateway.t, y: d.gateway.current, color: "#4e79a7" }, { name: "대기", t: d.gateway.t, y: d.gateway.pending, color: "#e15759" }] : null;
  pair(el, "gw", "게이트웨이 처리 중·대기 요청", "요청", [gw(sr), gw(ss)]);
}

function occupancy(el, sr, ss) {
  const o1 = sr?.dispatch?.occupancy, o2 = ss?.dispatch?.occupancy;
  if (!o1 && !o2) { el.innerHTML = `<div class="panel muted">routing 정보가 없습니다</div>`; return; }
  const ports = [...new Set([...Object.keys(o1?.instances || {}), ...Object.keys(o2?.instances || {})])].sort();
  const ser = (o, p) => o?.instances?.[p] ? Object.entries(o.instances[p]).map(([c, y]) => ({ name: c, t: o.t, y, color: CLASS_COLORS[c] })) : null;
  for (const p of ports) pair(el, "occ" + p, `인스턴스 ${p}`, "요청", [ser(o1, p), ser(o2, p)], { stack: true, cls: "short" });
}

function decisions(el, sr, ss) {
  const d1 = sr?.dispatch?.decisions, d2 = ss?.dispatch?.decisions;
  if (!d1 && !d2) { el.innerHTML = `<div class="panel muted">결정 로그가 없습니다</div>`; return; }
  const cls = [...new Set([...Object.keys(d1?.counts || {}), ...Object.keys(d2?.counts || {})])].filter(c => c !== "?");
  const kc = (kinds, k) => (k === "route" ? "#59a14f" : k.startsWith("shed") ? ["#e15759", "#ff9da7", "#9c755f", "#b07aa1"][kinds.filter(x => x.startsWith("shed")).indexOf(k) % 4] : "#bab0ac");
  for (const c of cls) {
    const row = document.createElement("div"); row.style.cssText = SIDE + ";margin-bottom:12px"; el.appendChild(row);
    for (const [d, side] of [[d1, "실측"], [d2, "SIM"]]) {
      const box = document.createElement("div"); row.appendChild(box);
      if (!d?.counts?.[c] || !Object.values(d.counts[c]).some(v => v.some(x => x))) { box.innerHTML = `<div class="panel muted">${side}: 없음</div>`; continue; }
      timeBars(chartBox(box, "short", "dec" + c + side), { title: `${side === "SIM" ? "[SIM] " : ""}${c}`, yname: "요청/10s", t: d.t, group: G,
        series: d.kinds.map(k => ({ name: k, y: d.counts[c][k], color: kc(d.kinds, k) })) });
    }
  }
}

function latency(el, lr, ls) {
  if (!lr && !ls) { el.innerHTML = `<div class="panel muted">채점이 끝나면 표시됩니다</div>`; return; }
  const B = (lr || ls).budgets, q = (lr || ls).q;
  const cls = [...new Set([...Object.keys(lr?.cdf || {}), ...Object.keys(ls?.cdf || {})])];
  for (const [k, unit, bk, title] of [["ttft_s", "s", "ttft_s", "TTFT"], ["itl_ms", "ms", "tbt_ms", "요청별 평균 토큰 사이 시간"]]) {
    const series = [];
    for (const c of cls) {
      if (lr?.cdf?.[c]?.[k]) series.push({ name: `${c} 실측`, x: lr.cdf[c][k], color: B[c]?.color });
      if (ls?.cdf?.[c]?.[k]) series.push({ name: `${c} SIM`, x: ls.cdf[c][k], color: B[c]?.color, dash: true });
    }
    cdf(chartBox(el, "", "cdf" + k), { title: `${title} 누적분포 · 실선 실측, 점선 SIM · 예산 ` + cls.map(c => `${c} ${B[c]?.[bk]}${unit}`).join(", "),
      xname: unit, q, series, xmax: Math.max(...cls.map(c => (B[c]?.[bk] || 0) * 2.5)) });
  }
}
