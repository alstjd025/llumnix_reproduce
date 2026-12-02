# 논문 수치의 근거 — evidence.md

제출본(NSDI '27 Fall #515, `ms_dev/submitted_version/nsdi27fall-paper515.pdf`, 2026-09-23)이 기대는 수치를 전부
한 곳에 적는다. 각 수치마다 **어느 실험의 어느 run 집합에서 나왔고, 반복이 몇 번이고, 어떤 채점 규칙으로 셌고,
옆에 무엇을 같이 적어야 하는지**를 둔다. 작성 2026-10-11. 확인한 파일은 각 줄에 적었다.

표기: **✓** 파일에서 같은 값을 확인함 · **✗** 파일의 값과 다름(맞는 값을 같은 칸에 적음) · **⚠** 출처 파일을
찾지 못했거나 일부만 확인함.

---

## 1. 사용법

- `project/` 안에서 **수치는 이 파일에만 적는다.** 다른 문서는 이 파일의 절을 가리키고 수치를 옮겨 적지 않는다.
  옮겨 적으면 재측정 뒤 낡은 사본이 남는다(옛 기록에서 같은 오류를 여러 번 고쳤다).
- 재측정으로 값이 바뀌면 **행을 지우지 않는다.** 값 칸을 새 값으로 바꾸고, 행 끝의 "대체됨" 칸에
  `옛 값 → 새 값, 날짜, 이유, 새 run 이름`을 적는다. 인용을 금지해야 하는 옛 값이면 §7에도 한 줄 넣는다.
- 그림을 다시 그리면 `Agent_applications/agent_motivation_experiment/paper_figures/<이름>.csv`가 그려진 값의
  정본이다. 이 파일의 값과 CSV가 다르면 CSV를 열어 이 파일을 고친다.
- 근거 문서는 2026-10-11에 `archive/`로 옮겨졌다. 아래에서 `archive/EXP-NNN`은
  `archive/Agent_applications/agent_motivation_experiment/experiments/EXP-NNN_*.md`, `archive/README(그림)`은
  `archive/Agent_applications/agent_motivation_experiment/paper_figures/README.md`, `archive/STATUS`는
  `archive/llumnix_reproduce/ms_dev/notes/STATUS.md`의 줄임이다.

---

## 2. 모든 실험에 공통인 조건

| 항목 | 값 | 근거 |
|---|---|---|
| 기본 함대 | B200 8장 한 노드, Llama-3.1-70B-Instruct 인스턴스 4대, 각 TP=2, 엔진은 수정하지 않은 vLLM, migration 끔 | archive/EXP-108, `fig_exp131_horizon.py` 머리말 |
| 둘째 모델 | Qwen2.5-72B 4대(한 시간 trace와 지평 sweep만) | archive/EXP-113, archive/EXP-136 |
| 셋째 함대 | Llama-3.1-8B-Instruct 8대, 각 TP=1, **모든 예산을 절반으로**(chat 2.5 s / 25 ms, deepresearch 5 s / 50 ms, swe 3.5 s / 38 ms — 37.5가 아니라 38인 것은 플래그가 정수로 파싱되기 때문) | archive/EXP-126 §2 |
| 클래스 구성(정적 sweep) | 믹스 `m1`: 요청 수 기준 chat 76.9 % / deepresearch 15.4 % / swe 7.7 % | archive/README(그림) "The workload" 절 |
| 정적 sweep | 요청 단위 Poisson 도착, 도착률 10·15·20·25·35·45·55·70 req/s, 조건당 8분, 조건마다 엔진과 제어평면 재시작, 2반복 | archive/EXP-108 §4 |
| 한 시간 trace | `dyn60_shift_m2Am1B_b1045`: Azure LLM Inference 2024(대화+코드) 4일 창의 도착 **순서**를 순위 변환으로 10.8~45.0 req/s 대역에 옮긴 것. **클래스 구성은 Azure에서 온 것이 아니라 합성 일정이다** — 15분마다 m2 → A → m1 → B, chat이 요청의 93.0 → 33.3 → 76.9 → 60.0 %. 한 시간 전체로는 chat 65.4 %(98,240건 중 64,292건) | archive/EXP-109 §1, archive/README(그림) `fig_azure_trace_shape.py` 절, `class_latency_outcome_rows.csv` |
| Qwen용 trace | 위 trace를 도착만 0.644배로 솎아낸 것(7.0~29.6 req/s, 63,437건). 0.644는 두 모델의 용량 비(18.3/28.4 req/s) | archive/EXP-113 §1 |
| 8B용 trace | 위 trace를 6.20배로 늘린 것(67~279 req/s, 615,228건) | archive/EXP-126 §2, archive/EXP-128 §5 |

**arm 이름**(결과 디렉토리 이름에 들어가는 문자열)과 논문 이름의 대응:

| 논문 | arm | 무엇인가 |
|---|---|---|
| FluidServe | `fsv3capgnofrct75` | v0.4 채택 구성: 클래스별 인스턴스 상한(논문의 demand-aware spread control) 켬, 마지막 수단 강제 배치 끔, swe를 토큰당 75 ms로 약속 |
| FluidServe w/o Affinity | `noaffnocaphour` | 위에서 **클래스 선호와 클래스별 인스턴스 상한을 둘 다** 끈 것(EXP-138, 기록 파일 없음, §4.13) |
| llm-d | `llmdslot75` | llm-d 상류 `predicted-latency-slo` 구성, 별도 스택(Envoy + EPP) |
| PolyServe | `polyservept75` | 정적 클래스 분할에 원 논문의 메커니즘 여섯을 켠 이식 |
| Llumnix* | `slot75` | Llumnix의 SLO 필터 정책(`--scheduling-policy slo`)에 요청별 SLO를 실어 보내도록 이 저장소가 고친 것(커밋 `9e0d51d`, 2026-07-25 "carry a per-request SLO from the client to the scheduling filters") |
| vLLM* | `vllmcachet75` (정적 sweep은 `vllmcache`) | PyPI `vllm-router` 0.1.15의 기본 정책 `cache_aware`(SGLang model gateway의 fork)를 이식한 것. admission control 없음 |

근거: archive/EXP-108 §3, archive/EXP-109 §2, `archive/llumnix_reproduce/ms_dev/notes/vllm-router-baseline.md` §1.

---

## 3. 채점 규칙

### 3.1 논문 주 지표: `ladder95` (2026-09-03 고정)

규칙을 가진 코드는 하나다: `Agent_applications/agent_motivation_experiment/analysis_scripts/request_level/deadline_ladder_attainment.py`
(`--frac` 기본값 0.95). 그림 스크립트는 이 스크립트가 쓴 요청 단위 판정 파일(`results/aggregate_analysis/ladder95/verdicts/`)을
읽기만 한다.

```
토큰 i(0부터)가 제때  : 보낸 시각 + TTFT_SLO + i × TBT_SLO 안에 도착  (첫 토큰의 마감은 정확히 TTFT_SLO)
요청이 제때           : 그 요청 토큰의 95 % 이상이 제때
token goodput         : 자기 마감을 지킨 토큰 수 ÷ 분석 창(초)
request goodput       : 제때인 요청 수 ÷ 분석 창(초)   (거절·미완은 제때가 아니다)
```

- 분모 셋: **admitted**(받아들여 끝난 요청), **offered**(도착 전부, 거절은 위반), **모든 도착**(미완까지 위반).
  분석 창은 `exp22_fluidserve.py`의 `load_run`: 첫 도착 뒤 60초(warmup)와 마지막 도착 전 20초(drain)를 자른다.
- **첫 토큰에 별도 조건이 없다.** 출력이 긴 요청은 뒤 토큰이 예산보다 빠르면 첫 토큰의 지각이 흡수된다. 첫 토큰
  성능을 주장하려면 TTFT 분포를 따로 인용한다(archive/README(그림) 맨 앞 절).
- 이 규칙은 앞선 규칙(관용 90 %, 요청 단위 goodput, 첫 토큰 별도 조건)과 **같은 표에 넣지 않는다.**
- ✗ **논문 §6.1 Metrics의 문장과 다르다.** 논문은 "A request contributes to request goodput if its final token meets
  the corresponding deadline"이라 쓰는데, 코드는 마지막 토큰이 아니라 **토큰의 95 % 이상**이다. 개정 때 문장을 코드에 맞춘다.

### 3.2 다른 규칙을 쓰는 그림 — 섞으면 안 된다

`exp22_fluidserve.py`의 `SLO_RULES`(“평균 규칙”): 요청이 제때 = TTFT ≤ 예산 **그리고** 평균 토큰당 시간
`(e2e − ttft)/(출력 토큰 − 1)` ≤ 예산. goodput = 규칙을 지킨 **요청의 출력 토큰 전량**.
**그림 15(지평 sweep)와 그림 18(SLO 배수)은 이 규칙이다.** 같은 run이 두 규칙에서 다른 값을 낸다 — EXP-108
35 req/s FluidServe 반복 1이 평균 규칙 13,365 tok/s, ladder95 13,932 tok/s(`exp131_horizon_goodput.csv`,
`/home/nxclab/handover/motivation_4panel_t75_withfs_col/exp108_paper_ladder95.csv`). 논문은 모든 그림이 §6.1의
정의를 따른다고 읽히게 쓰여 있으므로 ✗, 개정 때 두 그림의 캡션에 규칙을 적는다.

### 3.3 클래스 예산 (논문 Table 2)

| 클래스 | TTFT | 토큰당 | 비고 |
|---|---|---|---|
| Chat (ShareGPT) | 5 s | 50 ms | |
| Agent (SWE) | 7 s | 75 ms | ✓ 원래 약속은 **전체 시간 30초**였고 FluidServe v0.4가 "7초 + 토큰당 75 ms"로 바꿨다. EXP-108부터 **모든 arm에** 이 형태를 알렸다(FluidServe는 `--fluidserve-class-budgets 25:decode:75`, 나머지 셋은 `mix_short_m1_t75fair.json`의 `slo.swe.tbt_ms=75`). 채점은 환경변수 `FS_SWE_TBT_MS=75`. **30초 규칙으로 채점한 수치와 같은 표에 넣지 않는다** |
| Deep Research (Search Arena) | 10 s | 100 ms | |

근거: archive/EXP-108 §2, archive/README(그림) `fig_motivation_tg_4panel` 절. 8B 함대는 전부 절반(§2 표).

---

## 4. 그림·표별 근거

### 4.1 그림 1 — 점 하나가 정책 하나: token goodput 대 admitted 달성률, 거절률 표기

- **주장(캡션)**: FluidServe만 token goodput과 요청 달성률을 함께 높게 유지하고 거절률은 다른 정책과 같거나 낮다.
  Azure trace, Llama-3.1-70B 4대.
- **출처**: ⚠ **그린 스크립트와 CSV를 저장소에서 찾지 못했다.** PDF 첫 쪽의 벡터 좌표를 축 눈금으로 환산해
  점의 값을 읽고(축: x 0~16k, y 0~100 %) EXP-109(한 시간 trace, 다섯 arm × 2반복, ladder95) 반복 2와 대조했다.

| 정책 | PDF에서 읽은 점 (goodput tok/s, admitted %) | EXP-109 반복 2 (반복 1) | 그림의 거절률 | EXP-109 거절률 반복 2 (반복 1) |
|---|---|---|---|---|
| FluidServe | 약 11,460, 약 100 (별 모양이라 중심이 ±1 % 흔들림) | 11,587 / 100.0 (11,637 / 99.9) | 21 % | 20.7 % (19.9 %) ✓ |
| llm-d | 약 8,490, 97.9 | 8,571 / 98.0 (7,925 / 97.9) | 42 % | 42.5 % (49.1 %) ✓(반복 2) |
| PolyServe | 약 8,530, 65.1 | 8,646 / 65.2 (8,518 / 67.1) | 18 % | 17.9 % (22.5 %) ✓(반복 2) |
| Llumnix* | 약 6,810, 47.1 | 6,827 / 47.0 (6,829 / 46.1) | 39 % | 39.9 % (39.6 %) ✗ 반올림하면 40 % |
| vLLM* | 약 2,820, 24.2 | 2,689 / 45.4 (2,726 / 45.2) | 0 % | 0.0 % ✓ |

- **판단**: 넷(FluidServe, llm-d, PolyServe, Llumnix*)의 점은 **EXP-109 반복 2와 1~1.5 % 안에서 맞는다**(x가 일관되게
  1 % 남짓 작다 — 분석 구간을 59.25분에서 자른 값일 수 있으나 확인 못 함). ⚠ **vLLM\*의 y(약 24 %)는 admitted 45.4 %와
  다르다.** 그 arm은 도착의 52 %가 한 시간 안에 끝나지 않았는데(`class_latency_outcome_rows.csv`: 미완 51.7~52.3 %),
  미완을 위반으로 세면 21.6~21.8 %라 24 %와도 맞지 않는다. ⚠ Llumnix*의 39 %는 어느 반복의 반올림과도 다르다.
- **해결 (2026-10-20)**: 사용자가 그린 스크립트를 넣었다 — 안쪽 `paper_figures/figure1_scripts/scatter/fig_goodput_vs_attainment.py`,
  입력은 같은 폴더 `data/verdicts/`의 EXP-109 요청별 ladder95 판정(다섯 arm × 2반복), 그림에는 **반복 2만** 그린다. 사본을 돌려 얻은
  반복 2 값: FluidServe 11,458 tok/s / 99.96 % / 거절 20.9 %, llm-d 8,491 / 97.95 / 42.4, PolyServe 8,527 / 65.16 / 18.0,
  Llumnix* 6,814 / 47.11 / 39.4, vLLM* 2,815 / 24.22 / 0.0 — PDF에서 읽은 점·거절률과 모두 맞는다. 위 표의 EXP-109 열과 다른 이유:
  ① x는 0~59.25분 구간의 제때 도착한 출력 토큰/초다(위 표는 다른 구간). ② y는 met / (도착 − 거절)이고 **끝나지 않은 요청을
  admitted이면서 실패로 센다** — vLLM*의 24 %가 이것이다(미완을 분모에서 빼면 45.4 %). ③ Llumnix* 거절률은 이 계산으로 39.4 %라
  39 %가 맞다. 남은 일: 그림이 반복 하나만 쓴다는 것, vLLM* 점의 정의를 본문에 적을지.
- **같이 적을 것**: vLLM*은 거절 0 %인 대신 **도착의 52 %가 끝나지 않았다**(EXP-109 §5 ⑤). 반복 하나의 점이다.
  **개정 때 할 일**: 그림을 EXP-109 CSV에서 그리는 스크립트를 만들고(두 반복을 다 표시), vLLM* 점의 정의를 정한다.

### 4.2 표 1 — 워크로드 길이 통계

- **출처**: archive/README(그림) "Length distributions" 절. 게이트웨이에서 잰 토큰 수, **EXP-53(네 정책 정적 sweep,
  2026-08-03 전후)의 15 req/s 네 arm 합산(arm마다 run 1개), 완료된 요청만**(27,560건). 그 도착률에서는 아무 arm도 거절하지 않아
  길이가 포화에 잘리지 않았고, 네 arm의 클래스별 중앙값이 2 % 안에서 같다.

| 클래스 (README) | n | 입력 중앙값 / p90 / 표준편차 | 출력 중앙값 / p90 / 표준편차 |
|---|---|---|---|
| chat | 21,178 | 556 / 1,580 / 589 | 384 / 775 / 395 |
| deep research | 4,225 | 3,993 / 7,519 / 2,411 | 971 / 1,233 / 274 |
| agent (swe) | 2,157 | 5,725 / 7,787 / 1,416 | 517 / 648 / 119 |

- ✗ **논문 표 1은 SWE-agent와 Search-arena 두 행이 서로 바뀌어 있다.** 논문은 SWE-agent 행에 3,993 / 7,519 / 2,411 /
  971 / 1,233 / 274를, Search-arena 행에 5,725 / … / 119를 적었는데, README에서 그 값들은 각각 **deep research**와
  **agent**의 것이다. 그림 6(b)의 분포(EXP-108 10 req/s, 다른 모집단)도 같은 방향을 가리킨다: 출력 중앙값 Search Arena
  969, SWE-bench 489(`length_refinement_distribution.csv`). chat 행은 맞다 ✓.
- **같이 적을 것**: agent 클래스의 입력은 SWE-bench Lite의 동시성 1 실행 기록 하나를 그대로 다시 보낸 것이라 입력
  분포가 그 기록으로 고정된다. 평균은 입력 677 / 4,328 / 5,788, 출력 445 / 973 / 531(chat / deep research / agent).

### 4.3 표 2 — 클래스별 SLO

§3.3. ✓ 값은 코드(`exp22_fluidserve.py`의 `SLO_RULES`, `FS_SWE_TBT_MS=75`)와 워크로드 설정과 같다. 8B 함대는 절반이고
논문 §6.1이 그렇게 적는다 ✓.

### 4.4 그림 3 — Azure trace의 도착률과 클래스 구성 편차

- **스크립트/값**: `fig_arrival_and_mix.py`, `arrival_and_mix.csv`(패널 a 5,760점 = 1분 간격 4일, 패널 b 576점 = 10분 구간).
- **데이터**: Azure LLM Inference 2024 대화+코드 trace의 분당 요청 수를 인덱스로 더한 것, `dyn60_azure4d.plan.json`의
  창(6시부터 4일, 5,760분).
- **값**: (a) 최대/최소 = 1.000/0.17328 = **5.77배** → 논문 "5.8×" ✓. p95/p5는 3.37배(archive/README(그림)
  `fig_azure_trace_shape.py` 절 — 강건한 쪽을 원하면 이 값). (b) 구성 편차 최대 **40.2 %** → 논문 "up to 40%" ✓.
- **(b)가 무엇인가**: 그 10분 구간의 클래스 구성이 창 전체 평균 구성과 같아지려면 **클래스를 바꿔야 하는 도착의 비율**
  (total variation distance). 0은 "한 클래스"가 아니라 "평균 구성"이다.
- **같이 적을 것 / 말하면 안 되는 것**:
  - Azure trace의 클래스는 **대화와 코드 둘뿐**이다. 우리 세 클래스 구성(10:2:1 등)의 근거가 아니다.
  - **우리가 재생하는 trace의 도착률 폭은 이 그림의 5.8배가 아니라 설계한 값**(10.8~45.0 req/s, 순위 변환)이고,
    **클래스 구성 일정은 합성**이다(§2). 논문 §3 "for experiments, we use the production-derived trace in Figure 3"는
    재생 trace의 구성도 Azure에서 온 것처럼 읽힌다 ⚠.
  - 도착률과 코드 비중의 상관은 +0.57(지연 0), 최대 +0.63 — "둘이 서로를 예측하지 못한다"를 말하려면 이 값을 적는다.
  - ⚠ `fig_arrival_and_mix.py`와 `fig_azure_rate_and_mix.py`의 주석 두 곳에 "15.6x"가 남아 있는데 CSV의 값은 5.77배다.
    15.6배를 인용하지 않는다.

### 4.5 그림 4 — llm-d와 PolyServe의 인스턴스별 클래스 구성 (33~36분)

- **스크립트/값**: `fig_class_mix_hour.py`(선택지로 두 arm, 33~36분 확대, 배치 크기 높이, 달성률 선),
  `class_mix_hour_abs_2arms_pl_zoom_all4_batch_att.csv`(CSV에는 **인스턴스별 달성률 선만** 있다. 띠의 클래스 구성은
  `build_class_mix_tables.py`의 표에서 온다).
- **run**: EXP-109 반복 1 — `260831_2128_exp109r1_llmdslot75_shift`, `260831_2232_exp109r1_polyservept75_shift`. n=1.
- **달성률 선**: admitted 분모, ladder95, 90초 창을 30초마다(CSV `window_s`, `step_s`).

| 인스턴스(순위, 포트) | llm-d 평균 (최소~최대) | PolyServe 평균 (최소~최대) |
|---|---|---|
| 1 | 8002: 99.6 (97.1~100) | 8000: 53.0 (27.1~100) |
| 2 | 8003: 100.0 | 8001: 38.4 (27.9~63.8) |
| 3 | 8001: 98.7 (91.3~100) | 8002: 98.3 (88.2~100) |
| 4 | 8000: 100.0 | 8003: 100.0 |

- **본문 주장과 대조**: "llm-d가 chat을 네 대 전부에 퍼뜨린다" ✓ — 한 시간 동안 인스턴스별 chat 비중 65.5 / 62.5 / 60.4 /
  59.9 %. "PolyServe가 chat을 1~2번에 가둔다" ✓ — 94.6 / 84.1 / 0 / 0 %, preemption 0회(archive/EXP-109 §5 ④, 반복 1).
- **같이 적을 것**: 3분 확대 구간 하나, 반복 하나다. 인스턴스 순서는 포트가 아니라 **한 시간 동안 chat을 많이 든 순서**다.
  달성률은 admitted 분모라 거절이 안 보인다(그 한 시간 거절률 llm-d 49.0 %, PolyServe 22.5 %, 반복 1).

### 4.6 그림 5 — 한 인스턴스의 KV·배치·토큰당 시간·달성률 (12분)

- **스크립트/값**: `fig_engine_tbt.py`, `engine_tbt.csv`.
- **run**: EXP-109 반복 1의 **Llumnix\***(`260831_2346_exp109r1_slot75_shift`), 엔진 8002, 35~47분. n=1.
- **값**: KV 사용률 23.2~100 %, 실행 중 요청 수 59~392(패널 a는 각자 창 안 최소~최대로 정규화), 엔진이 보고한 토큰당
  시간 25.0~378.6 ms(축은 150 ms에서 자르고 넘은 초는 그림 위에 적는다), admitted 달성률 13.3~100 %.
- **같이 적을 것**: 패널 a는 **모양만** 보여준다(정규화). 달성률은 admitted 분모이고 **그 12분 동안 이 arm은 도착의
  28.3 %를 거절했다**(스크립트 머리말). 캡션의 "with Llumnix"는 Llumnix의 SLO 필터 정책(Llumnix*)이다.

### 4.7 그림 6 — 출력 길이 추정 오차와 클래스별 길이 분포

- **스크립트/값**: `fig_length_refinement.py --weighted`, `length_refinement.csv`, `length_refinement_distribution.csv`.
- **모집단**: EXP-108(정적 sweep. 이 그림은 출력 길이만 쓰므로 채점 규칙과 무관하다) **10 req/s, 네 arm × 2반복 합산, 완료 요청만, 34,598건.**
  그 도착률에서는 아무 arm도 거절하지 않는다.
- **무엇을 재나**: j 토큰을 낸 요청의 최종 길이를 "j + j에서 아직 돌던 요청들의 **남은 길이 중앙값**"으로 추정하고
  `|추정 − 실제| / 실제`의 중앙값을 낸다. 합친 분포로 추정한 것(Aggregated)과 자기 클래스 분포로 추정한 것(Workload-level,
  클래스별 오차를 j에서 살아 있는 요청 수로 가중 평균).

| j (낸 토큰) | 0 | 200 | 400 | 600 | 800 | 1000 |
|---|---|---|---|---|---|---|
| Aggregated 오차 % | 43.8 | 34.6 | 26.2 | 20.0 | 12.4 | 9.0 |
| Workload-level 오차 % | 35.6 | 24.9 | 16.9 | 13.5 | 11.6 | 9.7 |
| 살아 있는 요청 수 | 34,598 | 27,511 | 19,797 | 11,227 | 6,393 | 3,241 |

- (b) 출력 중앙값: 합침 458, ShareGPT 384, Search Arena 969, SWE-bench 489; p90/p10 비 12.0 / 12.4 / 1.8 / 2.2.
  `--weighted`는 각 클래스 곡선에 도착 비중을 곱해 셋의 합이 회색(합침) 곡선이 되게 한 판이다.
- **같이 적을 것 / 말하면 안 되는 것**:
  - **우리 구현이 아니다.** 그림의 추정기는 남은 길이의 **중앙값**이고, 논문 식 (1)과 구현은 조건부 **평균**
    `E[L − j | L > j]`를 쓴다. 그림은 "그런 재평가가 가진 정보의 양"이지 우리 코드의 정확도가 아니다.
  - 곡선은 **살아남은 요청 위에서** 계산되어 j가 커질수록 모집단이 작아지고 꼬리가 길어진다. 살아 있는 요청이
    200건 미만이면 그리지 않는다(agent 클래스는 j=600에서 끝난다).
  - 각 요청의 정확한 길이를 정책에 알려 줘도 35 req/s 점수는 −0.2점만 움직였다(EXP-64, 길이 오라클 실험).

### 4.8 그림 11·12 — 한 시간 trace의 token goodput 시계열과 request goodput 막대

- **스크립트/값**: `fig_hour_goodput_split.py` → `hour_token_goodput_3panel.pdf`(그림 11), `hour_request_goodput_3panel.pdf`
  (그림 12), `hour_goodput_split.csv`(**request goodput만** 있다. 그림 11의 시계열 값은 CSV로 남기지 않았다 ⚠).
- **run**: 패널마다 다섯 arm × 2반복. 선과 막대는 **반복 2**, 막대 위 가는 표시가 두 반복의 범위.
  - (a) Llama-3.1-70B 4대: EXP-109, `results/*exp109r[12]_<arm>_shift`, 채점 구간 59.25분.
  - (b) Qwen2.5-72B 4대: EXP-113, `results/*exp113r[12]_<arm>_shiftq`, 58.75분.
  - (c) Llama-3.1-8B 8대, **절반 예산**: EXP-126(FluidServe·PolyServe), EXP-126b(llm-d·Llumnix*), EXP-128(vLLM*),
    `results/*exp126h62r[12]_<arm>c25d50s38ftc2500d5000s3500_shift62`, 60분 전체. 판정 파일은 `ladder95_halved/` 따로.
- **채점**: ladder95(절반 예산 패널은 절반 예산으로).

| request goodput (r/s), 반복 1 / 반복 2 | vLLM* | Llumnix* | PolyServe | llm-d | FluidServe |
|---|---|---|---|---|---|
| (a) Llama-70B | 6.03 / 5.95 | 7.65 / 7.76 | 14.08 / 14.53 | 13.56 / 15.33 | 21.71 / 21.52 |
| (b) Qwen-72B | 4.24 / 4.24 | 5.25 / 5.27 | 10.49 / 10.54 | 9.56 / 9.95 | 14.19 / 14.17 |
| (c) Llama-8B 절반 예산 | 37.52 / 36.67 | 34.17 / 33.19 | 92.78 / 92.72 | 106.40 / 111.20 | 123.67 / 123.61 |

- **두 반복 평균으로 낸 FluidServe 배수**(이 CSV로 계산): (a) vLLM* 3.61, Llumnix* 2.81, PolyServe 1.51, llm-d 1.50 ·
  (b) 3.34, 2.70, 1.35, 1.45 · (c) 3.33, 3.67, 1.33, 1.14. → 논문 "1.14–3.67×" ✓(최소 8B 대 llm-d, 최대 8B 대 Llumnix*),
  "llm-d 대비 1.14–1.50×" ✓, "PolyServe 대비 1.33–1.51×" ✓. 그린 반복 2만으로 계산하면 1.11–3.72×가 되므로
  **논문 배수는 두 반복 평균이다.**
- **token goodput(그림 11) 확인 가능한 부분**: (a)는 EXP-109 표(ladder95, 전 구간)로 FluidServe 11,637 / 11,587,
  llm-d 7,925 / 8,571, PolyServe 8,518 / 8,646, Llumnix* 6,829 / 6,827, vLLM* 2,726 / 2,689 tok/s. 평균 배수는 llm-d 1.41 ✓,
  PolyServe 1.35(논문 상한 1.36과 0.01 차이), Llumnix* 1.70, vLLM* 4.29. (b)는 반복 1만 기록에 있다(FluidServe 12,266,
  PolyServe 9,612, llm-d 9,254, Llumnix* 7,860, vLLM* 2,907). ⚠ **논문 "1.10–4.04×", "llm-d 대비 1.10–1.41×", "PolyServe
  대비 1.20–1.36×"의 전체 범위는 재현하지 못했다** — (b) 반복 2와 (c)의 ladder95 한 시간 token goodput 표가 이 기계에 없다
  (`results/aggregate_analysis/ladder95/`가 복원되지 않았다). 그림 구간(59.25분)으로 자른 값을 썼을 가능성이 있다.
- **같이 적을 것**:
  - (c)는 다른 실험이다: 다른 모델, 8대, trace 6.20배, **예산 절반**. 그 함대에서 표준 예산으로는 **PolyServe가 앞섰다**
    (EXP-125, 반복 1, 평균 규칙: PolyServe 76.0 대 FluidServe 68.2 offered). 절반 예산을 택한 이유가 "작은 모델의 높은
    처리율"이라는 논문 문장은 그 측정을 말하지 않는다(archive/EXP-126 §1·§6.4). ⚠ 개정에서 가장 공격받기 쉬운 곳.
  - (c)의 **vLLM\*은 도착의 59.4 %가 `client connection exhausted`로 끝났다** — 부하 생성기의 연결이 고갈된 것이고 정책을
    잰 것이 아니다. Llumnix*도 거절이 아닌 오류가 11.0 %다(archive/EXP-128 §5.1·§5.3).
  - (b)의 vLLM*은 부하 생성기가 밀려 51~54분 도착이 다른 arm의 절반이었고 분석 창이 149초 길다(archive/EXP-113 §3 ①).
  - 채점 구간이 패널마다 다르다(59.25 / 58.75 / 60분).

### 4.9 그림 13 — 한 시간 trace(Llama-70B)의 클래스별 TTFT·TBT·결과

- **스크립트/값**: `fig_class_latency_outcome_rows.py`, `class_latency_outcome_rows.csv`. EXP-109 다섯 arm × **2반복 평균**.
- **결과(도착 대비 %, 평균, 괄호는 두 반복 범위)**:

| arm | chat 제때 / 거절 | deepresearch 제때 / 거절 | swe 제때 / 거절 | 전체 제때 / 거절 / 미완 |
|---|---|---|---|---|
| FluidServe | 84.2 (83.6~84.8) / 15.7 | 68.6 (68.0~69.1) / 30.6 | 73.7 (73.0~74.4) / 25.9 | 79.5 / 20.3 / 0.2 |
| llm-d | 52.9 (47.6~58.1) / 46.1 | 56.5 / 41.8 | 47.8 / 50.1 | 53.0 / 45.7 / 0.2 |
| PolyServe | 49.5 / 9.5 (놓침 40.9) | 45.6 / 53.3 | **80.2** (79.3~81.1) / 19.1 | 52.7 / 20.2 / 0.2 |
| Llumnix* | 30.0 / 46.1 | 27.1 / 7.4 (놓침 63.8) | 18.7 / 59.2 | 27.9 / 39.5 / 0.5 |
| vLLM* | 30.0 / 0 (미완 50.1) | 6.8 / 0 | 4.6 / 0 | 21.7 / 0 / 52.0 |

- **지연(완료 요청, P50 / P95)**: FluidServe TBT chat 43.5 / 45.8, swe 70.7 / 76.0, deepresearch 71.2 / 75.3 ms; TTFT chat
  0.42 / 1.47, swe 1.47 / 3.88, deepresearch 1.72 / 5.36 s. 축 밖 표기(논문에 찍힌 수): vLLM* TTFT P95 chat 1.3k s, swe P50 393
  / P95 1.7k s, deepresearch P50 367 / P95 1.5k s, Llumnix* deepresearch TTFT 17.2 / 23.9 s, swe P95 14.7 s; vLLM* TBT chat P95 171,
  swe P50 150 / P95 469, deepresearch P95 312 ms — 전부 CSV 평균과 ✓.
- **본문 주장과 대조**:
  - "llm-d rejects 34.8–45.7%" — 70B 45.7 %(49.0과 42.4의 평균) ✓, Qwen 43.5 %(44.4/42.5, 평균 규칙 표) 범위 안,
    8B 33.2~36.0 %(평균 34.6 %, EXP-128 표) ⚠ 하한 34.8을 ladder95 표로 확인하지 못함.
  - "PolyServe performs best for the Agent workload" ✓(80.2 대 73.7).
  - "FluidServe achieves 1.51× higher SLO-compliant request throughput in the Llama-3.1-70B setting" ✓ — PolyServe 대비
    request goodput 두 반복 평균 21.61/14.30.
  - "99.9–100% of its admitted requests satisfy their SLOs across all three configurations" — 70B 99.9 / 100.0 ✓, Qwen 99.9(반복 1) ✓,
    8B ⚠ ladder95 절반 예산 값이 기록에 없다(평균 규칙 표는 99.5~99.6, archive/EXP-128 §5.1).
  - "class-wise TBT stays close to each workload's SLO target" — chat 43.5/50, swe 70.7/75는 맞지만 **deepresearch는
    71.2/100 ms**다. deepresearch가 swe와 같은 인스턴스에 앉아 75 ms 기준을 따르기 때문이다. 문장을 좁혀야 한다 ⚠.
- **같이 적을 것**: 수염은 반복 폭이 아니라 **요청 분포의 P95**다. 지연은 **끝난 요청 위에서** 재므로 arm마다 모집단이
  다르다(절반을 거절한 arm은 그 이유만으로 빨라 보인다) — (c)와 같이 읽어야 한다. 규칙선은 명목 약속이지 채점 규칙이
  아니다(P95가 선 위여도 5 %가 실패한 것이 아니다).

### 4.10 그림 14 — 정적 rate sweep, 다섯 정책, 네 패널

- **스크립트/값**: `fig_motivation_tg_4panel.py`(`_withfs_col` 판), `motivation_throughput_vs_goodput_4panel_t75_withfs.csv`
  (arm × 도착률마다 평균, 최소, 최대, 반복 수). 이 그림만 따로 다시 그리는 묶음이 `/home/nxclab/handover/motivation_4panel_t75_withfs_col/`.
- **run**: EXP-108(2026-08-31, 네 arm × 8 도착률 × 2반복 = 64 run) `results/*exp108r[12]_<arm>_t75[fair]_rpm_<rpm>`.
  **예외 둘**: llm-d 10 req/s 칸은 EXP-108 두 반복이 거절 0.0 % 대 42.0 %로 갈려 **EXP-110 반복 3·5로 대체**(사용자 결정
  2026-09-02, EXP-110이 그 칸을 세 번 더 재서 세 번 다 거절 0 %), vLLM*은 EXP-108에 없어 **EXP-77(2026-08-10)**
  `results/*exp77r[12]_vllmcache_m1_rpm_*`를 같은 규칙으로 다시 채점(70 req/s는 반복 1개).
- **채점**: ladder95.

| 도착률 (req/s) | 25 | 35 | 45 | 55 | 70 |
|---|---|---|---|---|---|
| FluidServe goodput (tok/s) | 12,296 | 13,796 (13,661~13,932) | 15,503 | 14,861 (13,865~15,856) | 15,355 (14,559~16,150) |
| llm-d | 9,074 | 8,815 (8,339~9,290) | 9,565 (8,405~10,726) | 8,081 | 7,428 |
| PolyServe | 10,469 | 9,746 | 8,738 | 8,502 | 7,580 |
| Llumnix* | 10,244 | 6,565 | 4,990 | 5,411 | 5,156 |
| vLLM* | 12,444 | 3,005 | 1,456 | 1,068 | 658 (n=1) |
| FluidServe admitted % / 거절 % | 100.0 / 2.6 | 99.8 / 22.7 | 99.9 / 30.4 | 99.8 / 47.6 | 99.8 / 56.8 |

- **배수**: 35~70 req/s에서 admission이 있는 세 기준선(PolyServe, Llumnix*, llm-d) 대비 FluidServe는 **1.42(35, PolyServe)
  ~ 3.11(45, Llumnix\*)배** → 논문 "1.42–3.11×" ✓, 그때 admitted 99.75~99.91 % → "99.8–99.9%" ✓. 25 req/s에서는
  1.17~1.36배, 10~20 req/s에서는 0.99~1.10배(모두 100 % 근처라 천장이다).
- ✗/⚠ **서론 문장의 범위 설정**: 서론은 "Compared with vLLM, Llumnix, llm-d, and PolyServe … 1.42–3.11× on synthetic"이라 쓰는데
  이 범위는 **vLLM\*을 빼고 35 req/s 이상만** 본 것이다(vLLM* 대비는 35~70에서 4.6~23.3배). 본문 §6.2는
  "admission-enabled baselines"라고 바르게 적었다.
- **같이 적을 것**: vLLM*만 다른 세션이고 그 사이 2026-08-28에 장비를 초기화·복원했다(세션 간 이동은 최대 4.6점으로 쟀지만
  그 측정은 복원을 사이에 두지 않는다). vLLM*은 어느 도착률에서도 거절하지 않는다((d)에 그 곡선이 없는 이유). llm-d의
  반복 폭이 크다(35 req/s goodput 8,339~9,290, 45 req/s 8,405~10,726). 관용을 90 %로 낮춰도 FluidServe +0.0점, PolyServe +2.6점
  (최대 5.2) — 관용이 우리에게 유리한 잣대가 아니다.
- ⚠ archive/README(그림)의 이 그림 절에 손으로 옮긴 표(예: FluidServe 35 req/s 13,336)는 **CSV와 다르다**(13,796). 그 표는
  낡았다. CSV만 인용한다.

### 4.11 그림 15 — 예측 지평(horizon) sweep

- **스크립트/값**: `fig_exp131_horizon.py`, `exp131_horizon_goodput.csv`.
- **run**: 정적 8분, 지평마다 2반복.
  - (a) Llama-70B, **35 req/s**: h=1·10 EXP-131j, h=25 EXP-131h, h=50·250·500 EXP-131e
    (`results/*exp131[ehj]r[12]_fsv3t75h<H>_t75_rpm_2100`), **h=100은 EXP-108의 FluidServe 두 run**(대조군 재사용).
  - (b) Qwen-72B, **22.4 req/s**(1,344 rpm, 두 모델의 용량 대비 같은 위치를 노린 값): EXP-136 `results/*exp136qr[12]_*_rpm_1344`.
- **채점**: ✗ **평균 규칙**(§3.2), ladder95가 아니다.

| h | 1 | 10 | 25 | 50 | 100 (배포값) | 250 | 500 |
|---|---|---|---|---|---|---|---|
| Llama goodput (tok/s) | 6,149 | 12,858 | **14,394** | 14,328 | 13,246 | 10,121 | 8,282 |
| Llama 모든 도착 % / admitted % / 거절 % | 34.8 / 100 / 65.1 | 74.8 / 100 / 24.4 | 82.8 / 99.96 / 15.3 | 82.6 / 99.6 / 15.1 | 74.5 / 98.7 / 22.2 | 59.3 / 88.5 / 30.9 | 49.2 / 79.8 / 35.5 |
| Qwen goodput (tok/s) | 6,721 | 13,267 | **13,878** | 13,741 | 13,237 | 10,029 | 7,588 |

- **같이 적을 것 / 말하면 안 되는 것**:
  - **배포값 h=100은 최적이 아니다.** 두 모델 모두 h=25~50이 더 높다(Llama +1,082~+1,148 tok/s, all-arrivals +8점). 100은
    설계 단계에서 정했고 흔들지 않았으므로 **평가 전체의 FluidServe 수치는 이 축에서 하한**이다(archive/EXP-131 §8.3).
  - **원인 서술이 기록과 다르다** ⚠. 논문은 긴 지평의 손실을 "KV-cache growth 같은 실행 동태의 불확실성"으로 설명하지만,
    기록이 측정한 기전은 ① 짧은 쪽: 대기 중인 prefill 청크 수 ÷ h가 1에서 포화해 모든 iteration을 prefill을 나르는 최악의
    step으로 보아 속도 판정이 과도하게 비관적이 된다 ② 긴 쪽: 도착 요청의 미래 KV 선청구 `min(h, 기대 출력)`이 출력 전체에
    가까워져 도착 하나가 과도하게 비싸 보인다. **그리고 KV 투영 항(inflow − outflow)을 떼면 오히려 좋아졌다**: 청구 창
    50에서 투영 켬 81.5~83.8 대 끔 83.8~87.5(archive/EXP-131 §8.1·§8.2). "투영이 있어야 낫다"는 반증된 상태다.
  - 35 req/s(Qwen은 22.4 req/s) 한 점이다. Qwen은 "용량 대비 같은 위치"에 맞췄는데도 거절률이 낮게 나와(14.2 % 대 22.3 %)
    두 모델이 같은 압력이 아니었다(archive/EXP-136 §7.5).

### 4.12 그림 16 — 클래스 선호를 끈 것과 기준선의 KV·배치·달성률

- **스크립트/값**: `fig_kv_batch_attain.py`, `kv_batch_attain_4arms.csv`(run마다 한 행, 엔진별 중앙값 포함).
- **run**: 한 시간 trace, Llama-70B. FluidServe·llm-d·PolyServe는 EXP-109 반복 1·2, **FluidServe w/o Affinity는 EXP-138
  반복 1개**(`260914_0539_exp138r1_noaffnocaphour_shift`).
- **측정**: KV·배치는 엔진의 Prometheus 게이지를 초 단위로 맞춰 함대 값(배치 = 네 엔진 실행 요청 합, KV = 네 풀 평균)을 만들고
  분석 창의 중앙값. 달성률은 ladder95 admitted.

| arm | KV 중앙값 % | 배치 중앙값 | admitted % | 거절 % | token goodput | request goodput |
|---|---|---|---|---|---|---|
| FluidServe (r1 / r2) | 67.1 / 67.4 | 685 / 681 | 99.95 / 99.96 | 19.9 / 20.6 | 11,636 / 11,586 | 21.89 / 21.70 |
| **w/o Affinity (r1만)** | 46.8 | 521 | 99.999 | **16.2** | **11,682** | **22.94** |
| llm-d | 40.0 / 40.2 | 342 / 358 | 97.9 / 98.0 | 49.0 / 42.4 | 7,925 / 8,570 | 13.66 / 15.41 |
| PolyServe | 48.1 / 48.3 | 601 / 608 | 67.1 / 65.2 | 22.5 / 17.8 | 8,517 / 8,646 | 14.22 / 14.66 |

- **본문 주장과 대조**: "Removing affinity substantially reduces both cluster KV-cache occupancy and decode batch size" ✓
  (67 → 47 %, 683 → 521). "w/o affinity still maintains nearly 100%" ✓.
- **반드시 같이 적을 것** ✗/⚠:
  - 논문의 "w/o Affinity"는 **클래스 선호와 클래스별 인스턴스 상한을 둘 다 끈 것**이다(EXP-138 드라이버 머리말).
    논문은 선호만 뺀 것처럼 읽힌다.
  - **같은 CSV에서 w/o Affinity의 goodput이 더 높고 거절이 더 낮다**(token 11,682 대 11,586~11,636, request 22.94 대
    21.70~21.89, 거절 16.2 % 대 19.9~20.6 %). 반복 1개라 차이를 판정할 수는 없지만, **"affinity가 안전을 더 높은 이용률로
    바꾼다"를 goodput 이득으로 읽게 하면 안 된다** — 이 run에서 높은 KV·배치는 더 많은 goodput으로 이어지지 않았다.
  - 선호만 끈 한 시간 run(EXP-132, 반복 1, 상한 켬)은 모든 도착 76.3 대 대조군 78.5/77.8로 −1.4~−2.2점, 판정 문턱 아래
    (archive/EXP-132 §6.2). 정적 35 req/s에서는 상한이 켜져 있을 때만 선호가 값을 한다: 상한 켬 73.3~75.5 → 선호 끔
    69.9~71.4, 상한 끔 85.6~85.8 → 둘 다 끔 85.6~85.7(EXP-138 드라이버 머리말이 인용한 EXP-137 결과; EXP-137 파일의 결과 절은
    비어 있다 ⚠).
  - admitted 달성률은 거절을 벌하지 않는다. 거절률을 캡션에 적는다(스크립트 머리말).

### 4.13 그림 17 — FluidServe와 w/o Affinity의 인스턴스별 클래스 구성·배치·TBT

- **스크립트/값**: `fig_class_mix_hour.py --preset exp138 …`, `class_mix_hour_abs_exp138_batch_tbt.csv`(엔진이 보고한 토큰당
  시간 선만, 120초 평활). 띠는 클래스 구성 표에서 온다.
- **run**: FluidServe = EXP-109 반복 1(`260831_2015_exp109r1_fsv3capgnofrct75_shift`), w/o Affinity = EXP-138 반복 1. 각각 n=1.
- **EXP-138이 무엇인가(기록 파일 없음)**: 드라이버 `Agent_applications/agent_motivation_experiment/k8s/exp07/run_exp138_noaffnocap_hour.sh`
  머리말 — 2026-09-14, `run_exp135_nocap_hour.sh`의 스냅샷에 arm 하나(`noaffnocaphour`: 배포 구성에서
  `--fluidserve-enable-affinity=false`와 `--fluidserve-class-instance-cap=false`)를 더했다. 나머지 세 모서리는 다시 돌리지
  않았다(대조군 EXP-109 2반복, 선호만 끔 EXP-132 1반복, 상한만 끔 EXP-135 2반복). 디스크에 있는 것은 **반복 1 하나**다
  (`kv_batch_attain_4arms.csv`, 이 그림의 CSV). 드라이버는 "클래스별로 읽으라"고 적었는데 그 클래스별 결과는 어디에도 적혀
  있지 않다 ⚠.
- **값(인스턴스별 토큰당 시간, 한 시간 중앙값 / p90, ms)**: FluidServe 44.0/45.1, 44.8/74.1, 70.2/74.4, 71.3/74.8 — **두 대는
  chat 속도(약 44 ms), 두 대는 swe 속도(약 70~75 ms)**. w/o Affinity는 네 대 전부 44.8~44.9 / 45.5~45.6 — chat이 네 대에 다 있다.
- **같이 적을 것**: 반복 하나씩이다. w/o는 상한까지 끈 것이다. 분리의 대부분은 선호가 아니라 판정 조건이 만든다는 측정이
  있다 — chat 없는 인스턴스 수가 선호 켬 2.1/4, 끔 1.8/4(상한은 둘 다 켬), "분리의 86 %를 판정 조건이 혼자 만든다"
  (archive/STATUS 2026-09-14 절, EXP-132). 한 시간 동안 FluidServe chat의 유효 인스턴스 수(`1/Σs²`, 60초 창 중앙값)는 1.64,
  llm-d는 3.45(EXP-109 반복 1, `fig_class_mix_hour.py` 머리말).

### 4.14 그림 18 — SLO 배수 0.7~1.3에서의 token·request goodput (35 req/s)

- **스크립트/값**: `fig_exp139_slo_scale.py`, `exp139_slo_scale_goodput.csv`(run마다 한 행).
- **run**: k = 0.7·0.9·1.1·1.3은 EXP-139(2026-09-14 한 세션) `results/*exp139k<K>r<R>_*`; **k = 1.0은 EXP-108**(2026-08-31,
  다른 세션) `results/*exp108r<R>_*_rpm_2100`. 여섯 예산(세 클래스 × TTFT·토큰당)을 정책 입력과 채점 양쪽에서 k배.
- **채점**: ✗ **평균 규칙**(`all_arrivals_attainment.one_run`, §3.2). 거절·미완은 위반.
- **반복 수**: k=0.7 전 arm 2; **k=0.9·1.1 전 arm 1**; k=1.0 전 arm 2; k=1.3 FluidServe·llm-d 2, **PolyServe·Llumnix\* 1**.

| k | FluidServe tok/s | llm-d | PolyServe | Llumnix* |
|---|---|---|---|---|
| 0.7 | 11,923 / 11,841 | 4,657 / 6,222 | 3,846 / 3,799 | 6,125 / 6,130 |
| 0.9 | 13,796 | 5,867 | 3,676 | 4,249 |
| 1.0 | 13,365 / 13,126 | 8,490 / 7,789 | 3,961 / 4,032 | 3,237 / 3,280 |
| 1.1 | 13,501 | 10,718 | 6,425 | 1,547 |
| 1.3 | 13,692 / 13,588 | 9,241 / 8,640 | **13,738** | 1,540 |

- **같이 적을 것 / 말하면 안 되는 것**:
  - k=1.3에서 PolyServe는 FluidServe에 "근접"한 것이 아니라 **같거나 조금 높다**(13,738 대 13,588~13,692, PolyServe 반복 1개).
    request goodput도 29.30 대 28.35~28.64. FluidServe의 admitted가 k=1.3에서 95.0 %로 내려간다.
  - PolyServe는 예산에 적응하지 않는다: 예산을 넓혀도 지연 분포가 세 분위수 전부 0.5 ms 안에서 같고, 달성률 상승은 합격선이
    고정된 분포를 지나간 결과다. FluidServe는 실측 토큰당 시간 ÷ 예산이 0.87~0.90으로 예산을 따라간다(archive/STATUS 제출 시점
    절, EXP-139 §8.6).
  - k=1.0은 다른 세션(세션 간 이동 최대 4.6점). llm-d 반복 차이가 최대 11.7점(k=0.7: 18.5 대 30.2 모든 도착).
  - request goodput은 모든 도착 달성률 × 35 req/s라 달성률이 주지 않는 정보가 없다.
  - Llumnix*는 예산이 풀릴수록 나빠진다(21.6 → 6.7 %): 예산이 유일한 제동이라 배치가 커지고 KV가 넘친다(archive/STATUS).

---

## 5. 본문 수치

| 위치 | 논문 문장 | 근거 | 판정 |
|---|---|---|---|
| 초록 | "up to 3.67× the request goodput on production-derived traces" | §4.8, 8B 절반 예산 대 Llumnix* | ✓ (두 반복 평균) |
| 초록 | "up to 3.11× the token goodput on synthetic workloads" | §4.10, 45 req/s 대 Llumnix* | ✓ |
| 그림 1 | 거절률 llm-d 42 %, FluidServe 21 %, PolyServe 18 %, Llumnix 39 %, vLLM 0 % | §4.1, EXP-109 반복 2 | ✓ 스크립트 `figure1_scripts/scatter`로 재계산해 일치(2026-10-20) |
| 그림 1 | 축 값(점 위치) | §4.1 | ✓ 다섯 점 모두 일치. vLLM*의 y 24 %는 미완 요청을 admitted·실패로 센 값 |
| 서론 | "1.42–3.11× on synthetic workloads" (vLLM 포함 문장) | §4.10 | ✗ 범위는 vLLM* 제외, 35 req/s 이상 |
| 서론 | "1.10–4.04× on the Azure trace" | §4.8 | ⚠ 70B만 확인(1.41~4.29), 전체 범위 미확인 |
| 서론 | "99.8–100% SLO attainment among admitted requests" | §4.9, §4.10 | ✓ 정적 99.75~99.91, 70B 한 시간 99.9~100.0 (8B ⚠) |
| 그림 3 | "5.8×", "about 40%" | §4.4 | ✓ 5.77배, 40.2 % |
| §3 | 8×B200, Llama-3.1-70B-Instruct, vLLM 4대 | §2 | ✓ (각 TP=2를 적는 것이 좋다) |
| §3 | "we use the production-derived trace in Figure 3" | §4.4 | ⚠ 재생 trace의 도착률 대역과 클래스 구성은 설계한 것 |
| §3.1 | llm-d가 chat을 네 대에, PolyServe가 1~2번에 | §4.5 | ✓ |
| §3.2 | 배치·KV가 몇 분 안에 크게 흔들린다(그림 5) | §4.6 | ✓ KV 23~100 %, 배치 59~392 |
| §3.2 | "PolyServe uses the average decode length" | PolyServe 이식의 `--polyserve-tier-decode-tokens`(`50:428,75:494,100:985`, 클래스 평균 출력 길이) | ✓ (archive/EXP-108 §5.1) |
| §4.2.1 각주 1 | "h = 100 iterations" | `pkg/consts/consts.go` `DefaultFluidserveHorizonSteps = 100` | ✓ (최적이 아님, §4.11) |
| §4.4 각주 2 | "a 5-second window" | `fluidserve_instancecap.go`: `fsCapBucketMs = 5000`, 평활 상수 = 3.0 × 클래스 체류 시간, 15~120초로 제한 | ⚠ 5초는 집계 단위이고 실제로 반응하는 시간은 15~120초 |
| §5 | "5.6K line Go scheduler" | `fluidserve-implementation-facts.md` §7: 정책 6개 파일 5,614행(테스트 3,069행 제외, 2026-09-09) | ✓ 당시 기준. 지금 저장소는 5,925행 |
| §5 | "192 µs of scheduling overhead per incoming request" | EXP-140: 결정 전체 192 µs(정책 169 µs, 공유 인프라 23 µs), 스케줄러 `-v 0`, 35 req/s | ✓ |
| §5 | "nearly constant as the number of concurrently served requests increases" | EXP-140: 동시 요청 100건당 +10~12 µs, 800건에서 가변항 +80~96 µs(기저의 약 30 %) | ⚠ 기울기는 `-v 4`에서 잰 값이고 `-v 0`에서 다시 재지 않았다 |
| §6.1 | Llama-8B 8대는 TTFT·TBT를 절반 | §2 | ✓ (선택 이유는 §4.8 참조) |
| §6.1 | "Llumnix*: We extend it to support heterogeneous SLOs" | 커밋 `9e0d51d` | ✓ |
| §6.1 | "this variant outperforms the original Llumnix in our experiments" | EXP-53(정적, 프로파일 수정 전, 평균 규칙, swe 30초): 45 req/s offered Llumnix SLO 52.4 대 Llumnix 32.1 | ⚠ 논문 규칙(ladder95, swe 75 ms)으로는 Llumnix 부하 균등화 arm을 잰 적이 없다 |
| §6.1 | vLLM*: "built-in cluster scheduler of vLLM; balances instance load and prefix-cache locality" | `vllm-router-baseline.md` §1·§2 | ⚠ 정확히는 PyPI `vllm-router` 0.1.15의 기본 `cache_aware`(SGLang model gateway fork) |
| §6.2 | "improving it by 1.10–4.04×" (token, 한 시간) | §4.8 | ⚠ |
| §6.2 | request goodput "1.14–3.67×" | §4.8 | ✓ |
| §6.2 | token "1.10–1.41× over llm-d", "1.20–1.36× over PolyServe" | §4.8 | ⚠ 70B 값(1.41, 1.35)만 확인 |
| §6.2 | request "1.14–1.50×" (llm-d), "1.33–1.51×" (PolyServe) | §4.8 | ✓ |
| §6.2 | "99.9–100% of its admitted requests" (세 함대) | §4.9 | ⚠ 8B 미확인 |
| §6.2 | "rejecting 34.8–45.7% of offered requests" (llm-d) | §4.9 | ⚠ 상한 45.7 ✓, 하한 34.8 미확인(34.6 근처) |
| §6.2 | "1.51× higher SLO-compliant request throughput" (70B) | §4.9 | ✓ PolyServe 대비 |
| §6.2 | "its class-wise TBT stays close to each workload's SLO target" | §4.9 | ⚠ deepresearch는 71/100 ms |
| §6.2 | "improving token goodput by 1.42–3.11× across all admission-enabled baselines", "99.8–99.9%" | §4.10 | ✓ (35~70 req/s) |
| §6.3 | 지평의 두 실패 방향(짧으면 보수적, 길면 불확실성) | §4.11 | ⚠ 기전 서술이 기록과 다름 |
| §6.4 | affinity 제거 시 KV·배치 감소, 거의 100 % 유지 | §4.12 | ✓ 다만 w/o는 상한까지 끈 것이고 goodput은 더 높다 |
| §6.4 | 그림 17의 확장·수축 서술 | §4.13 | ⚠ 반복 1, 분리의 대부분은 판정 조건 |
| §6.5 | 1.3배에서 PolyServe가 근접 | §4.14 | ✗ 같거나 높다(반복 1) |
| §8 | "our results (Figure 13) show no pathological starvation" | §4.9 | ✓ 다만 FluidServe는 deepresearch 30.6 %, swe 25.9 %를 거절(chat 15.7 %) |

---

### 4.9a llm-d 재현 확인 (2026-11-19~20, EXP-167)

클러스터 재구축 뒤 논문 버전 llm-d를 다시 세웠다(EPP llm-d-router `644a8856`을 upstream Dockerfile 절차로 다시 빌드 — 같은 절차가 08-06 이미지 바이너리를 바이트 단위로 재현;
예측기 `ec7626b`; `deploy/llmd/router-paper.yaml`·`predictor-paper.yaml`; 근거는 EXP-165 기록). 그림 11~13과 같은 trace·설정(`dyn60_shift_m2Am1B_b1045` + `..._t75fair.json`, 부하 생성 12개)에서 2회:
모든 도착 **56.76**(54.99·58.52) 대 그림 13 **53.0**(49.9·56.3), 거절률 42.4 %(44.2·40.6) 대 45.7 %(49.0·42.4), chat 55.74 대 52.9, swe 45.96 대 47.8 — 논문 반복 범위 ± 세션 간 4.6점 안이다.
**deepresearch 모든 도착만 66.43 대 56.5로 약 10점 높다**(원인 미확인). admitted 98.7(98.72·98.69).
같은 trace에서 PolyServe·Llumnix SLO도 다시 쟀다(EXP-168, 2026-11-20, 2회씩): PolyServe 모든 도착 **53.70** 대 그림 13 52.7, 거절 17.9 대 20.2 %, chat 51.85 / deepresearch 42.96 / swe 80.66 대 49.5 / 45.6 / 80.2;
Llumnix SLO 27.69 대 27.9, 거절 39.45 대 39.5 %, chat 29.85 / deepresearch 26.91 / swe 18.14 대 30.0 / 27.1 / 18.7 — 둘 다 재현(지금 바이너리 `7dc2355c`, PolyServe tier 표는 swe 494토큰; §6 12번).

## 6. 같이 적어야 오독되지 않는 한계

1. **총계의 우위는 대부분 chat에서 온다.** 정적 믹스 m1에서 chat이 요청의 76.9 %, 한 시간 trace 전체로 65.4 %다.
   논문 규칙(EXP-108, ladder95)의 정적 35 req/s 클래스별 offered: FluidServe chat 75.1~77.4 / deepresearch 84.7~84.8 /
   swe 72.5~72.6, llm-d 32.3~41.5 / 64.5~68.2 / 63.5~80.4, PolyServe 38.1~39.1 / 51.0~53.0 / **90.9~94.2**
   (`exp108_paper_ladder95.csv`). 즉 **swe에서는 PolyServe가 35~70 req/s 전부에서 앞서고**(45 req/s 82.4~82.7 대 55.1~56.9),
   llm-d와는 35 req/s와 70 req/s에서 범위가 겹친다.
   ⚠ 옛 기록(`archive/Agent_applications/agent_motivation_experiment/paper_evaluation_2026-08/05_per_class.md`)의
   "deepresearch는 45 req/s부터 llm-d에 진다"는 **swe를 30초로 채점하고 FluidServe v0.2로 돈 옛 sweep**의 결과다. 논문 규칙의
   EXP-108에서는 deepresearch가 55 req/s까지 앞서고 70 req/s에서 겹친다(33.7~48.3 대 37.6~38.4). 개정에서 클래스별 표를
   싣는다면 EXP-108로 다시 만든다.
2. **PolyServe가 swe를 이긴다**(한 시간 trace 80.2 대 73.7, §4.9). 정적 분할은 지켜 줄 클래스를 배포 시점에 고정하고 그 대가를
   나머지 클래스가 낸다 — 같은 run에서 PolyServe의 chat은 받아들인 것의 약 41 %를 놓친다.
3. **클래스별 인스턴스 상한(논문의 demand-aware spread control)은 정적 35 req/s에서 10~12점을 잃게 하고 한 시간 trace에서는
   총점이 중립이다.** 상한 하나만 끈 정적 run(EXP-134, 2반복): 모든 도착 73.3/75.3 → 85.8/85.6, 거절 22.0/23.4 % → 11.9/12.1 %,
   goodput 13,259/12,990 → 14,668/14,633, admitted 변화 없음. 한 시간(EXP-135, 2반복): 모든 도착 78.5/77.8 → 78.5/78.4로 차이 없음,
   deepresearch만 68.0/69.1 → 66.0/65.7(−2.0~−3.4). 상한은 **용량을 대가로 deepresearch를 보호**하고 그 대가는 용량이 구속할 때만
   청구된다(archive/STATUS 2026-09-14 절). 논문은 이 메커니즘의 ablation을 싣지 않았다.
4. **배포 구성의 네 요소를 다 빼면 정적 35 req/s에서 약 9.5점 좋아진다**(누적 ablation EXP-133, 2반복: 74.3 → 83.8, 거절 22.7 →
   14.1 %, goodput 13,125 → 14,124). 배포 구성이 그 셀에서 손해를 보고 있다는 뜻이고, 상한을 채택한 근거가 한 시간 trace의
   재분배였으므로 그 셀이 재는 양은 아니다.
5. **지평 100은 최적이 아니고, KV 투영 항은 값을 증명하지 못했다**(§4.11). 논문의 "receding-horizon projection" 기여를 개정에서
   어떻게 쓸지 정해야 한다.
6. **8B 함대의 예산 절반**(§4.8): 표준 예산에서는 PolyServe가 앞섰다(EXP-125, 반복 1).
7. **preemption 횟수는 세션을 건너 비교하지 않는다.** 같은 셀·같은 설정에서 완료 1,000건당 preemption이 EXP-108(08-31) 16.7 / 15.2,
   EXP-133 `cum0`(09-14) 45.1이었다. 점수는 세션을 건너가고(73.3~75.3 대 73.6~75.5) preemption은 안 건너간다. 가장 유력한 원인은
   2026-09-04에 엔진 인자에 추가된 `--api-server-count 4`이고 확정하지 못했다(archive/STATUS).
8. **반복이 하나뿐인 칸**: 그림 1(EXP-109 반복 2만), 그림 4·5(EXP-109 반복 1), 그림 16·17의 w/o Affinity(EXP-138), 그림 17의
   FluidServe(EXP-109 반복 1), 그림 18의 k=0.9·1.1 전부와 k=1.3의 PolyServe·Llumnix*, 그림 14의 vLLM* 70 req/s.
9. **기준선 쪽 주의**: llm-d는 조건마다 예측기를 새로 학습해서 반복 폭이 크다(정적 10 req/s에서 거절 0 % 대 42 %, 한 시간 70B에서
   offered 49.9 대 56.3). PolyServe의 시간 기반 admission 검사(원 논문 §4.6)는 거부의 0.0~0.3 %만 차지하고 실제 거부는 KV 용량
   판정(79.9~100 %)이 만든다 — "메커니즘을 전부 주었다"가 아니라 이 분해로 적는다(archive/EXP-108 §8.3).
10. **모든 성능 실험은 스케줄러 `-v 4`에서 돌았다.** 로깅이 결정마다 약 127 µs를 썼지만 네 정책이 같은 조건이었다. 오버헤드
    수치 192 µs만 `-v 0`에서 따로 쟀다(archive/EXP-140 §8).
11. **한 시간 trace는 admission이 있는 넷의 곡선을 59.2분까지만 그린다.** 마지막 2분은 아직 돌던 요청이 admitted 분모에서 빠져
    잘 하는 arm을 부풀린다(마지막 다섯 창: llm-d admitted 96.4 대 모든 도착 28.4, FluidServe 98.5 대 70.0). 같은 arm의 세션 간
    이동은 FluidServe offered 3.8점으로 쟀다(archive/README(그림) `exp109_hour` 절, archive/EXP-109 §8).
12. **PolyServe 한 시간 trace run의 swe 기대 출력 길이 (2026-11-18 EXP-165에서 발견, 논문 run에서는 미확인).** PolyServe가 §4.5 KV 투영에
    쓰는 tier별 기대 출력 길이 표(`--polyserve-tier-decode-tokens`)는 `PS_MIX_CONFIG`가 가리키는 워크로드 설정의 `tbt_ms`를 key로 만든다.
    한 시간 trace 드라이버(`run_exp109_hour.sh:190-191`부터 EXP-164까지의 복사본)는 run_cell에서 그 값을 export한 직후 `set_arm`에서 지워서,
    표가 기본 설정(`mix_short_m1_balanced.json`, swe `tbt_ms` 25)에서 `25:494,50:428,100:985`로 만들어진다. 요청은 swe를 75 ms로 달고 오므로(`t75fair`)
    표에서 찾지 못하고 기본값 463토큰을 쓴다 — swe의 KV 증가를 494 대신 463토큰(6 % 작게)으로 투영한다. chat·deepresearch는 영향이 없다.
    정적 드라이버(`run_exp108_t75.sh`)는 지우지 않아 `50:428,75:494,100:985`였다(그림 14). **그림 11~13의 PolyServe(EXP-109)가 이 표로 돌았는지는
    그 run의 `scheduler_deploy_*.yaml`(맥 SSD)로 확인해야 한다.** EXP-165부터는 고친 드라이버(`run_exp165_hour.sh`)가 표를 검사한다.
    **8B 절반 budget 패널(그림 11·12 (c), EXP-126)의 PolyServe는 이 결함으로 돌았다(2026-11-23 확인, EXP-176 기록 run 4).** EXP-126 체인 로그
    (`/home/nxclab/tools/exp126.log` 113~120행)에 PolyServe arm의 tier 표가 `25:464,50:403,100:1094`(기본 설정의 key)로 찍혀 있고, 요청은 절반 budget의
    tier chat 25 / deepresearch 50 / swe 38을 달고 왔다. 그래서 70B와 달리 **세 클래스 모두** 틀린 길이를 썼다: chat은 swe의 464, deepresearch는 chat의
    403(클래스 평균 1,094), swe는 표에 없어 기본값. EXP-126 기록 §3의 "tier 경계 25/38/50 확인"은 체인 스크립트의 사전 점검 출력이었다.
    같은 절반 budget을 결함 없이 잰 PolyServe(EXP-176, 새 gateway, 2회)는 거절률 22.62 %(EXP-126 36.8~37.2 %), request goodput 127.24 r/s(EXP-126
    92.78 / 92.72)로 둘 다 세션 간 문턱을 넘게 다르다. 결함이 이 차이를 얼마나 설명하는지는 EXP-126 run이 이 기계에 없어 정하지 못했다(옛 gateway는
    거절률을 낮추는 쪽이라 이 방향을 설명하지 못하고, 그 사이 PolyServe 결정 코드의 변경은 없다). **논문의 "8B에서 PolyServe 대비 1.33배"는 이 결함
    위의 값이므로 그대로 쓰지 않는다** — 고친 비교는 EXP-176 절반 budget 판정(진행 중)으로 대신한다.

---

## 7. 인용 금지 수치

| 값 | 무엇이었나 | 대신 쓸 값 | 출처 |
|---|---|---|---|
| 0.013 ms (결정당) | `fluidserve-implementation-facts.md` §8의 결정 비용. 밀리초로 내림한 히스토그램을 평균으로 읽은 것 | 192 µs (정책 169 µs) | archive/INDEX.md, archive/EXP-140 §2 |
| 9~15 µs | 같은 히스토그램의 `sum/count`. 실제로는 "1 ms를 넘은 결정의 비율"이다(11~19배 과소) | 192 µs | archive/EXP-140 §2 |
| 290~320 µs | 스케줄러 `-v 4`에서 잰 결정 비용(로깅 때문에 40 % 과대) | 192 µs | archive/EXP-140 §6 |
| EXP-108 llm-d 10 req/s 두 반복(`260831_0409…`, `260831_1252…`) | 거절 0.0 % 대 39.9~42.0 %로 갈린 칸 | EXP-110 반복 3·5 | archive/STATUS, `excluded_runs.tsv` |
| "선청구의 몫 −44점" | 누적 ablation `cum5`(지평 1). 지평이 속도 추정의 prefill 비중 분모에도 들어가 혼입됐다 | 없음(분리 측정 안 함) | archive/STATUS 2026-09-14 절 |
| 세션을 건넌 preemption 비교 | §6 7번 | 같은 세션 안에서만 | archive/STATUS |
| EXP-56 "정적 45 req/s에서 클래스 선호 +7.5점" | 길이 프로파일 수정 전, 배포 구성이 아님 | 정적 35 req/s +1.9~+5.6(상한 켬), 45 req/s +9.1~+11.4 | archive/STATUS, EXP-137 머리말 |
| EXP-53·EXP-54의 PolyServe 값 (16,363 / 3,509 / 26.7 / 27.5 / 17.1 / 3,192) | PolyServe 길이 프로파일 수정 전 | 20,212 / 9,064 / 26.5 / 35.6 / 18.9 / 5,632 | `archive/llumnix_reproduce/ms_dev/notes/retracted.tsv` |
| 1.50배, 18.7 req/s | FluidServe 대 llm-d의 90 % 용량 비, llm-d 90 % 유지 도착률(반복 1회) | 1.40배, 20.3 req/s | retracted.tsv |
| "gate 92~96 %, memory 0 %" | infeasible 사유 비율(워크로드 수정 전) | 게이트 84~98 %(10~20 req/s)·71~82 %(25~70), 메모리 17~20 %(35 req/s 위) | retracted.tsv |
| 11,549 / 11,399 | EXP-104 요약표의 선호 켬/끔 한 시간 goodput. 어느 정의로도 재현 안 됨 | 11,126·11,224 / 10,906·10,920 | retracted.tsv |
| 15.6배 | 그림 3 스크립트 주석에 남은 도착률 폭 | 5.77배(최대/최소), 3.37배(p95/p5) | §4.4 |
| README(그림)의 그림 14 손 표 | CSV와 다른 낡은 값 | `motivation_throughput_vs_goodput_4panel_t75_withfs.csv` | §4.10 |
| e2e 30초로 채점한 모든 swe·총점 수치(`static_sweep_2026-08`, EXP-53, EXP-71 등) | swe 약속 형태가 다르다 | EXP-108 이후 t75 수치 | archive/EXP-108 §3, §8.5 |
| 평균 규칙 수치와 ladder95 수치를 한 표에 | 규칙이 2·3위를 바꾼다(EXP-109: llm-d 54.0 > PolyServe 30.8 → 56.3 ≈ 53.6) | 한 규칙만 | archive/EXP-109 §5 ③ |

---

## 8. 2026-10-10 재현 확인 (측정 완료, 그대로 옮긴다)

규칙 ladder95. 함대 Llama-3.1-70B 4대 × TP=2.

**정적 — EXP-108과 같은 조건, 35 req/s, 8분**

| arm | 양 | 재현 반복 1 / 반복 2 | 비교 기준 (EXP-108) |
|---|---|---|---|
| FluidServe `fsv3capgnofrct75` | 모든 도착 달성률 | 77.5 / 76.1 | 75.4 (범위 74.6~76.2) |
| | admitted | 99.7 / 99.9 | 99.8 |
| | 거절률 | 22.3 / 23.8 % | 22.7 % |
| | token goodput | 13,818 / 13,643 tok/s | 13,796 |
| PolyServe `polyservept75` | 모든 도착 달성률 | 45.3 / 42.5 | 43.7 (43.3~44.1) |
| | admitted | 50.7 / 48.0 | 50.3 |
| | 거절률 | 10.6 / 11.5 % | 10.5~10.8 % |
| | token goodput | 9,818 / 9,475 | 9,746 |

**한 시간 mix-shift trace — FluidServe, 반복 1**

| 양 | 재현 | EXP-109 (반복 1 / 반복 2) |
|---|---|---|
| 도착 수 | 98,243 | 98,240 / 98,211 |
| 모든 도착 달성률 | 79.3 | 80.0 / 79.3 |
| admitted | 99.9 | 99.9 / 100.0 |
| token goodput | 11,591 tok/s | 11,637 / 11,587 |
| 클래스별 chat / deepresearch / swe | 83.6 / 70.1 / 72.9 | 84.8·83.7 / 68.6·69.7 / 74.5·73.1 |

run(이 기계의 `Agent_applications/agent_motivation_experiment/results/`에 있다): `261010_0038_rpro1010r1_*`,
`261010_0053_rpro1010r2_*`, `261010_0218_rpro1010pr1_*`, `261010_0238_rpro1010pr2_*`, `261010_0253_rpro1010hr1_*`.
같은 디렉토리의 `261010_0021_rpro1010bsmoke_*`는 연기 시험이라 표에 넣지 않았다.
⚠ "비교 기준 75.4 / 43.7"은 이 문서에서 다시 계산하지 않았다. 같은 run의 offered(미완을 분모에서 뺀 값)는
`exp108_paper_ladder95.csv`에서 FluidServe 78.1 / 76.3, PolyServe 44.5 / 45.3이다.

---

## 9. 데이터 위치 — 그림을 다시 그리려면

- **이 기계에는 위 다섯 재현 run과 2026-10-20 리비전 실험(EXP-141~143) run밖에 없다.** 2026-10-06 컨테이너 초기화로 run 디렉토리가 전부 사라졌다. 사본:
  - 맥 외장 SSD `/Volumes/volume1/nxc13_backup_2026-09-23/`: run 1,841개 전부. 단 **`tbt_events.jsonl`(토큰별 도착 시각)과
    `agent_logs`는 빠져 있다.**
  - Lustre `/NHNHOME/storage/home_backup_2026-08-28/`: `results_priority/`(2026-08-28 백업, 1,296개 — **그 날짜 뒤의 EXP-108~140은
    여기 없다**), `results_archive_2026-10-05/`(tbt·agent_logs, zstd), `tbt_archive_2026-09-10/`(tbt 140개).
  - Lustre `/NHNHOME/share/nxclab_backup_1024/`(2026-10-24): 리비전 실험 EXP-141·142·143의 run 31개 전부(tbt·agent 로그 포함),
    그 run들의 대시보드 스케줄러 기록, Figure 1 입력 CSV. 파일 수·바이트·주요 파일 md5를 원본과 대조했다(`MANIFEST.txt`).
  - 근거: `archive/llumnix_reproduce/ms_dev/scripts/clean_backup_scripts/README.md` §1.
- **값만 필요하면 run이 필요 없다**: `paper_figures/*.csv`가 그려진 값 전부다(그림 11 시계열과 그림 1 제외).
- **그림 스크립트를 그대로 다시 돌리려면** ladder95 판정 캐시 `results/aggregate_analysis/ladder95/`(와 `ladder95_halved/`)가
  필요한데 **이 기계에 없다.** 맥 SSD의 사본에서 복원하거나, tbt를 Lustre에서 풀어 `deadline_ladder_attainment.py`로 다시 채점한다.
  다른 규칙이나 다른 SLO 배수로 다시 채점할 때도 tbt가 필요하다.

| 그림·표 | 필요한 run (결과 디렉토리 이름 패턴) | tbt 필요 |
|---|---|---|
| 그림 1 | `*exp109r2_*_shift` 다섯 arm (스크립트 없음) | 판정 캐시가 없으면 예 |
| 표 1 | EXP-53 15 req/s 네 arm, 각 1 run (`*exp53r*_rpm_900`) | 아니오 |
| 그림 3 | run 불필요. `traces/azure/plots/_minute_{conv,code}2024.csv`, `traces/dynamic/canonical/dyn60_azure4d.plan.json` | 아니오 |
| 그림 4 | `260831_2128_exp109r1_llmdslot75_shift`, `260831_2232_exp109r1_polyservept75_shift` (+ `scheduler_dispatch.log` 기반 클래스 구성 표) | 달성률 선에 판정 캐시 |
| 그림 5 | `260831_2346_exp109r1_slot75_shift` (엔진 8002 Prometheus) | 달성률 선에 판정 캐시 |
| 그림 6 | `*exp108r[12]_*_rpm_600` 여덟 run | 아니오 |
| 그림 11·12 | `*exp109r[12]_*_shift`, `*exp113r[12]_*_shiftq`, `*exp126h62r[12]_*_shift62` (각 10 run) | 판정 캐시 |
| 그림 13 | `*exp109r[12]_*_shift` 10 run | 판정 캐시 |
| 그림 14 | `*exp108r[12]_*_t75*_rpm_*` 64 run, EXP-110 llm-d 10 req/s 반복 3·5, `*exp77r[12]_vllmcache_m1_rpm_*` 15 run | 판정 캐시 (`/home/nxclab/handover/motivation_4panel_t75_withfs_col/`에 채점된 표가 있어 이 그림은 바로 그릴 수 있다) |
| 그림 15 | `*exp131[ehj]r[12]_fsv3t75h*_rpm_2100` 12 run, `*exp108r[12]_fsv3capgnofrct75_t75_rpm_2100` 2 run, `*exp136qr[12]_*_rpm_1344` 14 run | 아니오(평균 규칙) |
| 그림 16 | `*exp109r[12]_{fsv3capgnofrct75,llmdslot75,polyservept75}_shift`, `260914_0539_exp138r1_noaffnocaphour_shift` | 달성률에 판정 캐시 |
| 그림 17 | `260831_2015_exp109r1_fsv3capgnofrct75_shift`, `260914_0539_exp138r1_noaffnocaphour_shift` | 아니오 |
| 그림 18 | `*exp139k*r[12]_*` 22 run, `*exp108r[12]_*_rpm_2100` 8 run | 아니오(평균 규칙) |

---

## 10. 리비전 실험 — 8B 함대(Llama-3.1-8B × 8, TP=1)의 표준 budget 한 시간 trace (EXP-170~174, 2026-11-20~22)

**이 절은 제출본의 수치가 아니라 리비전에서 새로 잰 수치다.** 제출본의 8B 결과(§4.8 (c), EXP-126)는 **모든 budget을 절반으로** 둔
것이고, 이 절은 **표준 budget**(chat 5 s / 50 ms, deepresearch 10 s / 100 ms, swe 7 s / 75 ms)이다. 채점 규칙도 판정 파일도 다르므로
§4.8 (c)의 값과 이 절의 값을 한 표에 놓지 않는다. 작성 2026-11-23, 값은 대시보드 API(`/api/runs/<run>`, analysis_scripts의 ladder95
함수를 그대로 부른다)에서 run마다 읽었다.

**공통 조건**: 한 시간 trace `shift62`(`dyn60_shift_m2Am1B_b1045_x620.csv`, 70B용 trace를 6.20배로 늘린 것, 채점되는 도착 약 608,000건),
부하 생성 프로세스 36개, 프로파일 `llama31-8b-b200-tp1`, 채점 ladder95(`FS_SWE_TBT_MS=75 FS_SWE_TTFT_S=7`). 구성 이름:
**v0.6** = FluidServe v0.6(arm `fsg10dl`), **PolyServe**(arm `polyservept75`), **후보 3** = v0.6에서 클래스별 인스턴스 상한을 끄고 인스턴스별
KV 가격 판정을 더한 것(arm `fsxc3`, EXP-172; `project/versions/`의 "v0.6-후보3"과는 다른 구성이다), **B+C2** = v0.6에 KV 유입 속도
제한과 Little의 법칙으로 낸 첫 토큰 시간 추정을 더한 것(arm `fsxbc2`, EXP-173).

**gateway가 두 가지다 — 섞어 읽지 않는다.** 2026-11-22 이전의 gateway(`05745270`)는 scheduler를 호출할 때마다 새 연결을 열어서, 8B 함대의
도착률에서는 임시 포트가 고갈되면 호출이 실패하고 그 요청을 admission 판정 없이 round-robin으로 인스턴스에 보냈다(`traps.md` 함정 G).
그렇게 들어간 요청의 비율은 옛 gateway의 PolyServe가 받아들인 요청의 7~10 %, KV를 조이는 후보들이 20~54 %, v0.6이 4건 수준이다(EXP-174 기록의 값). 고친
gateway(`3590c1af`, 연결 재사용, counter `gateway_scheduling_fallback_total`)의 여섯 run은 전부 0건이다. **옛 gateway의 PolyServe와 후보 3
값은 인용하지 않는다**(아래 10.3에 값과 이유를 남긴다). v0.6은 대체 배치가 사실상 없었으므로 옛 gateway의 2회도 유효하다.

### 10.1 새 gateway, 같은 체인 (EXP-174, 2026-11-21~22, 여섯 run 모두 대체 배치 0건)

run: PolyServe r1 `261121_2246_exp174hr1_polyservept75_shift62`, r2 `261122_0242_exp174hr2_polyservept75_shift62`; 후보 3 r1
`261122_0001_exp174hr1_fsxc3_shift62`, r2 `261122_0358_exp174hr2_fsxc3_shift62`; B+C2 `261122_0122_exp174hr1_fsxbc2_shift62`; v0.6
`261122_0518_exp174hr1_fsg10dl_shift62`. scheduler 바이너리: v0.6·PolyServe `7dc2355c`, 후보 3 `5d52124e`, B+C2 `956149dc`.
클래스 행은 모든 도착 / admitted / 거절률(%)이다. 2회인 구성은 r1 / r2 (평균).

| 지표 | v0.6 (1회) | PolyServe (2회) | 후보 3 (2회) | B+C2 (1회) |
|---|---|---|---|---|
| 채점된 도착 수 | 608,311 | 608,961 / 609,126 | 608,156 / 608,062 | 608,370 |
| 모든 도착 | 63.53 | 77.77 / 78.12 (**77.95**) | 83.60 / 84.28 (**83.94**) | 66.09 |
| admitted | 96.56 | 99.07 / 99.18 (99.13) | 95.80 / 96.00 (95.90) | 99.40 |
| 거절률 % | 34.04 | 21.43 / 21.14 (21.29) | 12.53 / 12.04 (12.29) | 33.38 |
| token goodput tok/s | 68,535 | 74,194 / 74,257 (74,226) | 81,663 / 82,096 (81,880) | 68,806 |
| 엔진이 만든 토큰 전체 tok/s | 69,501 | 74,247 / 74,304 (74,276) | 82,946 / 83,406 (83,176) | 68,903 |
| chat | 63.67 / 96.22 / 33.74 | 85.99 / 98.79 / 12.90 (평균) | 89.76 / 94.66 / 5.06 (평균) | 66.64 / 99.09 / 32.68 |
| deepresearch | 72.76 / 97.79 / 25.12 | 52.52 / 100.00 / 47.35 (평균) | 62.98 / 99.20 / 36.18 (평균) | 69.12 / 100.00 / 30.53 |
| swe | 47.64 / 95.76 / 50.18 | 79.49 / 100.00 / 20.51 (평균) | 89.27 / 98.64 / 9.39 (평균) | 58.35 / 99.99 / 41.59 |
| preemption 횟수 (엔진 counter 합, 같은 체인 안에서만 비교) | 52,335 | 0 / 0 | 51,375 / 51,236 | 10,126 |
| KV 사용률 평균 | 0.815 | 0.496 / 0.495 | 0.803 / 0.797 | 0.797 |

지표별 판정(같은 체인, 문턱 = max(모든 도착·거절률·클래스별 모든 도착 4점 / admitted 1점 / goodput 5 %, 두 구성 각각의 반복 범위)):

- **PolyServe − v0.6**: 모든 도착 **+14.42**, admitted **+2.57**, 거절률 **−12.75**, goodput **+8.3 %** — 전부 다르다. 클래스별(모든 도착 /
  admitted / 거절률): chat +22.32 / +2.57 / −20.84, deepresearch **−20.24** / +2.21 / +22.23, swe +31.85 / +4.24 / −29.67. v0.6이 나은 지표는
  deepresearch 모든 도착 하나다.
- **후보 3 − v0.6**: 모든 도착 **+20.41**, admitted −0.66(차이 없음), 거절률 **−21.75**, goodput **+19.5 %**. chat +26.09 / −1.56 / −28.68,
  deepresearch −9.78 / +1.41 / +11.06, swe +41.63 / +2.88 / −40.79.
- **후보 3 − PolyServe**(각 2회): 모든 도착 **+5.99**, admitted **−3.23**, 거절률 **−9.00**, goodput **+10.3 %**, 엔진이 만든 토큰 전체
  **+12.0 %**. chat +3.77(차이 없음) / **−4.13** / **−7.84**, deepresearch **+10.46** / −0.80(차이 없음) / **−11.17**, swe **+9.78** / **−1.36** / **−11.12**.
- **B+C2 − v0.6**(각 1회): 모든 도착 +2.56(차이 없음), admitted **+2.84**, 거절률 −0.66(차이 없음), goodput +0.4 %(차이 없음).

**같이 적어야 하는 한계**: v0.6과 B+C2는 이 체인에서 **1회**다. v0.6이 들어간 판정은 차이가 문턱의 3배 이상이라는 크기와, 아래 10.2의
옛 gateway 2회가 같은 값이라는 사실에 기대고 있다. B+C2는 1회뿐이므로 "admitted가 오른다" 이외의 판정은 반복이 필요하다. 후보 3의
admitted 95.90은 PolyServe(99.13)보다 낮다 — 받아들인 요청 가운데 SLO를 어기는 비율이 더 높다는 뜻이고, preemption이 run당 약 51,000회
남아 있는 것과 같이 적는다. deepresearch는 어느 구성에서도 한 클래스만 불리하게 거절된다(PolyServe 47.35 %, 후보 3 36.18 %) — 요청을
클래스와 무관하게 같은 가치로 세기 때문에 KV를 오래·많이 차지하는 요청이 먼저 거절된다.

### 10.2 v0.6, 옛 gateway 2회 대 새 gateway 1회 (gateway 수정이 v0.6을 바꾸는가)

옛 gateway run(EXP-170, 2026-11-20~21): r1 `261120_0230_exp170hr1_fsg10dl_shift62`, r2 `261120_0603_exp170hr2_fsg10dl_shift62`.

| 지표 | 옛 gateway r1 / r2 (평균) | 새 gateway (1회) | 차이 | 세션 간 문턱 |
|---|---|---|---|---|
| 모든 도착 | 64.71 / 63.03 (63.87) | 63.53 | −0.34 | 4.6 |
| admitted | 96.48 / 97.03 (96.76) | 96.56 | −0.20 | 1 |
| 거절률 % | 32.76 / 34.90 (33.83) | 34.04 | +0.21 | 4.6 |
| token goodput tok/s | 69,338 / 68,225 (68,782) | 68,535 | −0.4 % | 5 % |
| 엔진이 만든 토큰 전체 tok/s | 70,241 / 68,976 (69,609) | 69,501 | −0.2 % | 5 % |
| chat | 65.48 / 96.19 / 31.82, 62.74 / 97.16 / 35.35 | 63.67 / 96.22 / 33.74 | 평균 대비 −0.44 / −0.46 / +0.15 | 4.6 / 1 / 4.6 |
| deepresearch | 71.92 / 97.76 / 26.00, 73.11 / 97.80 / 24.82 | 72.76 / 97.79 / 25.12 | +0.24 / +0.01 / −0.29 | 4.6 / 1 / 4.6 |
| swe | 48.99 / 95.38 / 48.57, 47.91 / 94.35 / 49.18 | 47.64 / 95.76 / 50.18 | −0.81 / +0.89 / +1.30 | 4.6 / max(1, 1.03) / 4.6 |
| preemption 횟수 (세션이 달라 비교하지 않는다) | 53,491 / 53,724 | 52,335 | — | — |
| KV 사용률 평균 | 0.814 / 0.817 | 0.815 | — | — |

**판정: 어느 지표도 다르지 않다.** 따라서 표준 budget의 8B 함대에서 v0.6이 PolyServe에 지는 것은 gateway의 대체 배치가 만든 측정 결함이
아니다. v0.6의 8B 값은 세 run(옛 2회 + 새 1회)이 같은 값을 준다: 모든 도착 63.0~64.7, admitted 96.5~97.0, 거절률 32.8~34.9 %.

### 10.3 인용하지 않는 값 — 옛 gateway의 PolyServe와 후보 3

기록으로만 남긴다. 받아들인 요청의 일부가 admission 판정 없이 들어갔으므로 그 정책의 값이 아니다.

| 구성 | run | 모든 도착 | admitted | 거절률 % | goodput tok/s | 대체 배치 |
|---|---|---|---|---|---|---|
| PolyServe, 옛 gateway (EXP-170) | `261120_0341_exp170hr1_polyservept75_shift62`, `261120_0452_exp170hr2_polyservept75_shift62` | 72.81 / 74.15 (73.48) | 95.91 / 96.44 (96.18) | 24.00 / 23.03 (23.52) | 72,238 / 72,921 (72,580) | 받아들인 요청의 7~10 % |
| 후보 3, 옛 gateway (EXP-172) | `261120_1159_exp172hr1_fsxc3_shift62`, `261120_1724_exp172hr2_fsxc3_shift62`, `261120_2120_exp172hr3_fsxc3_shift62` | 72.50 / 81.63 / 73.87 (76.00, 범위 9.13) | 91.50 / 96.23 / 93.43 (93.72) | 20.69 / 14.96 / 20.91 (18.85) | 74,394 / 79,490 / 74,749 (76,211) | 20~54 %(KV를 조이는 후보들 전체의 범위) |

- 새 gateway에서 PolyServe는 모든 도착이 73.48 → 77.95, admitted가 96.18 → 99.13으로 **올랐다**. 옛 값이 PolyServe를 낮게 잡고 있었으므로,
  EXP-170의 "v0.6이 9.61점 진다"는 새 gateway 기준으로 **14.42점**이다.
- 후보 3의 반복 범위는 9.13점(옛 gateway, 3회) → 0.68점(새 gateway, 2회)이다. 옛 편차는 대체 배치 비율이 run마다 달랐기 때문이다.
- EXP-172·173의 다른 후보들(인스턴스 상한만 끈 것, preemption에 반응하는 AIMD KV 창, KV 유입 속도 제한 단독 등)의 값도 전부 옛 gateway에서
  잰 것이라 이 절에 옮기지 않았다. 필요하면 새 gateway에서 다시 잰 뒤에 적는다. 기록은 `EXP-172_8b-fleet-candidates.md`,
  `EXP-173_flow-concept.md`.

### 10.4 근거 파일과 데이터 위치

- 실험 기록(판정 규칙은 실행 전에 적음): `Agent_applications/agent_motivation_experiment/experiments/EXP-170_8instance-standard-budget.md`,
  `EXP-172_8b-fleet-candidates.md`, `EXP-173_flow-concept.md`, `EXP-174_gateway-connection-reuse-remeasure.md`.
- run 디렉토리: `Agent_applications/agent_motivation_experiment/results/<run>`(8B 한 시간 run은 하나에 34~67 GB이고 일부는 `/NHNHOME`으로
  옮기고 symlink를 두었다). gateway counter와 gateway 로그는 `/home/nxclab/scratch/exp174/gwmetrics_*`, `gwlog_*`.
- 70B에서 후보 3과 PolyServe를 새 gateway로 잰 실험(EXP-175)은 chain이 2026-11-23 07:27에 끝났고 그 값은 §11에 있다.

---

## 11. 리비전 실험 — 70B 함대(Llama-3.1-70B × 4, TP=2)의 섞인 한 시간 trace, 새 gateway (EXP-175, 2026-11-22~23)

**이 절도 제출본의 수치가 아니라 리비전에서 새로 잰 수치다.** 물은 것: 8B 함대에서 PolyServe를 앞선 후보 3(§10.1)이 제출 논문의 70B 함대에서도
앞서는가, 그리고 후보 3이 v0.6에서 바꾼 두 가지 가운데 어느 것이 70B의 값을 움직이는가. 작성 2026-11-23, 값은 대시보드 API(`/api/runs/<run>`)에서
run마다 읽었고 평균·차이는 반올림 전 값으로 계산했다(실험 기록의 표와 0.01 다른 칸이 있다).

**공통 조건**: 한 시간 trace `shift`(`dyn60_shift_m2Am1B_b1045.csv`, 그림 11~13과 같은 trace, 채점되는 도착 약 98,000건), 부하 생성 프로세스 12개,
채점 ladder95(`FS_SWE_TBT_MS=75 FS_SWE_TTFT_S=7`), gateway는 scheduler 연결을 재사용하는 바이너리 `3590c1af`(§10의 "새 gateway"). 여섯 run 전부 gateway의
대체 배치 counter(`gateway_scheduling_fallback_total`)가 0건이고 엔진 4대가 끝까지 지표를 보고했다. 구성 이름: **PolyServe**(arm `polyservept75`,
tier 표 `50:428,75:494,100:985`, scheduler `7dc2355c`), **v0.6**(arm `fsg10dl`, **이번 chain에서 돌리지 않았다** — EXP-161의 2026-11-16 기록 2회, 옛 gateway),
**cap만 끈 것**(arm `fsxnocap` = v0.6에서 class instance cap, 즉 클래스마다 그 클래스의 요청을 받을 수 있는 인스턴스 수를 제한하는 규칙만 끈 것,
scheduler `7dc2355c`), **후보 3**(arm `fsxc3` = v0.6에서 class instance cap을 끄고 인스턴스별 KV 가격 판정을 더한 것, scheduler `5d52124e`).

run: PolyServe r1 `261122_0648_exp175hr1_polyservept75_shift`, r2 `261122_1040_exp175hr2_polyservept75_shift`; 후보 3 r1
`261122_0803_exp175hr1_fsxc3_shift`, r2 `261122_0917_exp175hr2_fsxc3_shift`; cap만 끈 것 r1 `261122_1153_exp175hr1_fsxnocap_shift`, r2
`261122_1307_exp175hr2_fsxnocap_shift`; v0.6(기록) r1 `261116_1027_exp161hr1_fsg10dl_shift`, r2 `261116_1140_exp161hr2_fsg10dl_shift`.

### 11.1 값 (각 2회, r1 / r2 (평균))

클래스 행은 모든 도착 / admitted / 거절률(%)의 2회 평균이다.

| 지표 | PolyServe (이번 chain) | v0.6 (EXP-161 기록, 다른 세션) | cap만 끈 것 (이번 chain) | 후보 3 (이번 chain) |
|---|---|---|---|---|
| 채점된 도착 수 | 97,999 / 98,007 | 97,964 / 97,968 | 97,966 / 97,975 | 97,968 / 98,003 |
| 모든 도착 | 53.84 / 53.76 (**53.80**) | 80.78 / 80.60 (**80.69**) | 80.69 / 81.47 (**81.08**) | 82.07 / 83.16 (**82.62**) |
| admitted | 65.83 / 65.60 (65.71) | 99.92 / 99.87 (99.90) | 99.92 / 99.93 (99.93) | 99.93 / 99.94 (99.94) |
| 거절률 % | 18.01 / 17.85 (17.93) | 18.94 / 19.07 (19.00) | 19.02 / 18.25 (18.64) | 17.65 / 16.59 (17.12) |
| token goodput tok/s | 8,666 / 8,682 (8,674) | 11,767 / 11,760 (11,763) | 11,742 / 11,844 (11,793) | 11,936 / 11,964 (11,950) |
| 엔진이 만든 토큰 전체 tok/s | 11,101 / 11,142 (11,121) | 11,772 / 11,769 (11,770) | 11,751 / 11,849 (11,800) | 11,939 / 11,969 (11,954) |
| chat | 52.01 / 54.96 / 5.23 | 85.43 / 99.99 / 14.51 | 86.24 / 99.99 / 13.68 | 88.43 / 99.99 / 11.49 |
| deepresearch | 42.92 / 98.78 / 56.29 | 69.19 / 99.86 / 30.03 | 67.92 / 99.98 / 31.40 | 67.20 / 99.97 / 32.20 |
| swe | 80.68 / 99.38 / 18.75 | 75.90 / 99.42 / 23.54 | 76.84 / 99.50 / 22.67 | 78.88 / 99.59 / 20.68 |
| preemption 횟수 (엔진 counter 합, 같은 chain 안에서만 비교) | 0 / 0 | 1,612 / 1,728 | 1,596 / 1,303 | 1,227 / 813 |
| KV 사용률 평균 / p90 | 0.42 / 0.61, 0.42 / 0.60 | 0.57 / 0.99 | 0.53 / 0.99, 0.53 / 0.99 | 0.54 / 0.99, 0.51 / 0.97 |

클래스별 값의 run별 원값과 반복 범위는 `EXP-175_candidate3-on-70b.md` §5의 run별 표에 있다.

### 11.2 지표별 판정

같은 chain의 문턱 = max(모든 도착·거절률·클래스별 모든 도착 4점 / admitted·클래스별 admitted 1점 / goodput 5 %, 두 구성 각각의 반복 범위).
세션이 다른 비교(v0.6 기록, EXP-168 기록)의 문턱은 4점 자리가 4.6점이다. 클래스별 차이는 모든 도착 / admitted / 거절률 순서다.

- **측정 경로 확인 — 이번 chain의 PolyServe − EXP-168의 PolyServe(2026-11-19, 옛 gateway, 2회: 모든 도착 53.71, admitted 65.58, 거절률 17.89 %,
  goodput 8,653 tok/s)**: 모든 도착 +0.10, admitted +0.13, 거절률 +0.04, goodput +0.25 %, chat +0.16 / +0.20 / +0.10, deepresearch −0.04 / −0.39 / −0.11,
  swe +0.02 / +0.02 / +0.01 — **어느 지표도 다르지 않다.** 70B에서는 gateway를 바꾼 것이 PolyServe의 값을 바꾸지 않았고, 옛 gateway로 잰 70B 기록과
  이번 chain을 세션 간 문턱으로 비교할 수 있다.
- **후보 3 − PolyServe(같은 chain)**: 모든 도착 **+28.81**, admitted **+34.23**, goodput **+37.8 %**, 엔진이 만든 토큰 전체 **+7.5 %**,
  chat **+36.41** / **+45.03** / **+6.26**(후보 3이 chat을 더 많이 거절한다), deepresearch **+24.28** / **+1.19** / **−24.10** — 다르다. 전체 거절률 −0.82,
  swe −1.80 / +0.22 / +1.93 — 차이 없음. preemption은 후보 3에만 있다(run당 1,227·813회 대 0회).
- **후보 3 − v0.6(기록, 세션 간)**: 모든 도착 +1.92, admitted +0.04, 거절률 −1.89, goodput +1.6 %, chat +3.00 / 0.00 / −3.02, deepresearch
  −1.99 / +0.11 / +2.16, swe +2.99 / +0.17 / −2.87 — **어느 지표도 다르지 않다.**
- **cap만 끈 것 − v0.6(기록, 세션 간) = class instance cap을 끈 효과**: 모든 도착 +0.38, admitted +0.03, 거절률 −0.37, goodput +0.25 %,
  chat +0.82 / 0.00 / −0.83, deepresearch −1.27 / +0.12 / +1.37, swe +0.95 / +0.09 / −0.87 — **어느 지표도 다르지 않다.**
- **후보 3 − cap만 끈 것(같은 chain) = KV 가격의 효과**: 모든 도착 +1.54, admitted +0.01, 거절률 −1.52, goodput +1.3 %, chat +2.18 / 0.00 / −2.19,
  deepresearch −0.72 / 0.00 / +0.80, swe +2.04 / +0.09 / −2.00 — **어느 지표도 다르지 않다.** preemption은 후보 3 쪽이 두 run 모두 적지만(평균 1,020회 대
  1,450회) 차이 430회가 후보 3의 반복 범위 414회와 같은 크기이고 실행 전에 문턱을 정하지 않았으므로 판정하지 않는다.

### 11.3 같이 적어야 하는 한계와 읽는 법

- **후보 3이 70B에서 PolyServe를 앞서는 것은 v0.6이 이미 가진 차이다.** v0.6(기록)은 이번 chain의 PolyServe보다 모든 도착이 26.89점, cap만 끈 것은
  27.28점, 후보 3은 28.81점 높다. 세 FluidServe 구성은 서로 어느 지표에서도 다르지 않으므로, **"후보 3이 70B에서 v0.6보다 좋다"고 쓰지 않는다.**
  쓸 수 있는 문장은 "후보 3은 70B에서 v0.6과 측정 편차 안에서 같은 값을 낸다"이다.
- **KV 가격은 70B에서 결정을 거의 바꾸지 않는다.** 가격 조건이 유일하게 실패한 조건이었던 (routing 시도, 후보 인스턴스) 평가가 후보 3의 두 run에서
  739회·511회(전부 deepresearch)이고, 같은 run에서 token 간격 조건이 유일했던 평가는 49,522회·43,772회다. 이 횟수는 요청 수가 아니라 평가 횟수다
  (대기 중인 요청은 다시 평가될 때마다 또 세어진다).
- 모든 구성이 **2회**이고, trace 하나(`shift`)·모델 하나(70B)다. v0.6은 다른 세션·옛 gateway의 기록이며, 측정 경로가 같다는 것은 PolyServe로만 확인했다.
  "차이 없음"은 문턱(세션 간 4.6점, 같은 chain 4점) 안이라는 뜻이고, 1~3점의 차이가 실제로 있는지는 이 반복 수로 가릴 수 없다.
- 8B 함대의 같은 구성 값은 §10.1이다(후보 3이 PolyServe보다 모든 도착 +5.99점, admitted는 3.23점 낮다). 두 함대의 trace와 도착 수가 다르므로 §10과
  이 절의 값을 한 표에 놓지 않는다.
- 근거 파일: `Agent_applications/agent_motivation_experiment/experiments/EXP-175_candidate3-on-70b.md`(판정 규칙과 예측은 실행 전에 적음), EXP-161의 v0.6은
  `EXP-161_*.md`, EXP-168의 PolyServe는 `EXP-168_*.md`. gateway counter와 로그는 `/home/nxclab/scratch/exp175/gwmetrics_*`, `gwlog_*`.

---

## 12. 리비전 실험 — 8B 함대, 논문의 절반 budget과 더 빡빡한 budget, 새 gateway (EXP-176, 2026-11-23~24)

**이 절은 제출본의 수치가 아니라 리비전에서 새로 잰 수치다.** 물은 것: 제출 논문의 8B 조건(모든 budget 절반, 그림 11·12 (c)의 EXP-126)에서 v0.6과
후보 3이 PolyServe를 앞서는가. EXP-126 PolyServe가 tier 표 결함으로 돌았다는 것은 §11 다음의 항목 12(위 "같이 적어야 하는 한계" 목록)에 적었다.
작성 2026-11-23, 값은 `/home/nxclab/scratch/exp176/score.py`(대시보드의 채점 함수를 절반 budget 환경으로 부른 것)로 냈다. **대시보드 점수는 표준 budget이라
이 run들에 쓰지 않는다.**

**공통 조건**: Llama-3.1-8B × 8(TP=1), trace `shift62`(도착 약 609,000건), 부하 생성 36 프로세스, gateway `3590c1af`(여섯 run 모두 대체 배치 0건), 채점
ladder95 at chat 2.5 s / 25 ms, deepresearch 5 s / 50 ms, swe 3.5 s / 38 ms(`FS_CHAT_TTFT_S=2.5 FS_DR_TTFT_S=5 FS_SWE_TTFT_S=3.5 FS_CHAT_TBT_MS=25
FS_DR_TBT_MS=50 FS_SWE_TBT_MS=38`). FluidServe 계열은 `--fluidserve-class-budgets 25:decode:38,50:decode:25,100:decode:50`, PolyServe는 tier 표
`25:403,38:464,50:1094`(기동 인자로 확인). scheduler: PolyServe·v0.6 `7dc2355c`, 후보 3 `5d52124e`. 이 budget의 값은 표준 budget(§10)·더 빡빡한 budget과 한 표에 놓지 않는다.

run: PolyServe `261122_1804_exp176hr1_polyservept75_shift62h`, `261122_2150_exp176hr2_polyservept75_shift62h`; 후보 3 `261122_1919_exp176hr1_fsxc3_shift62h`,
`261122_2305_exp176hr2_fsxc3_shift62h`; v0.6 `261122_2039_exp176hr1_fsg10dl_shift62h`, `261123_0025_exp176hr2_fsg10dl_shift62h`.

### 12.1 값 (각 2회, r1 / r2 (평균))

클래스 행은 모든 도착 / admitted / 거절률(%)의 2회 평균.

| 지표 | PolyServe | v0.6 | 후보 3 |
|---|---|---|---|
| 모든 도착 | 74.07 / 75.70 (**74.88**) | 75.94 / 74.95 (**75.45**) | 76.92 / 74.08 (**75.50**) |
| admitted | 97.03 / 96.65 (96.84) | 99.38 / 99.19 (99.29) | 99.73 / 99.55 (99.64) |
| 거절률 % | 23.61 / 21.62 (22.62) | 23.48 / 24.33 (23.90) | 22.76 / 25.48 (24.12) |
| token goodput tok/s | 69,451 / 70,421 (69,936) | 75,931 / 75,297 (75,614) | 76,376 / 74,961 (75,668) |
| 엔진이 만든 토큰 전체 tok/s | 71,010 / 72,398 (71,704) | 76,213 / 75,666 (75,940) | 76,635 / 75,305 (75,970) |
| request goodput r/s (ladder95로 성공한 요청 ÷ 채점 구간) | 125.82 / 128.65 (127.23) | 129.02 / 127.33 (128.17) | 130.65 / 125.84 (128.24) |
| chat | 81.34 / 95.75 / 15.02 | 78.60 / 99.86 / 21.27 | 77.43 / 99.79 / 22.40 |
| deepresearch | 45.89 / 99.92 / 53.95 | 67.38 / 97.34 / 30.40 | 69.58 / 99.44 / 29.65 |
| swe | 90.24 / 99.40 / 9.21 | 72.90 / 99.22 / 26.47 | 75.62 / 99.15 / 23.69 |
| preemption (같은 chain 안에서만 비교) | 0 / 0 | 10,284 / 12,213 | 7,239 / 9,440 |
| KV 사용률 평균 | 0.438 / 0.443 | 0.602 / 0.622 | 0.595 / 0.623 |

### 12.2 지표별 판정 (같은 chain, 문턱 = max(4점 / admitted 1점 / goodput 5 %, 두 구성의 반복 범위))

- **v0.6 − PolyServe**: 모든 도착 +0.56, 거절률 +1.29, request goodput +0.7 % — 차이 없음. admitted **+2.44**, token goodput **+8.1 %**, 엔진 출력 **+5.9 %** — 다르다
  (v0.6이 높다). chat −2.74(같음) / **+4.11** / **+6.25**, deepresearch **+21.49** / **−2.58** / **−23.56**, swe **−17.33** / −0.19(같음) / **+17.26**.
- **후보 3 − PolyServe**: 모든 도착 +0.62, 거절률 +1.50, request goodput +0.8 % — 차이 없음. admitted **+2.79**, token goodput **+8.2 %**, 엔진 출력 **+5.95 %** — 다르다.
  chat −3.91(같음) / **+4.04** / **+7.38**, deepresearch **+23.69** / −0.48(같음) / **−24.30**, swe **−14.62** / −0.25(같음) / **+14.48**.
- **후보 3 − v0.6**: deepresearch admitted **+2.10**(후보 3이 높다)만 다르고 나머지 열네 지표는 차이 없음(모든 도착 +0.06). preemption은 후보 3이 두 반복 모두 적다(평균
  8,340 대 11,249, 문턱 없음).

### 12.3 같이 적어야 하는 한계와 읽는 법

- **절반 budget에서 FluidServe는 PolyServe보다 끝까지 처리한 요청 수가 많지 않다.** 논문의 "8B에서 PolyServe 대비 1.33배"(request goodput)는 tier 표 결함이
  있던 PolyServe(EXP-126: 거절률 36.8~37.2 %, 92.7 r/s) 위의 값이고, 결함 없이 잰 PolyServe(127.23 r/s)는 FluidServe(128.2 r/s)와 같다. 쓸 수 있는 문장은
  "같은 요청 수를 처리하면서 받은 요청의 마감을 더 지키고(admitted 99.3~99.6 대 96.8) 마감 안 토큰이 8 % 많다"이다.
- 두 정책은 다른 요청을 고른다: PolyServe는 deepresearch를 54 % 거절하고 swe를 91 % 처리, FluidServe는 세 클래스 거절률이 21~30 %.
- 각 구성 2회, trace 하나. EXP-126과의 차이가 tier 표 결함 하나로 전부 설명되는지는 EXP-126 run이 이 기계에 없어 확인하지 못했다.
- 근거 파일: `Agent_applications/agent_motivation_experiment/experiments/EXP-176_tighter-budgets-8b.md`(판정 규칙·예측은 실행 전에 적음).

### 12.4 더 빡빡한 budget (EXP-176 뒤 절반, 2026-11-23~24)

**채점 규칙이 12.1~12.3과 다르다**(chat 2.5 s / 15 ms, deepresearch 5 s / 35 ms, swe 3.5 s / 25 ms: `FS_CHAT_TBT_MS=15 FS_DR_TBT_MS=35 FS_SWE_TBT_MS=25`,
첫 토큰은 절반 budget과 같다). 이 값을 12.1의 표와 한 표에 놓지 않는다. 이 budget은 사용자가 정한 값이고 외부 근거가 없으므로 budget 민감도로만 쓴다. FluidServe 계열은
`--fluidserve-class-budgets 25:decode:25,50:decode:15,100:decode:35`, PolyServe tier 표 `15:403,25:464,35:1094`, PolyServe 워크로드는 새 파일
`mix_dyn60_shift_m2Am1B_b1045_x620_c15d35s25ftc2500d5000s3500fair.json`. 여섯 run 모두 gateway 대체 배치 0~1건.

run: PolyServe `261123_0136_exp176hr1_polyservept75_shift62t`, `261123_0533_exp176hr2_polyservept75_shift62t`; 후보 3 `261123_0301_exp176hr1_fsxc3_shift62t`,
`261123_0648_exp176hr2_fsxc3_shift62t`; v0.6 `261123_0422_exp176hr1_fsg10dl_shift62t`, `261123_0809_exp176hr2_fsg10dl_shift62t`.

| 지표 | PolyServe | v0.6 | 후보 3 |
|---|---|---|---|
| 모든 도착 | 64.35 / 64.91 (**64.63**) | 73.67 / 73.09 (**73.38**) | 74.17 / 73.11 (**73.64**) |
| admitted | 94.05 / 93.77 (93.91) | 99.93 / 99.91 (99.92) | 99.95 / 99.94 (99.95) |
| 거절률 % | 31.54 / 30.74 (31.14) | 26.20 / 26.76 (26.48) | 25.72 / 26.77 (26.24) |
| token goodput tok/s | 62,608 / 62,665 (62,637) | 74,184 / 74,185 (74,184) | 74,232 / 74,261 (74,246) |
| 엔진이 만든 토큰 전체 tok/s | 65,412 / 65,637 (65,524) | 74,251 / 74,283 (74,267) | 74,293 / 74,314 (74,303) |
| request goodput r/s | 109.29 / 110.27 (109.78) | 125.12 / 124.17 (124.64) | 125.94 / 124.21 (125.07) |
| chat | 67.94 / 91.71 / 25.91 | 74.39 / 99.98 / 25.59 | 74.56 / 99.98 / 25.43 |
| deepresearch | 47.75 / 99.63 / 51.97 | 71.01 / 99.73 / 28.45 | 70.47 / 99.84 / 29.07 |
| swe | 75.83 / 98.65 / 23.11 | 72.22 / 99.92 / 27.70 | 74.23 / 99.92 / 25.70 |
| preemption | 0 / 0 | 1,538 / 2,157 | 1,315 / 1,928 |
| KV 사용률 평균 | 0.278 / 0.321 | 0.449 / 0.469 | 0.443 / 0.467 |

지표별 판정(같은 chain, 문턱은 12.2와 같다):

- **v0.6 − PolyServe**: 모든 도착 **+8.75**, admitted **+6.01**, 거절률 **−4.66**, token goodput **+18.4 %**, 엔진 출력 **+13.3 %**, request goodput **+13.5 %** — 다르다.
  chat **+6.45** / **+8.27** / −0.32(같음), deepresearch **+23.26** / +0.10(같음) / **−23.52**, swe −3.61(같음) / **+1.27** / **+4.59**.
- **후보 3 − PolyServe**: 모든 도착 **+9.01**, admitted **+6.04**, 거절률 **−4.90**, token goodput **+18.5 %**, 엔진 출력 **+13.4 %**, request goodput **+13.9 %** — 다르다.
  chat **+6.62** / **+8.27** / −0.49(같음), deepresearch **+22.72** / +0.21(같음) / **−22.90**, swe −1.61(같음) / **+1.28** / +2.59(같음).
- **후보 3 − v0.6**: 열다섯 지표 모두 차이 없음(모든 도착 +0.26).

읽는 법: 이 budget에서 FluidServe 후보 하나가 불가가 된 이유는 거의 전부 토큰 간격 조건이다(조건 하나만 걸린 평가 약 180만 회, 메모리 3,600~5,200회).
절반 budget에서 같았던 두 정책이 여기서 갈리는 것은 PolyServe가 받은 chat의 8 %가 15 ms 마감을 놓치고(admitted 91.71) deepresearch를 절반 넘게 거절하기 때문이다.
**쓸 수 있는 문장: 8B 함대에서 토큰 간격 budget을 절반에서 더 줄이면 FluidServe와 PolyServe의 모든 도착 차이가 0에서 약 9점으로 커진다(각 2회, trace 하나).**

---

## 13. 리비전 실험 — 회계 일관성과 사용량 문턱 판정 (EXP-177·177b·178, 2026-11-24)

**이 절은 제출본의 수치가 아니라 리비전에서 새로 잰 수치다.** 물은 것: v0.6의 KV 넘침(받는 판정이 h step 동안의 유출을 미리 빼서 인스턴스가 상한보다 6~8 % 위에 머무는 것)을
고치면서 후보 3의 "요청 하나의 사용량으로 고르는" 효과를 유지할 수 있는가, 그리고 토큰 간격이 한계인 조건에서도 같은 원리가 처리량을 올리는가.
**용어**: 후보 3·A·T·D3의 λ·μ 장치는 **사용량 문턱 판정**이다 — 요청 하나가 일생 동안 쓸 자원량(KV × 시간 c = (prompt − prefix hit) × E[L] + E[L²]/2, GPU 시간
a = prefill 작업 + corr × (c_n × E[L] + c_kv × c) + corr × c0 × E[L] × (1 − B_q/B_min)⁺)이 인스턴스의 지금 문턱(1/λ, 1/μ)을 넘으면 그 인스턴스에서 받지 않는다.
문턱 변수는 부족도 u가 1을 넘는 동안 내려가고(λ ← λ·exp((u−1)Δt/H), H = h × step) 1 아래면 올라가 없어진다. 코드 식별자는 `--fluidserve-kv-price`.

| 구성 | 메모리 판정(4번) | 사용량 문턱 판정(5번) | 바이너리 |
|---|---|---|---|
| 후보 3 | v0.6과 같음(h step 끝점 예측 + 청구 ≤ min(capKv, 0.95 × pool 환산)) | KV 쪽, u = (물리 KV + 대기 prefill) ÷ pool — 넘쳤을 때만 켜짐 | `5d52124e` |
| D0 | 지금 논리 KV + 청구 ≤ min(capKv, capMem) | 후보 3과 같음 | `5d52124e` + `--fluidserve-mem-level-test` |
| A | 물리 KV + 대기 prefill + (prompt − prefix hit) ≤ pool (capKv 유지; h·z·0.95가 빠짐) | KV 쪽, u에 "메모리 판정 하나 때문에만 막혀 pend·거절된 요청들의 prompt"를 더함 | `1b89579b` (`--fluidserve-kv-price=stock`) |
| T | A와 같음 | GPU 시간 쪽만(KV 쪽 0), 부족도 = (step의 요청 작업 시간 + 토큰 간격 판정 때문에만 막힌 요청들의 step당 a) ÷ (판정선 − 고정 비용) | `58a6e641` (`=time`) |
| D3 | A와 같음 | 두 쪽 모두, λ × c + μ × a ≤ 1 | `1de94045` (`=dual`) |

공통: 클래스별 인스턴스 상한 끔, 토큰 간격 판정·처리 중 요청 보호·첫 토큰 마감은 v0.6과 같음, gateway `3590c1af`, 모든 run 대체 배치 0건. 비교 기준은 다른 세션의 기록이라 세션 간 문턱
(모든 도착·거절률·클래스별 모든 도착 max(4.6, 범위), admitted max(1, 범위), goodput max(5 %, 범위))으로 판정한다.

### 13.1 8B 표준 budget (`shift62`, 채점 ladder95 표준 budget)

| 지표 | D0 (1회) | **A (2회)** | T (1회) | **D3 (2회, EXP-178)** | 후보 3 (EXP-174, 2회) | PolyServe (EXP-174, 2회) |
|---|---|---|---|---|---|---|
| 모든 도착 | 70.85 | **88.41 / 88.64** | 76.47 | **88.83 / 89.53** | 83.94 | 77.95 |
| admitted | 99.83 | 99.68 / 99.75 | 99.86 | 98.79 / 99.28 | 95.90 | 99.13 |
| 거절률 | 28.90 % | 11.14 / 10.97 % | 23.27 % | 9.88 / 9.61 % | 12.29 % | 21.29 % |
| token goodput tok/s | 72,764 | 83,262 / 83,299 | 75,407 | 83,980 / 84,344 | 81,880 | 74,226 |
| chat 모든 도착 / admitted / 거절률 | 74.68 / 99.93 / 25.18 | 97.07 / 99.65 / 2.47 | 82.21 / 99.82 / 17.53 | 97.62 / 98.73 / 0.98 (평균) | 89.76 / 94.66 / 5.06 | 85.99 / 98.79 / 12.90 |
| deepresearch | 70.97 / 99.44 / 28.31 | 59.32 / 99.84 / 40.30 | 63.91 / 99.94 / 35.72 | 59.67 / 99.73 / 39.83 (평균) | 62.98 / 99.20 / 36.18 | 52.52 / 100.00 / 47.35 |
| swe | 51.46 / 99.94 / 48.47 | 93.75 / 99.94 / 6.13 | 68.35 / 100.00 / 31.59 | 95.44 / 99.88 / 4.35 (평균) | 89.27 / 98.64 / 9.39 | 79.49 / 100.00 / 20.51 |
| preemption | 15,168 | 4,577 / 3,901 | 3,642 | 4,449 / 4,565 | 약 51k | 0 |
| KV 사용률 평균 | 0.809 | 0.738 / 0.742 | 0.795 | 0.735 / 0.732 | 0.80 | 0.50 |

run: D0 `261123_0959_exp177hr1_fsxc3lvl_shift62`, A `261123_1114_exp177hr1_fsxstock_shift62`·`261123_1350_exp177hr2_fsxstock_shift62`, T `261123_1229_exp177hr1_fsxtime_shift62`,
D3 `261123_1907_exp178hr1_fsxdual_shift62`·`261123_2017_exp178hr2_fsxdual_shift62`.

- **A − PolyServe (2회 대 2회)**: 모든 도착 **+10.57**, 거절률 **−10.23**, goodput **+12.2 %**, 엔진 출력 **+12.2 %**, chat **+11.08 / −10.44**(모든 도착/거절률), deepresearch **+6.80 / −7.05**,
  swe **+14.27 / −14.38** — 다르다(A가 낫다). admitted와 클래스별 admitted는 차이 없음. **나쁜 지표가 없다.**
- **A − 후보 3**: admitted **+3.81**, chat 모든 도착 **+7.31**·admitted **+4.99**, swe admitted **+1.30** — 다르다. 모든 도착 +4.58(문턱 4.60 바로 아래), goodput +1.7 % 등 나머지는 차이 없음. preemption 약 51k → 약 4k.
- **D0**: 사전 규칙의 1회 탈락(후보 3보다 13.1점 낮음). 넘침을 끊자 부족도가 1을 넘지 않아 문턱이 생기지 않았고(문턱 판정 단독 거절 약 160만 → 1.7만), 거절이 도착 순서대로 떨어졌다.
- **T**: 사전 반증(A보다 11.9점 낮음) — 넘침이 없는 표준 budget에서 받는 결정을 막는 것은 KV(메모리 판정 단독 1,141만)라 KV 쪽 문턱이 필요하다.
- **D3 (2회)**: A와 열다섯 지표 모두 차이 없음(모든 도착 +0.66; r1의 chat admitted −1.27은 2회 평균 −0.92로 문턱 안). 후보 3 대비 모든 도착 **+5.24**·admitted **+3.13**·chat **+7.86 / +4.08**·swe **+6.17** — 다르다.
  PolyServe 대비 모든 도착 **+11.23**, goodput **+13.4 %**, 클래스별 모든 도착·거절률 모두 낫고 admitted는 같음 — 나쁜 지표 없음.

### 13.2 8B 절반 budget (채점 규칙이 다르다; 기준은 §12의 EXP-176 2회)

| 지표 | D3 (1회) | T (1회) | PolyServe | v0.6 | 후보 3 |
|---|---|---|---|---|---|
| 모든 도착 | **87.43** | **87.28** | 74.88 | 75.45 | 75.50 |
| admitted | 99.80 | 99.78 | 96.84 | 99.29 | 99.64 |
| 거절률 | 12.28 % | 12.40 % | 22.62 % | 23.90 % | 24.12 % |
| request goodput r/s | 148.53 | 148.24 | 127.23 | 128.17 | 128.24 |
| token goodput tok/s | 81,883 | 82,048 | 69,936 | 75,614 | 75,668 |
| chat | 96.76 / 99.78 / 3.00 | 96.24 / 99.83 / 3.57 | 81.34 / 95.75 / 15.02 | 78.60 / 99.86 / 21.27 | 77.43 / 99.79 / 22.40 |
| deepresearch | 58.05 / 99.86 / 41.60 | 59.33 / 99.82 / 40.25 | 45.89 / 99.92 / 53.95 | 67.38 / 97.34 / 30.40 | 69.58 / 99.44 / 29.65 |
| swe | 89.03 / 99.84 / 10.75 | 88.42 / 99.47 / 11.05 | 90.24 / 99.40 / 9.21 | 72.90 / 99.22 / 26.47 | 75.62 / 99.15 / 23.69 |
| preemption | 638 | 852 | 0 | 약 11k | 약 8k |

run: D3 `261123_1510_exp177bhr1_fsxdual_shift62h`, T `261123_1626_exp177bhr1_fsxtime_shift62h`(채점 `/home/nxclab/scratch/exp176/score.py`, 절반 budget 여섯 개).
- D3: 사전 기준 네 가지(≥ 78.9, deepresearch ≤ 60, swe ≥ 80, admitted ≥ 99) 모두 충족. PolyServe 대비 모든 도착 +12.55(1회 대 2회).
- T ≈ D3(같은 chain, 1회씩): 이 조건의 이득은 GPU 시간 쪽 문턱이 거의 전부 낸다.

### 13.3 70B (Llama-3.1-70B × 4 TP2, 표준 budget, 섞인 한 시간 trace `shift` 약 9.8만 도착, 부하 생성 12; EXP-178b)

D3 2회: `261123_2138_exp178bhr1_fsxdual_shift`, `261123_2248_exp178bhr2_fsxdual_shift`. 기준은 다른 세션 기록 2회씩: v0.6(EXP-161 `fsg10dl`), 후보 3·cap만 끈 것·PolyServe(EXP-175, §11).

| 지표 | D3 (r1 / r2) | v0.6 | 후보 3 | cap만 끈 것 | PolyServe |
|---|---|---|---|---|---|
| 모든 도착 | 84.82 / 84.33 | 80.78 / 80.60 | 82.07 / 83.16 | 80.69 / 81.47 | 53.84 / 53.76 |
| admitted | 99.97 / 99.95 | 99.92 / 99.87 | 99.93 / 99.94 | 99.92 / 99.93 | 65.83 / 65.60 |
| 거절률 % | 14.97 / 15.47 | 18.94 / 19.07 | 17.65 / 16.59 | 19.02 / 18.25 | 18.01 / 17.85 |
| token goodput tok/s | 11,722 / 11,641 | 11,767 / 11,760 | 11,936 / 11,964 | 11,742 / 11,844 | 8,666 / 8,682 |
| chat 모든 도착 / 거절률 | 96.67 / 96.57, 3.21 / 3.31 | 85.64 / 85.22, 14.30 / 14.71 | 87.17 / 89.69, 12.76 / 10.22 | 85.87 / 86.61, 14.05 / 13.31 | 52.18 / 51.84, 5.24 / 5.21 |
| deepresearch 모든 도착 / 거절률 | 52.52 / 51.74, 47.14 / 47.96 | 68.52 / 69.86, 30.71 / 29.35 | 68.63 / 65.77, 30.71 / 33.68 | 67.97 / 67.88, 31.36 / 31.44 | 42.72 / 43.11, 56.48 / 56.10 |
| swe 모든 도착 / 거절률 | 78.64 / 76.69, 21.18 / 23.16 | 76.63 / 75.16, 22.96 / 24.13 | 78.67 / 79.10, 20.82 / 20.53 | 75.66 / 78.03, 23.82 / 21.52 | 80.46 / 80.90, 18.97 / 18.52 |
| 클래스별 admitted (chat / dr / swe, 평균) | 99.97 / 99.99 / 99.89 | 99.99 / 99.86 / 99.42 | 99.99 / 99.97 / 99.59 | 99.99 / 99.98 / 99.50 | 54.96 / 98.78 / 99.38 |
| preemption | 38 / 32 | 1,612 / 1,728 | 1,227 / 813 | 1,596 / 1,303 | 0 / 0 |

- **D3 − v0.6**: 모든 도착 +3.88, admitted +0.06, 거절률 −3.79, token goodput −0.7 %, swe 세 지표 — **차이 없음**. chat 모든 도착 **+11.19**, chat 거절률 **−11.25** — 다르다(좋음).
  deepresearch 모든 도착 **−17.06**, 거절률 **+17.52** — 다르다(나쁨). 후보 3·cap만 끈 것과도 같은 모양(chat +8.2~+10.4, deepresearch −15.1~−15.8, 나머지 차이 없음).
- **D3 − PolyServe**: 모든 도착 +30.78, admitted +34.25, goodput +34.7 %, chat +44.60, deepresearch +9.21 / 거절률 −8.74 — 다르다(D3가 낫다). 거절률·swe는 차이 없음.
- 사전 반증(모든 도착 < 76.1 또는 admitted 1점 넘게 하락)에 해당하지 않지만, 예측("v0.6·후보 3과 어느 지표도 다르지 않거나 더 낫다")은 deepresearch에서 틀렸다.
  r1만으로 적었던 "v0.6 대비 +4.13"은 2회 평균 +3.88로 문턱 안이다.
- **읽는 법**: 70B에서는 KV가 한계가 아니다(메모리 판정 하나로 막힌 평가 약 2.5천, KV 사용률 평균 0.40). 일하는 것은 GPU 시간 쪽 문턱이고, 처리한 토큰 총량은 v0.6과 같으며
  그 토큰을 deepresearch 대신 chat에 썼다. 늘어난 요청 수는 세션 간 문턱보다 작다. 즉 70B에서 v0.61은 v0.6보다 나아지지 않았고, deepresearch를 17점 희생해 chat을 11점 올린 같은 처리량이다.
- capKv 비교(`pace_kv`)는 두 run 모두 혼자 막은 경우가 0이다(걸린 평가 19만~21만은 모두 다른 판정과 같이 걸렸다).

### 13.4 읽는 법과 한계

- **묶이는 자원에 따라 필요한 문턱이 다르다**: KV가 먼저 한계인 8B 표준에서는 KV 쪽(A ≫ T), 토큰 간격이 먼저 한계인 8B 절반에서는 GPU 시간 쪽(T ≈ D3). D3는 두 쪽을 같이 두어
  8B의 두 조건을 하나의 정책으로 덮는다(8B 표준 2회 89.18, 8B 절반 1회 87.43). 70B(2회 84.58)에서는 v0.6과 전체 지표가 같고 클래스 구성만 바뀐다(13.3).
- **오프라인 상한(EXP-177 에이전트 ④, Little의 법칙으로 계산)**: 8B 표준 90~94, 8B 절반 88~91. A·D3가 그 바로 아래다.
- **의도적으로 포기하는 것**: deepresearch(요청 하나당 KV × 시간·GPU 시간이 가장 큼)의 거절 약 40 %. 단 PolyServe보다는 deepresearch도 더 처리한다(표준 59.3 대 52.5, 절반 58.1 대 45.9, 70B 52.1 대 42.9). 70B에서는 이 거절이 v0.6보다 17.5점 많아 가장 크게 보인다.
  모든 요청의 가치를 1로 둔 선택(요청 수 목표)에서 나오는 결과이고, 논문에 목표로 명시해야 한다.
- 한계: D3·T 절반 budget과 D3 표준은 1회; 비교 기준은 다른 세션 기록; trace 한 계열; 70B에서 v0.6보다 나아지지 않음. 속도 판정(gate, 처리 중 요청 보호)에는 h step 예측(proj)이 아직 들어 있다.
- 근거 파일: `EXP-177_overnight-candidates.md`, `EXP-178_d3-standard-and-70b.md`, 에이전트 보고 `/home/nxclab/scratch/idea1124/reports/`, 오프라인 분석 `/home/nxclab/scratch/idea1124/data/`.


## 14. 시뮬레이터 검증 — 실측 run을 요청마다 실측 인스턴스에 고정해 BLIS로 재생 (SIM-01, 2026-11-25)

시뮬레이터(BLIS fork `fluidserve-sim` `378130a`)가 엔진 동작을 재현하는지 보는 단계다. 거절과 배치는 실측의 결정을 그대로 쓰므로 모든 도착 점수와 거절률은 구조상 같고,
판정하는 것은 받아들인 요청의 결과와 엔진 지표다. 실측 값은 같은 채점 코드(`analysis_scripts/sim/score_sim.py`, 실측 D3 r1에서 §13.3 값과 같음)로 낸 것이다.
시뮬레이터는 같은 입력이면 같은 값을 내므로 반복 범위가 0이다. 구성: scenario `v012g`(vLLM 0.12 맞춤: 토큰 예산 8192, block 16, 첫 chunk admission,
CUDA graph 512, KV 584,928 토큰), host 가정 지연 0, 클라이언트가 출력 앞 3토큰을 늦게 받는 것 반영, **step 시간 배율 0.90(D3 r1에서만 정함)**.

| 지표 | D3 r1 `261123_2138_exp178bhr1_fsxdual_shift` 실측 / 시뮬 | PolyServe r1 `261122_0648_exp175hr1_polyservept75_shift` (검증용) | v0.6 r1 `261116_1027_exp161hr1_fsg10dl_shift` (검증용) |
|---|---|---|---|
| admitted | 99.97 / 99.30 | 65.83 / 99.14 | 99.92 / 99.23 |
| chat / dr / swe admitted | 99.98 / 100.00 / 99.88 — 99.99 / 100.00 / 94.26 | 55.15 / 98.78 / 99.39 — 98.89 / 99.98 / 99.85 | 99.99 / 99.85 / 99.61 — 100.00 / 100.00 / 93.81 |
| token goodput tok/s | 11,722 / 11,699 | 8,666 / 11,031 | 11,767 / 11,752 |
| 토큰 간격 p50 상대 차이 (chat / dr / swe) | −2 / −4 / +0 % | −19 / −5 / +5 % | −8 / −18 / −10 % |
| 첫 토큰 시간 p50 상대 차이 (엔진 도착 기준) | −50 ~ −59 % | −48 ~ −65 % | −57 ~ −64 % |
| preemption, 인스턴스별 실측 / 시뮬 (0인 인스턴스 생략) | 38 / 0 | 0 / 0 | 38 / 1, 1,082 / 20, 492 / 1 |

- 보정하지 않은 BLIS(배율 1.0, CUDA graph 수정 전): D3 r1 admitted 84.76, swe admitted 50.93, preemption 2,734.
- **읽는 법**: 배율 하나로는 맞지 않는다. FluidServe가 토큰 간격을 budget 아래로 유지하는 run의 chat·deepresearch만 맞고, 동시 decode 약 250개인 PolyServe chat
  인스턴스(실측 62 ms 대 시뮬 50 ms), context가 긴 swe의 꼬리, 첫 토큰 시간, v0.6의 preemption이 틀린다. step 단위 보정 데이터가 필요하다.
- 한계: 각 정책 1회(r1)만 재생; step 시간 배율을 정한 run(D3)은 판별력이 낮다(받아들인 요청이 거의 다 SLO를 지킨다).
- 근거 파일: `SIM-01_blis-pinned-replay.md`, 값 `/home/nxclab/scratch/simreplay/logs/`.

## 15. 시뮬레이터 step 시간 보정 (SIM-02, 2026-11-27, 70B TP=2 B200, GPU 사용)

시뮬레이션 수치이고 논문 arm 비교가 아니다. 근거 파일 `SIM-02_blis-step-calibration.md`, 기록 `/home/nxclab/scratch/exp180/`.

| 항목 | 값 |
|---|---|
| 계측이 step 시간을 바꾸는가 (같은 칸, 엔진이 잰 평균 토큰 간격, 순정 / 계측) | 26.52 / 26.59 ms (+0.25 %), 18.66 / 18.71 ms (+0.29 %) |
| 순수 decode step, 실측 ÷ BLIS 보정 전 가격 | decode 1~256개: 0.74~0.80, 320~512개: 0.86~0.94 |
| prefill만 있는 step, 실측 ÷ BLIS | prefill 2k~8k(캐시 없음): 1.09~1.15, 128~256: 0.72 |
| 맞춘 식 v1의 오차 (맞춤에 쓰지 않은 데이터) | 섞인 step 중앙값 1.3 %·p90 4.5 %, chain 1.5 %·6.1 % |
| 엔진 직접 재생(PolyServe run 처음 15분) 대 실측 run, 요청이 체감한 토큰 간격 | 인스턴스 0 chat 59.95 / 59.41 ms, 인스턴스 2 chat 57.39 / 58.07, 인스턴스 1 dr 36.33 / 36.07, 인스턴스 3 swe 20.23 / 20.05 |
| 같은 요청의 시뮬 (v1) | 47.53 / 49.35 / 33.88 / 20.23 ms |
| 재생 step에 대한 v1의 편향 (decode 150~450개) | −3 ~ −5 % |
| step 평균 편향과 재생 결과의 토큰 간격 차이 | v1(약 −3 %) → 실측보다 10~20 % 빠름, v3(+1.2 %) → 5~20 % 느림 |

- **읽는 법**: 엔진 직접 재생은 실측을 1 % 안으로 재현한다. 시뮬레이터의 차이는 step 시간 식의 몇 % 오차가, 요청을 실측 인스턴스에 고정한 재생에서 10~20 %로 증폭된 것이다.
- 한계: 70B 한 구성; 엔진 직접 재생은 PolyServe 15분 한 번; 8B는 아직.

## 16. 정책 포함 시뮬레이션 — 실제 Llumnix 정책 코드로 실측 70B run 재현 (SIM-03, 2026-11-27)

시뮬레이션 수치다. 실측 run의 모든 도착을 시뮬레이터에 넣고, 배치·대기·거절을 실제 정책 코드(정책 host, Llumnix `feat/simhost` `aeed2fe`)가 가상 시각으로 결정한다.
step 시간은 SIM-02 v1(통제 측정 칸으로만 맞춘 식; 이 세 run의 결과를 보지 않았다). 각 run 1회, 시뮬레이터는 같은 입력이면 같은 출력. 근거 `SIM-03_policy-in-the-loop-sim.md`.

| run (실측 / 시뮬) | 모든 도착 | admitted | 거절률 % | chat admitted | deepresearch 모든 도착 | swe 모든 도착 | goodput tok/s |
|---|---|---|---|---|---|---|---|
| D3 v0.61 `261123_2138_exp178bhr1_fsxdual_shift` | 84.82 / 84.98 | 99.97 / 99.98 | 14.97 / 14.90 | 99.98 / 99.99 | 52.52 / 54.05 | 78.64 / 78.56 | 11,722 / 11,789 |
| v0.6 `261116_1027_exp161hr1_fsg10dl_shift` | 80.78 / 80.98 | 99.92 / 99.92 | 18.94 / 18.78 | 99.99 / 100.00 | 68.52 / 69.70 | 76.63 / 76.90 | 11,767 / 11,844 |
| PolyServe `261122_0648_exp175hr1_polyservept75_shift` | 53.84 / 57.44 | 65.83 / 73.19 | 18.01 / 21.43 | 55.15 / 63.62 | 42.72 / 49.49 | 80.46 / 78.81 | 8,666 / 9,084 |

- **읽는 법**: FluidServe 두 run은 지표마다 판정해 모든 지표가 같다(한 시간 trace 문턱). PolyServe는 admitted·chat admitted·chat 거절률·deepresearch가 다르다 — 과부하로 도는 chat
  인스턴스에서 step 시간 식이 3~5 % 빠르기 때문이다(§15). 다른 step 시간 식(v3·v4)으로는 D3의 거절률이 23 %로 벗어난다: FluidServe의 수용 판단은 엔진 속도에 민감하다.
- 한계: 70B × 4, trace 한 계열, 각 1회. 다른 trace·8B·다른 인스턴스 수는 미검증.

## 15. 리비전 실험 — 70B, 클래스 하나만 있는 한 시간 trace의 FluidServe (EXP-180, 2026-11-27~28)

**이 절은 제출본의 수치가 아니라 리비전에서 새로 잰 수치다.** 물은 것: 클래스가 하나뿐인 workload에서 기존 scheduler는 두 방향으로 틀리는데(EXP-164·165), FluidServe도 그런가.

**공통 조건**
- 함대: Llama-3.1-70B × 4 (TP2), gateway `3590c1af`
- 채점: ladder95(`FS_SWE_TBT_MS=75 FS_SWE_TTFT_S=7`)
- trace는 EXP-164·165와 같은 파일이다.
  - 대화만: 도착 2.5배, 약 24.6만 건, 부하 생성 36
  - coding agent만: 약 9.8만 건, 12
  - 자료 조사만: 약 9.8만 건, 12

**버전**
- 대화만: **v0.62**(`7617e00d`)로 쟀다. v0.61(`1de94045`)의 대화만 두 run은 빈 인스턴스가 잠기는 버그의 영향을 받아 쓰지 않는다. 그 run은 `261126_2358_exp180hr1_fsxdual_onlychat25`, `261127_0332_exp180hr2_fsxdual_onlychat25`이고, 값은 EXP-180 기록에 있다.
- coding agent만·자료 조사만: v0.61로 쟀다. 인스턴스별 빈 시간 비율이 0.00~0.01이라 v0.62가 바꾸는 상황이 없었고, 다시 재지 않는다(2026-11-29 사용자 결정).
- 기준선은 다른 세션 2회씩이다. PolyServe·llm-d·Llumnix SLO는 EXP-165이고(Llumnix SLO는 이 trace들에서 논문판과 결정이 같다), v0.6은 EXP-164이다.

| trace | 시스템 | 모든 도착 | admitted | 거절률 % | token goodput | preemption |
|---|---|---|---|---|---|---|
| 대화만 2.5배 | FluidServe v0.62 | 71.95 / 72.48 | 99.90 / 99.93 | 27.90 / 27.39 | 20,859 / 20,935 | 0 / 0 |
| | v0.6 | 68.42 / 67.89 | 99.94 / 99.93 | 31.5 / 32.0 | 19,863 (평균) | 0 |
| | llm-d | 60.60 / 61.77 | 99.28 / 99.67 | 38.9 / 38.0 | 17,973 / 18,265 | — |
| | PolyServe | 20.43 / 19.44 | 29.65 / 28.52 | 31.0 / 31.7 | 7,975 (평균) | 0 / 0 |
| | Llumnix SLO | 21.55 / 21.41 | 31.46 / 31.22 | 31.4 / 31.3 | 7,652 (평균) | 0 / 0 |
| coding agent만 | FluidServe v0.61 | 65.34 / 65.13 | 99.80 / 99.74 | 34.38 / 34.55 | 9,031 / 9,009 | 0 / 0 |
| | v0.6 | 53.78 / 54.24 | 97.66 / 97.70 | 44.8 / 44.4 | 7,342 (평균) | 0 |
| | llm-d | 40.36 / 44.70 | 89.72 / 97.56 | 54.9 / 54.1 | 5,922 / 6,158 | — |
| | PolyServe | 41.98 / 42.12 | 99.72 / 99.83 | 57.9 / 57.8 | 5,688 (평균) | 0 / 0 |
| | Llumnix SLO | 2.66 / 2.64 | 4.85 / 4.82 | 44.8 / 44.8 | 389 (평균) | 9,302 / 9,109 |
| 자료 조사만 | FluidServe v0.61 | 43.87 / 43.37 | 97.78 / 97.44 | 54.85 / 55.20 | 11,866 / 11,764 | 6,807 / 6,636 |
| | v0.6 | 37.86 / 38.32 | 97.49 / 97.21 | 60.9 / 60.3 | 10,411 (평균) | 11,649 / 11,700 |
| | llm-d | 11.83 / 18.29 | 86.50 / 86.91 | 86.3 / 78.9 | 3,578 / 5,516 | 4,175 / 3,727 |
| | PolyServe | 31.72 / 31.60 | 100.00 / 100.00 | 68.2 / 68.3 | 8,391 (평균) | 0 / 0 |
| | Llumnix SLO | 0.47 / 0.45 | 0.97 / 0.93 | 51.3 / 51.3 | 5,294 (평균) | 20,623 / 20,616 |

**지표별 판정**: 문턱은 모든 도착·거절률 max(4.6, 범위), admitted max(1, 범위), goodput max(5 %, 범위)이다. 지표마다 표는 EXP-180 기록에 있다.
- **세 trace 모두**: 모든 도착이 PolyServe·llm-d·Llumnix SLO보다 높다(다르다).
- **v0.6과의 비교**:
  - 대화만: 모든 도착·admitted·거절률은 차이 없음, token goodput은 v0.62가 많다.
  - coding agent만: 모든 도착·admitted·거절률·goodput 모두 FluidServe가 낫다.
  - 자료 조사만: 모든 도착·거절률·goodput은 FluidServe가 낫고, admitted는 차이 없음.
- **FluidServe가 낮은 칸 하나**: 자료 조사만의 admitted가 PolyServe(100.00)보다 낮다(97.61).

**같이 적어야 하는 한계**
- 자료 조사만에서는 출력이 길고(평균 약 1,100 토큰) 길이가 비슷한 요청만 온다. 메모리 판정이 받은 뒤 자라는 KV를 세지 않으므로 preemption이 run당 약 6.7천 회 남고, admitted가 99에 못 미친다. 사전 예측 P1·P2가 이 trace에서 반증되었다.
- 기준선은 모두 다른 세션이고, 일부(PolyServe·Llumnix SLO)는 옛 gateway에서 쟀다. 70B 섞인 trace에서는 gateway를 바꿔도 PolyServe 값이 같았다(§11.2).
- coding agent만·자료 조사만의 FluidServe는 v0.61 측정이다.
- 근거 파일: `Agent_applications/agent_motivation_experiment/experiments/EXP-180_single-class-v061.md`, 체인 로그 `/home/nxclab/tools/exp180_chain.log`, run별 요약 `/home/nxclab/scratch/exp180/runstat.py`.

## 17. 시뮬레이터 정확도 표 — 70B TP=2 × 4대, 실측이 있는 모든 조건 (SIM-07, 2026-11-29)

시뮬레이션 수치와 실측 수치를 나란히 놓은 것이다. 시뮬레이터 구성은 SIM-06(규모 확대)과 같다: step 식 v6, 결정론적(같은 입력이면 같은 출력), 실제 정책 코드를 정책 host에서 부른다.
실측은 대시보드 ladder95 점수, 같은 arm·workload의 모든 반복. 판정은 지표마다 |시뮬 − 실측 평균| > max(문턱, 실측 반복 범위)이면 "다르다"(문턱: 모든 도착·거절률·클래스별 모든 도착 4점,
admitted·클래스별 admitted 1점, goodput 5 %). 근거 `Agent_applications/.../experiments/SIM-07_accuracy-table-70b.md`, 표 생성 `analysis_scripts/sim/sim07_table.py`.

| 정책 | 혼합 한 시간 trace (지표 10개) | chat만 (4) | deepresearch만 (4) | swe만 (4) |
|---|---|---|---|---|
| FluidServe v0.62 | 실측 84.58 [84.33–84.82] (2회, v0.61) / 시뮬 84.84 — 다른 지표 0 | 72.21 [71.95–72.48] (2) / 73.17 — 0 | 43.62 [43.37–43.87] (2, v0.61) / 42.79 — 0 | 65.24 [65.13–65.34] (2, v0.61) / 64.55 — 0 |
| PolyServe | 53.75 [53.37–54.04] (4) / 52.81 — 4 | 19.93 [19.44–20.43] (2) / 20.25 — 0 | 31.66 [31.60–31.72] (2) / 31.83 — 0 | 42.05 [41.98–42.12] (2) / 41.44 — 0 |
| Llumnix SLO | 43.65 [43.53–43.79] (3) / 44.55 — 4 | 21.48 [21.41–21.55] (2) / 21.69 — 0 | 0.46 [0.45–0.47] (2) / 0.44 — 0 | 2.65 [2.64–2.66] (2) / 2.63 — 0 |
| FluidServe v0.6 | 81.26 [80.60–81.90] (4) / 81.52 — 0 | 68.16 [67.89–68.42] (2) / 69.49 — 0 | 38.10 [37.86–38.32] (3) / 37.22 — 1 | 54.04 [53.78–54.24] (3) / 53.52 — 0 |
| llm-d (SIM-08, 2026-12-02; 요청 표는 v0.61 run의 것) | 56.76 [54.99–58.52] (2) / 54.40 — 1 | 61.18 [60.60–61.77] (2) / 62.12 — 0 | **15.06 [11.83–18.29] (2) / 30.57 — 4** | 42.53 [40.36–44.70] (2) / 43.92 — 0 |

- 값은 모든 도착 %: 실측 평균 [범위] (반복 수) / 시뮬레이션.
- **v0.62 행의 실측 중 혼합·deepresearch만·swe만은 v0.61 run이다.** 두 버전의 차이는 비어 있는 인스턴스의 사용량 문턱을 유지하느냐(v0.61) 0으로 두느냐(v0.62) 하나이고,
  이 세 trace의 v0.61 실측 6개 run에서는 어느 엔진도 2.1분 넘게 비지 않았다(lock-out이 있었던 chat만 v0.61 실측은 55.6분·34.4분). 시뮬레이터에서도 deepresearch만·swe만은
  두 버전의 정책 출력이 바이트 단위로 같다.
- **다른 지표는 모두 혼합 trace에서 과부하인 클래스의 admitted 쪽이다.** PolyServe: admitted +2.70, 거절률 +4.70, chat admitted +2.15, deepresearch 모든 도착 +5.31.
  Llumnix SLO: admitted +2.26, chat admitted +5.64, deepresearch 모든 도착 −7.09, deepresearch admitted −15.55(원인 미확인).
- **모든 도착의 정책 순위는 네 trace 모두 실측과 같다.** 혼합 trace의 격차 FluidServe − PolyServe: 실측 30.83 [30.29–31.45], 시뮬 32.03. FluidServe − Llumnix SLO: 실측 40.93, 시뮬 40.29.
- 같은 trace를 v0.61 run의 요청 표(SIM-06의 4대 점, swe 예산 75로 바꿈)로 돌린 PolyServe는 56.16(다른 지표 2: admitted +2.34, chat admitted +3.23). 요청 표에는 그 run에서 관찰된 출력 길이가 들어간다.
- **llm-d 행(SIM-08)**: 논문 구성을 BLIS에 이식한 것(예측기를 시뮬레이션 시각으로). deepresearch만에서 시뮬레이션은 실측의 엔진 KV 포화와 preemption(엔진마다 수백~2,600회)을 재현하지 못하고
  (preemption 0, 네 인스턴스에 고르게 배치) admitted 100.00 대 실측 86.70이다. 원인 미확인(`SIM-08` 결과 절). 혼합 trace는 deepresearch 모든 도착 하나만 문턱 경계(−4.23 대 4.00).
- **한계**: 70B × 4대 하나의 규모, 한 시간 trace 네 계열. llm-d는 위 행으로 추가했다(2026-12-02); 처음에는 BLIS가 논문 구성을 지원하지 않아 빠졌다. 그 밖에 Llumnix load-balance(이 서버에 70B 실측 run 없음)는 빠졌다. v0.61의 lock-out처럼
  "어느 순간 인스턴스가 비는지"에 달린 결함 경로는 시뮬레이터가 실측을 따라가지 못한다(혼합 trace에서는 시뮬에서만 일어나고, chat만에서는 실측에서만 일어났다).

## 18. 시뮬레이터 — FluidServe v0.62에서 판정 5(사용량 문턱 판정)만 끈 비교 (SIM-09, 2026-12-01)

**시뮬레이션 수치이고 실측이 아니다.** 물은 것: v0.62에서 다른 것은 그대로 두고 판정 5만 끄면(메모리 판정은 "지금 쥔 양" 판정 그대로, 문턱 변수는 결정에 쓰지 않음,
모드 `--fluidserve-kv-price=stockonly`) 무엇이 달라지는가. 두 arm 모두 같은 정책 host(`simhost-v062-sim09` md5 `b4ea2c24…`, 브랜치 `sim09-stockonly` `d4ff543`)와
같은 BLIS(`blis-sim09` md5 `061288bc…`)로, 조건마다 결정론 1회. 대조 arm(`v62`)의 정책 출력은 70B 네 조건에서 SIM-06·07의 v0.62 run과 바이트 단위로 같다.
step 시간 식은 70B `l70_tp2_b200_v6`, 8B `l8_tp1_b200_v3`. 근거 파일 `Agent_applications/agent_motivation_experiment/experiments/SIM-09_v062-without-usage-threshold.md`
(판정 규칙은 실행 전에 적음), 표 생성 `/home/nxclab/scratch/simreplay/sim09/`, 점수 `/home/nxclab/scratch/simreplay/logs/score_Psim09*`.

값은 `v62`(판정 5 켬) / `v62no5`(판정 5 끔). 문턱 4점(모든 도착·거절률·클래스별), admitted 1점, goodput 5 %. "잠정"은 차이가 문턱의 2배 이하.

| 조건 | 모든 도착 | admitted | 거절률 % | token goodput tok/s | 클래스별 모든 도착 chat / dr / swe | preemption |
|---|---|---|---|---|---|---|
| 70B × 4 섞인 한 시간 trace | 84.84 / 84.53 | 99.97 / 99.99 | 15.03 / 15.32 | 11,732 / 12,072 | 96.82 / 92.22 · 52.90 / 64.07 · 77.44 / 79.70 | 16 / 83 |
| 70B × 4 대화만 2.5배 | 73.17 / 68.96 | 99.95 / 99.97 | 26.72 / 30.96 | 21,201 / 20,114 | — | 0 / 0 |
| 70B × 4 coding agent만 | 64.55 / 52.69 | 99.68 / 96.88 | 35.14 / 45.52 | 8,921 / 7,207 | — | 0 / 0 |
| 70B × 4 자료 조사만 | 42.79 / 38.76 | 97.72 / 100.00 | 55.97 / 61.05 | 11,575 / 10,251 | — | 6,133 / 6,978 |
| 8B × 8 표준 budget | 89.95 / 74.92 | 99.93 / 99.98 | 9.83 / 24.94 | 84,292 / 74,306 | 98.91 / 80.26 · 59.11 / 64.42 · 95.83 / 65.41 | 6,236 / 3,750 |
| 8B × 8 절반 budget(제출 논문의 8B 조건) | 87.59 / 75.90 | 99.91 / 99.93 | 12.25 / 23.96 | 82,335 / 76,186 | 97.05 / 77.68 · 58.81 / 70.47 · 87.60 / 75.95 | 748 / 984 |
| 8B × 8 더 빡빡한 budget | 77.82 / 73.68 | 99.92 / 100.00 | 22.11 / 26.26 | 71,216 / 74,612 | 90.38 / 75.27 · 44.69 / 71.73 · 69.41 / 68.87 | 33 / 254 |

**지표별 판정(요약)**
- 8B 표준: 모든 도착·거절률·token goodput·chat·swe 모든 도착이 다르다(판정 5가 있는 쪽이 높다). deepresearch 모든 도착은 잠정(판정 5가 있는 쪽이 낮다). admitted 차이 없음.
- 8B 절반: 모든 도착·거절률·클래스별 모든 도착 셋이 다르다(chat·swe는 판정 5 쪽이 높고 deepresearch는 낮다). token goodput은 잠정(판정 5 쪽이 높다). admitted 차이 없음.
- 8B 더 빡빡한: 모든 도착·거절률 잠정, token goodput 차이 없음, chat은 판정 5 쪽이 높고 deepresearch는 낮다(둘 다 다르다), swe 차이 없음.
- 70B 섞인: 모든 도착·token goodput 차이 없음, deepresearch는 판정 5 쪽이 낮다(다르다), chat은 판정 5 쪽이 높다(잠정).
- 단일 클래스: coding agent만은 모든 도착·admitted·거절률·goodput 모두 판정 5 쪽이 높다. 대화만은 모든 도착·거절률·goodput 잠정(판정 5 쪽이 높다). 자료 조사만은
  goodput이 판정 5 쪽이 높고(다르다), admitted는 판정 5 쪽이 낮다(97.72 대 100.00, 다르다), 모든 도착·거절률 잠정.
- admitted와 preemption은 조건에 따라 방향이 다르다. 판정 5가 admitted를 올리거나 preemption을 줄인다는 근거는 이 실험에서도 생기지 않았다.

**같이 적어야 하는 것**
- 단일 클래스 trace에서도 차이가 나는 것은 판정 5가 같은 클래스 안에서 prompt가 긴(prefix hit를 뺀 prompt가 큰) 요청을 먼저 거절하기 때문이다(8B 표준 chat: 거절된 요청 평균
  prompt 1,739 대 받은 요청 704; 판정 5를 끄면 796 대 694). 즉 판정 5는 클래스 사이만이 아니라 같은 클래스 안에서도 prompt 길이로 고른다.
- 엔진이 계산한 prefill 토큰은 일곱 조건 모두 판정 5를 끈 쪽이 많다(예: 8B 표준 552.8 M 대 572.9 M, 8B 더 빡빡한 440.8 M 대 505.4 M). 원인(사용량에 prefix hit를 뺀 prompt가
  들어가 prefix가 있는 요청을 고름)은 검증하지 않은 해석이다.
- 대조 arm의 실측 재현(SIM-04 규칙): 8B 표준은 실측 v0.61 2회 대비 13개 지표 중 1개(chat admitted 시뮬 99.98 대 실측 평균 98.73)만 다르고, 8B 절반은 실측 v0.61 1회 대비
  13개 모두 같다. 8B 더 빡빡한 budget은 FluidServe v0.62 실측이 없어 시뮬레이터 안의 두 arm 비교만 뜻이 있다(요청 표는 v0.6 실측 run `261123_0809_exp176hr2_fsg10dl_shift62t`).
- 8B 표준 실측 run은 스케줄러 dispatch 로그에서 도착의 3.2 %가 빠져 있어, 그 요청들의 스케줄러 도착 시각은 그 run의 지연 중앙값으로 만들었다(`build_requests.py`의 기존 규칙).
- 결정론 1회씩이고 식을 흔든 run은 없다(사용자 지시). 닫힌 고리 정책은 순간 몰림 구간에서 작은 차이로 갈라질 수 있으므로(SIM-04 후속) "잠정" 판정은 그 점을 감안해 읽는다.
