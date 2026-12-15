# 사용자 서사 요약과 서사 주장별 기존 데이터 목록 (2026-12-15, 읽기만 함)

질문은 이렇게 이해했습니다. PPT와 ATC 리비전에 쓸 서사 다섯 항목(과잉 반응, 그 원인인 이질성, 튜닝 의존, SLO를 보지 않는 load balancer의 위치, routing이 쓸 수 있는 capacity를 정한다)에 대해 두 가지를 정리합니다. (a) 사용자가 이미 써 둔 것, (b) 지금 있는 실측·시뮬레이션 수치 가운데 각 주장을 간단히 보여줄 수 있는 것. 새 수치는 계산하지 않았습니다. 아래 수치는 `project/evidence.md`나 실험 파일의 결과 절에 있는 값만 옮겼습니다. 채점 규칙은 따로 적지 않으면 ladder95입니다.

---

## (a) 사용자가 이미 쓴 서사 (원문 인용과 위치)

**1. Notion "FluidServe" 페이지 → "Revision" → "v0.7 Storyline"** (https://app.notion.com/p/39a0cc07ac63808bb7c9da1ae337b22b, 2026-12-14 편집). 지금 서사의 원본입니다.
- High-level problem 세 개:
  - "Existing policies overreact: over rejects or over admits → SLO violations or underutilize, and the behavior is unpredictable"
  - "Existing policies needs explicit hyper-parameter tuning: which highly depends on and sensitive to cluster settings and performance."
  - "Existing policies lacks SLO-scalability: … agentic workflows consists of background search, coding, foreground interaction… need distinct latency targets. → strand or fragment the resources"
- Challenge: "Their behavior largely differs with settings e.g., SLOs, instances, models", "Admission and routing are tightly coupled". 이 목록에서 RL과 SLI 기반 strawman 항목은 취소선으로 지워져 있습니다.
- Problem (deep), "what makes existing policies overreact?":
  - "Ignores prefill interference … Existing policy들은 그 대신 단순히 overprovision 해버림 … → not a fundamental solution, hyper parameter tuning"
  - "보수적으로 만드는건 쉽지만, 공격적으로 하는건 어려움 — 한번 overload 되면 요청을 버리지 않고는 복구까지 시간이 오래 걸림 — preemption이 지속적으로 일어남"
  - "memory and compute bound? — batch latency — KV cache ignorance"
- Preliminaries: "Investigation on existing policies → llm-d, llumnix, polyserve, vllm, LMETRIC, past-future, Scorpio … needs categorization". 아래에 시스템 × (SLO 지원, SLO-aware routing, SLO-aware admission) 표가 있고 칸은 대부분 비어 있습니다.
- Design principles:
  - "keep the policy simple so that the behavior is predictable, eliminate hyperparameters"
  - "First come first serve … best effort tier도 없음"
  - "No runtime migration"
  - "지금 받은 요청은 앞으로 새로운 요청이 들어오지 않는다면 반드시 SLO를 맞춘다"
  - "Maximum affinity and minimum capacity loss"
- Evaluation: "Trace → dominant change", "ablation", "sensitivity to length estimation (VS. oracle)".
- 같은 페이지 "Todo & Idea"에 routing 아이디어가 있습니다: "**dispatch 했을때 cluster 전체가 잃는 capacity를 minimize 하도록 routing 하면?** … 그럼 affinity 많은 쪽(max) & capacity loss 적은(min)쪽으로? → 두 term 간의 weight tuning이 필요해지나?"
- "Revision Flow / useful artifacts" 항목: "Single decode batch → capacity constraints: tight decode speed instance → Speed cap is batch → Marginal KV cache space; loose decode speed instance → Speed cap is KV cache space → small batch". 이것이 "KV 병목인지 batch 병목인지는 클래스 구성에 따라 다르다"는 주장의 원형입니다.
- 공정성 원칙(같은 페이지 "System consistency" 6번): "class 별로 차별이 없어야 한다는게 … 동일한 양의 자원을 받아야 한다는건 아님 … FIFO에 가깝게".

**2. Notion Daily plan 2026-12-15** (https://app.notion.com/p/4370cc07ac6380cebc3dd1dcd5804c1d). 목요일 발표 틀로 적은 질문들입니다.
- "파라미터less 라고 주장할수있나?"
- "heterogeneity가 tuning을 complex 시킨다고 할수있나? 어떤 파라미터를 어떻게? — latency provisioning; prefix hit(kv cache), load balance (queue, RR) — prefill heavy → kv hit, decode heavy → batch — **결국 이건 overload를 못막는건데 이게 heterogeneity랑 무슨 상관?**"
- "Overreaction", "결과도 heterogeneous?", "SLO 정의는?"
- 고민: "KV hit과 load balance를 하는애들은 SLO aware한 decision 자체가 없는데 비교를 해야할까?", "admission/routing algorithm이 맞을까 system이 맞을까?"

**3. Notion Daily plan 2026-12-03·12-04.**
- 12-03: "LLM serving cluster의 capacity maximize 는 굉장히 어렵다 … compute는 capacity stranding, memory는 preemption." 같은 날 "확률 기반 outflow 예측 자체가 필연적으로 overprovision인가?"라고 묻고, inflow까지 넣으면 "Feedback cycle이 생기고 tuning twick 시스템이 될 가능성이 높으므로 일단 반려"라고 적었습니다.
- 12-04: "새로운 네러티브로 가려면 horizon 을 제거하는걸 검토해야함 … parameterless 하게 만들려면".

**4. 같은 Notion 페이지의 옛 서사(NSDI 이후 메모).** "Problems: 1. Imprecise load signal … 2. Mutually exclusive design of load balancing and load shedding … 3. SLO, service tier diversity → diverse ideal operating region"이 있고, "Capacity stranding … Instance partitioning (dedicate) 방식으로 하면 capacity stranding이 생긴다?"가 있습니다.

**5. 사용자 목소리가 아닌 자료(구분해서 읽어야 함).**
- Notion "Reframing*" 페이지(10-21)는 문체와 출처 표시로 보아 GPT가 쓴 글을 붙여 넣은 것입니다. 거기서 쓸 만한 문장은 "Resource consumption이 아니라 requirement composition이 capacity를 바꾼다"입니다. 다만 같은 글이 PolyServe에도 tier autoscaling과 lazy promotion이 있다고 경고합니다.
- `project/notes/atc-direction.md`, `atc-experiments.md`, `atc-paper.md`, `atc-v062-code.md`(2026-11-30)는 문체로 보아 에이전트가 저자를 위해 쓴 메모입니다. 그 메모의 중심축은 "병목에 따라 요청을 받는 비용이 달라지는 cluster admission"이고, 지금 서사보다 판정 5(사용량 문턱 판정)에 기대고 있습니다. 판정 5는 v0.7에서 빠졌으므로 그 축은 지금 서사와 맞지 않습니다.
- 저장소 티켓 D1(도착 순서 admission), D2(capacity 손실이 가장 작은 곳으로 routing), Q4(판정 5의 클래스 차별 몫)에는 사용자 결정이 인용되어 있습니다.

---

## (b) 주장별 근거 목록

공통 주의: "세션 간"은 다른 날 잰 run끼리의 비교이고 판정 문턱이 4.6점입니다. SIM은 결정론적 시뮬레이션 1회이고, 같은 입력이면 같은 값을 냅니다.

### 주장 1. 기존 정책은 과잉 반응한다: 너무 많이 거절하거나(under-admit) 너무 많이 받는다(over-admit)

| 근거 | 무엇을 보여주나 | 값 (분모, 반복 수) | 주의 |
|---|---|---|---|
| **EXP-169 §2·§5.2 표** (`experiments/EXP-169_capacity-root-cause.md`). 기존 run을 분석만 했고 새 run은 없음. 70B × 4, trace 네 개 | 같은 엔진 출력에서 정책마다 운전점이 다르다는 것. **가장 단순한 한 장의 그림이 될 수 있는 표** | **chat 2.5배**: 엔진이 만든 토큰은 v0.6 20,548, PolyServe 20,705, Llumnix SLO 20,629 tok/s로 거의 같습니다. 그런데 마감을 지킨 비율(goodput ÷ 엔진 출력)은 0.97, 0.39, 0.37이고, 엔진 토큰 간격은 49.0, 71.4, 77.6 ms(budget 50)입니다. 이것이 **과잉 수용**입니다.<br>**swe만**: PolyServe 52.9 ms·KV 0.38, llm-d p90 63.6 ms(budget 75). 이것이 **과소 수용**입니다. Llumnix SLO는 117.3 ms·KV 0.99·모든 도착 2.65입니다. 각 2회 평균 | 기준선 run과 v0.6 run은 다른 세션입니다. FluidServe는 v0.6 값이고, 지금 버전으로 다시 잰 것이 아닙니다 |
| EXP-169 §5.3 요약 | 과잉 반응의 공통 원인 네 가지 | ① 예측하는 step 시간이 실측의 0.46~0.77이고 decode만 예측하므로 더 받게 됩니다. ② KV를 세는 방식이 다릅니다. PolyServe는 물리 KV 30~60 %에서 멈추고, Llumnix SLO는 KV를 보지 않아 1.00까지 갑니다. ③ 클래스가 섞이면 판정 기준이 가장 빡빡한 클래스로 내려갑니다. ④ 경로 선택이 한 엔진에 몰립니다 | 서술형 결과입니다 |
| evidence §11.1 (EXP-175, 70B 섞인 trace, 새 gateway, 2회) | PolyServe의 과소 수용과 과잉 수용이 한 run 안에 같이 나타남 | PolyServe: KV 평균 0.42, chat admitted 54.96(받은 chat의 45 %가 마감을 놓침), deepresearch 거절 56.29 % | 같은 chain에서 잰 값입니다 |
| evidence §15 (EXP-180·165, 단일 클래스 trace) | 기준선이 trace마다 서로 반대 방향으로 실패함 | PolyServe의 admitted는 chat 2.5배 29.65/28.52(과잉 수용), swe만 99.72/99.83(거절 57.9 %, 과소 수용). Llumnix SLO는 swe만 admitted 4.85, preemption 9,302, deepresearch만 0.97 | 세션 간입니다. 기준선 중 일부는 옛 gateway로 쟀습니다 |
| evidence §4.6 (논문 그림 5, Llumnix* 엔진 하나, 12분, n=1) | 과잉 수용 뒤 회복되지 않는 모습의 시계열 | KV 23.2~100 %, 실행 중 요청 59~392, 토큰 간격 25.0~378.6 ms, 그 12분 거절 28.3 % | 1회이고 admitted 분모입니다 |
| evidence §4.14 (그림 18, 평균 규칙, 1~2회) | 예산을 풀면 Llumnix*가 오히려 나빠짐(과잉 수용) | token goodput: k=0.7에서 6,125, k=1.3에서 1,540 | 평균 규칙이므로 ladder95 표와 섞지 않습니다 |

### 주장 2. 근본 원인은 workload 이질성이다

| 근거 | 값 | 주의 |
|---|---|---|
| EXP-169 §5.3 ③. 클래스가 섞이면 가장 빡빡한 budget이 batch 전체에 걸림 | llm-d(`podMinTPOTSLO`), PolyServe promotion, Llumnix SLO 변경 구성이 모두 chat의 50 ms를 swe·deepresearch에도 적용합니다. 이것이 "섞인 trace에서 기준선과 벌어지는 차이의 주된 원인"으로 적혀 있습니다. 섞인 trace에서 동시 처리 수는 llm-d 99~103, v0.6 167입니다 | 원인을 분해한 측정이 아니라 각 정책의 로그를 해석한 것입니다 |
| evidence §4.13 (그림 17, n=1) | FluidServe는 인스턴스별 토큰 간격 중앙값이 두 대는 44.0·44.8 ms, 두 대는 70.2·71.3 ms입니다. affinity와 cap을 끈 run은 네 대 모두 44.8~44.9 ms입니다 | 각 1회입니다. 같은 run에서 goodput은 차이가 없습니다(주장 5 참조) |
| **반론이 되는 데이터**: evidence §15 단일 클래스 | 이질성이 없는 단일 클래스 trace에서도 기준선이 크게 실패합니다(PolyServe chat만 모든 도착 20.43, Llumnix SLO swe만 2.66) | **실패가 이질성만으로 생기는 것은 아닙니다.** 단일 클래스에서의 실패는 예측 오차와 KV 회계에서 옵니다. "이질성 = 근본 원인"은 범위를 좁혀 써야 합니다. 클래스 사이의 이질성과 배치 조건(모델, budget, 도착률) 사이의 이질성을 나눠 쓰는 것을 권합니다 |
| 배치 조건에 따라 순위가 뒤집힘: §10.1과 §11 | v0.6은 8B 표준 budget에서 PolyServe에 집니다(63.53 대 77.95). 70B에서는 이깁니다(80.69 대 53.80) | 8B와 70B의 trace가 다릅니다 |

### 주장 3. 기존 시스템은 hyperparameter에 의존하고, 이질적인 조건에서는 단 하나의 최적 설정이 없다

**기준선의 손잡이:**

| 손잡이 | 근거 | 값 | 주의 |
|---|---|---|---|
| **llm-d가 예측하는 latency 분위수(p90 대 p50)**. 사용자가 말한 "보수적인 latency 예측 계수"에 가장 직접 대응 | EXP-166·167, revision.md, evidence §4.9a. 각 2회 | 섞인 trace에서 p90 → p50으로 바꾸면 모든 도착 +6.3, 거절률 −9.5, admitted −4.6, 받은 chat의 36 %가 budget을 넘습니다. swe만에서는 admitted 93.6 → 67.6, chat 2.5배에서는 admitted 99.47 → 95.97입니다. 지표마다, trace마다 더 나은 쪽이 다릅니다 | llm-d는 반복 간 편차가 큽니다(최대 14점) |
| **Llumnix SLO 논문판 대 수정판**(처리 중 요청 기준 TPOT 판정) | EXP-141(정적 35 req/s, 3회), EXP-143(한 시간, 1회), EXP-168(한 시간, 2회) | 정적 trace에서는 admitted 38.3 → 25.8로 **나빠지고**, 한 시간 trace에서는 모든 도착 27.69 → 43.58로 **좋아집니다**. 같은 바꿈이 workload에 따라 반대 방향입니다 | 0.9 계수 자체를 sweep한 데이터는 **없습니다** |
| PolyServe의 tier 길이 표 | evidence §6의 12번. EXP-126(결함 있는 표)과 EXP-176(고친 표) | 8B 절반 budget에서 request goodput 92.7 대 127.23 r/s | 세션과 gateway가 다르고, 결함이 이 차이를 얼마나 설명하는지는 확인되지 않았습니다 |
| PolyServe의 SLO 배수 (§4.14, 평균 규칙) | | k=1.0에서 3,961, k=1.3에서 13,738 tok/s. 예산을 넓혀도 지연 분포는 그대로입니다 | 1~2회 |

**FluidServe 자신의 옛 손잡이들.** 이 데이터는 주장을 보여주지만, 동시에 "우리 옛 버전도 그랬다"는 뜻입니다. v0.7이 parameterless를 주장하는 동기로 쓸 수 있습니다.

| 손잡이 | 근거 | 값 | 주의 |
|---|---|---|---|
| horizon h | §4.11, 평균 규칙, 2회 | 모든 도착이 h=1에서 34.8, h=25에서 82.8, h=100에서 74.5, h=500에서 49.2 | |
| 판정선 계수 0.9 → 1.0 | EXP-161, 2회 | 모든 도착 +4.9, 그러나 swe admitted 99.65 → 97.90 | |
| class instance cap | §6의 3번. EXP-134·135, 2회 | 정적 trace에서 +12점, 한 시간 trace에서는 중립 | |
| 길이 프로파일 배수 | archive EXP-63, 옛 버전, swe 30초 규칙 | ×2.0이 ×1.0보다 +5.59 | archive 데이터입니다 |
| gateway 대기 창(35 s 대 5 s) | archive EXP-83, 옛 규칙, 2회 | 35 req/s에서 +10.9, 45 req/s에서 +17.1 | **사용자가 기억한 ">10점"은 이것입니다.** 기준선의 손잡이가 아니라 FluidServe의 손잡이였습니다 |
| 대기(pend) | SIM-18, alpha-6, 70B | 끄면 모든 도착 86.60 → 84.43(문턱 안), swe만 잠정적으로 다름 | |

**과잉 provisioning의 근거:**
- PolyServe의 KV 평균은 0.42(70B, §11.1)와 0.50(8B, §10.1)이고 preemption은 0입니다.
- llm-d p90은 chat 2.5배에서 44 ms(budget 50)로 돕니다(EXP-169).
- 반대쪽 근거도 있습니다. v0.6은 8B에서 preemption 52,335회이고 PolyServe에 집니다(§10.1). 엔진을 끝까지 쓰는 정책이 preemption 비용을 치르는 예입니다.

### 주장 3b. KV 병목인지 batch(토큰 간격) 병목인지는 클래스 구성과 배치 조건에 따라 다르다

이 주장은 **기존 데이터가 가장 강한 주장**입니다.

| 근거 | 값 |
|---|---|
| **EXP-169 §2**: 같은 70B 함대, v0.6 | chat 2.5배는 토큰 간격 49.0/50 ms에 붙어 있고 KV는 0.37입니다(batch 병목). deepresearch만은 KV 0.99이고 토큰 간격은 72.9/100 ms입니다(KV 병목). swe만은 79.1/75 ms, KV 0.66입니다 |
| **evidence §13.4** (EXP-177·178) | 8B 표준에서는 KV 쪽 문턱이 필요합니다. A(KV 쪽 문턱) 88.41/88.64 대 T(GPU 시간 쪽만) 76.47이고, 메모리 판정 하나로만 막힌 평가가 1,141만 회입니다. 8B 절반에서는 GPU 시간 쪽이 일합니다(T 87.28 ≈ D3 87.43, 각 1회). 70B에서는 메모리 판정 하나로만 막힌 평가가 약 2.5천 회, KV 평균 0.40이고, 토큰 간격 판정 하나로만 막힌 평가가 49,522/43,772회입니다(§11.3) |
| §12.4 (8B 더 빡빡한 budget) | 불가 판정의 거의 전부가 토큰 간격 판정(약 180만 회)이고, 메모리는 3,600~5,200회입니다 |
| §18 (SIM-09, 판정 5를 끈 비교) | 같은 판정을 끈 효과가 조건마다 다릅니다. 8B 표준 −15.03점, 70B 섞인 trace 차이 없음 |

### 주장 4. SLO를 보지 않는 load balancer(vLLM router, LMetric, Llumnix load-balance)를 어디에 놓을까

| 근거 | 값 | 주의 |
|---|---|---|
| vLLM* (`vllm-router` 0.1.15 `cache_aware`), 정적 sweep §4.10 | token goodput이 25 req/s에서 12,444(FluidServe 12,296과 같음)이고 70 req/s에서 658입니다. admission이 없어 과잉 수용이 극단까지 갑니다 | 다른 세션입니다. 70 req/s는 1회입니다 |
| vLLM*, 한 시간 trace §4.9 | 거절 0 %, 미완 52.0 %, 모든 도착 21.7 | |
| Llumnix load-balance | ladder95로 잰 적이 **없습니다**. archive EXP-53(평균 규칙, swe 30초)의 45 req/s 값이 32.1(Llumnix SLO 52.4)뿐입니다 | |
| LMetric | 구현과 측정이 없습니다. 분석만 있습니다: `project/research/2026-12-02_routing-capacity/q5_lmetric-mooncake-scenarios.md`의 결론은 "남에게 지우는 비용" 대 "자기 비용"의 차이가 결정을 바꾸는 경우가 좁다는 것입니다 | |

제안하는 위치: 이 시스템들은 routing만 하고 admission이 없는 정책이므로 "과잉 수용 쪽의 극단"으로 놓을 수 있습니다. 또는 같은 admission 위에 routing만 바꾼 비교(아래 빈 곳 2)로 다룰 수 있습니다. 12-15 메모의 고민("비교를 해야할까?")에 대한 답의 재료입니다.

### 주장 5. 요청을 어디로 routing하느냐가 쓸 수 있는 capacity를 정한다

| 근거 | 값 | 주의 |
|---|---|---|
| EXP-169 ③, §4.13, §4.5 | llm-d는 chat을 네 대에 모두 둡니다(인스턴스별 chat 비중 59.9~65.5 %). chat이 실제로 퍼진 인스턴스 수(1/Σs²)는 FluidServe 1.64, llm-d 3.45입니다 | 메커니즘을 보여주는 데이터입니다 |
| **반대 방향 데이터 ①** §4.12 (EXP-138, n=1) | affinity와 cap을 끈 쪽이 goodput 11,682 대 11,586~11,636, 거절 16.2 % 대 19.9~20.6 %로 오히려 조금 높습니다 | 1회입니다 |
| 반대 방향 데이터 ② EXP-132 | 선호만 끈 run은 −1.4~−2.2점으로 문턱 안입니다. "분리의 86 %를 판정 조건이 혼자 만든다"고 기록되어 있습니다 | |
| 반대 방향 데이터 ③ **SIM-16** | v0.7의 손실 routing을 v0.62의 정렬 순서로 바꿔도 네 조건 모두 모든 지표가 차이 없습니다(8B 표준 80.75 대 81.89). 사전에 정한 구간에서 deepresearch는 여전히 여덟 대 모두로 갔습니다 | |
| 반대 방향 데이터 ④ C20·SIM-14 | 손실 routing은 클래스를 모으지 않습니다. v0.62의 분리는 정렬 순서가 아니라 판정 5가 만든 것으로 보입니다(잠정) | |

**지금 상태(v0.7-alpha-6)는 이렇습니다.**
- 70B 섞인 trace: 실측(EXP-182)이 86.29, v0.62가 84.80이고 지표마다 차이가 없습니다. deepresearch 모든 도착만 높습니다.
- 8B 표준: 실측 78.80 대 v0.61 88.83/89.53입니다. 시뮬레이션(SIM-17)은 81.38 대 89.95입니다.
- 따라서 "routing이 capacity를 정한다"는 **메커니즘은 그림으로 보일 수 있지만, goodput으로 이어진다는 측정은 아직 없습니다.**

---

## (c) 빈 곳과 가장 싸게 채우는 방법

1. **기준선 손잡이 sweep이 없습니다.** Llumnix SLO의 0.9 계수, PolyServe tier 길이 배수, llm-d 분위수를 같은 trace에서 바꾼 sweep이 필요합니다.
   - 가장 싼 방법: BLIS 시뮬레이션을 기존 요청 표로 돌리는 것입니다. CPU만 쓰고 결정론적입니다.
   - 조건은 시뮬레이터가 실측과 맞는 단일 클래스 trace 셋과 8B 표준·절반으로 합니다. SIM-07에서 단일 클래스는 다른 지표가 0개였고, 섞인 trace의 PolyServe·Llumnix SLO는 다른 지표가 4개였습니다.
   - "조건마다 최적 계수가 다르다"를 한 그림으로 보일 수 있습니다.
   - 계수 격자는 결과에 영향을 주는 숫자이므로 먼저 사용자 승인이 필요합니다.
2. **routing만 바꾼 비교가 없습니다.** 같은 admission(alpha-6 또는 v0.62) 위에서 routing만 least-load, prefix 우선(LMetric 근사), 같은 클래스 수, 손실 최소로 바꾸는 시뮬레이션입니다. SIM-16의 틀(`--fluidserve-traj-routing`)을 다시 쓸 수 있습니다. 주장 4와 5를 함께 채웁니다.
3. **병목 종류 표 하나.** 기존 run의 "판정 하나로만 막힌 평가" 횟수(메모리 판정 대 토큰 간격 판정)를 70B 섞인 trace, 70B 단일 클래스 셋, 8B 세 budget으로 한 표에 모으면 됩니다. 새 run은 필요 없습니다. 값은 §11.3, §12.4, §13에 일부 있고, 8B 절반과 단일 클래스는 대시보드 recorder에서 읽어야 합니다.
4. **과잉 반응의 시계열.** EXP-168·175의 PolyServe·Llumnix SLO run과 FluidServe run으로 엔진 토큰 간격 ÷ budget, KV, 거절률을 같은 시간축에 그리면 됩니다. EXP-169의 `analysis_scripts/capacity/engine_work.py`와 결과 `/home/nxclab/scratch/capacity/engine_work.tsv`를 재사용합니다. 그림 5는 1회 run이라 대체가 필요합니다.
5. **"overload에서 회복이 오래 걸린다"는 직접 측정이 없습니다.** 부하 상승 뒤 하강 구간에서 회복 시간을 잰 데이터가 없습니다. 섞인 trace의 15분 경계 앞뒤를 기존 run에서 잘라 보는 분석이 가장 쌉니다.
6. **parameterless 주장의 걸림돌.** v0.7에는 승인되지 않은 계산 격자가 있고(C23), 판정 D의 여유 방법이 미정이며(C6), pend 시간 상수 35 s와 500 ms가 남아 있습니다. 발표에서는 "조정할 손잡이를 줄였다"까지만 주장하는 것이 안전합니다.

**관련 파일**
- `/home/nxclab/llumnix_reproduce/project/evidence.md` (§4.5, 4.6, 4.9, 4.10, 4.11, 4.12, 4.13, 4.14, 4.9a, 6, 10~18)
- `/home/nxclab/llumnix_reproduce/Agent_applications/agent_motivation_experiment/experiments/` 아래 `EXP-169_capacity-root-cause.md`, `EXP-166_*`, `EXP-167_*`, `EXP-168_*`, `EXP-180_*`, `EXP-181_*`, `EXP-182_*`, `SIM-16_*`, `SIM-17_*`, `SIM-18_*`
- archive의 `EXP-63_profile-sensitivity.md`, `EXP-83_hold-window-control.md`
- `/home/nxclab/llumnix_reproduce/project/issues/` 아래 `C20`, `D1`, `D2`, `Q1`, `Q2`, `Q4`, `C6`
- `/home/nxclab/llumnix_reproduce/project/research/2026-12-02_routing-capacity/` 아래 `q5`, `q6`

Notion에서는 "FluidServe 연구 티켓" 데이터베이스의 행을 따로 조회하지 않았습니다. 티켓의 원본인 저장소 파일을 읽었습니다.