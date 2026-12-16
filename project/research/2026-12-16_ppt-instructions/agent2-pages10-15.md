# 10~14쪽과 숨긴 25쪽 검토: 문제 정의 P1~P3와 challenge

덱과 저장소 파일은 하나도 고치지 않았고 읽기만 했습니다. 수치는 `project/evidence.md`, EXP-158·165·166·167·169 실험 기록, `paper_figures/`의 CSV에서 옮겼습니다. 새로 계산한 것은 step 시간 법칙(엔진 한 step의 시간을 KV 양과 batch 크기로 적은 식)에 넣은 예시 숫자뿐이고, 그 숫자에는 모두 "illustrative"라고 표시했습니다.

## 0. 계층 결정과 그 이유

사용자의 의심이 맞습니다. 지금의 "P1. over-reacts"는 P2·P3와 수준이 다릅니다.
- **Overreaction은 결과로 보이는 증상입니다.** 기준이 되는 지표는 admitted 달성률(받아들인 요청 중 SLO를 지킨 비율)과 거절률입니다.
- **P2(어느 자원이 병목인지)와 P3(어디에 배치하는지)는 그 증상을 만드는 메커니즘입니다.**

증상과 원인을 같은 번호 목록에 넣으면 듣는 사람은 "P1이 P2·P3의 결과 아닌가?"라고 묻게 됩니다. 그래서 아래처럼 나눕니다.

| 수준 | 쪽 | 내용 |
|---|---|---|
| 관찰 (증상) | 8~9 | 기존 AR 정책은 overreact한다. 같은 정책이 어떤 workload에서는 너무 많이 받고(over-admit), 다른 workload에서는 너무 많이 거절한다(over-reject) |
| 관찰의 확인 | 10 | 두 방향 모두 capacity를 낭비한다. over-reject였던 경우에도 step 시간과 KV 양쪽에 여유가 있었다 |
| 원인 (한 문장) | 11 위쪽 | 이질성 때문에 "요청 하나를 더 받는 비용"이 workload에 따라 달라지고, 그래서 고정된 규칙의 오차 부호(너무 많이 받는 쪽인지 너무 적게 받는 쪽인지)도 workload에 따라 바뀐다 |
| 메커니즘 P1 | 11 | 그 비용은 요청이 머무는 동안 내내 치르는데, 얼마인지는 받을 때 모른다(출력 길이 이질성) |
| 메커니즘 P2 | 12 | 어느 자원(step 시간인지 KV인지)이 묶일지는 SLO와 길이 구성이 정한다 |
| 메커니즘 P3 | 13 | 어느 인스턴스에 놓느냐에 따라 같은 요청이 쓰는 capacity가 달라진다 |
| Challenge C1 | 14 | 고정 margin을 튜닝하는 방식은 한 workload에서만 맞는다 |
| Challenge C2 | 15 | 부하 신호(KV, batch, queue)를 그대로 쓰면 SLO 위험을 알 수 없다. 요청마다의 마감 결과로 바꿔야 한다 |

**P1~P3를 이질성 하나에 묶는 문장**은 이렇게 씁니다. "Heterogeneity (different prompt/output lengths and TTFT/TBT budgets, with a mix that changes over time) makes the cost of admitting one request depend on (P1) its own unknown future, (P2) which resource the current mix is short of, and (P3) which instance it lands on."

**튜닝(13쪽)은 P1으로 올리지 않고 challenge로 둡니다.** P는 workload와 하드웨어가 가진 성질이고, challenge는 "가장 쉬운 해결책이 왜 안 되는가"입니다. 튜닝은 기존 해결책 쪽의 성질이라 challenge가 맞습니다. 이렇게 나누면 뒤의 FluidServe 세 축과 한 칸씩 맞습니다.
- P1과 C2 → "받은 요청들의 약속(마감 사다리)으로 판정한다". 마감 사다리는 i번째 토큰의 마감이 도착 시각 + TTFT 예산 + i × TBT 예산이라는 뜻입니다.
- P2 → "두 병목을 한 모델로 계산한다".
- P3 → "쓰는 capacity가 가장 작은 곳에 배치한다".
- C1 → 설계 목표 "성능에 민감한 손잡이를 줄인다".

**페이지 수 선택지.** 위 표대로 하면 한 쪽이 늘어납니다(새 11쪽, 기존 11→12, 12→13, 13→14, 14→15). 쪽 수를 유지해야 하면 P1을 10쪽 아래 절반에 합칩니다.

**한 가지 단서.** 9쪽의 단일 클래스 trace에서도 기준선이 실패합니다. 그러니 "이질성이 유일한 원인"이라고 쓰면 안 됩니다. 대신 이렇게 씁니다. "같은 정책이 workload(SLO, 길이)마다 반대 방향으로 실패한다. 이것 자체가 workload 간 이질성의 효과이고, 섞인 trace에서는 그 두 방향이 한 run 안에서 동시에 나타난다."

---

## 9쪽 (범위 밖이지만 연결 때문에 한 줄)

- 9쪽의 표는 EXP-165와 EXP-169의 값과 일치합니다. 70B × 4대, 단일 클래스 한 시간 trace, 각 2회 평균입니다.
- 머리글을 **"Each policy over-admits on one workload and over-rejects on another (= overreaction)"**으로 바꾸고, "overreaction"이라는 말을 여기서 처음 정의합니다.
- 색 규칙을 하나로 정합니다. 빨강은 over-admit(admitted가 낮음), 주황은 over-reject(admitted ≈ 100인데 거절률이 높음)입니다.
  - 지금 llm-d chat "99 / 38 %"가 빨강인데, 이 칸은 over-admit이 아닙니다.
  - PolyServe research "100 / 68 %"와 coding "100 / 58 %"는 주황이 맞습니다.
  - Llumnix SLO 세 칸과 PolyServe chat "29 / 31 %"가 빨강이어야 합니다.

---

## 10쪽: Overreaction wastes capacity in both directions

**제목**: `Overreaction Wastes Capacity in Both Directions`

**본문 (슬라이드, 영어)**
- Over-admission: engines run past the TBT budget → admitted requests miss their SLO
- Over-rejection: requests are rejected while **both** step time and KV cache still have room
- The same policy shows **either** error depending on the workload → the error comes from the workload, not from a single bad threshold

**그림 (새로 그림, 네이티브 scatter): "operating point" 그림**
- x축: `Engine TBT / TBT budget`. 0.4~1.6이고, x = 1에 세로 점선을 긋습니다.
- y축: `KV-cache usage (mean)`. 0~1이고, y = 0.95에 가로 점선을 긋습니다.
- 왼쪽 아래 사각형(x < 1, y < 0.95)을 연한 회색으로 칠하고 "room left on both resources"라고 적습니다.
- 점 하나가 (정책, trace) 하나입니다. 색은 정책, 모양은 trace입니다(원 = chat, 사각 = coding(swe), 삼각 = research(deepresearch)).
- 점 옆에 거절률을 적습니다.
- 넣을 값은 아래 표입니다. 출처는 EXP-169 §2 표이고, 각 2회 평균입니다. 엔진이 잰 토큰 간격과 KV는 5~55분의 평균입니다.

| trace (TBT 예산) | 정책 | 엔진 TBT ms → 비 | KV | 거절률 % | admitted % |
|---|---|---|---|---|---|
| chat 2.5배 (50) | PolyServe | 71.4 → 1.43 | 0.58 | 31.3 | 29.1 |
| | Llumnix SLO | 77.6 → 1.55 | 0.65 | 31.4 | 31.3 |
| | llm-d | 44.2 → 0.88 | 0.32 | 38.5 | 99.5 |
| coding만 (75) | PolyServe | 52.9 → 0.71 | 0.38 | 57.8 | 99.8 |
| | llm-d | 63.6 → 0.85 | 0.48 | 54.5 | 93.6 |
| | Llumnix SLO | 117.3 → 1.56 | 0.99 | 44.8 | 4.8 |
| research만 (100) | PolyServe | 49.1 → 0.49 | 0.60 | 68.3 | 100.0 |
| | llm-d | 63.9 → 0.64 | 0.49 | 82.6 | 86.7 |
| | Llumnix SLO | 77.6 → 0.78 | **1.00** | 51.3 | 0.95 |

그림에서 읽히는 것은 세 가지입니다.
- **오른쪽이나 위로 벗어난 점이 over-admit입니다.** Llumnix SLO research는 x가 1보다 작지만 KV가 1.00이고 preemption이 약 2만 회여서, 받은 요청이 첫 토큰 마감을 놓칩니다.
- **회색 사각형 안에서 거절률이 50~83 %인 점이 over-reject입니다.** PolyServe의 coding과 research, llm-d의 coding과 research가 여기에 있습니다.
- **같은 색(같은 정책)이 사각형 안팎에 모두 있습니다.** PolyServe가 대표적입니다.

**(선택) 기준점.** FluidServe v0.6 점을 속이 빈 회색 표시로 넣으면 "실제 한계가 어디인지"가 보입니다.
- chat: 0.98 / 0.37 / 거절 31.8 %
- coding: 1.05 / 0.66 / 44.6 %
- research: 0.73 / 0.99 / 60.6 %

**사용자 질문 "over reject는 capacity가 있음을 어떻게 보이지? TTFT, TBT로?"에 대한 답**

근거 세 겹을 이 순서로 씁니다.
1. **엔진 쪽 여유는 TBT ÷ 예산과 KV를 같이 보여 줍니다.** 위 그림이 그것입니다. 한쪽만 보면 반박당합니다. "TBT는 남았지만 KV가 찼다"거나 그 반대일 수 있기 때문입니다. 두 자원이 동시에 남았다는 것이 근거입니다. 예: PolyServe coding은 52.9/75 ms이고 KV 0.38인데 요청의 57.8 %를 거절했습니다.
2. **TTFT는 쓰지 않습니다.** 섞인 trace에서 받은 요청의 TTFT ÷ 예산 중앙값이 네 정책 모두 0.06~0.13입니다(`paper_figures/70b_slo_headroom.png` 왼쪽 패널). 그래서 TTFT로는 정책이 구분되지 않습니다. 같은 그림의 오른쪽 TBT 패널은 쓸 수 있습니다.
   - llm-d가 받은 요청의 TBT ÷ 예산 중앙값은 0.65(r1)와 0.69(r2)입니다. 그런데 거절률은 40.6~44.2 %입니다(EXP-167 p90, 2회).
   - 그림을 바로 쓸 수 있는 대체안입니다. 다만 FluidServe 점은 v0.62 1회입니다.
3. **같은 trace를 다른 정책이 실제로 처리했습니다.** coding만 trace에서 FluidServe v0.6은 거절 44.6 %에 admitted 97.7 %였고, PolyServe는 거절 57.8 %였습니다. 약 13점의 도착은 받아도 SLO를 지킬 수 있었던 요청입니다. 세션이 달라서 판정 문턱은 4.6점이고, 13점은 그것을 넘습니다.

**쓰지 말 것 세 가지**
- **"Avg SM / memory utilization"(25쪽 메모).**
  - nvidia-smi의 GPU utilization은 커널이 돈 시간의 비율이라 decode가 돌기만 하면 100 %에 가깝습니다.
  - GPU 메모리 사용량은 vLLM이 시작할 때 KV pool을 미리 잡아 두므로 늘 일정합니다.
  - 써야 하는 것은 vLLM의 `kv_cache_usage_perc`(사용 중인 KV block의 비율)와 엔진이 잰 토큰 간격입니다.
- **`70b_reject_with_room.csv`의 비율.** 기준선 60~99.6 %, FluidServe 80.4 %입니다.
  - 기준이 느슨합니다. "그 초에 prompt만큼의 KV가 비어 있고 TBT가 예산 아래인 엔진이 하나라도 있었는가"만 봅니다. 요청이 앞으로 만들 KV와, 그 요청이 추가하는 step 시간은 보지 않습니다.
  - 그래서 FluidServe와 기준선이 잘 구분되지 않습니다.
- **EXP-158(shadow)의 수치.** 같은 상태에서 판정선을 0.9에서 1.0으로 바꿔 다시 계산하면, v0.5가 거절한 요청의 96~99 %에 대해 받아 줄 인스턴스가 있었습니다. 이 값은 FluidServe의 옛 0.9 margin이 over-reject했다는 근거입니다. 그러나 이 run은 swe TTFT 예산이 잘못된 설정(11.8 s)으로 돌았다는 정정이 붙어 있고, "이득의 상한"으로만 읽어야 합니다. 발표에서는 빼는 것을 권합니다.

**발표자 노트 (한국어)**
"over-admit은 SLO 위반으로 바로 보입니다. over-reject는 '거절했으니 꽉 찼던 것 아니냐'는 반문을 받습니다. 그래서 거절하던 순간에 step 시간과 KV 두 자원이 모두 남아 있었다는 것을 보입니다. PolyServe는 coding에서 예산 75 ms인 엔진을 53 ms, KV 38 %로 돌리면서 요청의 58 %를 거절했습니다. 그런데 같은 PolyServe가 chat에서는 예산 50 ms인 엔진을 71 ms로 돌렸습니다. 정책 하나에 오차가 하나 있는 것이 아니라, workload가 바뀌면 오차의 방향이 바뀝니다. 이것이 다음 쪽의 질문입니다."

**의도한 효과**: "거절이 많다 = 보수적이다(안전하다)"는 통념을 깨고, overreaction을 원인 분석이 필요한 증상으로 올려놓습니다.

**같이 적을 한계**: 기준선(11-18~19)과 v0.6(11-17~18)은 세션이 다릅니다. 엔진 값은 네 엔진의 평균이라, 한 엔진에 몰린 경우(llm-d research r1)를 가립니다.

---

## 11쪽 (새로 넣음): Why? Heterogeneity → P1

**제목**: `Workload Heterogeneity Complicates AR` (11~13쪽 공통). 부제는 `P1. Admission is a long-lived commitment with an unknown cost`

**본문**
- Root cause (맨 위 강조 상자): *Heterogeneous lengths and SLOs make the cost of admitting one more request depend on the request and on the mix.*
- A request holds KV and step time for its whole lifetime: median ≈ 19 s (chat), 39 s (coding), 97 s (research)
- Its output length is unknown at admission and varies widely within a class (chat p90/p10 = 12×)
- Undoing an admission means preemption (recompute, missed TTFT) → policies either **ignore** the future or **pad** it with a fixed margin

**그림**
- 왼쪽: 클래스별 "머무는 시간" 막대 세 개. 값은 출력 길이 중앙값 × TBT 예산입니다.
  - chat 384 × 50 ms = 19.2 s
  - coding 517 × 75 ms = 38.8 s
  - research 971 × 100 ms = 97.1 s
  - 출처는 evidence §4.2(EXP-53, 15 req/s, 완료 요청 27,560건)입니다.
  - 그림 주석에 "lower bound if every token is produced exactly at budget; TTFT excluded"라고 적습니다.
- 오른쪽: 두 응답 방식을 두 칸으로 나눕니다.
  - **Ignore the future: Llumnix SLO.** 다음 한 decode step만 보고 KV 판정이 없습니다. coding만에서 KV 0.99, preemption 9,302회, admitted 4.83 %입니다. research만에서 KV 1.00, preemption 2.06만 회, admitted 0.95 %입니다.
  - **Pad the future: llm-d.** 예측 latency의 90번째 백분위수를 SLO와 비교합니다. coding만에서 엔진 TBT 63.6/75 ms, KV 0.48에서 거절 54.5 %입니다.
- (선택) 출력 길이 추정 오차를 넣을 수 있습니다. 받는 순간(낸 토큰 0)의 중앙 상대오차는 43.8 %(클래스를 합친 분포)와 35.6 %(클래스별 분포)입니다(§4.7, EXP-108, 34,598건). 주의: 이 추정기는 중앙값 기반이고 우리 구현이 아닙니다.

**발표자 노트**
"요청 하나를 받는 비용은 받는 순간이 아니라 요청이 끝날 때까지 치릅니다. research는 수십 초에서 백 초 가까이 KV를 쥐고 있습니다. 그리고 얼마나 길어질지는 받을 때 모릅니다. 한번 받으면 되돌리는 방법이 preemption뿐이라, 기존 정책은 미래를 무시하거나 고정 margin으로 덮습니다. 무시한 Llumnix SLO는 KV가 꽉 차서 받은 coding 요청의 95 %가 마감을 놓쳤고, 덮은 llm-d는 예산의 85 %에서 멈추고 절반을 거절했습니다. 길이 분포가 클래스마다 다르니 맞는 margin도 클래스마다 다릅니다."

**의도한 효과**: 25쪽의 "LLM에서는 over-admit이 위험하다(요청이 오래 머문다) → 보수적 margin"이라는 직관을 수치로 보이고, 14쪽(튜닝)으로 이어지는 이유를 미리 깔아 둡니다.

**쪽 수를 유지해야 하면**: 이 쪽의 오른쪽 두 칸만 10쪽 아래에 한 줄씩 넣고, 머무는 시간은 발표자 노트로 돌립니다.

---

## 12쪽 (기존 11쪽): P2, mixed compute-memory bottleneck

**제목**: `P2. Which Resource Binds Depends on SLO and Lengths`

**본문**
- Step time per instance ≈ c0 + c_kv·KV + c_n·n (+ prefill chunks of arriving requests)
- Tight TBT → few requests per batch fit the step-time budget → **batch-bound, KV left over**
- Loose TBT or long contexts → batch grows until the KV pool is full → **KV-bound, step time left over**
- Measured on one 70B fleet: chat ×2.5 runs at 49.0/50 ms with KV 0.37; research-only at KV 0.99 with 72.9/100 ms
- A policy that predicts one side well and the other badly fails in opposite directions (PolyServe: 71 ms on a 50 ms chat budget; 53 ms and KV 38 % on a 75 ms coding budget while rejecting 58 %)

**"왜, 어떻게 바뀌는가"의 설명 (발표자가 이해해야 할 식)**

70B TP=2 B200의 decode-only 회귀식을 씁니다. 377,838 step으로 맞췄고 R² = 0.952입니다(`fluidserve.json` `decode_step_law`).
- c0 = 16.36 ms
- c_kv = 1.28 × 10⁻⁵ ms/token
- c_n = 0.0764 ms/request
- 인스턴스 KV pool P = 584,928 token

L을 "처리 중 요청 하나가 쥔 KV token 수"라고 하면 다음이 나옵니다.
- step 시간이 예산 B에 닿는 batch 크기: n_step = (B − c0) / (c_n + c_kv·L)
- KV가 찰 때의 batch 크기: n_kv = P / L
- **step 쪽이 먼저 묶이는 조건**: B < B\* = c0 + c_kv·P + c_n·P/L = **23.9 + 44,705 / L ms**

그러니 L이 작을수록(짧은 문맥) B\*가 커져서 웬만한 예산에서는 step 시간이 묶이고, L이 클수록 KV가 묶입니다. 예산을 좁히면 step 쪽, 넓히면 KV 쪽으로 넘어갑니다.

| 예 (illustrative, decode-only 식) | L | B\* | 예산 50 ms | 예산 100 ms |
|---|---|---|---|---|
| chat (실측에서 역산: KV 0.37 × P ÷ 엔진당 253건 ≈ 855) | 855 | 76 ms | n = 385, step 쪽이 묶임, KV 56 % 사용 | n = 684, KV 쪽이 묶임 |
| research (KV 0.99 × P ÷ 193건 ≈ 3,000) | 3,000 | 39 ms | n = 195, KV 쪽이 묶임 (step 38.8 ms) | 같음 |

**prefill이 그 경계를 옮깁니다.** 실측 step은 decode-only 식보다 길고, 차이는 같은 step에 섞인 prefill chunk 때문입니다.
- chat: 식 38.5 ms, 실측 49.0 ms
- research: 식 38.5 ms, 실측 72.9 ms
- coding: 식 33.2 ms, 실측 79.1 ms

coding은 decode만 보면 KV 쪽이 묶여야 하지만(L ≈ 2,490, B\* = 42 ms), 실제로는 prompt가 길어서(중앙값 5.7k) step 쪽이 묶였습니다. KV 0.66에서 79/75 ms였습니다. 그래서 decode만 예측하는 PolyServe와 Llumnix SLO의 step 예측이 실측의 0.46~0.77이 됩니다(EXP-169).

**사용자 메모를 고칠 곳**: "prefill heavy이면 attainment가 떨어지고 decode heavy이면 over-reject한다"는 데이터와 맞지 않습니다. coding은 prefill이 가장 무거운데도 PolyServe가 over-reject했습니다.
- 정확한 서술: "PolyServe는 step 시간을 낮게(prefill을 뺌, chat에서 실측의 0.58~0.62), KV를 높게(prefix를 공유하는 token을 따로 세고, 처리 중 요청마다 기대 출력 전체를 다시 더함) 계산한다. 그래서 그 workload에서 step 쪽이 묶이면 over-admit, PolyServe가 센 KV 쪽이 먼저 차면 over-reject가 된다."
- coding에서는 PolyServe가 센 논리 KV가 물리 KV의 2.43배라(91.5 % 대 37.7 %), KV 38 %에서 "가득 찼다"고 판정했습니다.
- 거절 판정의 89~100 %가 메모리 판정이었습니다. 이 카운터는 요청 수가 아니라 후보 인스턴스를 평가한 횟수를 셉니다(EXP-165).

**그림 (두 칸)**
- **왼쪽, 기존 PNG**: `ms_dev/ppt_figures_20261216/prefill_decode_plane.png`. 원본은 `Agent_applications/.../paper_figures/fig_prefill_decode_plane.py`와 `prefill_decode_plane.csv`입니다. 이 그림이 정확히 보여 주는 것은 이렇습니다.
  - 데이터 출처 10개에서 나온 workload 16개를 입력 token 수(prefill 부하)와 출력 token 수(decode 부하)의 log 평면에 놓았습니다.
  - 점은 표본당 산술 평균이고, 타원은 log10(token)의 ±0.5 표준편차입니다.
  - 평균의 범위가 입력 69(DeepResearch Bench) ~ 69,728(Copilot coding agent), 출력 28(Azure code) ~ 14,895(OpenThoughts math)로 각 축에서 세 자리수에 걸칩니다.
  - 사분면으로 이렇게 읽습니다.
    - 왼쪽 위(짧은 입력, 긴 출력: 추론, 장문 생성)는 KV가 오래 커지므로 예산이 느슨하면 KV 쪽이 묶입니다.
    - 오른쪽 아래(긴 입력, 짧은 출력: coding agent, Mooncake tool & agent)는 prefill chunk가 같은 step의 decode를 늦추므로 step 쪽이 묶입니다.
    - 왼쪽 아래(chat, API)는 요청이 짧고 많아서 예산이 빡빡하면 batch 크기 쪽이 묶입니다.
  - 주의 1: 표본 단위가 섞여 있습니다. 원은 서빙 trace의 요청, 사각은 agent 안의 LLM 호출 하나, 마름모는 deep-research 과제 전체(입력 68 token, 최종 보고서 12,707 token이라 서빙 요청 하나가 아님), 삼각은 학습 데이터셋 예시(LongWriter, OpenThoughts)입니다.
  - 주의 2: 1,000/1,000의 사분면 선은 아직 정하지 않은 값입니다.
  - 주의 3: 우리 실험의 세 클래스(ShareGPT, Search-Arena, SWE-bench)는 이 그림의 workload가 아닙니다. 이 그림은 "현실 workload가 평면의 모든 쪽에 퍼져 있다"는 동기로만 씁니다.
- **오른쪽, 새로 그림, "bottleneck map"**:
  - x축은 KV tokens per running request L(log, 300~30,000), y축은 TBT budget(ms, 20~150)입니다.
  - 곡선 B\*(L) = 23.9 + 44,705/L을 긋습니다. 곡선 아래는 "step-time (batch) bound: KV left over", 위는 "KV bound: step time left over"라고 적습니다.
  - 점 셋을 찍습니다: chat (855, 50)은 아래, research (3,000, 100)은 위, coding (2,490, 75)은 위에 찍고 아래쪽으로 화살표를 그어 "measured: step-bound by prefill (79/75 ms, KV 0.66)"이라고 적습니다.
  - 그림 주석: "illustrative; decode-only step law of Llama-3.1-70B TP=2 B200; L derived from measured KV and batch".

**`70b_kv_batch_scatter.png`는 이 쪽이 아니라 15쪽(C2)에 씁니다.** 그 그림은 병목 전환을 보여 주지 않고, "클러스터 평균 부하가 같아도 결과가 다르다"를 보여 줍니다.

**발표자 노트**
"step 시간은 batch 크기와 KV 양에 비례해서 늘어납니다. 예산이 50 ms처럼 빡빡하면 KV가 반쯤 비어 있어도 batch 크기가 먼저 막히고, 100 ms처럼 느슨하거나 문맥이 길면 KV가 먼저 찹니다. 실제로 같은 70B 클러스터에서 chat은 49/50 ms, KV 37 %로 막혔고, research는 KV 99 %인데 73/100 ms였습니다. prompt가 긴 coding은 prefill 때문에 step 쪽이 막혔습니다. 그래서 한쪽 자원만 보거나 한쪽만 정확히 예측하는 정책은 workload에 따라 정반대로 틀립니다."

**의도한 효과**: "KV만 보면 된다"와 "latency만 보면 된다"를 둘 다 막고, 어느 쪽이 묶이는지를 설정이 아니라 계산으로 정해야 한다는 FluidServe의 두 번째 축으로 연결합니다.

---

## 13쪽 (기존 12쪽): P3, placement decides usable capacity

**제목**: `P3. Where a Request Goes Decides How Much Capacity It Uses`

**본문**
- An instance's admissible step time is set by its **tightest** resident
- A tight-SLO request placed on an instance lowers the step-time limit for every request there, for as long as it stays
- KV is additive: it gives no reason to group or split classes by itself. But KV left on a step-bound instance can be used only by requests that add little step time
- → The cost of a request = the larger of its **KV share** and its **step-time share** on the instance it lands on

**"kv 측면에서는 어떻다고 해야 하지? 뭐가 기준이지?"에 대한 답**
- **step 시간 쪽은 함께 놓인 요청에 따라 한계가 바뀝니다.** 인스턴스가 지켜야 할 step 시간 = 처리 중 요청 가운데 가장 빡빡한 TBT 예산입니다. 그래서 빡빡한 요청이 어디에 가느냐가 그 인스턴스에 있는 모든 요청의 capacity를 바꿉니다. 이 효과는 llm-d(`podMinTPOTSLO`), Llumnix SLO 수정판, PolyServe promotion에 모두 있습니다(EXP-169 §5.3).
- **KV 쪽은 단순히 더해집니다.** 누가 같이 있든 요청 하나의 KV는 같습니다. 그래서 KV만으로는 "모아라 / 흩어라"가 나오지 않고, "그 요청의 KV 최대치가 남은 pool에 들어가는가"만 기준이 됩니다.
- **두 자원이 만나는 곳에서 기준이 나옵니다.** step 쪽이 묶인 인스턴스(chat)에는 KV가 남고, KV 쪽이 묶인 인스턴스(research)에는 step 시간이 남습니다. 남은 자원을 쓸 수 있는 것은 다른 쪽을 거의 쓰지 않는 요청뿐입니다.
- 따라서 기준은 **"그 인스턴스에서 그 요청이 쓰는 몫 = max(남은 KV에서의 몫, 남은 step 시간에서의 몫)"이고, 가장 빡빡한 예산을 낮추면 그 손실까지 포함합니다.** 이것이 FluidServe v0.7-alpha-6의 routing 손실과 같은 정의입니다.

**그림 (새로 그림, 도형 세 줄), "same 10 requests, two placements" + KV 패널**

맨 위에 이렇게 표시합니다: **Illustrative: decode-only step law of 70B (c0 16.36 ms, c_n 0.0764 ms/request, c_kv 1.28e-5 ms/token), prefill ignored, every request holds 800 KV tokens, pool 584,928 tokens/instance.** 아이콘 10개 = 빨강 4개(tight, TBT 50 ms)와 파랑 6개(loose, TBT 100 ms)이고, **아이콘 하나 = 처리 중 요청 90건**입니다. 인스턴스 두 대를 나란히 그리고, 각 인스턴스 아래에 "step time bar vs. budget line"과 "KV bar"를 둡니다.

- **(A) Spread**: 각 인스턴스에 빨강 2 + 파랑 3 = 450건
  - step = 16.36 + 0.0764×450 + 1.28e-5×360,000 = 16.36 + 34.39 + 4.62 = **55.4 ms**
  - 인스턴스의 한계는 가장 빡빡한 50 ms이므로 두 인스턴스 모두 초과합니다. **tight 요청 360건 전부가 TBT를 놓칩니다.** KV는 62 %입니다.
- **(B) Grouped**:
  - 인스턴스 1(빨강 4 = 360건): 16.36 + 27.51 + 3.69 = **47.6 ms ≤ 50 ✓**, KV 49 %
  - 인스턴스 2(파랑 6 = 540건): 16.36 + 41.27 + 5.54 = **63.2 ms ≤ 100 ✓**, KV 74 %
- **최대 capacity 비교**(예산을 지키는 최대 처리 중 요청 수):
  - spread: 인스턴스당 388건, 합 776건
  - grouped: tight 인스턴스 388건 + loose 인스턴스 731건(KV가 찬다: 584,928/800), 합 1,119건, **44 % 많음**
- **(C) KV 패널**(같은 illustrative 가정): 인스턴스 1(B의 tight 쪽, 47.6 ms, KV 51 % = 296,928 token이 비어 있음)에 KV가 큰 loose 요청(각 3,000 token, research 같은 것)을 더 넣는 경우입니다.
  - KV로는 98건이 들어갑니다.
  - step으로는 50 − 47.57 = 2.43 ms의 여유를 한 건당 0.0764 + 0.0385 = 0.115 ms로 나누어 **21건**만 들어갑니다.
  - 그래서 남은 KV의 약 4/5는 이 요청들이 쓸 수 없습니다. 반대로 3,000-token 요청만 있는 인스턴스는 195건에서 KV가 차는데 step은 38.8 ms라 100 ms 예산의 대부분이 남습니다.
  - 그림 문구: "Leftover KV on a step-bound instance and leftover step time on a KV-bound instance are usable only by the complementary request type."

**실측 근거 (그림 아래 한 줄, 또는 발표자 노트)**
- EXP-169, 섞인 한 시간 trace, 70B × 4대: llm-d는 chat을 네 대 모두에 퍼뜨립니다. 그래서 네 대 모두 chat의 50 ms 기준으로 판정되고 36~52 ms에서 돌며, 엔진당 동시 처리는 101건입니다(p90 구성).
- FluidServe v0.6은 chat을 일부 엔진에 모았습니다. chat 엔진은 45~50 ms, swe와 deepresearch만 가진 엔진은 70~77 ms였고, 엔진당 동시 처리는 167건입니다. 5분 단위 엔진 간 차이 평균은 21.7 ms 대 6.8 ms입니다. 세션이 다르고 v0.6 값입니다.
- PolyServe는 같은 run 안에서 chat 엔진은 51~68 ms로 over-admit하고, swe와 deepresearch 엔진은 KV 0.29~0.58에서 deepresearch 56 %를 거절했습니다(EXP-168 r1, 1회). 두 방향이 한 run에 동시에 나타난 사례입니다.

**정직하게 같이 둘 것 (발표 범위가 소개라도 질문이 나오면 답할 내용)**
- 이 그림은 메커니즘이고, "배치를 바꾸면 goodput이 오른다"는 측정은 아직 없습니다. v0.4에서 affinity를 끈 run은 goodput에 차이가 없었습니다(EXP-138, 1회). v0.7-alpha-6의 손실 기반 routing은 아직 클래스를 모으지 않습니다(C20, SIM-16에서 routing만 바꿔도 지표 차이 없음).
- 사용자 메모의 "tight SLO 요청들이 전부 흩어지면 쉽게 overload된다"는 위 (A)와 정확히 같은 말이라 그대로 써도 됩니다. 단 "class를 모아야 한다"로 결론 내리지 말고, **"어디에 놓을지는 모으기/흩기 규칙이 아니라 요청이 쓰는 몫으로 정해야 한다"**로 씁니다. 모으기가 항상 맞지는 않기 때문입니다. KV가 큰 클래스를 한 대에 몰면 KV가 먼저 찹니다.

**발표자 노트**
"같은 10묶음의 요청도 어떻게 나누느냐에 따라 한쪽은 모든 빡빡한 요청이 마감을 놓치고, 다른 쪽은 전부 지키면서 44 %를 더 받을 수 있습니다. 이유는 인스턴스의 허용 step 시간이 거기 있는 가장 빡빡한 요청의 예산으로 정해지기 때문입니다. KV는 누가 같이 있든 똑같이 더해지니 그 자체로는 기준이 아닙니다. 대신 step이 막힌 인스턴스에 남은 KV는 step을 거의 쓰지 않는 요청만 쓸 수 있습니다. 그래서 기준은 그 인스턴스에서 그 요청이 두 자원 가운데 더 많이 쓰는 쪽의 몫입니다."

**의도한 효과**: routing을 "부하를 고르게 나누는 문제"가 아니라 admission과 묶인 "capacity를 얼마나 쓰느냐의 문제"로 바꾸어 보이게 합니다.

---

## 14쪽 (기존 13쪽): C1, tuning

**제목**: `Challenge 1. A Tuned Margin Fits Only One Workload` ("Parmeter" 오타도 고칩니다)

**본문**
- Existing AR policies expose safety margins: latency quantile (llm-d p90), TPOT factor (Llumnix 0.9), KV thresholds (llm-d 0.8, Dynamo 0.80), reserved output per request (PolyServe)
- One knob, four workloads: switching llm-d from p90 to p50 helps one workload, hurts another, and changes nothing on a third
- Inside one mixed run, the same switch helps chat and hurts research → no single value is right when the mix changes

**예시: llm-d의 latency quantile(p90 → p50)을 고릅니다.** 기준선 시스템 자체의 손잡이이고, 2회씩 쟀고, 방향이 workload마다, 클래스마다 뒤집힙니다.

| trace | 거절률 p90 → p50 | admitted p90 → p50 | 모든 도착 p90 → p50 | 판정 |
|---|---|---|---|---|
| chat 2.5배 (EXP-166, 같은 날) | 38.5 → 42.8 | 99.47 → 95.97 | 61.19 → 54.83 | admitted만 p50이 나쁨 |
| coding만 (EXP-167 대 EXP-165, 다른 세션) | 54.5 → 59.7 | 93.64 → **67.60** | 42.53 → 27.59 | p50이 나쁨 |
| research만 | 82.6 → 85.7 | 86.70 → 84.83 | 15.06 → 12.18 | 차이 없음 (반복 범위가 큼) |
| 섞인 한 시간 trace (EXP-167, 번갈아 같은 chain) | 42.4 → **32.9** | 98.71 → 94.16 | 56.76 → **63.07** | 모든 도착과 거절률은 p50이 좋고, admitted는 p50이 나쁨 |
| 섞인 trace 안의 클래스별 모든 도착 | | | chat 55.74 → 67.83 ↑, swe 45.96 → 52.79 ↑, **research 66.43 → 54.83 ↓** | 같은 run 안에서 반대 방향 |

**그림 (새로 그림)**: x = rejection rate (%), y = admitted SLO attainment (%)인 평면에 trace마다 화살표 하나(꼬리 p90, 머리 p50)를 그립니다. 네 화살표가 서로 다른 방향을 가리키는 것이 메시지입니다. 오른쪽에 작은 막대를 붙입니다: 섞인 trace의 클래스별 모든 도착을 p90과 p50 막대 쌍으로, chat ↑, swe ↑, research ↓.

**주의**: llm-d는 반복 간 편차가 큽니다(최대 14점, 예: chat p50 모든 도착 47.72와 61.93). coding과 research의 p50은 다른 세션의 p90과 비교한 값입니다.

**사용자 메모 "uniform한 상황에서는 하나의 best fit을 찾을 수 있었음"은 표현을 고칩니다.** 데이터는 단일 클래스 trace에서도 최적값이 trace마다 다르다고 말합니다. 정확한 서술은 이렇습니다. "workload가 고정되어 있으면 그 workload에 맞춰 오프라인으로 값을 고를 수 있다. 그러나 최적값이 workload마다 다르고, 섞인 trace에서는 같은 run 안에서도 클래스마다 반대 방향이며, 클래스 구성은 시간에 따라 바뀐다." 우리 한 시간 trace는 15분마다 chat 비중이 93.0 → 33.3 → 76.9 → 60.0 %로 바뀝니다. 이 일정은 합성한 것입니다.

**(선택, 발표자 노트나 예비 슬라이드)**: 우리 옛 버전도 같은 문제를 가졌습니다. FluidServe v0.4의 예측 지평 h를 바꾸면 모든 도착이 h = 1에서 34.8, 25에서 82.8, 100(배포값)에서 74.5, 500에서 49.2였습니다. 평균 규칙(ladder95 아님), 35 req/s 정적 trace, 2회입니다(evidence §4.11). "그래서 v0.7은 h를 없앴다"로 15쪽 설계 목표(성능에 민감한 손잡이 줄이기)에 연결합니다. 단 v0.7에도 계산 격자와 대기 시간 상수(35 s, 500 ms)가 남아 있으므로 "parameterless"가 아니라 **"fewer performance-sensitive knobs"**까지만 주장합니다.

**발표자 노트**
"overreaction을 margin으로 고치면 되지 않느냐는 질문에 대한 답입니다. llm-d의 손잡이 하나, 예측 latency의 백분위수를 90에서 50으로 바꾸면 섞인 trace에서는 거절이 줄어 좋아 보입니다. 그런데 coding에서는 받은 요청의 SLO 달성률이 94 %에서 68 %로 떨어지고, 같은 섞인 run 안에서도 chat은 좋아지고 research는 나빠집니다. margin은 workload 하나에 맞출 수 있지만, workload가 섞이고 바뀌면 맞는 값이 하나로 정해지지 않습니다."

**의도한 효과**: P1~P3(이질성)이 왜 튜닝으로 해결되지 않는지를 한 장의 데이터로 보이고, "zero-tuning보다는 손잡이를 줄인다"는 설계 목표의 근거로 씁니다.

---

## 15쪽 (기존 14쪽): C2, load signals

**제목**: `Challenge 2. Load Signals Do Not Tell SLO Risk`. "strawmen"은 빼는 것을 권합니다. strawman은 "반박하기 쉽게 약하게 바꾼 상대 주장"이라는 뜻이라, 여기서 말하려는 "그 신호만으로는 부족하다"와 뜻이 다릅니다.

**본문**
- Queue length, batch size and KV usage describe **how full** an instance is, not **whose deadline** is at risk
- The same KV usage means opposite things: chat at KV 0.37 is at its limit (49/50 ms); coding under PolyServe at KV 0.38 has 30 % step-time headroom (53/75 ms)
- The same cluster load gives different outcomes: PolyServe and FluidServe run at almost the same KV and batch, yet admitted attainment is 66 % vs 99.98 %
- → Load signals must be **translated into per-request deadline consequences**, and that translation depends on the mix

**그림**
- **기존 PNG**: `ms_dev/ppt_figures_20261216/70b_kv_batch_scatter.png`(원본 `paper_figures/fig_70b_kv_batch_scatter.py`, `.csv`). 이 그림이 정확히 보여 주는 것은 이렇습니다.
  - 70B × 4대, 섞인 한 시간 trace에서 클러스터 KV 사용률 중앙값(x)과 클러스터 처리 중 요청 수 중앙값(y)입니다. 1초마다 잰 값이고, 첫 도착 60초 뒤부터 마지막 도착 20초 전까지입니다.
  - Llumnix SLO 90.9 %, 895건 / PolyServe 48.0 %, 607건 / llm-d 39.9 %, 389건 / FluidServe 45.1 %, 589건.
  - 그림 옆에 결과를 붙입니다.
    - PolyServe: 모든 도착 53.80, admitted 65.71, 거절 17.9 % (EXP-175, 2회)
    - FluidServe v0.62: 모든 도착 84.80, admitted 99.98 (EXP-181 run 1, 1회, 다른 세션)
  - **PolyServe와 FluidServe가 거의 같은 점에 있는데 결과가 다르다**는 것이 메시지입니다. 그 PolyServe run 안에서 chat 엔진은 예산을 넘고(51~68 ms), swe와 deepresearch 엔진은 KV 0.29~0.58에서 거절했습니다. 두 오차가 엔진마다 따로 생기는 것을 클러스터 평균이 가립니다.
- 보조(작은 상자, 1회 사례): llm-d의 포화 판정은 엔진마다 max(queue ÷ 5, KV ÷ 0.8)를 내고 그 평균을 씁니다. 그런데 queue 비율에 상한이 없어서, research만 r1의 처음 21분 동안 엔진 하나(queue 24~27, KV 100 %)가 평균을 1.18~1.34로 만들었습니다. 그동안 나머지 세 엔진은 KV 0~2 %였고, 거절률은 86 %였습니다(EXP-169 §3.1). r2에서는 이렇게 몰리지 않았습니다.

**"우리도 저 정보를 쓰는 게 있긴 하지 않나?"에 대한 답: 씁니다.**

FluidServe v0.7-alpha-6이 읽는 입력은 이렇습니다.
- 인스턴스의 물리 KV 사용량 (지금 쥔 양 판정)
- 처리 중 요청 목록과 각 요청이 낸 token 수 (progress 보고)
- 대기 중인 prefill token
- 관측한 step 시간 (step 법칙의 보정 계수)

즉 원재료는 같습니다. 다른 것은 **그 값을 무엇으로 바꾸느냐**입니다.
- 기존 정책은 "KV 0.8 이상이면 / queue 5 이상이면 / 예측 TPOT가 0.9 × SLO를 넘으면" 같은 문턱과 비교합니다.
- FluidServe는 같은 값으로 처리 중 요청 하나하나의 마감 결과를 계산합니다.
  - **토큰 간격 판정**: 새 요청이 들어온 뒤의 step 시간이 각 처리 중 요청의 남은 여유와 필요한 속도를 지키는가.
  - **첫 토큰 판정**: 새 요청 자신이 첫 토큰 마감을 지키는가.
  - **메모리 예측 판정**: 클래스별 출력 길이 분포로 가중한 KV 궤적의 최대치가 pool에 들어가는가.

따라서 challenge는 "load signal을 쓰지 말라"가 아니라 **"load signal에서 '누구의 마감이 얼마나 위험한가'로 가는 변환이 workload 구성에 따라 달라서, 고정 문턱으로는 그 변환을 대신할 수 없다"**입니다. 슬라이드에 "We use the same signals; what differs is what they are converted into"라고 한 줄 넣으면, 청중의 같은 질문을 미리 막습니다.

**발표자 노트**
"KV 37 %와 38 %는 거의 같은 숫자인데, 하나는 이미 예산 끝에 붙은 chat 엔진이고 다른 하나는 30 % 여유가 있는 coding 엔진입니다. 클러스터 전체로 봐도 PolyServe와 FluidServe는 KV와 batch가 거의 같은데 받은 요청을 지킨 비율이 66 %와 100 %입니다. 저희도 KV, batch, queue를 읽습니다. 다만 그것을 문턱과 비교하지 않고, 처리 중인 요청 각각이 마감을 지킬 수 있는지로 바꿔서 판정합니다."

**의도한 효과**: "더 좋은 부하 지표를 찾으면 된다"는 반론을 막고, 판정 단위를 인스턴스 부하에서 요청별 마감으로 바꾸는 FluidServe의 첫 번째 축으로 연결합니다.

---

## 25쪽 (숨김): 지우고 내용을 옮깁니다

내용이 세 가지인데, 모두 다른 쪽에 더 정확하게 들어갑니다.
1. "over-admit → SLO miss, over-reject → capacity loss"는 9~10쪽과 같습니다.
2. "Overreject는? Avg SM / memory utilization?"의 답은 "쓰지 않는다"입니다(10쪽의 "쓰지 말 것" 참고). 그 답 자체를 10쪽 발표자 노트에 넣습니다.
3. "LLM에서는 over-admit이 위험하다(요청이 오래 머문다) → 보수적으로 margin을 두거나, 제대로 못 막고 너무 많이 받는다"는 새 11쪽(P1)의 핵심 문장입니다. 여기에 머무는 시간 19/39/97 s, Llumnix SLO와 llm-d의 사례가 붙습니다.

따로 둘 이유가 없으므로 지우는 것을 권합니다. 덱 파일에서 지우기가 꺼려지면 숨긴 상태로 끝에 두어도 됩니다.

---

## 참고 파일 (모두 절대 경로)
- `/home/nxclab/llumnix_reproduce/Agent_applications/agent_motivation_experiment/experiments/EXP-169_capacity-root-cause.md`: §2 운영점 표, §3.1 PolyServe KV 분해와 llm-d 포화, §5.2·5.3
- `/home/nxclab/llumnix_reproduce/Agent_applications/agent_motivation_experiment/experiments/EXP-165_single-class-baselines.md`: 거절 사유 표, 판정
- `/home/nxclab/llumnix_reproduce/Agent_applications/agent_motivation_experiment/experiments/EXP-166_llmd-median-predictor.md`, `/home/nxclab/llumnix_reproduce/Agent_applications/agent_motivation_experiment/experiments/EXP-167_llmd-median-swe-dr-mixed.md`
- `/home/nxclab/llumnix_reproduce/Agent_applications/agent_motivation_experiment/experiments/EXP-158_v05-shadow-variants.md`: 결과와 정정(발표에서는 빼기를 권함)
- `/home/nxclab/llumnix_reproduce/Agent_applications/agent_motivation_experiment/paper_figures/`: `prefill_decode_plane.csv`, `fig_prefill_decode_plane.py`, `70b_kv_batch_scatter.csv`, `fig_70b_kv_batch_scatter.py`, `70b_slo_headroom.png/.csv`, `70b_reject_with_room.csv`, `fig_70b_slo_headroom.py`
- `/home/nxclab/llumnix_reproduce/project/evidence.md`: §4.2(길이 통계), §4.7(길이 추정 오차), §4.11(h sweep), §11.1(PolyServe 섞인 trace)
- `/home/nxclab/llumnix_reproduce/project/research/2026-12-14_baseline-hyperparameters/reports/fluidserve-v0.7-alpha-6.md`: step 법칙 계수, 50행
