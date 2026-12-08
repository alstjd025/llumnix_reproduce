"""③ 결과 페이지: run 목록, run 하나의 상세(점수·검사·시계열·지연 분포), 두 run의 설정 비교."""
import hashlib
import json
import os
import re
import queue
import threading
import time

import numpy as np
from fastapi import APIRouter, HTTPException

import checks
from api import jsonable
from config import CFG, HERE
from sources import dispatch, live, recorder, runs, scoring, timeseries

router = APIRouter()
_summary_lock = threading.Lock()


def _checks_version():
    h = hashlib.md5()
    for d in ("checks", "sources"):
        for f in sorted(os.listdir(os.path.join(HERE, d))):
            if f.endswith(".py"):
                h.update(open(os.path.join(HERE, d, f), "rb").read())
    return h.hexdigest()[:12]


def _dir(name):
    try:
        return runs.run_dir(name)
    except FileNotFoundError:
        raise HTTPException(404, f"no run {name}")


def engine_totals(d):
    sm = os.path.join(d, "server_metrics")
    t0 = timeseries.run_t0(sm)
    out = {}
    for port in timeseries.engine_ports(sm, CFG["kube"]["engine_ports"]):
        s = timeseries.engine_series(sm, port, t0 or 0)
        if s:
            out[str(port)] = s["totals"]
    return out


def summary(name, info=None):
    """채점 결과 + run 검사 + 엔진 누적값. 끝난 run은 디스크에 캐시한다(점수 캐시 키와 검사 코드 md5가 같으면 재사용)."""
    d = _dir(name)
    info = info or dict(runs.parse_name(name), name=name, excluded=runs.exclusion_reasons(name))
    st, score = scoring.status(name, d)
    if st != "scored":
        return dict(score_state=st, score=score, checks=None, engines=None)
    p = os.path.join(scoring.cache_dir(name), "summary.json")
    key = [score.get("scored_at"), _checks_version(), info.get("excluded")]
    try:
        c = json.load(open(p))
        if c.get("key") == key:
            return c
    except (OSError, ValueError):
        pass
    with _summary_lock:
        eng = engine_totals(d)
        req = scoring.requests_table(name)
        ctx = dict(name=name, dir=d, info=info, score=score, requests=req, engines=eng)
        out = jsonable(dict(key=key, score_state=st, score={k: v for k, v in score.items() if k != "trace"},
                            checks=checks.evaluate("run", ctx), engines=eng,
                            preemptions=sum((e.get("preemptions") or 0) for e in eng.values()) if eng else None))
        tmp = p + ".tmp"
        json.dump(out, open(tmp, "w"))
        os.replace(tmp, p)
    return out


# 목록이 검사 계산을 기다리지 않게 한다. checks/·sources/의 파일이 바뀌면 모든 run의 요약 캐시 키가 바뀌는데(_checks_version),
# 예전에는 목록 요청 하나가 run 200여 개의 요약을 차례로 다시 계산하느라(한 시간 trace run 하나에 약 10초) 30분 넘게 응답하지
# 않았다(2026-11-27). 이제 목록은 점수 캐시로 바로 응답하고, 요약(검사·엔진 누적값)은 작업 스레드 하나가 뒤에서 채운다.
_bg_q = queue.Queue()
_bg_seen = set()
_bg_lock = threading.Lock()


def _bg_worker():
    while True:
        name, info = _bg_q.get()
        try:
            summary(name, info)
        except Exception as e:  # noqa: BLE001 — 한 run의 실패가 작업 스레드를 멈추지 않게
            print(f"background summary {name}: {e!r}", flush=True)
        finally:
            with _bg_lock:
                _bg_seen.discard(name)


threading.Thread(target=_bg_worker, daemon=True, name="summary-bg").start()


def summary_nowait(name, info):
    """캐시된 요약이 있으면 그것을, 없으면 점수만 담아 바로 돌려주고 요약 계산을 작업 스레드에 맡긴다."""
    d = _dir(name)
    st, score = scoring.status(name, d)
    if st != "scored":
        return dict(score_state=st, score=score, checks=None, engines=None)
    key = [score.get("scored_at"), _checks_version(), info.get("excluded")]
    try:
        c = json.load(open(os.path.join(scoring.cache_dir(name), "summary.json")))
        if c.get("key") == key:
            return c
    except (OSError, ValueError):
        pass
    with _bg_lock:
        if name not in _bg_seen:
            _bg_seen.add(name)
            _bg_q.put((name, info))
    return dict(score_state="scored", score=score, checks=None, engines=None, preemptions=None, summarizing=True)


_FAMILIES = [("fs", "FluidServe"), ("polyserve", "PolyServe"), ("slot", "Llumnix SLO"), ("llmd", "llm-d"),
             ("loadbalance", "Llumnix"), ("vllm", "vLLM*")]
_VERSION = re.compile(r"v\d+(?:\.\d+)*(?:-(?:후보\d+|alpha|beta))?")


def _family_version_model(r, cfg):
    """결과 페이지 필터용: arm 코드의 접두어로 정책 계열, arm 표시 이름에서 버전(v0.6, v0.6-후보1 …), run_config의 model에서
    모델 크기(70B, 8B …). arm 표시 이름이 config에 없으면 버전은 비운다."""
    arm = r.get("arm") or ""
    fam = next((f for pre, f in _FAMILIES if arm.startswith(pre)), "기타")
    label = (r.get("arm_label") or "").replace("[SIM] ", "")
    m = _VERSION.search(label) if fam == "FluidServe" else None
    ver = m.group(0) if m else ("" if fam != "FluidServe" else "버전 미기재")
    mm = re.search(r"(\d+)[Bb]\b", str((cfg or {}).get("model") or ""))
    return fam, ver, (mm.group(1) + "B") if mm else ""


@router.get("/runs")
def list_runs():
    out = []
    allr = runs.list_runs()
    real_names = {r["name"] for r in allr if not r.get("sim")}
    for r in allr:
        row = dict(r)
        d = runs.run_dir(r["name"])
        row["family"], row["version"], row["model"] = _family_version_model(r, runs.run_config(d))
        if r.get("sim"):
            # SIM-06 runs simulate scaled synthetic inputs: there is no measured run to compare with
            row["sim_of_exists"] = r.get("sim_of") in real_names
        if r["state"] == "done":
            s = summary_nowait(r["name"], r)
            row["score_state"] = s["score_state"]
            sc = s.get("score") or {}
            for k in ("offered", "admitted", "rejected_pct", "goodput_tok_s", "n", "error"):
                row[k] = sc.get(k)
            row["preemptions"] = s.get("preemptions")
            row["checks"] = [dict(id=c["id"], status=c["status"], title=c["title"], summary=c["summary"])
                             for c in (s.get("checks") or [])]
            row["summarizing"] = bool(s.get("summarizing"))
        else:
            row["score_state"] = r["state"]
        if r.get("sim"):
            # 시뮬레이션 run의 시각축(server_metrics의 t)은 재현한 실측 run에 맞춰져 있다(첫 표본 = 실측 수집기 시작). 끝은 디렉토리
            # 수정 시각이 아니라 시뮬레이션의 마지막 표본이다.
            d = runs.run_dir(r["name"])
            try:
                with open(os.path.join(d, "server_metrics", "gateway.jsonl"), "rb") as f:
                    f.seek(max(0, os.path.getsize(f.name) - 4096))
                    row["end_ts"] = float(json.loads(f.read().splitlines()[-1])["t"])
            except (OSError, ValueError, KeyError, IndexError):
                pass
            man = runs.sim_manifest(d) or {}
            row["sim_created"] = man.get("created")
            # 목록의 "시작"과 정렬 기준은 시뮬레이션을 실행한 시각이다(사용자 요청 2026-11-29). 재현한 실측 run의 시각은 따로 둔다.
            # 끝 시각도 같은 만큼 옮겨, "걸린 분"(끝 - 시작)이 시뮬레이션한 trace 길이로 남게 한다.
            sim_ts = None
            try:
                sim_ts = time.mktime(time.strptime(man["created"], "%Y-%m-%d %H:%M:%S"))
            except (KeyError, TypeError, ValueError):
                try:
                    sim_ts = os.path.getmtime(os.path.join(d, "sim_manifest.json"))
                except OSError:
                    sim_ts = None
            if sim_ts is not None and row.get("start_ts"):
                row["real_start_ts"] = row["start_ts"]
                if row.get("end_ts"):
                    row["end_ts"] = sim_ts + (row["end_ts"] - row["start_ts"])
                row["start_ts"] = sim_ts
        out.append(row)
    return jsonable(out)


@router.get("/runs/{name}")
def run_detail(name):
    d = _dir(name)
    info = dict(runs.parse_name(name), name=name, excluded=runs.exclusion_reasons(name))
    st, age = runs.state_of(d)
    info.update(state=st, idle_s=age)
    s = summary(name, info) if st == "done" else dict(score_state=st)
    if info.get("sim"):
        info["sim_manifest"] = runs.sim_manifest(d)
        try:
            runs.run_dir(info["sim_of"])
            info["sim_of_exists"] = True
        except FileNotFoundError:
            info["sim_of_exists"] = False
    return jsonable(dict(info=info, config=runs.run_config(d), **s))


@router.get("/runs/{name}/series")
def run_series(name):
    """시계열 전부. 시간축은 수집기가 첫 줄을 쓴 시각을 0으로 한 초 단위다."""
    d = _dir(name)
    sm = os.path.join(d, "server_metrics")
    t0 = timeseries.run_t0(sm)
    if t0 is None:
        return dict(t0=None)
    running = runs.state_of(d)[0] == "running"
    disp = dispatch.summarize(d, t0, live_now=time.time() if running else None)
    inst_port = (disp or {}).get("inst_port", {})
    engines = {}
    for port in timeseries.engine_ports(sm, CFG["kube"]["engine_ports"]):
        s = timeseries.engine_series(sm, port, t0)
        if s:
            s.pop("totals", None)
            engines[str(port)] = s
    out = dict(t0=t0, running=running, engines=engines, gateway=timeseries.gateway_series(sm, t0),
               scheduler=timeseries.scheduler_series(sm, t0, inst_port), dispatch=disp)
    if running:
        out["interim"] = live.interim(d, t0)
    return jsonable(out)


@router.get("/runs/{name}/latency")
def run_latency(name):
    """클래스별 TTFT·토큰 사이 시간의 분포(분위수 101개), 10초 단위 결과(ladder95 성공/실패/거절/미완료), 받은 요청의 SLO 위반 종류."""
    _dir(name)
    req = scoring.requests_table(name)
    if req is None:
        raise HTTPException(409, "not scored yet")
    sc = scoring.cached_score(name, runs.run_dir(name)) or {}
    t0_series = timeseries.run_t0(os.path.join(runs.run_dir(name), "server_metrics"))
    shift = (sc.get("t0_requests") or 0) - (t0_series or 0) if sc.get("t0_requests") and t0_series else 0.0
    qs = np.linspace(0, 1, 101)
    cdf, outcome, violations = {}, {}, {}
    bin_s = 10
    nb = int((req["rel"].max() + shift) // bin_s) + 1 if len(req) else 0
    for c, sub in req.groupby("class"):
        served = sub[~sub["rejected"].astype(bool) & ~sub["errored"].astype(bool)]
        cdf[c] = dict(
            ttft_s=np.nanquantile(served["first_token_latency"], qs).tolist() if served["first_token_latency"].notna().any() else None,
            itl_ms=np.nanquantile(served["itl_ms"], qs).tolist() if served["itl_ms"].notna().any() else None,
            n=int(len(served)))
        b = ((sub["rel"] + shift) // bin_s).astype(int).clip(0, max(nb - 1, 0))
        cut = sub["cutoff"].astype(bool)
        rej = sub["rejected"].astype(bool) & ~cut
        err = sub["errored"].astype(bool) & ~rej & ~cut
        met = sub["ladder_ok"].astype(bool) & ~rej & ~err & ~cut
        miss = ~met & ~rej & ~err & ~cut
        outcome[c] = {k: np.bincount(b[m], minlength=nb).tolist()
                      for k, m in (("met", met), ("missed", miss), ("rejected", rej), ("errored", err), ("cutoff", cut))}
        # 받은 요청이 만든 토큰과 그중 마감 안 토큰을 그 요청의 도착 시각 bin에 넣는다(토큰이 실제로 나온 시각이 아니다).
        done = met | miss
        ntok = sub["n_tokens"].fillna(0).to_numpy(float)
        outcome[c]["tok_all"] = np.bincount(b[done], weights=ntok[done.to_numpy()], minlength=nb).tolist()
        outcome[c]["tok_ontime"] = np.bincount(b[done], weights=(ntok - sub["n_late"].fillna(0).to_numpy(float))[done.to_numpy()],
                                               minlength=nb).tolist()
        # 받은 요청의 SLO 위반을 종류별로 나눈다. TTFT 초과와 평균 토큰 간격 초과는 서로 독립으로 세고,
        # 마감 위반(ladder95 실패)은 그 원인을 TTFT 초과 → 평균 간격 초과 → 둘 다 아님(중간에 몰린 지연) 순서로 하나에만 넣는다.
        bud = CFG["classes"].get(c, {})
        ok_rows = served[~served["cutoff"].astype(bool)]
        ttft_over = ok_rows["first_token_latency"] > bud.get("ttft_s", np.inf)
        tbt_over = ok_rows["itl_ms"] > bud.get("tbt_ms", np.inf)
        fail = ~ok_rows["ladder_ok"].astype(bool)
        violations[c] = dict(
            admitted=int(len(ok_rows)), deadline_fail=int(fail.sum()),
            fail_ttft=int((fail & ttft_over).sum()), fail_tbt=int((fail & ~ttft_over & tbt_over).sum()),
            fail_other=int((fail & ~ttft_over & ~tbt_over).sum()),
            ttft_over=int(ttft_over.sum()), tbt_over=int(tbt_over.sum()), tbt_over_met=int((tbt_over & ~fail).sum()))
    return jsonable(dict(q=qs.tolist(), cdf=cdf, bin_s=bin_s, t=[i * bin_s for i in range(nb)], outcome=outcome, violations=violations,
                         budgets=CFG["classes"]))


def _flatten(x, pre=""):
    out = {}
    if isinstance(x, dict):
        for k, v in x.items():
            out.update(_flatten(v, f"{pre}.{k}" if pre else str(k)))
    elif isinstance(x, list) and len(x) <= 20 and all(not isinstance(v, (dict, list)) for v in x):
        out[pre] = json.dumps(x)
    elif isinstance(x, list):
        for i, v in enumerate(x):
            out.update(_flatten(v, f"{pre}[{i}]"))
    else:
        out[pre] = x
    return out


@router.get("/diff")
def diff(a: str, b: str):
    """두 run의 run_config.json을 펼쳐서 다른 항목만 보여 준다. 이름에서 읽은 arm·도착률도 같이 비교한다.
    ⚠ 스케줄러 바이너리 md5와 플래그는 run 디렉토리에 기록되지 않는다(단계 4에서 대시보드가 기록하기 시작한다)."""
    ca, cb = runs.run_config(_dir(a)) or {}, runs.run_config(_dir(b)) or {}
    fa, fb = _flatten(ca), _flatten(cb)
    fa.update({f"(이름).{k}": v for k, v in runs.parse_name(a).items()})
    fb.update({f"(이름).{k}": v for k, v in runs.parse_name(b).items()})
    def _snap(name_):
        try:
            return json.load(open(os.path.join(recorder.rec_dir(name_), "stack.json")))["snapshots"][-1]
        except (OSError, ValueError, KeyError, IndexError):
            return None
    snaps = {a: _snap(a), b: _snap(b)}
    for name_, f in ((a, fa), (b, fb)):
        snap = snaps[name_]
        f["(스택).기록"] = "있음" if snap else "없음 — 대시보드 기록기가 시작되기 전의 run"
        # 한쪽에만 기록이 있으면 인자 수십 개가 전부 "다르다"로 나와 비교가 묻힌다. 둘 다 있을 때만 펼친다
        if not (snaps[a] and snaps[b]):
            continue
        f["(스택).scheduler_md5"] = ",".join(sorted((m or "?")[:8] for m in snap.get("scheduler_md5", {}).values()))
        f["(스택).gateway_md5"] = ",".join(sorted((m or "?")[:8] for m in snap.get("gateway_md5", {}).values()))
        args = snap.get("scheduler_args", [])
        i = 0
        while i < len(args):
            if args[i].startswith("--"):
                if "=" in args[i]:
                    k, v = args[i].split("=", 1)
                elif i + 1 < len(args) and not args[i + 1].startswith("--"):
                    k, v = args[i], args[i + 1]
                    i += 1
                else:
                    k, v = args[i], "(플래그만)"
                f[f"(스케줄러 인자).{k}"] = v
            i += 1
        for k, v in (snap.get("engine_env") or {}).items():
            f[f"(엔진 env).{k}"] = v
    skip = {"created_at", "server_session_name", "server_session_remote_dir", "server_session_local_dir",
            "(이름).date", "(이름).time"}
    rows, same = [], 0
    for k in sorted(set(fa) | set(fb)):
        if k in skip:
            continue
        va, vb = fa.get(k, "(없음)"), fb.get(k, "(없음)")
        if va == vb:
            same += 1
        else:
            rows.append(dict(key=k, a=va, b=vb))
    return jsonable(dict(a=a, b=b, differ=rows, same=same))


@router.get("/runs/{name}/fluidserve")
def run_fluidserve(name):
    """대시보드가 기록한 FluidServe 내부 값(sources/recorder.py). 인스턴스 번호는 엔진 포트로 바꾼다."""
    d = _dir(name)
    p = os.path.join(recorder.rec_dir(name), "fluidserve.jsonl")
    stack = None
    try:
        stack = json.load(open(os.path.join(recorder.rec_dir(name), "stack.json")))
    except (OSError, ValueError):
        pass
    if not os.path.exists(p):
        return jsonable(dict(recorded=False, stack=stack))
    sm = os.path.join(d, "server_metrics")
    t0 = timeseries.run_t0(sm) or 0
    inst_port = (dispatch.parse(d) or {}).get("inst_port", {})
    rows = timeseries.tail(p)
    # 수집기가 기록한 구간 밖의 표본은 이 run의 것이 아니다(기록기가 예전에 run이 끝난 뒤 2분 동안 다음 조건의 값을
    # 이어 적었다). 그 구간으로 자른다.
    gw = timeseries.tail(os.path.join(sm, "gateway.jsonl"))
    if gw:
        lo, hi = gw[0]["t"], gw[-1]["t"]
        rows = [r for r in rows if lo - 5 <= r["t"] <= hi + 5]
    t = [r["t"] - t0 for r in rows]
    per_inst, per_tier, fleet = {}, {}, {}
    keys = set()
    for r in rows:   # 모든 표본에서 키를 모은다(마지막 몇 개만 보면 그 순간 비어 있던 인스턴스가 통째로 빠진다)
        keys.update(k for k in r if k not in ("t",))
    for k in sorted(keys):
        name_, _, lab = k.partition("|")
        short = name_.replace("scheduler_fluidserve_", "")
        ys = [r.get(k) for r in rows]
        if lab.startswith("instance="):
            inst = lab.split("=", 1)[1]
            if inst_port and inst not in inst_port:
                continue   # 재시작 전 인스턴스
            per_inst.setdefault(short, {})[str(inst_port.get(inst, inst))] = ys
        elif lab.startswith("tier="):
            from config import class_of_tier
            # A label can carry more than the tier (the shadow counters add
            # variant=, real=, shadow=); the class name replaces only the tier part.
            first, _, rest = lab.partition(",")
            cls = class_of_tier(first.split("=", 1)[1]) if first.split("=", 1)[1].isdigit() else None
            per_tier.setdefault(short, {})[(cls + ("," + rest if rest else "")) if cls else lab] = ys
        else:
            fleet[short + (f"[{lab}]" if lab else "")] = ys
    return jsonable(dict(recorded=True, t=t, per_instance=per_inst, per_tier=per_tier, fleet=fleet, stack=stack))
