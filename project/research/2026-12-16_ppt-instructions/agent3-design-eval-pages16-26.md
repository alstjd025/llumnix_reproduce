# 15~23쪽 작성 지시 (설계 목표, 원칙, FluidServe 설계, 평가, 요약, 토론, 계획)

읽은 자료: BRIEF, slides.txt, `project/versions/fluidserve-v0.7-alpha.md`, D3 티켓, `reports/fluidserve-v0.7-alpha-6.md`, `project/guide/fluidserve-version-changes.html`, C13 티켓, EXP-182, SIM-06.
그림은 `ms_dev/ppt_figures_20261216/`의 PNG를 열어 보았고, 각 그림의 CSV(`paper_figures/*.csv`)와 그린 스크립트의 docstring에서 run 출처를 확인했습니다. 논문 Fig 13 PDF와 `results/aggregate_analysis/sim06/sim06_scaling_4panel.png`도 열어 보았습니다.
- 표시 규칙: 확인하지 않은 값은 **[미확인]**, 설명하려고 만든 숫자는 **[예시]**로 표시했습니다.
- 슬라이드 문구는 영어, 지시와 발표자 노트는 한국어로 적었습니다.

---

## 먼저 알아야 할 사실 세 가지 (발표 전체에 영향)

1. **평가 그림의 FluidServe는 v0.7-alpha-6가 아닙니다.**
   - 18·19쪽 막대그림: 70B는 v0.62 1회(EXP-181 run 1), 8B는 v0.61(표준 budget 2회, 절반 budget 1회)입니다.
   - 논문 Fig 13: v0.4, 2026-08-31~09-01 세션입니다.
   - 사용자는 버전 불일치가 괜찮다고 했습니다. 그래도 그림 아래에 한 줄을 넣기를 권합니다: "FluidServe results: earlier version (v0.62 / v0.61); design shown is v0.7-alpha".
   - 이유: 70B에서 v0.62와 v0.7-alpha-6는 지표마다 차이가 없습니다(deepresearch 모든 도착만 v0.7-alpha-6가 높음). 그러나 8B에서는 v0.7-alpha-6가 78.80으로 v0.61(88.83·89.53)보다 낮습니다. 그래서 "보여 주는 설계 = 측정한 시스템"이라고 말하면 사실과 다릅니다.
2. **v0.7-alpha-6의 판정은 다섯이 아니라 넷입니다.**
   - v0.62에는 판정이 다섯 있었습니다. v0.7에서는 사용량 문턱 판정(λ·μ)을 없앴습니다(도착 순서 원칙 D1 때문).
   - 대신 판정 1·2(판정선, 처리 중 요청 보호)를 토큰 간격 판정(slack-now) 하나로 합쳤습니다.
   - 그래서 지금은 4개 판정(token-interval, first-token, memory-prediction, current-holdings)과 routing 하나, 그리고 hold/reject 규칙이 있습니다.
3. **Llumnix 표기가 그림마다 다릅니다.**
   - 18·19쪽 막대그림의 "Llumnix SLO"는 리비전 수정판(slot75inc)입니다.
   - Fig 13의 "Llumnix"는 논문 원래 판정(slot75), 즉 "Llumnix SLO 논문판"입니다.
   - Fig 13을 쓰면 범례를 "Llumnix SLO (paper version)"으로 고쳐 부르거나 그림 아래에 적어야 합니다.

---

## 15쪽 Design Goals

**사용자 질문 정리**: 세 가지를 물었습니다. (1) "Zero-tuning"이라고 해도 되는가, (2) "Workload-scalability"와 "generality" 중 무엇이 맞는가, (3) 목표를 하나 더 둔다면 무엇인가.
- 제 판단: 목표는 앞의 Problems(P1 과잉 반응, P2 두 병목, P3 placement)와 Challenges(튜닝, load signal)에 하나씩 대응해야 청중이 흐름을 따라옵니다.
- 그래서 세 목표를 이렇게 대응시켰습니다:
  - G1 ↔ 튜닝 challenge
  - G2 ↔ heterogeneity
  - G3 ↔ P1 과잉 반응과 load signal challenge

**슬라이드 문구 (최종 제안)**
- **G1. No hand-tuned knobs** — decisions use measured engine profiles and the SLOs themselves; no safety margins, score weights, or load thresholds.
- **G2. Generality** — one configuration across request mixes, SLO sets, and models; no per-workload re-tuning.
- **G3. Predictable admission** — an admitted request keeps its SLO; a request is rejected only when no instance can serve it in time.

**발표자 노트 / 근거**
- **"Zero-tuning"은 쓰지 않습니다.** v0.7-alpha-6에는 아직 값이 남아 있어서 질문을 받으면 방어할 수 없습니다(alpha-6 보고서 §5). 남은 값은 다음과 같습니다.
  - 모델과 하드웨어마다 다시 재는 프로파일: decode step 식 c0·c_kv·c_n, prefill step 표.
  - 워크로드마다 다시 재는 클래스별 출력 길이 분포. 온라인 갱신은 없습니다.
  - 추정기 상수: 보정 corr의 갱신율 0.002, 첫 토큰 지연 보정의 z = 1.65와 표본이 모이기 전 쓰는 300 ms.
  - 계산 격자 256/16 step. 사용자 승인 없이 들어간 값이고 실제 run으로 영향을 확인하지 않았습니다(C23).
  - hold/reject 경로가 아직 v0.62 추정값을 씁니다(C17). 그래서 예측 범위 h = 100 step, 0.95 같은 v0.62 상수가 그 경로에 남아 있습니다.
- **G1 문구가 방어할 수 있는 이유**: 결정 규칙 안의 margin(Llumnix SLO 0.9, llm-d p90), score weight(llm-d 2/2/3), saturation threshold(llm-d queue 5 / KV 0.8) 같은 값은 v0.7에서 정말 없습니다.
  - 판정 비교는 계수 1.0이고, memory 판정 pool도 여유 계수 없이 씁니다.
  - routing 손실에도 가중치나 측정 창이 없습니다.
  - 남은 것은 "측정한 입력"과 "추정기 상수"입니다. 그래서 "no hand-tuned margins/weights/thresholds"는 사실이고 "zero parameters"는 사실이 아닙니다.
- **G1의 근거 수치 (이 목표가 왜 필요한가, 13쪽과 연결)**
  - FluidServe 자신의 옛 예측 범위 h를 바꾼 결과, 모든 도착 달성률이 h = 1에서 34.8, 25에서 82.8, 100에서 74.5, 500에서 49.2였습니다(evidence §4.11, 평균 규칙, 2회).
  - llm-d를 p90에서 p50으로 바꾸면 거절은 줄지만 swe admitted가 93.6에서 67.6으로 떨어집니다(EXP-166/167).
  - 즉 손잡이의 최적값이 워크로드마다 다릅니다. v0.62 → v0.7 과정이 이 손잡이를 없애는 과정이었다고 말하면 됩니다.
- **G2는 "generality"를 권합니다.** "Workload-scalability"는 이 분야에서 쓰는 용어가 아니라서 청중이 되묻습니다.
  - Notion의 "SLO-scalability"(클래스 수가 늘어도 파티션으로 자원을 쪼개지 않는다)는 G2에 한 줄로 넣을 수 있습니다: "any number of SLO classes share instances (no static partition)".
  - **"scalability"(인스턴스 수와 결정 비용)는 목표로 걸지 않기를 권합니다.** 20쪽의 근거가 아직 약합니다. 8B에서 결정 시간 평균이 304.7 ms이고 미해결입니다.
- **G3 선택 이유**: 후보는 셋이었습니다(predictable behaviour / SLO-scalability / no overreaction). 이 가운데 "predictable"을 구체적인 약속으로 바꾼 것이 G3입니다.
  - 근거는 Notion 원칙 "지금 받은 요청은 앞으로 새로운 요청이 들어오지 않는다면 반드시 SLO를 맞춘다"와 "keep the policy simple so that the behavior is predictable"입니다.
  - "no overreaction"은 문제를 뒤집은 말일 뿐이라 목표로 약합니다.
  - 정직하게 덧붙일 것: 기댓값 기준이지 보장이 아닙니다(출력 길이 분포에 기댐). 70B 섞인 한 시간 trace에서 admitted는 v0.7-alpha-6 99.47, v0.62 99.98(각 1회)입니다.

---

## 16쪽 Principles & Assumptions

**사용자 질문**: "가정이라고 해야 하나 원칙이라고 해야 하나?"
- 답: 둘을 나누어 적습니다. 원칙은 우리가 일부러 고른 제약이고, 가정은 환경에 대해 기대는 사실입니다.
- 지금 슬라이드의 세 항목(FCFS·no priority, no BE, no migration/preemption)은 모두 **원칙**입니다.

**슬라이드 구성: 왼쪽 "Design principles (our choices)", 오른쪽 "Assumptions (what we rely on)"**

원칙과 한 줄 근거(슬라이드에 그대로 써도 됨):
1. **Arrival order, no class priority.** — A tight SLO makes a request more demanding, not more important; ranking classes would raise goodput by starving costly classes, and would need a priority weight to tune.
   - 노트: 클래스마다 SLO는 같은 무게의 약속입니다. 우선순위를 두는 순간 "어느 클래스를 버릴지"를 스케줄러가 정하게 되고, 그 비율이 또 하나의 손잡이가 됩니다.
   - v0.62의 사용량 문턱 판정을 없앤 이유가 이것이었습니다(D1, "도착 순서대로 받고 클래스를 일부러 차별하지 않는다").
   - 정직하게: 과부하에서는 자원을 많이 쓰는 요청이 판정을 덜 통과하는 크기 편향이 어떤 경계 판정에도 남습니다(22쪽 fairness와 연결).
2. **No best-effort tier.** — BE traffic cannot be assumed to exist, and when it does it absorbs over-admission and hides admission errors; we design for the case where every request has an SLO.
   - 노트: BE가 있으면 과잉 수용의 비용을 BE가 떠안아 보이지 않게 됩니다. BE가 없는 서비스(모든 요청이 사용자 앞단)도 있습니다. BE를 나중에 아래 등급으로 얹는 것은 막지 않습니다.
3. **No migration, no intentional preemption.** — Decide correctly at admission instead of repairing afterwards: migration moves GBs of KV cache and slows both instances, intentional preemption discards computed work, and both add new decisions (when, whom, where) with their own parameters.
   - 노트: Llumnix의 migration과는 직교합니다. 합치는 것은 future work입니다.
   - 정직하게: 엔진(vLLM)은 KV가 모자라면 스스로 preemption합니다. v0.7의 메모리 예측 판정은 pool에 여유를 두지 않아 preemption이 남습니다(C6).
4. **(추가 권장) Hold, then reject early.** — If no instance can take a request now, it waits at the gateway only while its first-token deadline is still reachable; otherwise it is rejected immediately.
   - 노트: Llumnix SLO의 거절은 모두 gateway의 5 s 시간 초과입니다. 그 거절은 인스턴스가 이미 과잉 수용된 뒤에 일어납니다. 우리는 거절을 결정 시점에 냅니다.

가정(오른쪽):
- Each request carries its class SLO (TTFT budget + per-token budget).
- Per-class output-length distributions are available from history (offline profile).
- Engines are continuous-batching vLLM instances with chunked prefill, and they report their status (queue, KV, running requests).
- The gateway sees the response stream, so it reports each request's first-token time and token count.
- 동종 인스턴스(같은 모델, 같은 GPU)는 현재 구현의 사실입니다. 가정으로 적을지는 사용자가 정할 일입니다.

---

## 17쪽 이후 FluidServe 설계: 어떻게 나눌까

**사용자 메모 "5가지 판정, 순서대로 한 페이지씩"에 대한 제안**
- 판정을 한 장씩 넘기면 청중은 다섯(실제로는 넷) 개의 조건식을 외우게 되고 "왜 이렇게 했는가"를 놓칩니다.
- 짧은 소개 발표에는 **핵심 아이디어 순서**가 낫습니다. 넷 중 두 판정(첫 토큰, 지금 쥔 양)은 기존 시스템에도 있는 성격이라 한 줄이면 됩니다.
- 권장 구성은 5장입니다(시간이 없으면 ★ 3장만: 17-A, 17-C, 17-E).
  - 17-A ★ Overview: 구조와 결정 흐름
  - 17-B Idea 1: 받은 요청의 약속 = deadline ladder와 slack
  - 17-C ★ Idea 2: 받은 요청들의 미래 궤적(trajectory)과 네 판정
  - 17-D 네 판정 요약 표(한 장)
  - 17-E ★ Idea 3: capacity 손실이 가장 작은 곳으로 routing (현재 상태 명시)

### 17-A. Overview

**제목**: FluidServe: admission and routing by the commitments of admitted requests

**bullets**
- Gateway holds every request; the scheduler decides **admit to which instance / hold / reject**.
- For each instance: "If we add q here, does **every admitted request** still meet its own deadlines, and does q?" → four checks.
- Among instances that pass: place q where it **consumes the least cluster capacity**.
- None passes → hold while q can still make its TTFT, otherwise reject.

**그림 (그릴 것)**
- 왼쪽부터: Clients → Gateway → Scheduler(FluidServe) → 4개의 vLLM instance.
- 화살표 이름:
  - Gateway → Scheduler: "schedule(q)". 되돌아오는 화살표는 셋: "instance i" / "hold (re-ask every 500 ms)" / "reject".
  - Gateway → Scheduler 점선: "progress: first-token time, tokens so far (every 100 ms), completion".
  - Instance → Scheduler 점선: "engine status: queue, KV used, running requests".
- Scheduler 상자 안은 세로 흐름도입니다.
  1. "for each instance: build trajectory of admitted requests + q"
  2. "4 checks"
  3. "feasible set" → 비어 있지 않으면 "min capacity loss → dispatch"
  4. 비어 있으면 "TTFT still reachable? → hold : reject"

**발표자 노트 (14쪽 질문 "우리도 queue·batch·memory를 쓰지 않나?"에 대한 답)**
- 씁니다. 다만 문턱과 비교하는 load signal로 쓰지 않습니다. 각 요청의 마감에 대한 예측을 만드는 **입력**으로만 씁니다.
- 기존 시스템은 "KV 80 % 넘으면 거절"처럼 신호를 문턱에 대고, 그 문턱이 워크로드마다 맞는 값이 다릅니다.

### 17-B. Idea 1: deadline ladder and slack

**제목**: Each admitted request is a commitment: a deadline per output token

**bullets**
- Token *i* of request *x* is due at **arrival + TTFT + i·TBT** (the same rule we score with). The staircase of these deadlines is the request's **deadline ladder**.
- **Slack** = how far ahead of its ladder the request is now. Tokens that arrived early form a buffer, because the user reads at a constant pace.
- A new request's prefill **stalls every running request** on that instance for one or more steps; the stall is harmless only if it fits in each request's slack.

**그림**
- x축은 시간, y축은 생성한 토큰 수입니다.
- 회색 계단선("deadline ladder")은 arrival+TTFT에서 시작해 TBT마다 한 칸씩 오릅니다.
- 파란 점선은 실제 토큰 도착입니다. 계단선보다 왼쪽(빠름)에 있습니다.
- "now" 세로선에서, 실제 곡선과 계단선 사이의 가로 거리를 양방향 화살표로 그리고 "slack"이라고 적습니다.
- 그 뒤에 파란 곡선이 평평해지는 구간을 빨간색으로 그리고 "q's prefill stall D"라고 적습니다.
  - 경우 ①: D < slack → 곡선이 계단선 왼쪽에 머뭅니다(OK).
  - 경우 ②: D > slack → 곡선이 계단선을 넘습니다(빨간 X, "deadline missed").

**예시 (숫자)**
- chat 요청 A: TTFT 5 s, TBT 50 ms, t = 0에 도착했습니다. 지금 t = 8 s이고 80 토큰을 냈습니다.
  - 80번째 토큰 마감 = 0 + 5 + 80 × 0.05 = 9 s이므로 slack = 9 − 8 = **1.0 s**입니다.
- q의 prompt는 16k 토큰입니다. 8,192 토큰 chunk 2개이고, 70B TP2 B200 프로파일에서 chunk 하나가 약 0.52 s입니다(`ttft.json` p50 519.7 ms).
  - 그래서 처리 중 요청 모두의 다음 토큰이 약 **1.0 s** 늦어집니다.
- A는 1.0 ≤ 1.0이라 아슬아슬하게 통과합니다.
- 같은 인스턴스의 swe 요청 B는 slack이 0.3 s라 막힙니다. 이 인스턴스는 q를 받을 수 없습니다.
- 숫자 표시: slack 값은 [예시], prefill 시간은 측정 프로파일 값입니다.

**노트**
- 기존 시스템은 이 stall을 보지 않습니다. PolyServe와 Llumnix SLO는 decode만 하는 step 표로 예측하므로 예측 step 시간이 실측의 0.46~0.77배입니다(EXP-169).
- 그 결과 chat 엔진 TBT가 Llumnix SLO 77.6 ms, PolyServe 71.4 ms로 budget 50 ms를 넘었습니다.

### 17-C. Idea 2: trajectory of admitted requests

**제목**: Predict the future of what is already admitted — then check both bottlenecks

**bullets**
- For each instance, project every admitted request until it finishes. Each request stays alive with the probability given by its class's output-length distribution, conditioned on the tokens it has already produced.
- From the projection: expected **decode step time** (measured law: c0 + c_kv·KV + c_n·n, plus prefill steps from a measured table) and expected **physical KV** over time.
- No future arrivals: each later request is checked when it arrives.
- Which resource binds (step time or KV) is **computed per instance**, not configured.

**그림 (두 개를 위아래로)**
- 위 그림: x축은 앞으로의 시간(step), y축은 expected KV(tokens)입니다.
  - 처리 중 요청 4~5개를 색이 다른 stacked area로 그립니다. 각 층은 토큰이 늘며 조금 올라갔다가 끝날 확률만큼 줄어듭니다.
  - 맨 위에 q의 층(빨강)을 얹습니다.
  - 가로 점선은 "KV pool"입니다. 최댓값 위치에 "expected peak" 표시를 합니다.
  - 작은 글씨로 "current holdings (now)" 막대를 왼쪽 끝에 그립니다.
- 아래 그림: 같은 x축에서 expected step time f(t)을 그립니다. 요청이 끝나면서 내려갑니다.
  - 맨 앞에 prefill step(q의 chunk)이 높은 막대로 튀어나오게 그립니다.

**예시 ([예시] 숫자, 실제 pool 크기는 [미확인])**
- pool = 1,000k tokens로 둡니다. 지금 쥔 KV 600k + 대기 prompt 50k + q의 prompt 20k = 670k ≤ 1,000k이므로 **current-holdings check는 통과**합니다.
- 그러나 deepresearch 요청 다수가 평균 약 1,000 토큰을 더 낼 것으로 예측되어 expected peak가 1,050k > 1,000k입니다. 그래서 **memory-prediction check가 거절**합니다.
- "지금은 비어 보이지만 받은 요청이 자라면서 넘친다"가 핵심입니다. Llumnix SLO는 KV를 보지 않아 KV 0.99~1.00까지 가고, swe만 있는 trace에서 preemption이 9,302번이었습니다(BRIEF/EXP-169).
- 생존 확률 예시: chat 출력 길이는 평균 428, p90 766입니다(70B 프로파일). 400 토큰을 낸 chat 요청이 200 토큰을 더 낼 확률 = S(600)/S(400)입니다.

**선행 연구 (슬라이드 하단 각주로 반드시)**
- "Future-KV-peak admission from a progress-conditioned output-length distribution: Past-Future Scheduler (LightLLM, ASPLOS '25), inside one engine."
- 우리 쪽에서 다른 점은 셋입니다: 클래스별 분포, prefix 공유와 chunk 시점을 넣은 물리 KV, 그리고 cluster routing 안의 판정 하나로 쓰는 것.
- memory 아이디어 자체를 새것이라고 하지 않습니다.

### 17-D. The four checks (한 장)

**제목**: Admit q to instance *i* only if all four checks pass

표로 그립니다. 열은 check / question / catches what existing policies miss 입니다.

| Check | Question | What it catches |
|---|---|---|
| **Token-interval check** (slack-now) | (a) q's prefill stall ≤ each admitted request's current slack; (b) decode step time now, with q ≤ each request's required pace | prefill interference; the tightest co-located budget |
| **First-token check** | waited + time until q's prompt finishes (queue ahead + own chunks) + measured delay bound ≤ q's TTFT | queueing delay at a busy instance |
| **Memory-prediction check** | expected peak physical KV of the trajectory with q ≤ KV pool | KV growth after admission |
| **Current-holdings check** | KV used now + queued prompts + q's prompt ≤ KV pool | immediate overflow |

**예시: 토큰 간격 판정의 (b) 조건** ([예시] 숫자)
- swe 요청 B는 TBT 75 ms, slack −0.3 s(이미 늦음), 남은 토큰은 기대 200개입니다.
- required pace = 75 + (−300 ms)/200 = **73.5 ms**입니다.
- q를 넣은 지금 step 시간이 74 ms이면 74 > 73.5라 불통입니다.
- required pace가 빈 인스턴스의 step 시간(c0 ≈ 16.4 ms, 70B)보다 빨라야 하는 요청은 어차피 구할 수 없습니다. 그런 요청은 판정에서 빼고, q를 막지 못하게 합니다.

**예시: 첫 토큰 판정** ([예시] 숫자)
- q는 TTFT 5 s이고 이미 1.2 s를 기다렸습니다.
- 인스턴스 1: 앞에 chunk 2개 + q 자신 1개 → 3 × 0.52 = 1.6 s. 1.2 + 1.6 + 0.3 = 3.1 s ≤ 5 s → 통과.
- 인스턴스 2: 앞에 chunk 6개 → 1.2 + 7 × 0.52 + 0.3 = 5.1 s > 5 s → 불통.
- 0.3 s는 측정 표본이 50개 모이기 전에 쓰는 지연 보정값입니다.

**노트**
- v0.62에는 판정이 다섯이었습니다. v0.7에서 사용량 문턱 판정을 없앴고(도착 순서 원칙), 처리 중 요청을 보는 두 판정을 토큰 간격 판정 하나로 합쳤습니다.
- 그 결과 예측 범위 h, 판정선 비율, 문턱 변수 λ·μ가 결정에서 빠졌습니다(G1 근거).
- 토큰 간격 판정의 (b) 조건 때문에, chat 요청이 하나라도 있는 인스턴스는 step 시간이 50 ms 이하로 묶입니다. 이것은 llm-d·Llumnix SLO와 같은 구조입니다(BRIEF 리뷰어 지적 2). 그래서 클래스 섞임의 비용을 admission만으로는 없앨 수 없고, routing이 필요합니다 → 17-E로 연결합니다.

### 17-E. Idea 3: routing by capacity loss

**제목**: Place q where it costs the cluster the least capacity

**bullets**
- An instance's admissible step time is set by its **tightest** admitted request. Decode capacity ≈ 1 − c0/B (70B: c0 = 16.4 ms → **0.67** at B = 50 ms, **0.84** at B = 100 ms).
- Loss of placing q on *i* = max(KV share × time, GPU-time share), both in instance·ms, **including the capacity lost if q lowers the instance's admissible step time**.
- No weights, no measurement window; prefix-cache hits reduce q's prefill and KV, so cache affinity is inside the same loss.

**그림**
- 인스턴스 A(chat 위주, 판정선 50 ms)와 B(deepresearch 위주, 판정선 100 ms)를 막대 두 개로 그립니다.
  - 각 막대의 높이는 decode capacity 0.67과 0.84입니다. 아래쪽 회색 부분은 "c0 (fixed per-step cost)"로 표시합니다.
- 화살표 ①: chat q → B(빨간 점선). "B's step budget drops 100 → 50 ms: loses (0.84 − 0.67)/0.84 ≈ **20 %** of B's decode capacity while q lives".
- 화살표 ②: chat q → A(초록 실선, 손실 작음).
- 반대 경우: deepresearch q의 decode 한 step 비용은 A에서 Δ/(50 − 16.4), B에서 Δ/(100 − 16.4)라 A 쪽이 약 **2.5배** 비쌉니다.

**정직한 상태 표시 (슬라이드 하단 회색 박스, 내부 발표용 문구)**
- "Status: implemented; class separation not yet achieved — q's own KV/GPU-time dominates the loss, so classes still spread over all instances (open work)."
- 노트:
  - 측정에서 routing의 이득을 주장하지 않습니다(C20).
  - v0.4에서는 인스턴스별 TBT 중앙값이 두 대는 44 ms, 두 대는 70~75 ms로 나뉜 관측이 있었습니다(1회).

---

## 18~20쪽 평가

### 그림별 내용 (모두 ladder95: 요청의 출력 토큰 95 % 이상이 deadline ladder 안이면 성공; swe는 TTFT 7 s + 75 ms/token)

| 파일 | 설정 | 시스템 | 지표 | 반복 |
|---|---|---|---|---|
| `request_goodput_1x3.png` | (a) Llama-3.1-70B ×4, 섞인 한 시간 trace(약 9.8만 도착) (b) 8B ×8 표준 budget (c) 8B ×8 절반 budget | vLLM, Llumnix SLO, PolyServe, llm-d, FluidServe | 왼쪽 축 request goodput(req/s, SLO를 지킨 요청 수/초), 오른쪽 축 거절률 | 70B 기준선 각 2회, FluidServe 1회(v0.62). 8B FluidServe 2회(std)·1회(half)(v0.61). **8B Llumnix SLO는 시뮬레이션 1회**(실측 run은 결정 평균 899 ms로 무효). 8B llm-d·vLLM 1회. vLLM 70B는 논문 시기 EXP-109 run |
| `token_goodput_1x3.png` | 같음 | 같음 | token goodput(마감 안 토큰/s) + 거절률 | 같음 |
| `*_baselines*.png`, `*_1x2_*` | 같은 값에서 FluidServe를 뺀 것(8쪽용), 또는 두 패널 | | | |
| `admitted_rejection_1x3.png` (`_v2` 값 동일) | 같음 | 같음 | admitted SLO 달성률(거절 제외 분모) + 거절률 | 같음 |
| `combined_rejection_vs_attainment_v3_nohalf_connected.png` | 70B(원)와 8B 표준(사각), 같은 시스템을 선으로 연결 | 같음 | x = admitted 달성률, y = 거절률 | 같음 |
| `combined_norm_request_goodput_vs_rejection.png` | 세 설정 | 같음 | x = 거절률, y = request goodput ÷ FluidServe | 같음 |
| `70b_kv_batch_scatter.png` | 70B | vLLM 제외 4개 | cluster KV 점유 P50 대 batch P50 | 기준선 2회, FluidServe 1회 |
| `prefill_decode_plane.png` | 공개 trace 10종의 입력·출력 길이 | — | 11쪽(heterogeneity)용. 평가 아님 | |
| 논문 Fig 13 `class_latency_outcome_grid.pdf` (CSV `class_latency_outcome_rows.csv`) | 70B 한 시간 trace, **2026-08-31~09-01 논문 시기(EXP-109)** | vLLM, **Llumnix SLO 논문판**, PolyServe, llm-d, **FluidServe v0.4** | 클래스별 TTFT·TBT P50(막대)/P95(수염, 오차막대 아님), 결과 구성(met/missed/rejected/unfinished) | 각 2회 |

### 18쪽 Evaluation: Goodput

- **그림**: `request_goodput_1x3.png`.
- **효과**: 8쪽에서 `request_goodput_1x3_baselines.png`(FluidServe 없음)를 썼다면, 18쪽에서 같은 그림에 FluidServe 막대가 더해진 모습이 됩니다.
  - 주의: 두 PNG의 y축 범위가 다를 수 있습니다(70B 패널 최댓값 15.6 대 23.2). 같은 축으로 다시 그려야 겹쳐 보입니다.
- **제목 문구**: "FluidServe serves more requests within SLO, without rejecting more".
- **한 줄 요약 (CSV 값)**
  - 70B: FluidServe **23.25 req/s**(거절 15.0 %). llm-d 15.57(42.4 %), PolyServe 14.76(17.9 %), Llumnix SLO 11.95(15.3 %), vLLM 5.71(0 %).
  - 8B 표준: **151.5**(9.7 %). PolyServe 132.4(21.3 %), Llumnix SLO 69.4(38.4 %, sim), llm-d 50.8(70.0 %), vLLM 39.9(0 %).
  - 8B 절반 budget: **148.5**(12.3 %). PolyServe 127.2(22.6 %), llm-d 107.5(36.2 %), Llumnix SLO 104.7(27.2 %, sim), vLLM 40.4(0 %).
- **말로 덧붙일 것**
  - 거절률이 Llumnix SLO와 같은데(15.0 대 15.3 %) goodput이 거의 두 배입니다. 차이는 "받은 요청을 지켰는가"이고, 19쪽으로 이어집니다.
  - 각주: "FluidServe: v0.62 (70B, 1 run), v0.61 (8B); Llumnix SLO on 8B: simulation".

### 19쪽 Evaluation: SLO attainment vs rejection, then latency (두 장 권장)

**19-1 (권장 그림)**: `combined_rejection_vs_attainment_v3_nohalf_connected.png`
- 오른쪽 아래(받은 요청을 지키고 거절은 적음)가 이상적인 위치라고 화살표로 표시합니다.
- 숫자: 순서는 admitted 달성률 / 거절률입니다.
  - 70B: FluidServe **99.98 / 15.0**, llm-d 98.7 / 42.4, PolyServe 65.7 / 17.9, Llumnix SLO 51.6 / 15.3, vLLM 21.7 / 0.
  - 8B 표준: FluidServe **99.0 / 9.7**, llm-d 99.7 / 70.0, PolyServe 99.1 / 21.3, Llumnix SLO 66.4 / 38.4(sim), vLLM 24.6 / 0.
- **한 문장**: "Existing policies trade one failure for the other — llm-d protects admitted requests by rejecting 42–70 %, Llumnix SLO and PolyServe reject less but miss SLO on 34–48 % of admitted requests on 70B; FluidServe is the only one near 99 % admitted at ≤ 15 % rejection."
- 10쪽 P1(과잉 반응)을 실험 결과로 마무리하는 장입니다.
- 대안 그림은 `admitted_rejection_1x3.png`입니다(같은 값을 막대로, 절반 budget 포함).

**19-2 Latency per class**: 논문 Fig 13
- 그림 아래에 "paper-era runs (FluidServe v0.4, Llumnix SLO paper version)"을 적습니다.
- **효과**: 10쪽 사용자 질문("over-reject가 capacity를 남긴다는 것을 어떻게 보이나 → TTFT, TBT로?")에 대한 답이 이 그림에 있습니다. 거절을 많이 하면서도 받은 요청의 TBT가 budget보다 한참 낮으면, 그 인스턴스에는 쓰지 않은 처리 속도가 남아 있었던 것입니다.
- **한 줄 요약 (CSV, 2회 값)**
  - **llm-d**: deepresearch TBT P50 41.8 / 43.8 ms(budget 100 ms)인데 deepresearch 도착의 40.7 / 43.0 %를 거절했습니다. chat은 TBT 39.3 / 40.4 ms(budget 50)인데 40.7~51.6 %를 거절했습니다 → **over-rejection**.
  - **PolyServe**: chat TBT P50 62.0 / 62.4 ms > budget 50(chat 도착의 38.6~43.2 %가 SLO missed) → **over-admission**. 같은 run에서 deepresearch는 48.1 ms(budget 100)인데 50.7~56.0 %를 거절 → **over-rejection**. 한 시스템 안에서 두 오류가 같이 나타납니다.
  - **Llumnix SLO 논문판**: swe TBT 81.2~81.5 ms > 75, deepresearch TTFT P50 17.1~17.2 s > 10 s.
  - **FluidServe v0.4**: TBT P50이 chat 43.5, swe 70.7, deepresearch 71.1~71.2 ms로 budget 안이면서 가깝습니다. TTFT P50은 0.42 / 1.46~1.49 / 1.71~1.73 s입니다. 전체 met은 79.1~79.8 %(기준선 21.6~56.2 %).
  - vLLM은 TTFT P95가 수십 분(1.2k~1.7k s)이고 도착의 약 절반이 끝나지 않았습니다.
- 주의: TTFT·TBT는 끝난 요청만으로 잰 값이라, 많이 거절한 시스템은 남긴 요청만으로 빨라 보입니다. (c) 패널을 같이 보여야 합니다.

**선택(시간이 되면)**: `70b_kv_batch_scatter.png`
- 70B에서 Llumnix SLO는 KV P50 90.9 %, batch 895로 메모리를 끝까지 씁니다(과잉 수용 쪽).
- llm-d는 KV 39.9 %, batch 389로 남깁니다(과잉 거절 쪽).
- FluidServe는 45.1 %, 589입니다.
- 이 그림은 "자원을 얼마나 썼나"만 보여 주므로, 19-1 다음에 보조로만 씁니다.

### 20쪽 Scalability: 기존 데이터로 만들 수 있는 최소 슬라이드

**제목**: "Scalability (preliminary)". 사용자가 원하면 "future work"로 표시합니다.

**왼쪽: 인스턴스 수 (시뮬레이터)**
- 그림은 `results/aggregate_analysis/sim06/sim06_scaling_4panel.png`(SIM-06)입니다.
  - 설정: BLIS 시뮬레이터, 70B TP2, 4 → 128대. 인스턴스당 부하를 같게 하려고 독립 사용자 집단을 인스턴스 수에 비례해 겹쳤습니다.
  - 시스템: FluidServe **v0.62** 대 PolyServe. 점마다 결정론적 1회입니다.
- 숫자:
  - admitted 달성률: FluidServe 99.97 → 97.22, PolyServe 67.98 → 43.33.
  - 인스턴스당 goodput: FluidServe 2,933 → 2,245 tok/s, PolyServe 2,223 → 1,527.
  - 모든 도착 달성률: FluidServe 84.8 → 64.8, PolyServe 56.2 → 35.8.
- 한 문장: "Across 4–128 instances FluidServe keeps admitted requests on SLO (≥ 97 %) and stays ahead of PolyServe."
- 반드시 같이 말할 것: v0.62는 16대 이후 거절률이 15.0 → 33.4 %로 오릅니다. 원인 후보 두 가지를 코드에서 찾았고, 인과는 미확인입니다.
  - (1) 자리를 못 찾은 요청의 수요를 거부한 모든 인스턴스에 중복으로 적는 사용량 문턱 판정. 이 판정은 v0.7에서 없앴습니다.
  - (2) prefix 인덱스가 인스턴스 32대까지만 구분합니다(B2). 이 문제는 남아 있습니다.
  - 16대 이상은 실측과 대조하지 않은 외삽입니다.

**오른쪽: 결정 비용 (실측, 작은 표)**
- 70B ×4: 결정 하나의 평균 시간(잠금 대기 포함)은 v0.62 0.35 ms입니다. v0.7-alpha는 30.1 ms였고, 궤적을 매번 처음부터 다시 계산하던 것을 고쳐 v0.7-alpha-6에서 **1.08 ms**가 되었습니다(EXP-181/182, 각 1회).
- 8B ×8, 도착 약 171 req/s: v0.7-alpha-6 평균 **304.7 ms**로 아직 미해결입니다.
  - 원인: 거절과 hold가 많은 시간대에 gateway가 500 ms마다 다시 물어, 결정 호출이 초당 800건을 넘습니다.
- 시뮬레이터 32대 v0.62의 정책 계산만 재면 p50 0.249 ms, p99 0.867 ms입니다.
- 결론 문구: "Decision cost: solved at 4 × 70B, open at high request rates (re-ask storms) → next: reuse decisions when state is unchanged, concurrent decisions."

**권장**: 이 장은 정직하게 "preliminary + to-do"로 둡니다. 15쪽 목표에는 scalability를 넣지 않습니다.

---

## 21쪽 Summary

**Lessons we learned (3)**
1. **Admission fails on the signal, not the margin.** Existing tests leave out prefill interference, KV growth, or the remaining lifetime, so the same policy over-admits on one workload and over-rejects on another.
   - 노트: PolyServe는 chat에서 budget 50 ms 인스턴스를 71.4 ms로 돌리고, swe만 있는 trace에서는 TBT 52.9 ms·KV 0.38인데 58 %를 거절합니다(EXP-165/169).
2. **The binding resource depends on the request mix.**
   - 노트: 같은 70B 함대에서 chat ×2.5 trace는 TBT 49.0/50 ms인데 KV 0.37입니다(step 시간이 묶음). deepresearch만 있는 trace는 KV 0.99인데 TBT 72.9/100입니다(KV가 묶음). 고정된 margin이나 weight는 많아야 한 가지 구성에만 맞습니다.
3. **Placement decides how much capacity exists.** An instance runs at the pace of its tightest request, so spreading tight requests everywhere lowers every instance's capacity.
   - 노트: 70B에서 decode capacity가 budget 50 ms면 0.67, 100 ms면 0.84입니다.

**Novelty of FluidServe (3)**
1. **Commitment-based admission.** q is checked against every admitted request's own deadline ladder: prefill stall within slack, decode pace within each request's required pace. It is not checked against current load or against q's predicted latency alone.
   - 노트: 아홉 시스템 분류에서 "각 처리 중 요청의 자기 ladder"를 기준으로 삼는 것은 FluidServe뿐입니다(taxonomy 축 C).
2. **One model for both bottlenecks, no margins.** Step-time law + prefill table + survival-weighted physical KV trajectory. Which resource binds is computed per instance.
   - 각주: future-KV-peak admission은 Past-Future(ASPLOS '25)가 먼저 했습니다. 우리 것은 클래스별 분포, 물리 KV, cluster 차원으로의 확장입니다.
3. **Routing by capacity loss.** One unit (instance·ms) covers KV, GPU time, and the cost of lowering an instance's pace; there are no weights.
   - 노트: "in progress"를 붙입니다(C20).

---

## 22쪽 Discussion (항목마다 "FluidServe에 왜 중요한가" 한 줄)

- **Fairness & multi-tenancy** — FluidServe does not rank classes, but under overload any cost-based admission test passes small requests more often than large ones.
  - 노트: SIM-06 4대 v0.62에서 모든 도착 달성률이 chat 96.8 % 대 deepresearch 52.9 %였습니다.
  - 논점: 이 편향을 "차별"로 볼지, 테넌트별 보장(quota, rate limit)을 위에 얹을지 정해야 합니다. 도착 순서 원칙과 테넌트 격리를 어떻게 같이 둘지가 열린 문제입니다.
- **PD-disaggregation** — FluidServe's token-interval check exists to protect decoding requests from prefill stalls; with prefill and decode on separate pools that interference disappears, but KV transfer and two coupled admission decisions appear (TTFT at the prefill pool, TBT + KV at the decode pool).
  - 논점: Dynamo·llm-d 같은 production 스택이 PD를 쓰는 만큼, "받은 요청의 약속 기준 admission"이 PD에서도 성립하는지 보여야 합니다.
- **(추가 권장) Output-length distribution drift** — 분포는 offline으로 한 번 만들고 갱신하지 않습니다. 워크로드가 바뀌면 궤적 예측이 틀립니다.
  - 논점: Past-Future는 몇 분 단위로 온라인 갱신합니다. oracle 길이와 비교하는 민감도 실험이 필요합니다.
- **(추가 권장) Scheduler scalability** — 결정이 lock 하나로 직렬화되어 있습니다. 2 s 안에 답하지 못하면 gateway가 admission 없이 round-robin으로 넣습니다.

---

## 23쪽 Plan (Next target: ATC '27, Jan)

**마감일은 [미확인]**입니다. 사용자가 적은 "Jan"만 씁니다.

아래 순서로 적기를 권합니다. GPU 없이 시뮬레이터로 먼저 할 수 있는 것을 앞에 두었습니다.
1. **Fix the version to evaluate** (v0.62 vs v0.7). 70B에서는 차이가 없고, 8B에서는 v0.7-alpha-6가 약 10점 낮습니다.
2. **Close the 8B gap in the simulator.** 후보는 둘입니다: 메모리 예측 판정에 여유가 없는 것(C6), 사용량 문턱 판정이 맡던 몫(Q4). routing 순서만 바꾸는 것은 이미 원인에서 제외했습니다(SIM-16).
3. **Routing that actually separates classes** (C20). 그리고 같은 admission 아래 routing만 바꾸는 비교.
4. **Remove inherited constants.** hold/reject도 궤적으로 바꾸고(C17), 격자 256/16의 영향을 확인합니다(C23).
5. **Sensitivity.** 출력 길이 분포를 oracle과 비교하고, z = 1.65와 300 ms에 대한 민감도를 봅니다.
6. **Scalability.** 상태가 바뀌지 않았으면 직전 판정을 다시 쓰고, 결정을 동시에 처리하고, 인스턴스 수 대비 결정 시간 곡선을 시뮬레이터로 그립니다.
7. **Paper.** 과잉 반응 서사로 다시 쓰고, Past-Future를 related work로 넣고, 분류 표(4개 축)를 넣습니다.

---

## 확인하지 못한 것
- 실제 KV pool 크기: 17-C 예시의 1,000k는 설명용입니다.
- ATC '27 마감일.
- `request_goodput_1x3.png`와 `_baselines.png`의 y축 범위가 같은지는 열어 본 모양으로만 판단했습니다(70B 패널의 최댓값이 달라 다를 가능성이 큽니다).
- SIM-06에서 v0.62 거절률이 오르는 원인의 인과(코드 메커니즘만 확인).
- v0.7-alpha-6로 다시 잰 scaling 데이터는 없습니다.

## 관련 파일
- `/home/nxclab/llumnix_reproduce/ms_dev/ppt_figures_20261216/` (request_goodput_1x3, admitted_rejection_1x3, combined_rejection_vs_attainment_v3_nohalf_connected, 70b_kv_batch_scatter)
- `/home/nxclab/llumnix_reproduce/Agent_applications/agent_motivation_experiment/paper_figures/{request_goodput_1x3.csv, admitted_rejection_1x3.csv, 70b_admitted_rejection.csv, class_latency_outcome_rows.csv, class_latency_outcome_grid.pdf}`
- `/home/nxclab/llumnix_reproduce/Agent_applications/agent_motivation_experiment/results/aggregate_analysis/sim06/sim06_scaling_4panel.png`
- `/home/nxclab/llumnix_reproduce/project/research/2026-12-14_baseline-hyperparameters/reports/fluidserve-v0.7-alpha-6.md` (§2.2 판정, §5 남은 파라미터)
- `/home/nxclab/llumnix_reproduce/deploy/profiling/llama31-70b-b200-tp2/ttft.json` (prefill 8,192 토큰 p50 519.7 ms)
