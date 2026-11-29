# 실험 대시보드 — 설계와 확장 방법

실험 파이프라인(클러스터 상태, 진행 중인 실험, 끝난 run의 점수와 시계열)을 브라우저 하나로 보기 위한 도구다.
2026-10-12 사용자 요청으로 만들었다. 사용자 한 사람이 SSH 터널로 접속해서 보는 것을 전제로 한다.

## 쓰는 법

```bash
cd /home/nxclab/llumnix_reproduce/dashboard
./run.sh start            # stop | restart | status | log
# 노트북에서:  ssh -L 8080:localhost:8080 <이 서버>  →  http://localhost:8080
```

- 127.0.0.1에만 연다. 인증이 없으므로 바깥 인터페이스에 열지 않는다(`config.yaml`의 `server.host`).
- 가상환경은 `/home/nxclab/tools/dashboard-venv`(시스템 Python의 pandas·numpy를 같이 쓴다). 로그는
  `/home/nxclab/scratch/dashboard.log`, 캐시는 `/home/nxclab/scratch/dashboard-cache/`.

## 지키는 원칙

1. **읽기만 한다 — 사용자 메모 하나만 예외다.** run·실험마다 사용자가 남기는 메모(2026-10-20 사용자 요청)는
   `config.yaml`의 `paths.notes`(= 바깥 저장소 `project/notes/`)에 Markdown 파일 하나씩으로 쓴다(`runs/<run 이름>.md`,
   `exp/<기록 파일 이름>.md`, `sources/notes.py`, `api/notes.py`, 화면은 `web/lib/notes.js`). 메모를 비워도 파일은 지우지 않고,
   다른 탭에서 먼저 바뀐 메모는 덮어쓰지 않는다(409). git 커밋·push는 사용자가 한다. 그 밖에는 — kubectl은 `get`·`logs`와 `exec … md5sum /proc/1/exe`만 실행할 수 있다(`sources/k8s.py`가 다른 명령을
   예외로 막는다). 결과 디렉토리(`results/`) 안에는 아무것도 쓰지 않는다. 측정 경로의 파일(`bin/`, `workloads/`,
   `run_experiment.py` 등)은 읽기만 한다. 실험을 시작·중지하는 기능은 넣지 않는다(2026-10-12 사용자 결정).
2. **수치는 논문과 같은 코드에서 나온다.** 채점은 `analysis_scripts/request_level/deadline_ladder_attainment.py`의
   `score_run`(ladder95)과 `exp22_fluidserve.load_run`을 그대로 부른다(`sources/scoring.py`). 대시보드에서 채점 규칙을
   다시 구현하지 않는다. 같은 이름의 양이 서로 다른 정의로 계산되는 일(클라이언트 TBT 1/1.92 사고)을 막기 위해서다.
3. **끝난 run은 한 번만 채점한다.** 캐시 키는 metrics.csv·tbt_events.jsonl의 크기와 수정 시각, 그리고 채점 스크립트들의 md5다.
   채점 스크립트를 고치면 모든 run이 자동으로 다시 채점된다. 채점은 별도 프로세스에서 하므로 웹 서버가 멈추지 않는다.
4. **바뀌는 값은 `config.yaml` 한 곳에 둔다.** 경로, arm 이름 → 표시 이름, 클래스 예산, 알려진 바이너리 md5, 기대하는 스택 상태.

## 구조

```
config.yaml / config.py   설정
server.py                 api/의 router를 등록하고 web/을 내보내고, 끝난 run을 채점 대기열에 넣는다(30초마다)
sources/                  데이터 읽기. 파일 하나 = 데이터 원천 하나. 결과는 dict나 DataFrame만 반환한다
  k8s.py                  kubectl(읽기 전용 wrapper)과 짧은 TTL 캐시
  host.py                 nvidia-smi, 디스크, 파일 md5, 엔진 /health
  runs.py                 결과 디렉토리 목록, 이름 해석, 상태(running/done/incomplete), 제외 목록
  timeseries.py           server_metrics/*.jsonl (늘어난 부분만 이어 읽는다)
  dispatch.py             scheduler_dispatch.log의 routing·FluidServe 결정, 인스턴스별 클래스 구성
  scoring.py              ladder95 채점(별도 프로세스)과 캐시
checks/                   상태 검사. 파일 안의 함수 하나 = 검사 하나
  cluster.py              실험 전 확인(바이너리 md5, 파드, 엔진 4/4, migration, 러너 Job, …)
  run.py                  run 하나의 확인(도착률, 엔진 수, 오류 종류, 클라이언트·엔진 TBT 대조, …)
api/                      HTTP API. 모듈 하나 = 화면 하나
web/                      index.html, app.js(페이지 등록), lib/(API·차트 도구), pages/(페이지 하나 = 파일 하나)
tests/                    test_known_runs.py(답을 아는 run으로 수치 검증), screenshot.py(화면과 콘솔 오류 확인)
```

## 확장하는 법

**검사를 하나 추가한다** — `checks/`의 아무 파일(새 파일도 된다)에 함수 하나를 쓴다. 자동으로 등록되어 화면에 나온다.

```python
@check("run_xxx", "run", "화면에 나올 제목(무엇이 참이어야 하는가)",
       "이 검사가 생긴 과거 사고. 경고가 뜨면 화면에 같이 나온다")
def run_xxx(ctx):          # cluster 검사는 ctx가 None, run 검사는 dict(name, dir, info, score, requests, engines)
    return Result("ok" | "warn" | "fail" | "na", "한 줄 요약", evidence=["근거 행", ...])
```

검사를 추가하면 **답을 아는 run에 한 번 돌려 본다**(정상 run에서 fail이 나면 검사가 틀린 것이다 — `tests/test_known_runs.py`가
정상 run 다섯에서 fail이 없는지 확인한다). 검사 코드가 바뀌면 run 검사 캐시는 자동으로 무효가 된다.

**데이터 원천을 추가한다** — `sources/`에 모듈을 만들고 dict를 반환하는 함수를 둔다. 웹에 직접 의존하지 않게 한다.

**논문 대조 항목을 추가한다** — `claims.yaml`. 그림 CSV가 있으면 `csv_sources`에 파일과 "CSV의 arm 이름 → run glob"만 적으면
행마다 항목이 펼쳐진다. 본문 수치는 `claims`에 한 항목씩. ladder95 값만 넣는다(규칙이 다른 수치를 한 표에 섞지 않는다).

**API를 추가한다** — `api/`에 모듈을 만들고 `router = APIRouter()`를 둔다. server.py는 고치지 않는다.
응답 전에 `api.jsonable()`을 거친다(numpy 값과 NaN을 JSON으로 바꾼다).

**페이지를 추가한다** — `web/pages/<이름>.js`에 `export async function render(el, params)`를 쓰고(주기적으로 갱신하면 정리 함수를
반환), `web/app.js`의 `PAGES`에 한 줄을 더한다. 그래프는 `lib/charts.js`의 `timeLines`·`timeBars`·`cdf`만 쓴다.
시간축 그래프에 같은 `group`을 주면 확대·커서가 같이 움직인다.

**화면 파일의 주소** — `index.html`이 부르는 파일은 `/s/<버전>/…`로 나간다(버전 = 기동 때 `web/` 파일의 최근 수정 시각).
화면을 고치면 `./run.sh restart`로 버전을 바꿔야 브라우저가 새 파일을 받는다(브라우저 cache를 피하는 방법이 이것뿐이었다, 2026-10-20).

**바꾼 뒤 확인** — `./run.sh restart`, `tests/test_known_runs.py`, 그리고 화면을 바꿨으면
`PLAYWRIGHT_BROWSERS_PATH=/home/nxclab/tools/pw-browsers /home/nxclab/tools/dashboard-venv/bin/python tests/screenshot.py <디렉토리> '#/runs'`
(콘솔 오류가 있으면 종료 코드 1).

## 시뮬레이션 run (2026-11-27 사용자 요청)

BLIS로 실측 run을 재현한 시뮬레이션도 같은 화면에서 본다. 사용자가 실측과 시뮬의 지표를 눈으로 비교하기 위해서다.

- **어디서 읽나**: `config.yaml`의 `paths.sim_results`(= `/NHNHOME/nxclab_simreplay/sim_results`). 실측 `results/`와 섞지 않는다.
- **이름**: `<재현한 실측 run 이름>__sim_<tag>`. 이름순 정렬에서 실측 run 바로 옆에 온다. `sources/runs.py`의 `parse_name`이 접미사를 떼고
  실측과 같은 규칙으로 읽은 뒤 `sim`, `sim_tag`, `sim_of`를 더하고 arm 표시 이름 앞에 `[SIM]`을 붙인다. 그래서 ④ 비교 화면에서 실측과
  한 칸으로 평균되지 않는다.
- **만드는 법**: `analysis_scripts/sim/run_policy_sim.sh`(시뮬레이션 → `sim_dashboard_dir.py` → 채점). 디렉토리 구성은 실측과 같다
  (metrics.csv, tbt_events.jsonl, run_config.json(+`simulation` 블록), request_ids.jsonl, server_metrics/의 엔진·게이트웨이·결정 로그)
  이고 `sim_manifest.json`에 BLIS·정책 host 바이너리 md5, 스케줄러 인자, step 시간 식, scenario, 입력 md5가 있다. 시뮬레이션이 만든 줄에는
  전부 `"sim": true`(결정 로그는 `[sim]`)가 붙는다.
- **시뮬레이션에 없는 값**: scheduler.jsonl(스케줄러 CMS 값 — in-flight 장부를 더한 값이라 시뮬레이터가 내보내지 않는다), prefix cache
  적중률, 대시보드 기록기의 FluidServe 내부 값, 시각별 preemption(총합이 0이 아니면). 화면은 이 칸을 비워 두고 그렇다고 적는다.
- **화면**: 목록과 run 상세에 SIM 표시. `#/simcmp/<시뮬 run>`(실측 vs 시뮬레이션) — 지표마다 판정(|시뮬 − 실측 평균| > max(문턱,
  실측 반복 범위); 실측 반복은 arm·워크로드·도착률·측정 시간이 같은 실측 run), 시간에 따른 결과·엔진 시계열·인스턴스별 클래스 구성·결정을
  왼쪽 실측, 오른쪽 시뮬로 같은 세로축 범위에 그리고, 지연 누적분포는 실선 실측·점선 시뮬로 겹친다.
- **엔진 포트**: run 디렉토리에 있는 `engine_<port>.jsonl`에서 읽는다(`timeseries.engine_ports`). 8B 함대(8대)와 큰 시뮬레이션을 위해
  설정값(4대)에 묶지 않는다.

## 결과 페이지의 정렬과 필터 (2026-11-29 사용자 요청)

- **기본 정렬은 "시작"의 최신순**이다. 실측 run의 시작은 수집기가 처음 기록한 시각, **SIM run의 시작은 시뮬레이션을 실행한 시각**(`sim_manifest.json`의 `created`, 없으면
  그 파일의 수정 시각)이고 재현한 실측 run의 시각은 그 아래에 작게 적는다. "걸린 분"은 SIM run에서 시뮬레이션한 trace 길이다. 시각축 그래프(server_metrics의 t)는 그대로 실측 run의 시각축이다.
- **필터**(`web/pages/runs.js`): 종류(실측/시뮬레이션), 정책(arm 코드 접두어로: `fs` FluidServe, `polyserve` PolyServe, `slot` Llumnix SLO, `llmd` llm-d, `loadbalance` Llumnix,
  `vllm` vLLM*), 버전(arm 표시 이름에서 `v0.6`, `v0.6-후보1` 같은 꼴; FluidServe arm의 표시 이름이 `config.yaml`에 없거나 버전이 없으면 "버전 미기재"), 모델(run_config의 model에서 70B/8B),
  워크로드(run 이름), 날짜 범위(시작 기준). 값은 `api/runs.py`의 `_family_version_model`이 붙인다 — `sources/`를 고치면 모든 run의 요약 캐시가 다시 계산되므로 API 층에 두었다.
- 새 arm은 `config.yaml`의 `arms`에 "FluidServe vX.Y …" 꼴로 이름을 적어야 버전 필터에 잡힌다.

## 알아 둘 함정

- ECharts에서 두 축이 모두 `value`이면 쌓기(stack)가 가로축에 적용된다. 시간축은 `type: "time"`(ms)로 둔다(`lib/charts.js`).
  쌓은 그래프에서는 `sampling`(점 솎아 내기)을 끈다. 계열마다 다른 점이 남아 쌓기가 어긋난다.
- 러너는 거절된 요청에도 `is_error`를 표시한다. 오류를 셀 때는 `errored & ~rejected`.
- 수집기는 cold restart 전부터 돌기 때문에 `scheduler.jsonl`에 재시작 전 인스턴스 번호가 섞여 있다. 그 run의 routing에 쓰인
  인스턴스만 남긴다.
- 스케줄러 로그 시각(glog)은 UTC이고 연도가 없다. 연도는 run 이름의 YYMMDD에서 가져온다.
- `pkill -f <이름>`은 그 이름을 명령줄에 가진 셸 자신도 죽인다. 중지는 `run.sh stop`(pidfile의 프로세스 그룹)으로 한다.
- 진행 중인 run의 결과는 `results/<run>/shards/`의 worker별 파일(metrics.p*.csv, tbt.p*.jsonl, request_ids.p*.jsonl)에 쌓이고
  run이 끝날 때 합쳐진다. request_ids는 요청이 **끝날 때** 기록되므로, 진행 중에는 routing됐지만 기록이 없는 요청을
  처리 중으로 센다(`dispatch.summarize(live_now=…)`).
- 수집기는 엔진 재시작 직후부터 돌지만 러너는 처음 warmup_sec 동안 1 req/s만 보낸다. 실시간 검사는 이 구간과 측정이 끝난
  뒤의 drain 구간에서 판정을 보류한다(`checks/live.py`의 `_phase`). 그러지 않으면 정상 run이 fail로 보인다.
- 체인이 정상 종료했는지는 마지막 줄 형식이 드라이버마다 달라서("… CHAIN DONE", "[exp108] rep1 <arm> DONE") 마지막 다섯 줄 안의
  DONE과 그 뒤의 ABORT/FAILED 유무로 판정한다.
- 목록 API(`/api/runs`)에서 `if 끝난 run … else …` 사이에 블록을 끼워 넣다가 `else`가 다른 조건에 붙어, 실측 run 236개의 채점 상태가 "scored" 대신 "done"으로
  나간 일이 있다(2026-11-29, 몇 시간 뒤 발견). API를 고친 뒤에는 `score_state` 분포를 한 번 본다.
- 시스템의 오래된 `websockets` 패키지가 uvicorn과 맞지 않아 `ws="none"`으로 띄운다(웹소켓을 쓰지 않는다).

## 계획 (2026-10-12)

| 단계 | 내용 | 상태 |
|---|---|---|
| 1 | 구조, ① 상태, ③ 결과(목록·상세·설정 비교) | 완료 — 재현 run 다섯의 점수가 evidence.md §8과 일치 |
| 2 | ② 실시간(진행 중인 run과 드라이버 스크립트), 결정 분석 | 완료 — 2026-10-12 smoke run(`dash1012r1`, 35 req/s 4분)으로 확인. 끝난 뒤 대시보드 점수 = 명령줄 채점 |
| 3 | ④ 비교(arm × 도착률, 반복 간 편차), ⑤ 논문 대조(`claims.yaml`) | 완료 — 재현 항목 넷이 일치. 논문 run은 SSD 데이터를 가져온 뒤 채워진다 |
| 4 | FluidServe 내부 값 기록(스케줄러 /metrics, 실험 중에도 켠다 — 사용자 결정), ⑥ 실험 기록, run별 바이너리 md5·플래그 기록 | 완료 — smoke run `dash1012br1`에서 2초마다 기록(한 번에 약 7 KB, 한 시간 run에 약 13 MB), 스택 스냅샷 셋(재시작 중 파드 3→2→1개) |

**run 디렉토리에 없는 정보** — 그 run이 쓴 스케줄러 바이너리 md5와 플래그, FluidServe 내부 값(`scheduler_fluidserve_*`
약 60종: 예측·실측 iteration 시간, 허용 속도, 클래스별 cap)은 run 디렉토리에 남지 않는다. 러너 수집기
(`llumnix_metrics.py`의 `SCHEDULER_METRICS`)가 정해진 목록만 남기기 때문이다. 측정 경로를 고치지 않고 대시보드의
기록기(`sources/recorder.py`)가 `<cache>/recorder/<run>/`에 따로 남긴다. **대시보드가 떠 있는 동안 시작된 run만** 기록되므로,
실험을 걸기 전에 `./run.sh status`를 확인한다. 2026-10-12 이전 run에는 이 기록이 없다.
