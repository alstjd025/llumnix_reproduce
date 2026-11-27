"""실측 vs 시뮬레이션: 시뮬레이션 run 하나와 그것이 재현하려는 실측 run(+ 같은 조건의 반복 run)을 지표마다 나란히 놓고 판정한다.

판정 규칙은 CLAUDE.md의 것을 그대로 쓴다: 지표마다 "|시뮬 − 실측 평균| > max(문턱, 실측 반복 범위, 시뮬 시드 범위)"이면 다르다.
시뮬 run의 tag가 "<base>-s<seed>"이면(SIM-05의 step 시간 흔들림 앙상블) 같은 base의 시드 전부를 평균과 범위로 쓴다.
문턱은 한 시간 trace(도착률이 이름에 없는 run)에서 모든 도착·거절률·클래스별 모든 도착·클래스별 거절률 4점, 정적 도착률에서 2점,
admitted와 클래스별 admitted 1점, goodput 5 %다. 실측 반복 run은 arm·워크로드·도착률·측정 시간이 같은 실측 run이다(제외 목록 제외).
"""
from fastapi import APIRouter, HTTPException

from api import jsonable
from sources import runs, scoring

router = APIRouter()


def _score(name):
    try:
        d = runs.run_dir(name)
    except FileNotFoundError:
        return None, "없음"
    st, sc = scoring.status(name, d)
    return (sc if st == "scored" else None), st


@router.get("/simcompare")
def simcompare(sim: str):
    info = runs.parse_name(sim)
    if not info.get("sim"):
        raise HTTPException(400, f"{sim} is not a simulation run")
    real = info["sim_of"]
    allr = runs.list_runs()
    me = next((r for r in allr if r["name"] == sim), None)
    ref = next((r for r in allr if r["name"] == real), None)
    if ref is None:
        raise HTTPException(404, f"measured run {real} not found")
    key = lambda r: (r.get("arm"), r.get("workload"), r.get("rate"), r.get("duration_min"))
    reps = [r["name"] for r in allr if not r.get("sim") and r["state"] == "done" and not r["excluded"]
            and key(r) == key(ref)]
    if real not in reps:
        reps.insert(0, real)
    sims = [r["name"] for r in allr if r.get("sim") and r.get("sim_of") == real]
    # SIM-05: a tag "<base>-s<seed>" is one seed of an ensemble; judge the ensemble (all seeds of the same base)
    # with the sim range in the threshold, as the project rule does for measured repeats.
    import re
    m = re.match(r"^(.+)-s(\d+)$", info.get("sim_tag") or "")
    seeds = sorted((n for n in sims if re.match(rf"^{re.escape(m.group(1))}-s\d+$", runs.parse_name(n).get("sim_tag") or "")),
                   key=lambda n: int(n.rsplit("-s", 1)[1])) if m else [sim]
    real_scores, skipped = {}, []
    for n in reps:
        sc, st = _score(n)
        if sc:
            real_scores[n] = sc
        else:
            skipped.append(dict(name=n, why=f"채점 상태 {st}"))
    sim_sc, st = _score(sim)
    seed_scores = [sc for sc in (_score(n)[0] for n in seeds) if sc]
    hour = ref.get("rate") is None
    floor_pt = 4.0 if hour else 2.0
    rows = []

    def add(label, get, floor, pct=False, group=""):
        rv = [get(s) for s in real_scores.values()]
        rv = [v for v in rv if v is not None]
        ss = [v for v in (get(x) for x in seed_scores) if v is not None]
        sv = sum(ss) / len(ss) if ss else None
        row = dict(group=group, metric=label, real=rv, sim=sv, sim_seeds=ss, floor=floor, unit="%" if pct else "pt")
        if rv and sv is not None:
            mean = sum(rv) / len(rv)
            rng = max(rv) - min(rv) if len(rv) > 1 else 0.0
            srng = max(ss) - min(ss) if len(ss) > 1 else 0.0
            if pct:
                diff = 100 * (sv / mean - 1) if mean else None
                thr = max(floor, 100 * rng / mean if mean else 0, 100 * srng / mean if mean else 0)
            else:
                diff, thr = sv - mean, max(floor, rng, srng)
            row.update(sim_range=srng, wide=(100 * srng / mean if pct and mean else srng) > 2 * floor)
            row.update(mean=mean, range=rng, diff=diff, threshold=thr,
                       verdict=None if diff is None else ("다름" if abs(diff) > thr else "같음"))
        rows.append(row)

    # 모든 도착 두 정의: offered는 측정 끝에서 잘린 요청(미완료)을 분모에서 빼고(대시보드 목록의 값), all_arrivals는 위반으로 센다
    # (evidence.md·EXP-181 표의 값). 같은 이름으로 두 값이 돌아다니지 않게 둘 다 적는다.
    add("모든 도착 % (미완료 제외, 대시보드 목록 값)", lambda s: s.get("offered"), floor_pt)
    add("모든 도착 % (미완료도 위반, evidence.md 값)", lambda s: s.get("all_arrivals"), floor_pt)
    add("admitted %", lambda s: s.get("admitted"), 1.0)
    add("거절률 %", lambda s: s.get("rejected_pct"), floor_pt)
    add("token goodput tok/s", lambda s: s.get("goodput_tok_s"), 5.0, pct=True)
    classes = sorted({c for s in list(real_scores.values()) + ([sim_sc] if sim_sc else []) for c in (s.get("per_class") or {})})
    for c in classes:
        pc = lambda s, k, c=c: ((s.get("per_class") or {}).get(c) or {}).get(k)
        add("모든 도착 % (미완료 제외)", lambda s, c=c: pc(s, "offered"), floor_pt, group=c)
        add("모든 도착 % (미완료도 위반)", lambda s, c=c: pc(s, "all_arrivals"), floor_pt, group=c)
        add("admitted %", lambda s, c=c: pc(s, "admitted"), 1.0, group=c)
        add("거절률 %", lambda s, c=c: pc(s, "rejected_pct"), floor_pt, group=c)
    return jsonable(dict(sim=sim, real=real, repeats=list(real_scores), skipped=skipped, other_sims=sims, seeds=seeds,
                         sim_state=st, hour_trace=hour, manifest=runs.sim_manifest(runs.run_dir(sim)), rows=rows,
                         sim_info=me, real_info=ref))
