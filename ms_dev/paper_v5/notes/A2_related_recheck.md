# A2. 관련 연구 판정 재검토 (사용자 피드백 F11) — 2026-11-30

**물은 것.** 11-27 관련 연구 조사(`/home/nxclab/scratch/related1127/`)는 일곱 가지를 "우리 것이라고 쓸 수 없다"고 판정했습니다. 사용자는 "너무 오버하는 것 아니냐, 보니까 그냥 딴소리하는 것들 같던데"라고 물었습니다.
이 문서는 각 논문의 **본문**(arXiv HTML 또는 PDF, 학회 페이지)을 다시 열어, 그 논문이 정확히 무엇을 어떤 설정에서 주장하는지, 그리고 그것이 FluidServe의 **어느 주장·관찰·측정**을 실제로 먼저 차지하는지를 가렸습니다.

**판정 범주** (세 가지로 나눕니다)
- **(a) 인용해야 하는 알려진 구성 요소**: 그 식이나 원리는 이미 있고 우리도 쓰지만, 우리는 그것을 기여로 주장하지 않습니다. 인용하고 "우리는 그것을 어디에 어떻게 쓰는가"로 구분합니다.
- **(b) 실제로 먼저 차지된 기여**: 우리가 기여로 쓰려던 것과 같은 것을 같은 종류의 설정에서 이미 했습니다. 주장을 줄이거나 concurrent work로 밝혀야 합니다.
- **(c) 비슷하게 들리지만 다른 명제**: 단어는 겹치지만 결정의 종류(엔진 안의 순서 대 클러스터의 거절), 목표(지연·처리량 대 SLO 달성), 정보(예측한 미래 대 측정한 지금)가 달라 우리 주장을 차지하지 않습니다.

---

## 0. 결론 먼저

**사용자의 의심은 절반 맞습니다.** 일곱 항목 가운데 다섯은 FluidServe가 애초에 기여로 주장할 필요가 없는 **구성 요소**(식 하나, 원리 하나)를 먼저 쓴 것이고, 그 논문들은 엔진 하나 안의 대기열 순서, 지연·처리량 목표, 거절 없음이라는 다른 문제를 풉니다. 그 의미에서 조사의 결론("판정 형태·비용식·작은 것 먼저·Little 식은 쓸 수 없다")은 맞지만, 그것을 근거로 "FluidServe의 선택 기여가 약해졌다"고 읽으면 과한 반응입니다.
**반대로 조사가 덜 반응한 곳도 넷 있습니다.** (1) PARK의 문턱 변수 갱신 신호가 우리 부족도 u와 사실상 같은 구조이고, (2) PackServe의 시간 판정이 prefill 간섭과 인스턴스별 실측 보정까지 우리와 같으며, (3) "자원이 남으면 문턱이 0이 된다"는 성질은 LP 쌍대 변수의 기본 성질이라 차별점이 아니고, (4) Service-Induced Congestion의 이론이 우리 자료 조사만 trace의 약점(preemption 약 6.7천 회, admitted 97.4~97.8)을 그대로 예측합니다.

| # | 조사가 "쓸 수 없다"고 한 것 | 확인한 논문 | 그 논문이 실제로 하는 것 (설정) | 판정 | 조사의 판정은 |
|---|---|---|---|---|---|
| 1 | 판정 형태 λ·c + μ·a ≤ 1 | Chen–Ye–Zhou (ICML 2026); PARK (arXiv 2611.34584, 제출 뒤) | 자원별 쌍대 가격 × 요청의 자원량 < 요청의 보상이면 받는 bid-price 규칙. Chen–Ye–Zhou는 Vidur 시뮬레이터, 예측 길이로 **미래 모든 decode step의 KV**를 제약, 요청 우선순위가 모두 같음. PARK는 실제 H200, 처리량 목표, 예측한 prompt + 예측 출력으로 메모리 footprint를 셈 | **(a)** | 맞음. 원래 우리도 형태를 주장하지 않았다(4판 7절) |
| 2 | KV × 시간 비용식 c | Justitia, SageSched, SVF, Nie et al., cμ | 요청 하나의 일생 KV 점유 면적 p·d + d²/2. 엔진 하나 안의 순서·공정성, 거절 없음 | **(a)** | 맞음. 단 Hermes는 초록에 이 식이 없어 근거로 확인하지 못함 |
| 3 | "일생 사용량이 작은 요청 먼저" | SVF (arXiv 2606.22327), cμ-rule (arXiv 2611.04807, 제출 뒤) | 엔진 하나의 대기열을 volume(또는 cμ 지수) 오름차순으로 정렬. 목표는 총 지연·holding cost, 거절 없음, 항상 켜짐, 미래 KV feasibility 검사 | 원리는 **(a)**, 우리 선택 장치에 대해서는 **(c)** | 원리에 대해서는 맞음, 우리 장치까지 먼저 차지했다고 보면 과함 |
| 4 | Little / 처리율 식 | Nie–Si–Zhou (ICML 2026) | GPU 하나의 안정 처리율 μ = M ÷ (b̄ · E[g]). FCFS, 모든 요청을 받음, 용량 계획용. 어떤 요청을 받느냐가 E[g]를 바꾼다는 분석은 없음 | 식은 **(a)**, "선택이 남은 손잡이"라는 관찰은 **(c)** | 식에 대해서는 맞음, 관찰까지 먼저 차지했다고 보면 과함 |
| 5 | "나누지 말고 공유" | QoServe(= Niyama, ASPLOS 2026) | 엔진 하나 안에서 등급이 다른 요청을 함께 처리(dynamic chunking, relegation). 클러스터 routing·배치 없음, 거절 없음 | 동기는 **(a)**, 우리 배치 장치에 대해서는 **(c)** | 맞음. 단 "빡빡한 요청이 batch 전체를 묶는다"는 관찰 자체는 PolyServe 원 논문에 이미 있음(조사가 놓침) |
| 6 | prefill 간섭을 넣은 시간 판정 | Scorpio (arXiv 2505.23022); PackServe (arXiv 2609.33224, 제출 4일 뒤) | Scorpio: 엔진 하나, 넣은 뒤 TPOT ≤ 처리 중 요청의 최소 TPOT SLO, prefill 간섭 없음. PackServe: 클러스터, prefill 간섭 + 인스턴스별 실측 EMA 보정을 넣은 TPOT 예측, pool 전체에 TPOT 목표 하나, 넣을 곳이 없으면 부하 균등화로 물러섬, 목표는 GPU-hour 절감 | 시간 판정 장치는 **(a)**, PackServe 기준으로는 거의 **(b)**(concurrent) | **덜 반응함**. PackServe가 조사 판정보다 더 가깝다 |
| 7 | "지금 상태만 보고 받으면 불안정하다" | Service-Induced Congestion (arXiv 2606.15555) | GPU 하나, 출력 길이가 결정적(deterministic), 입력 포화, 미래 성장을 예약하지 않는 greedy admission → 동질 workload에서 eviction 없는 평형이 불안정, 최대 50 % 처리량 손실. 섞으면(길이가 서로소) 안정 | 우리 주장을 차지하지 않음(**(c)**). 대신 **답해야 하는 반대 결과** | 범주가 틀림. "차지"가 아니라 "반론"이고, 우리 자료 조사만 결과가 그 반론의 한 사례 |

---

## 1. 확인 방법과 날짜 관계

- 각 논문의 arXiv 초록 페이지에서 서지·날짜를, arXiv HTML 본문(또는 PDF를 받아 `pdftotext`)에서 정식화·알고리즘·실험 설정을 읽었습니다. 본문을 끝까지 읽지 못한 곳은 §7에 적었습니다.
- NSDI '27 제출일은 2026-09-23입니다. 그보다 **뒤에** 공개된 것: PackServe(09-27), cμ-rule(11-03), Cap-and-Track(11-18), PARK(11-25). 다음 투고(ATC '27) 시점에는 이들이 두세 달 된 preprint이므로 "concurrent work"로 인용하는 것이 관례에 맞습니다. 그래도 같은 것을 "처음"이라고 쓰면 안 됩니다.
- 제출 **전** 공개: Scorpio(2025-05), Niyama(2025-03, ASPLOS 2026에서 QoServe로 출판), Justitia(2025-10), SageSched(2026-03), Nie–Si–Zhou(2026-05, ICML 2026), SVF(2026-06), Service-Induced Congestion(2026-06, v3 10-20), Chen–Ye–Zhou(arXiv 2026-07-04, ICML 2026 PMLR 306:17892–17912로 확인).

---

## 2. 항목별 상세

### 2.1 판정 형태 λ·c + μ·a ≤ 1 — Chen, Ye, Zhou (ICML 2026)와 PARK

**Chen–Ye–Zhou, "Online Linear Programming for Multi-Objective Routing in LLM Serving" (ICML 2026, arXiv 2607.03948)** — 본문 Sec. 3.1, 3.3, 4, 6, Algorithm 1·2를 읽었습니다.
- **결정 변수와 제약**: 대기 요청 j를 decode 장치 g에 기간 k에 내보낼지(x ∈ [0, 1]). 장치·기간마다 batch 크기와 KV 메모리 두 자원의 packing 제약이 있습니다. **KV 제약은 지금 메모리가 아니라 미래의 모든 decode step에 걸리며, 예측 출력 길이 ô로 계산한 메모리 kernel을 씁니다**(본문: admissions must not violate memory "on any device at any future decoding step").
- **받는 규칙**: margin Δ = r − aᵀp가 양수인 후보만 남겨 margin 순으로 정렬하고, 남은 용량에 들어가는 것부터 greedy로 넣습니다. 받지 않은 요청은 대기합니다. 영구 거절은 Sec. 5에서 확장으로만 언급합니다.
- **가격 갱신**: 과거 (r, a) 표본의 sample average approximation에 대한 projected subgradient, warm start. 가격은 0에서 잘리고(projection), 부하가 낮으면 "near-zero shadow prices"라고 적습니다.
- **SLO**: 처리량·평균 지연·TTFT·꼬리 지표의 가중합이 보상이고, 요청 등급이 없습니다(Sec. 6: "assumes homogeneous request priorities"). 토큰당 마감이 없습니다.
- **평가**: Vidur 시뮬레이터, A100 4장 가정, LMSYS-Chat-1M, 기준선은 round robin·least outstanding·random·power-of-2. 동시 결정과 오래된 상태는 다루지 않습니다.

**PARK, "Routing and Cache Retention for Multi-Turn LLM Inference: Theory and Implementation" (arXiv 2611.34584, 2026-11-25)** — Sec. 3~5와 Sec. 10.2 일부를 읽었습니다.
- fluid 모델에서 bid = 1 − λ_e·(기대 계산량) − γ_e·(기대 메모리 footprint) + session 지속 가치의 변화. 모든 endpoint의 bid가 0 이하이면 거절합니다.
- **메모리 footprint는 예측값**입니다: m_ie = blk(P̂ + Ô)(예측 prompt + 예측 출력을 KV block으로 환산).
- **가격 갱신 신호**: "excess desired demand"에 대한 projected subgradient, 덧셈 갱신 z⁺ = [z + η(D/C − 1)]₊. **desired demand는 용량 검사 전에 센 것**이라 붙잡혀 있거나 거절될 요청까지 포함하고, 진행 중 작업과 발행된 offer도 더합니다.
- 동시에 들어온 요청이 같은 용량을 이중으로 잡지 않도록, 짧게 유효한 admission offer로 용량을 예약하고 만료되면 풉니다.
- 목표는 완료 수(실험에서는 출력 처리량)이고, SLO·마감·TPOT 판정이 없습니다. 197B MoE, H200 16장(128장 확장), SWE·Terminal-Bench.

**판정: (a) 알려진 구성 요소.** "자원별 가격 × 요청의 자원량 ≤ 요청의 가치"는 bid-price control(Talluri–van Ryzin 1998)과 loss network(Kelly 1991)의 형태이고, Chen–Ye–Zhou가 LLM routing에, PARK가 실제 클러스터에 옮겼습니다. 4판도 이미 "규칙의 형태를 발명했다고 주장하지 않습니다"라고 썼으므로 잃는 것은 없습니다.

**놓치면 안 되는 점 (F4와 직접 연결됨).** Chen–Ye–Zhou도 "가격으로 고르고(Δ > 0), 남은 용량으로 넣을 수 있는지 본다"는 **두 단계 구조**를 갖습니다. 그러므로 "받을 수 있는지와 누구를 받을지를 **분리한다**"는 것 자체는 새롭지 않습니다. 새로운 것은 **각 단계가 쓰는 정보**입니다.
- Chen–Ye–Zhou: 고르는 단계(보상·자원량)와 넣는 단계(미래 모든 step의 KV) 모두 **같은 예측 출력 길이**를 씁니다.
- PARK: bid와 용량 검사 모두 **같은 예측 footprint** m_ie를 씁니다.
- PolyServe: 평균 출력 길이로 미래 KV를 계산해 넣을 수 있는지 정합니다.
- FluidServe: 넣을 수 있는지는 **측정한 지금 상태**(물리 KV + 아직 계산되지 않은 prompt, 지금 batch의 step 시간)로, 누구를 받을지는 **클래스 분포의 기대 일생 사용량**으로 정합니다.

이것이 사용자 피드백 F4("다른 정보로 정한다고 하려면 그 전에 정보 문제가 나와야 한다")에 대한 재료입니다. 선행 시스템은 **하나의 예측을 두 결정에 함께 쓰고**, 그 예측의 오차가 feasibility 쪽에서는 넘침이나 남김으로 바로 나타납니다. 이 문장은 위 세 논문의 본문으로 뒷받침됩니다.

### 2.2 KV × 시간 비용식 c — Justitia, SageSched, (Hermes), SVF, Nie et al., cμ

- **Justitia** (arXiv 2510.17015, SJTU): "KV token-time" c = p·d + d²/2를 정의하고, 메모리가 실제 병목이라는 이유를 듭니다. 이것으로 **agent 단위의 공정 대기열**(가상 종료 시각) 순서를 정합니다. 비선점, 거절 없음, 엔진 하나(vLLM), 목표는 완료 시간과 공정성. 비용은 agent 종류별 MLP로 예측합니다.
- **SageSched** (arXiv 2603.07917, SJTU): 𝒞 = O²/2 + I·O, 출력 길이 **분포**에서 Gittins index를 계산해 엔진 안의 대기열 순서를 정합니다. 목표는 time-to-last-token. 거절 없음.
- **SVF** volume = s·o + (o² + o)/2, **Nie et al.** g(s, o) = prefill 항 + o·s + o(o+1)/2, **cμ** m̃_j도 같은 적분입니다.
- **Hermes** (arXiv 2506.14851, ACM TACO 2026): 초록에는 KV × 시간 비용식이 없습니다(Gittins 순서와 backend prewarming). 조사가 "SJTU 계열"로 묶어 이 식의 출처로 적었지만 본문에서 확인하지 못했습니다. 이 식의 근거로는 Justitia·SageSched·SVF를 인용하고, Hermes는 확인 전에는 이 용도로 인용하지 않습니다.

**판정: (a).** 식은 요청이 일생 동안 쥐는 KV를 시간에 대해 적분한 것이고 다섯 편이 같은 꼴을 씁니다. 우리 c = (prompt − prefix hit) × E[L] + E[L²]/2의 차이(prefix hit를 빼는 것, 길이 분포의 2차 moment)는 사소합니다. "비용을 새로 정의한다"는 문장은 쓰지 않고, 이 식을 **거절 판정의 자원량**으로 쓴다는 것만 적습니다. "요청별 예측 대신 클래스 분포를 쓴다"도 1-bit SVF(클래스마다 대표 길이 하나)와 SageSched(분포)가 있으므로 새로움으로 주장하지 않습니다.

### 2.3 "일생 사용량이 작은 요청 먼저" — SVF와 cμ-rule

**SVF, "Geometry-Aware Online Scheduling for LLM Serving" (Kong, Qi, Ye, Zhou; arXiv 2606.22327 v3)**
- 엔진 하나의 대기열을 volume 오름차순으로 정렬하고, KV 용량이 남는 동안 앞에서부터 batch에 넣습니다. 목표는 총 종단 지연(이론), 실험은 토큰당 평균·P95 지연. 거절·SLO·마감이 없습니다.
- 분석의 메모리 제약은 미래 모든 step에 걸리는 forward-looking 검사입니다(Eq. 3c, Lemma G.2).
- 단일 worker만 다룹니다(Sec. 5: 다중 GPU 클러스터는 향후 과제). 계산 자원은 "토큰 하나 = 한 step"으로 추상화해 다루지 않습니다. 정책이 켜지는 조건이 없습니다(KV가 가득 찰 때까지 넣음).

**cμ-rule, "Asymptotic Optimality of cμ-Rule for LLM Inference Scheduling under Memory Constraint" (Li, Wang, Si; arXiv 2611.04807, 제출 뒤)**
- 클래스 j의 유효 서비스율 μ_j = [a_pf·s_j + (a_kv + b/M)·m̃_j]⁻¹(prefill 계산 + KV 읽기 + step 고정 비용을 메모리 몫으로 나눈 항). 우선순위는 c_j·μ_j이고 c_j는 클래스별 대기 비용 가중치입니다.
- fluid 모델에서 누적 holding cost 최소, 유한 workload에서 완료 시간 최소·출력 처리량 최대를 증명합니다.
- 실용판: 미래 모든 step에서 KV가 M 안에 머무는지 검사(출력 길이를 안다고 가정, 비선점) + backfill. H800 한 장, Llama-3-8B, 기준선 vLLM·MC-SF·SVF·WAIT.
- **계수가 고정된 하나의 지수**입니다. 어느 자원이 묶였는지에 따라 바뀌지 않고, 메모리가 주 병목이라고 가정합니다. 거절이 없습니다.

**판정: 원리는 (a), 우리 선택 장치에 대해서는 (c).**
- "자원이 묶이면 자원당 가치가 큰 요청을 먼저"라는 원리는 고전적인 cμ 규칙·knapsack·bid-price의 원리이고, 두 논문이 LLM 엔진에서 이론과 실측으로 확인했습니다. 우리는 이 원리를 새로 주장하지 않고 **이론적 근거로 인용합니다**(우리에게 유리합니다).
- 우리 장치는 다른 결정입니다. 그 논문들은 **늦게라도 언젠가 처리할 요청의 순서**를 정하고, 우리는 **클러스터에서 영구히 거절할 요청**을 정합니다. 그 논문들은 항상 켜져 있고(자원이 남아도 정렬은 계속됨), 우리 문턱은 그 자원 때문에 받지 못한 요청이 있을 때만 0이 아닙니다. 그 논문들은 자원 하나(SVF) 또는 고정 계수 합(cμ)이고, 우리는 KV × 시간과 GPU 시간에 문턱 변수가 따로 있어 묶인 자원 쪽만 움직입니다.
- 거절은 순서와 달리 되돌릴 수 없으므로 **누구를 희생하는지가 목표의 선택**이 됩니다(요청 하나의 가치를 1로 둔 결과 자료 조사 요청을 가장 먼저 거절함, 8B 표준에서 거절 약 40 %). 순서 논문들에는 이 문제가 없고, 우리 논문은 이것을 목표로 명시해야 합니다.

### 2.4 Little / 처리율 식 — Nie, Si, Zhou (ICML 2026)

**"A Queueing-Theoretic Framework for Stability Analysis of LLM Inference with KV Cache Memory Constraints" (arXiv 2605.04595)**
- 안정 문턱 μ = M ÷ (b̄ · E[g(s, o)]), λ < μ(1 − δ)이면 안정(Thm 4.2), λ > μ면 과부하(Thm 4.1). M은 KV 용량, b̄는 batch 시간, g는 요청 하나의 일생 누적 메모리 사용량.
- 정책은 "어떤 work-conserving 정책이든", 기본은 FCFS + continuous batching. 메모리에 들어가면 넣고, 넘치면 CPU로 swap(비용 없음 가정). **거절이 없습니다.**
- Little의 법칙이나 H = λG를 부르지 않습니다. 어떤 요청을 먼저 처리하느냐가 E[g]나 처리율을 어떻게 바꾸는지 **분석하지 않습니다**(SJF를 예로만 언급, 식 1은 정책에 의존하지 않음). 섞인 trace는 비율로 섞은 μ_mix만 있습니다.
- b̄를 메모리 점유와 무관한 상수로 둡니다. 근거로 "용량 근처에서는 batch당 attention 계산 총량이 거의 일정해진다"를 듭니다. 즉 **1초에 공급되는 memory-time = M ÷ b̄가 상수**라는 가정이 들어 있습니다.
- A100 8장, Llama-3-8B, vLLM v1, 예측 오차 대개 10 % 이내. 용량 계획(GPU 몇 대가 필요한가)에 씁니다.

**판정: 식은 (a), 우리 관찰과 그 쓰임은 (c).**
- "메모리가 묶이면 처리율 = 1초에 공급되는 KV × 시간 ÷ 요청 하나의 평균 KV × 시간"이라는 식은 Nie et al.이 먼저 썼습니다(우리 식 λ = (H ÷ τ) ÷ E[c]와 같은 내용). 식을 우리 통찰로 내세우면 안 되고, 인용해야 합니다. 그 바탕인 H = λG(Brumelle 1971, Heyman–Stidham 1980)는 고전입니다.
- 그러나 우리가 이 식으로 하려는 말은 반대 방향입니다. Nie et al.은 **E[g]를 workload가 주는 상수로 두고 필요한 용량(GPU 수)을 계산**합니다. 우리는 **공급(H ÷ τ)이 정책과 관계없이 거의 같다는 것을 측정으로 보이고, 그러므로 admission이 바꿀 수 있는 것은 받은 요청의 평균 일생 사용량 E[c]뿐**이라고 논증합니다. 이 결론과 그 측정은 Nie et al.에 없습니다.
- 우리 측정이 Nie et al.의 "b̄는 상수" 가정을 정책 여러 개에 걸쳐 확인해 주는 면도 있습니다. 같이 적으면 서로를 받쳐 줍니다.
- 주의: 4판의 "8B에서 초당 232~244 M token-step, 쥔 KV 1.6배, 731 G 대 728 G"는 `evidence.md`에 아직 없습니다(4판 부록이 이미 지적). 원고에 쓰려면 먼저 evidence에 옮겨야 합니다. 70B에서는 계산하지 않았습니다.
- 사용자 피드백 F10("Little의 법칙이 일반화한다는 게 뭔데, 뭘 알려고 쓰는 건데")에 대한 답도 여기서 나옵니다. 이 식을 쓰는 목적은 **"판정이 정확해진 뒤에 끝내는 요청 수를 더 늘릴 수 있는 변수가 무엇인가"를 정책과 무관하게 정하는 것**이고, 답은 "E[c], 곧 누구를 받느냐"입니다. Nie et al.과의 차이도 바로 이 목적의 차이로 적으면 됩니다.

### 2.5 "나누지 말고 공유" — QoServe (= Niyama, ASPLOS 2026)

**QoServe: Breaking the Silos of LLM Inference Serving (Goel et al., Microsoft Research; ASPLOS '26, arXiv 2503.22562 Niyama)**
- 엔진 하나(replica 하나) 안의 scheduler입니다(Sarathi 확장). 등급마다 GPU 클러스터를 따로 두는 대신 한 replica에서 함께 처리합니다. replica 사이 routing이나 클래스 배치를 다루지 않습니다.
- 장치: 처리 중 decode의 여유(slack)로 chunk 크기를 정하는 dynamic chunking, SRPF와 EDF 사이를 보간하는 우선순위, 과부하에서 일부 요청을 뒤로 미루는 relegation(**거절이 아니라 나중에 처리**). admission control은 없습니다.
- 공유 기준선이 가장 빡빡한 등급의 TBT를 맞추려고 chunk 256을 쓴다고 적지만, 빡빡한 요청이 느슨한 요청에게 주는 비용을 따로 분석하지는 않습니다.

**PolyServe 원 논문(arXiv 2507.17769)도 같은 관찰을 갖고 있습니다**(조사가 놓친 부분). "섞으면 서버가 더 작은 TPOT으로 돌아야 하고 batch 크기가 크게 줄어든다"(40 ms에서 약 150이던 batch가 20 ms 요청 하나로 약 50이 됨)를 등급별로 서버를 나누는 근거로 씁니다. step 고정 비용을 따로 분석하지는 않습니다.

**판정: 동기는 (a), 우리 배치 장치에 대해서는 (c).**
- "등급별로 나누면 이용률이 낮다"(QoServe, SageServe)와 "빡빡한 요청이 batch 전체를 묶는다"(PolyServe)는 둘 다 알려진 관찰입니다. 4판 4.2절이 이것을 새 문제처럼 쓰면 안 됩니다. Service-Induced Congestion도 "섞으면 eviction이 줄어든다"를 보였으므로 공유를 지지하는 근거가 하나 더 있습니다.
- 우리 쪽의 차이는 **클러스터 수준에서 경계 없이 분리가 생기게 하는 방법**입니다. 빡빡한 요청이 느슨한 인스턴스에 들어갈 때 늘어나는 step 고정 비용(보정 × c0 × E[L] × (1 − 이 요청의 budget ÷ 인스턴스의 가장 빡빡한 budget))을 그 요청의 GPU 시간 a에 더하고, 시간 판정과 함께 클래스가 저절로 갈라지게 합니다. 이 비용 항과 "1 − c0 ÷ budget"으로 모델 크기에 따른 섞는 비용을 정량화한 것(8B 4.5 %, 70B 24 %)은 확인한 논문들에 없습니다.
- 다만 이 배치 장치의 효과는 ablation이 없어 아직 가설입니다(4판 부록). 주장의 크기를 측정에 맞춰야 합니다.

### 2.6 prefill 간섭을 넣은 시간 판정 — Scorpio, PackServe (그리고 Lin et al.)

**Scorpio (Tang et al., arXiv 2505.23022 v2 2026-08-26)**
- TPOT Guard: 요청 하나를 넣었을 때 추정 TPOT이 처리 중 요청들의 최소 TPOT SLO를 넘지 않으면 넣습니다. 추정은 batch 크기와 평균 길이의 함수입니다. **prefill 간섭은 TPOT 추정에 넣지 않고**(TTFT에만), 이미 늦어진 요청의 남은 허용치도 다루지 않습니다. 메모리 판정이 없습니다.
- TTFT Guard: 마감이 이른 순서로 재배열하고, TTFT를 지킬 수 없는 요청은 거절합니다.
- 엔진 하나(vLLM, A100 4장 서버), replica routing 없음.
- **학회**: 조사는 "WISE 2026"이라고 적었지만 arXiv v2 페이지에 학회 표기가 없고 검색으로도 확인하지 못했습니다. 원고에는 arXiv로 인용하고, 학회 표기는 확인한 뒤에 붙입니다.

**PackServe (Tan et al., arXiv 2609.33224, 2026-09-27, Ant Group)**
- 인스턴스에 넣은 뒤의 TPOT을 **prefill/decode 간섭 항을 넣은 white-box 모형**으로 예측하고, pool에 설정된 TPOT 목표 아래인 후보만 남깁니다. **decode batch 크기 구간마다 실측 decode 시간으로 갱신하는 곱셈 EMA 보정**을 씁니다(prefill 간섭 부분은 보정에서 제외).
- TPOT 목표는 pool 전체에 하나이고, TTFT만 요청마다 다릅니다. 넣을 곳이 없으면 cache 인식 부하 균등화로 물러서고, 거절·대기열 정책은 기술하지 않습니다.
- 목표는 SLO를 지키며 활성 GPU 수를 줄이는 것(GPU-hour)이고, 과부하 구간을 따로 평가하지 않습니다. H20 64장, 운영 1,000장 이상.

**Lin et al., "Large-Scale LLM Inference with Heterogeneous Workloads: Prefill-Decode Contention and Asymptotically Optimal Control" (arXiv 2602.02987)**: prefill admission(gate)과 decode routing을 fluid·LP로 다루고 prefill-decode 간섭을 상태 의존 서비스율로 모형화합니다. 수치 실험만 확인했고 토큰당 SLO 클래스는 초록에 없습니다.

**판정: 시간 판정 장치는 (a). PackServe와 비교하면 거의 (b)(concurrent).**
- "넣은 뒤의 step 시간을 처리 중 요청의 가장 빡빡한 budget과 비교한다"는 Scorpio(엔진)와 PolyServe·Llumnix SLO에 있고, "prefill 간섭을 넣고 인스턴스별 실측으로 보정한다"는 PackServe에 있습니다. 조사의 "단독으로는 못 쓴다"는 판정은 맞고, 오히려 PackServe가 조사가 적은 것보다 더 가깝습니다(실측 보정까지 같음).
- 남는 세부 차이: 판정선이 min(새 요청 budget, 처리 중 요청들의 budget, **이미 늦어진 처리 중 요청들의 남은 허용치**)인 것, 그리고 여러 SLO 클래스와 과부하에서의 거절. 이것은 기여의 중심에 놓을 만한 크기가 아니므로 설계 절에서 사실로만 적습니다.
- 우리 쪽에서 차지되지 않은 것은 **장치가 아니라 진단**입니다. "기존 시스템의 시간 판정이 서로 반대 방향으로 틀린다(PolyServe는 prefill이 없는 정상상태를 가정해 대화만 trace에서 받은 요청의 대부분이 토큰 간격을 놓치고, llm-d는 90번째 백분위수 예측으로 넉넉하게 판정해 더 거절한다)"는 측정은 어느 논문에도 없습니다.

### 2.7 "지금 상태만 보고 받으면 불안정하다" — Service-Induced Congestion (Ao, Dong, Luo, Simchi-Levi; arXiv 2606.15555 v3)

PDF 전체(100쪽)를 받아 본문 Sec. 2~7과 부록 D.4를 읽었습니다.
- **모형**: GPU 하나, continuous batching, 입력 포화(대기열이 비지 않음), 클래스 안의 출력 길이가 **결정적**. admission은 "예상 footprint가 지금 메모리에 들어가면 받고, KV의 미래 성장을 위한 용량을 예약하지 않는다"(Sec. 2.2). 넘치면 가장 덜 진행된 요청부터 evict.
- **결과**: 동질 workload에서는 eviction 없는 평형이 불안정하고 최악의 limit cycle로 수렴해 처리량을 최대 50 % 잃습니다. 두 클래스에서 출력 길이가 서로소이면 평형이 안정하고, 공약수가 있으면 동기화된 진동이 생깁니다.
- **설계 원칙**(Sec. 5): eviction 없는 평형 속도로 admission 상한 두기(수요가 적으면 상한이 걸리지 않음), 길이가 서로소가 되도록 요청을 섞어 routing, 지속되는 eviction을 운영 구간을 벗어났다는 신호로 쓰기. 반대로 "과하게 보수적인 예약도 성능이 나쁠 수 있다"고 적어 미래 예약을 정답으로 제시하지 않습니다.
- **출력 길이가 무작위인 경우는 분석하지 않았습니다**(Sec. 7, 향후 과제: 무작위성이 완료 시점을 흩어 진동을 줄일 수도, 긴 꼬리가 메모리를 넘치게 할 수도 있다).
- **실제 GPU(부록 D.4)**: Qwen3-1.7B, SGLang, H20 2장, prefix cache 끔, 요청 전부를 시작 시 투입. 자연 출력(IFEval + GPQA Diamond)에서 대기열 순서만 섞자 280초 창의 eviction이 34회에서 15회, 처리량 +27.4 %(1회). 길이를 고정한 재생에서 42회 → 17회, 길이 구성을 서로소로 바꾼 routing에서 59.5회 → 0.5회, 처리량 +20.2 %.

**판정: 우리 주장을 차지하지 않습니다(c). 대신 답해야 하는 반대 결과입니다.** 조사가 이것을 "쓸 수 없는 것" 목록에 넣은 것은 범주가 틀렸습니다. 그러나 이 논문의 무게는 조사가 적은 것보다 큽니다.
1. **우리 메모리 판정이 바로 그들이 분석한 정책입니다.** v0.61·v0.62의 메모리 판정(물리 KV + 아직 계산되지 않은 prompt + (새 prompt − prefix hit) ≤ pool)은 받은 뒤 자랄 KV를 세지 않습니다. 그러므로 "측정한 지금 상태로 판정하면 오류가 없다"는 4판의 문장은 이 논문 앞에서 성립하지 않습니다.
2. **우리 자료 조사만 결과가 그 사례입니다.** EXP-180(70B, 각 2회, v0.61)에서 출력이 길고(평균 약 1,100 토큰) 길이가 비슷한 요청만 오는 자료 조사만 trace는 preemption이 run당 6,807회와 6,636회, admitted가 97.78과 97.44였습니다. 대화만(v0.62)·coding agent만(v0.61)은 preemption이 0회와 0회입니다. 같은 workload 종류에서 동질성과 출력 길이가 클수록 문제가 나타난다는 점이 이 논문의 기전과 맞습니다(우리 출력 길이는 결정적이지 않으므로 "같은 기전"이라고 단정하지는 않고 "일치한다"로 적습니다).
3. **섞인 workload에서는 우리 결과가 그들의 "섞으면 안정해진다"와 맞습니다.** 70B 섞인 한 시간 trace(EXP-178b, v0.61, 2회)에서 preemption이 38회와 32회였습니다. 8B 표준(EXP-178, 2회)은 4,449회와 4,565회로 많지만 admitted는 98.79와 99.28입니다.
4. **그들은 미래 예약을 대안으로 증명하지 않았습니다.** 그들의 처방은 admission 속도 상한과 섞기입니다. 따라서 이 논문은 "미래를 세야 한다"의 근거가 아니라 "지금 상태 판정은 동질적이고 출력이 긴 workload에서 eviction 주기를 만들 수 있다"의 근거입니다. 우리 논문은 이것을 한계 절에 이 논문을 인용해 적고, 그들의 속도 상한(또는 지속되는 preemption을 신호로 쓰는 것)을 고칠 방향으로 제시할 수 있습니다.

---

## 3. 조사가 덜 반응한 곳 (under-reaction)

1. **PARK의 가격 갱신 신호는 우리 부족도 u와 같은 구조입니다.** 조사는 "가깝다"고만 적었지만, PARK의 desired demand는 용량 검사 **전에** 센 수요(붙잡힌·거절될 요청 포함)에 진행 중 작업을 더한 것이고, D/C − 1의 부호로 가격을 올리고 내리며 0에서 자릅니다. 우리 u = (물리 KV + 대기 prompt + 메모리 판정 하나 때문에만 받지 못한 요청의 prompt) ÷ pool과 같은 생각입니다. 제출 뒤(11-25) 나온 preprint이므로 **concurrent work로 밝히고 "독립적으로 같은 신호에 이르렀다"고 적는 것**이 맞습니다. 남는 차이: 우리는 **그 자원 하나 때문에만** 막힌 요청을 그 자원의 부족도에 넣고(두 판정 모두에 걸린 요청은 어느 쪽의 문턱도 올리지 않음), 곱셈 갱신이며, 토큰당 마감이 있는 여러 SLO 클래스에서 시간 판정·첫 토큰 판정과 함께 돌아갑니다. 그리고 **왜 이 신호여야 하는지를 측정으로 보였습니다**(§5 주장 3).
2. **"자원이 남으면 문턱이 0이 된다"는 차별점이 아닙니다.** LP의 complementary slackness에 따라 묶이지 않은 제약의 쌍대 가격은 0이고, Chen–Ye–Zhou는 부하가 낮을 때 가격이 0에 가깝다고 적으며, PARK의 갱신도 수요가 용량보다 작으면 0으로 내려갑니다. 조사의 "남는 차별점 ②"는 이 형태로는 쓸 수 없습니다. 차별점이 될 수 있는 것은 "0이 되는 성질"이 아니라 **"무엇을 보고 0이 아니게 되는가"**(엔진의 사용률이나 넘침이 아니라 받지 못한 요청)이고, 그것도 PARK와 겹칩니다.
3. **자원마다 문턱 변수를 두는 것도 새롭지 않습니다.** Chen–Ye–Zhou에 batch 크기와 KV 두 자원의 쌍대 가격이, PARK에 계산과 메모리 두 가격이 있습니다. 우리가 주장할 수 있는 것은 장치가 아니라 **측정**입니다: 묶이는 자원이 모델과 budget에 따라 바뀌고, 한쪽 문턱만 둔 구성은 다른 조건에서 진다(§5 주장 4).
4. **PackServe의 시간 판정**(§2.6)이 조사가 적은 것보다 가깝습니다.
5. **지금 메모리로 받는 것은 엔진의 기본 동작입니다.** vLLM의 엔진 scheduler는 지금 남은 KV block으로 대기 요청을 넣고, 넘치면 preemption합니다. 그러므로 "지금 상태로 받는다"는 장치 자체를 새로움으로 쓸 수 없습니다. 차이는 **클러스터 admission 층**에서(그 층의 거절은 되돌릴 수 없어서 최근 시스템들이 미래 예측을 더해 왔다) 지금 상태만 쓰는 것이 왜 맞는지를 보이는 데 있습니다.
6. **Service-Induced Congestion이 우리 약점을 예측합니다**(§2.7).

## 4. 조사가 과했던 곳 (over-reaction)

1. **"판정 형태·비용식·작은 것 먼저·Little 식을 쓸 수 없다"에서 "FluidServe의 선택 기여가 약해졌다"로 넘어가는 것.** 이 넷은 원래 우리가 기여로 주장할 필요가 없는 구성 요소입니다. 그 논문들 대부분(SVF, cμ, Justitia, SageSched, QoServe, Nie et al.)은 **엔진 하나 안의 순서**, 지연·처리량·공정성 목표, 거절 없음이라는 다른 문제를 풉니다. 사용자의 "딴소리하는 것들 같다"는 이 다섯 편에 대해서는 맞습니다.
2. **"Little 처리율 식"의 차지 범위.** Nie et al.이 차지한 것은 식이고, "공급이 정책과 무관하게 거의 같으므로 admission이 바꿀 수 있는 것은 E[c]뿐"이라는 관찰과 논증은 차지하지 않았습니다.
3. **"나누지 말고 공유"의 차지 범위.** 엔진 안의 공유(QoServe)는 클러스터에서 경계 없이 분리가 생기게 하는 방법을 차지하지 않습니다.
4. **Service-Induced Congestion을 "쓸 수 없는 것"으로 분류한 것.** 그것은 차지가 아니라 반론이고, 반론에 답하면 오히려 원고가 단단해집니다.
5. **Chen–Ye–Zhou를 "같은 판정"으로 읽는 것.** 형태는 같지만, 그들의 넣을 수 있는지 판정은 예측 길이로 계산한 미래 모든 step의 KV이고, 등급이 없고, 시뮬레이터입니다. 받는 결정의 **정보**는 우리와 반대입니다.

---

## 5. FluidServe가 자신 있게 새로 주장할 수 있는 것

각 항목에 (i) 원고에 쓸 문장의 형태, (ii) 근거, (iii) 같이 적어야 하는 한계와 인용을 붙였습니다. 수치는 `evidence.md` §13·§15에서만 가져왔습니다.

### 주장 1 (진단, 가장 강함). 기존 클러스터 scheduler의 admission은 클래스가 하나뿐인 workload에서도 두 방향으로 틀리고, 그 방향은 시스템이 아니라 판정(메모리 판정, 시간 판정)마다 정해진다.
- 원고 문장 형태: "PolyServe, llm-d, Llumnix SLO를 클래스가 하나뿐인 한 시간 trace 셋에 돌리면, 같은 시스템이 한 trace에서는 받은 요청의 대부분이 SLO를 놓치고 다른 trace에서는 받을 수 있던 요청을 거절한다. 어느 쪽이 나타나는지는 어느 판정이 결정을 정하느냐에 달렸다."
- 근거(EXP-165, 70B, 각 2회): PolyServe 대화만 admitted 29.65 / 28.52, coding agent만 거절률 57.9 / 57.8 % · admitted 99.72 / 99.83, 자료 조사만 거절률 68.2 / 68.3 % · admitted 100.00 / 100.00. llm-d 자료 조사만 거절률 86.3 / 78.9 %에 admitted 86.50 / 86.91. Llumnix SLO coding agent만 admitted 4.85 / 4.82.
- 선행 연구 상태: 확인한 어느 논문도 배포된 scheduler의 admission 오류를 판정별·방향별로 측정하지 않았습니다. Service-Induced Congestion은 지금 메모리 admission이 넘칠 수 있다는 한 방향을 이론으로 보였을 뿐입니다.
- 한계: 기준선은 다른 세션이고 PolyServe는 다시 구현한 것입니다. 판정별 원인 일부는 코드에서 읽은 것입니다(4판 부록).

### 주장 2 (설계 원칙, 차별점의 중심). 받을 수 있는지는 측정한 지금 상태로만, 누구를 받을지는 기대 일생 사용량으로 — 두 결정에 **서로 다른 정보**를 쓴다.
- 원고 문장 형태: "최근의 클러스터 admission은 하나의 예측(출력 길이, 미래 KV footprint)을 넣을 수 있는지와 누구를 받을지 두 결정에 함께 쓴다. 넣을 수 있는지에 들어간 예측 오차는 바로 넘침이나 남김이 되지만, 누구를 받을지에 들어간 오차는 순서를 조금 바꿀 뿐이다. FluidServe는 예측을 오차가 싼 결정에만 쓴다."
- 근거: Chen–Ye–Zhou(미래 모든 step의 KV를 예측 길이로 제약, 가격도 같은 예측), PARK(예측 footprint m_ie를 bid와 용량 양쪽에), PolyServe(평균 출력 길이로 미래 KV), cμ 실용판·SVF 분석(미래 KV feasibility). FluidServe의 결과: 섞인 trace에서 admitted 8B 표준 98.79 / 99.28, 70B 99.97 / 99.95(EXP-178·178b, 2회), 단일 클래스 대화만 99.90 / 99.93, coding agent만 99.80 / 99.74.
- 반드시 같이 적을 것: (1) 엔진(vLLM)도 지금 메모리로 넣는다는 점과, 클러스터 층에서는 거절을 되돌릴 수 없어 시스템들이 미래 예측을 더해 왔다는 점. (2) Service-Induced Congestion과 우리 자료 조사만 결과(preemption 6,807 / 6,636회, admitted 97.78 / 97.44): 동질적이고 출력이 긴 workload에서는 지금 상태 판정이 preemption을 남긴다. "오류가 없다"가 아니라 "오류의 방향을 한쪽으로 고정하지 않는다, 그리고 남는 오류는 이 조건에서 나타난다"로 씁니다. (3) "분리" 구조 자체는 Chen–Ye–Zhou에도 있으므로 새로운 것은 분리가 아니라 **각 결정이 쓰는 정보**라고 정확히 씁니다.

### 주장 3 (관찰 + 장치). 받는 판정이 정확해지면 엔진 상태에는 자원이 모자라다는 신호가 나타나지 않으므로, 선택 문턱은 받지 못한 요청으로 켜야 한다.
- 원고 문장 형태: "판정이 정확하면 KV는 넘치지 않으므로, KV 사용률로는 '가득 찼고 아무도 기다리지 않는다'와 '가득 찼고 요청을 거절하고 있다'를 구분할 수 없다."
- 근거(EXP-177, 8B 표준, ladder95): 넘침을 신호로 쓴 구성에서 메모리 판정만 정확하게 고친 D0(1회)는 문턱이 거의 켜지지 않아(문턱 판정 단독 거절 약 160만 → 약 1.7만) 모든 도착 70.85, 신호를 받지 못한 요청으로 바꾼 A(2회)는 88.41 / 88.64.
- 같이 적을 것: PARK(concurrent, 2026-11-25)가 용량 검사 전의 desired demand로 가격을 갱신한다는 점, dual decomposition(Kelly 1998, Low–Lapsley 1999). **장치를 처음 만들었다고 쓰지 않고, "왜 이 신호여야 하는지를 정확한 판정과의 상호작용으로 보였다"고 씁니다.** D0가 1회라는 한계도 적습니다.

### 주장 4 (측정). 묶이는 자원은 모델과 budget에 따라 바뀌고, 한 자원의 문턱만 둔 구성은 다른 조건에서 진다.
- 근거(EXP-177·177b·178): 8B 표준에서 GPU 시간 쪽 문턱만 둔 T(1회) 76.47, KV 쪽이 있는 A 88.41 / 88.64, 둘 다 둔 D3 88.83 / 89.53. 8B 절반 budget에서 T 87.28, D3 87.43(각 1회).
- 같이 적을 것: 자원별 가격 자체는 Chen–Ye–Zhou·PARK에 있음, cμ는 고정 계수 하나의 지수. 8B 절반 budget과 T는 1회.

### 주장 5 (배치 장치, 가설 단계). step 고정 비용이 모델 크기에 따라 섞는 비용을 바꾸고, 빡빡한 요청이 느슨한 인스턴스에 주는 비용을 사용량에 넣으면 경계 없이 분리가 생긴다.
- "빡빡한 요청이 batch를 묶는다"는 PolyServe의 관찰을 인용하고, 우리가 더하는 것은 (1) 1 − c0 ÷ budget로 본 모델 크기 의존성(8B 4.5 %, 70B 24 %; c0는 프로파일 JSON 값), (2) 그 비용 항과 시간 판정으로 경계 없이 생기는 분리입니다. ablation(정렬 끔, 조이는 비용 끔)이 없으므로 효과는 주장하지 않고 설계로만 적는 것이 안전합니다.

### 주장 6 (조합과 평가 범위). 토큰당 마감이 다른 여러 SLO 클래스 × 클러스터 admission과 routing × 실제 B200 함대(8B × 8, 70B × 4) × ladder95.
- 가장 가까운 실제 클러스터 시스템인 PackServe는 TPOT 목표 하나, 거절 없음, GPU-hour 목표이고, PARK는 SLO 없음·처리량 목표, Chen–Ye–Zhou는 시뮬레이터·등급 없음입니다. 이 조합을 실측한 연구는 확인한 범위에 없습니다.
- "실제 클러스터에서 처음으로 자원 가격을 쓴다"는 PARK 때문에 쓰지 않습니다.

### 쓰면 안 되는 문장 (정리)
- "λ·c + μ·a 판정을 제안한다", "KV × 시간 비용을 새로 정의한다", "작은 요청 먼저가 최적임을 보인다", "Little의 법칙으로 처리율 식을 유도한다", "등급을 나누지 않고 공유한다는 새 관점", "prefill 간섭을 넣은 시간 판정을 처음 쓴다", "자원이 남으면 꺼지는 문턱이 우리의 차별점", "실제 클러스터에서 처음", "지금 상태로 판정하면 오류가 없다".

---

## 6. 원고에 주는 함의

1. **F4의 "정보 문제"는 관련 연구로 뒷받침됩니다.** 문제 절에서 "기존 시스템은 같은 예측을 두 결정에 쓴다"를 보이면(PolyServe의 평균 길이 → 미래 KV, Chen–Ye–Zhou·PARK의 예측 길이 → 가격과 용량), 핵심 생각 "다른 정보로 정한다"가 그 문제에 대한 답으로 읽힙니다.
2. **F3("왜 그렇게 했나, 왜 단순히 고칠 수 없나")에 대한 근거.** 클러스터 층의 거절은 되돌릴 수 없고 출력 길이는 받을 때 모르므로, 시스템들은 미래 예측을 넣어 왔습니다(엔진은 preemption으로 되돌릴 수 있어 지금 상태로 충분했다). 예측을 더 정확하게 만드는 길은 예측이 한 결정에서 두 결정 모두로 오차를 옮기기 때문에 끝나지 않습니다. 단, Service-Induced Congestion이 보인 대로 지금 상태만으로도 실패하는 조건이 있으므로, "미래를 빼면 된다"가 아니라 "미래 정보는 오차가 싼 결정에만 쓴다"로 써야 정직합니다.
3. **관련 연구 절의 구성 제안** (각 묶음에 "그들이 하는 결정 / 우리가 하는 결정"을 한 문장씩):
   - (a) 클러스터 SLO routing·admission: PolyServe, llm-d, Llumnix, PackServe(concurrent), Scorpio(엔진), SLOs-Serve, Mooncake.
   - (b) LLM 서빙의 OR·queueing 이론: Chen–Ye–Zhou, PARK(concurrent), Nie–Si–Zhou, Lin et al., Service-Induced Congestion, MC-SF. "형태와 식은 이들에게서 온다, 우리는 실제 함대에서 그것이 작동하는 조건(정보 분리, 신호, 자원 전환)을 보인다".
   - (c) 엔진 안의 일생 비용 순서: SVF, cμ(concurrent), Justitia, SageSched. "순서는 되돌릴 수 있고 거절은 되돌릴 수 없다".
   - (d) 공유 대 분리: QoServe, PolyServe의 관찰, Service-Induced Congestion의 섞기.
   - (e) 일반 overload control과 측정 기반 admission: Jamin et al. 1997, Breakwater, Rajomon, Cap-and-Track(concurrent, 예측 없이 거절 신호로 제어 — 지지 근거).
4. **한계 절에 추가**: Service-Induced Congestion을 인용해 자료 조사만 trace의 preemption과 admitted 97.4~97.8을 설명하고, 그들의 admission 속도 상한을 고칠 방향으로 적습니다.

---

## 7. 확인하지 못한 것

- **PARK**: Sec. 10.2("Bid and migration safeguards")를 끝까지 읽지 못했습니다. offer의 유효 시간, 가격 step 크기 값, 부하가 낮을 때 가격이 0이 되는지에 대한 명시는 확인하지 못했습니다(갱신식 [·]₊로 보아 0이 될 수 있습니다).
- **Chen–Ye–Zhou**: HTML 본문 끝 약 15 %(부록 일부)를 읽지 못했습니다. 모델 이름은 읽은 부분에 없었습니다.
- **Hermes**: 본문을 열지 않았습니다. KV × 시간 비용식의 출처로는 인용하지 않습니다.
- **Scorpio의 학회**: WISE 2026을 확인하지 못했습니다.
- **QoServe**: ASPLOS 판이 아니라 arXiv v1(Niyama)을 읽었습니다. 출판판의 수치를 인용하려면 ACM 판을 확인해야 합니다.
- **CONCUR, Cap-and-Track, Lin et al.**: 초록만 읽었습니다.
- 4판의 Little 분해 수치(232~244 M token-step/s, 731 G 대 728 G, KV 1.6배)는 `evidence.md`에 없습니다.

## 출처

- Chen, Ye, Zhou: https://arxiv.org/abs/2607.03948 , https://proceedings.mlr.press/v306/chen26ft.html , https://icml.cc/virtual/2026/poster/63108
- PARK: https://arxiv.org/abs/2611.34584
- Nie, Si, Zhou: https://arxiv.org/abs/2605.04595
- SVF: https://arxiv.org/abs/2606.22327
- cμ-rule: https://arxiv.org/abs/2611.04807
- Service-Induced Congestion: https://arxiv.org/abs/2606.15555 (v3 PDF, 부록 D.4)
- Justitia: https://arxiv.org/abs/2510.17015 ; SageSched: https://arxiv.org/abs/2603.07917 ; Hermes: https://arxiv.org/abs/2506.14851
- QoServe / Niyama: https://arxiv.org/abs/2503.22562 , https://www.microsoft.com/en-us/research/wp-content/uploads/2025/10/QoServe_CC_final_v2.pdf
- Scorpio: https://arxiv.org/abs/2505.23022 ; PackServe: https://arxiv.org/abs/2609.33224 ; Lin et al.: https://arxiv.org/abs/2602.02987
- PolyServe: https://arxiv.org/abs/2507.17769 ; CONCUR: https://arxiv.org/abs/2601.22705 ; Cap-and-Track: https://arxiv.org/abs/2611.24891
