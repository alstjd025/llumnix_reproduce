# capacity 단위 정의: 이론 조사, 실험 관찰, 후보 정의

## 0. 질문 이해와 요약

이 질문은 "routing이 최소로 하려는 클러스터 capacity 손실을 무슨 단위로 셀 것인가"를 묻는 것으로 이해했습니다. 그 단위는 다음 다섯 조건을 함께 만족해야 합니다.
- 서로 다른 자원(GPU 시간, KV 메모리, prefill 처리 능력)을 한 수로 합칩니다.
- 클래스를 섞으면 인스턴스의 판정선(그 인스턴스에서 처리 중인 요청 가운데 가장 빡빡한 TBT budget)이 내려가서 GPU 시간 capacity 자체가 줄어드는 효과를 담습니다.
- 출력 길이를 모르는 채 KV가 요청이 끝날 때까지 자라는 점을 다룹니다.
- 휴리스틱 가중치를 새로 만들지 않습니다.
- feasibility 판정(가능/불가 판정)과 같은 모델에서 나옵니다.

요약입니다. 아래에서 "단정"은 문서나 문헌으로 확인한 것이고, "추론"은 제가 계산하거나 해석한 것입니다.

1. **(추론, 이 보고서의 핵심) "capacity"에는 서로 다른 두 단위가 있고, 클래스를 섞는 비용이 두 단위에서 크게 다르게 나옵니다.**
   - 첫째는 순간 capacity입니다. 지금 이 인스턴스에 요청을 몇 개 더 넣을 수 있는가(동시 처리 여유)를 셉니다.
   - 둘째는 처리 속도 capacity입니다. 시간당 몇 개의 요청을 SLO 안에 끝낼 수 있는가를 셉니다.
   - 같은 상황을 두 단위로 재 보겠습니다. 70B의 deepresearch만 있는 포화된 인스턴스에 chat 하나가 들어가는 경우입니다.
     - 순간 capacity로 보면 step당 남는 작업 시간이 100 − 16.4 = 83.6 ms에서 50 − 16.4 = 33.6 ms로 줄어 0.40배가 됩니다.
     - 처리 속도 capacity로 보면 요청 처리 속도가 (1 − 16.4/50)/(1 − 16.4/100) = 0.80배가 됩니다. step이 짧아지면 처리 중인 요청도 그만큼 빨리 끝나기 때문입니다.
   - 이 손실 계산은 지금 판정 5가 쓰는 GPU 시간 사용량 a의 세 번째 항(가이드의 "조이는 비용", c0 × E[L] × (1 − B_q/B_min))과 정확히 같은 식이 나옵니다. 이 항은 가중치가 아니라 fluid 모델에서 유도되는 값입니다(2.4절에서 유도).
2. **(단정 + 추론) 서로 다른 자원을 가중치 없이 한 수로 만드는 방법은 문헌에 세 갈래뿐입니다.**
   - 병목 자원 하나만 보는 방법: Dominant Resource Fairness의 dominant share, 그리고 Erlang·Little 관계에서 묶이는 자원 하나로 처리 속도를 정하는 방식입니다.
   - 자원마다 쌍대 가격(shadow price)을 두는 방법: Kelly의 implied cost, bid price, 지금의 λ·μ입니다.
   - 결과를 "받을 수 있는 요청 수"라는 공통 단위로 바꾸는 방법: VM placement에서 쓰는 stranded resource 지표, admissible region입니다.
   - 셋 다 장점과 숨은 파라미터가 따로 있습니다(1절 표).
3. **(사용자 생각과 다른 점, 분명히 적습니다) 판정 5를 빼고 도착 순서대로 받는 원칙은 KV가 한계인 조건에서 처리량을 크게 잃고, capacity 손실을 최소로 하는 routing으로는 그 손실을 되찾을 수 없습니다.**
   - Little 관계에 따르면 처리 속도 = 묶이는 자원의 capacity ÷ admitted 요청의 평균 사용량입니다.
   - 도착 순서대로 받으면 평균 사용량이 도착 분포의 평균으로 고정되고, routing이 바꿀 수 있는 것은 인스턴스에 따라 달라지는 몫(prefix hit, 클래스를 섞는 비용)뿐입니다.
   - 근거는 둘입니다.
     - 실측 8B 표준 budget에서 문턱이 한 번도 켜지지 않은 D0는 모든 도착 70.85(1회)였고, 같은 메모리 판정에 문턱이 켜진 A는 88.41 / 88.64(2회)였습니다(`evidence.md` §13.1).
     - 시뮬레이터 SIM-09(조건마다 결정론적 1회)에서 8B 표준 budget의 모든 도착은 판정 5를 켰을 때 89.95, 껐을 때 74.92였습니다(`evidence.md` §18).

---

## 1. 이론과 시스템 조사

"이번 세션 확인"은 웹 검색으로 서지(제목·저자·학회·연도)를 확인했다는 뜻입니다. 본문 세부는 대부분 읽지 않았으므로, 메커니즘 설명은 제 기억이나 초록에 근거한 부분이 섞여 있고 그런 곳에는 "미확인"을 붙였습니다.

| # | 이론·시스템 | 서지 | "남은 capacity / 넣었을 때 잃는 capacity"의 정의 | 최적화 대상 | 우리 문제에 맞는 점 | 안 맞는 점 |
|---|---|---|---|---|---|---|
| T1 | Erlang loss, 다중 rate의 Kaufman–Roberts 재귀 | Erlang B 공식(고전). Kaufman, "Blocking in a shared resource environment", IEEE Trans. Commun. 1981. Ross, *Multiservice Loss Models for Broadband Telecommunication Networks*, Springer 1995 (세부 미확인) | 회선 N개, 클래스 j가 b_j개를 쓸 때 남은 capacity = N − Σ n_j b_j. 손실은 b_j | 거절 확률 계산(평가용) | **insensitivity**: Erlang 계열의 거절 확률은 점유 시간 분포가 아니라 평균에만 의존합니다(이 성질은 확인된 고전 결과입니다). 길이를 모르고 기대값 E[L]을 쓰는 지금 방식의 이론적 근거가 됩니다 | capacity N이 고정입니다. 우리의 GPU 시간 capacity는 처리 중인 요청의 클래스 구성에 따라 변하고, 요청 하나의 사용량 b_j도 고정이 아니라 KV가 자라며 커집니다 |
| T2 | Loss network의 implied cost | Kelly, "Routing in circuit-switched networks: optimization, shadow prices and decentralization", *Adv. Appl. Probab.* 20(1), 1988 (이번 세션 확인). Kelly, "Loss networks", *Ann. Appl. Probab.* 1991 | **call 하나를 받았을 때 그 때문에 앞으로 잃게 될 기대 수익**(implied cost). 링크마다 정의되고, 경로의 비용은 링크 비용의 합입니다. 이를 정하는 방정식이 링크마다 국소적(분산적)이라는 점이 초록에 있습니다 | 받은 call의 총 수익 | **사용자가 말한 "클러스터가 잃는 capacity"의 이론적 정의가 바로 이것입니다.** 단위가 "앞으로 거절될 요청 수"라서 우리 목표(모든 도착 점수)와 단위가 같습니다 | 각 클래스의 도착률(offered load)과 Markov 가정이 필요하고, 실제 계산은 Erlang fixed point로 근사합니다. 그리고 "가치 > implied cost이면 받는다"로 admission에 쓰면 비싼 클래스를 거르게 되어, 클래스를 차별하지 않는다는 원칙 (a)와 충돌합니다. routing에만 쓰면 충돌하지 않습니다 |
| T3 | State-dependent (separable) routing | Krishnan & Ott, "Forward-looking routing: a new state-dependent routing scheme", ITC-12, 1988. Ott & Krishnan, "Separable routing", *Ann. Oper. Res.* 1992 (둘 다 서지만 2차 인용으로 확인, 본문 미확인) | trunk group마다 "지금 k회선이 쓰이는 상태에서 하나를 더 받을 때 그 group에 앞으로 들어올 call의 거절이 늘어나는 정도"를 비용으로 두고, 경로 비용은 그 합입니다(특허·2차 문헌으로 확인). 거절이 없는 정책에서 policy iteration을 한 번 돌려 얻습니다. 이 비용이 Erlang B의 비(B(N)/B(k))로 표현된다는 것은 제 기억이며 **미확인**입니다 | 거절 수 최소 | 상태에 따라 계산되는 "넣었을 때 잃는 것"이 **가중치 없이 모델에서 나옵니다.** policy iteration 한 번이라는 구성이 우리가 원하는 "파라미터 없는 손실" 개념과 가장 가깝습니다 | 회선 하나의 1차원 상태를 가정합니다. 우리는 다차원이고 capacity가 클래스 구성에 따라 변합니다 |
| T4 | Trunk reservation | Key, "Optimal control and trunk reservation in loss networks", *Prob. Eng. Inf. Sci.* 4(2):203–242, 1990 (이번 세션 확인). 망 전체에서는 trunk reservation이 최적이 아니라는 결과는 2차 인용으로 확인 | 높은 가치의 클래스를 위해 회선 r개를 남겨 둡니다 | 수익 | 높은 가치의 클래스 몫을 보호하는 장치로서 판정 5와 같은 계열입니다 | reservation 크기 r이 바로 휴리스틱 파라미터이고, 클래스를 차별합니다. 원칙 (a)에 맞지 않습니다 |
| T5 | Effective bandwidth | Hui, "Resource allocation for broadband networks", IEEE JSAC 1988 (세부 미확인). Kelly, "Notes on effective bandwidths", in *Stochastic Networks: Theory and Applications*, Oxford 1996 | 확률적으로 변하는 source 하나를 스칼라 α_j(log 적률생성함수에서 나오는 값으로, 평균과 최대값 사이에 놓임)로 바꾸고, Σ n_j α_j ≤ C이면 QoS 위반 확률이 목표 이하가 됩니다 | 위반 확률 ε 아래에서 받는 수 | 길이를 모르고 자라는 KV를 **분산까지 담은 스칼라 하나**로 만드는 표준 방법입니다. 지금 c = raw·E[L] + E[L²]/2는 평균만 쓴 판입니다 | 위반 확률 ε(또는 공간 파라미터 s)를 정해야 하는데, 이것이 새 파라미터입니다. 평균만 쓰면 Little 관계와 같아집니다 |
| T6 | Admissible / schedulable region | Hyman, Lazar, Pacifici, "Real-time scheduling with quality of service constraints", IEEE JSAC 1991 (서지는 기억, 미확인) | capacity를 수 하나가 아니라 **클래스별 요청 수 벡터의 집합**(QoS를 지키는 영역)으로 정의합니다. admission은 그 영역 안에 머무는 것입니다 | QoS를 지키는 영역 안에서의 정책 | 우리 feasibility 판정이 정확히 이 영역입니다. 우리 모델에서 이 영역은 Σ_r w_r ≤ B_min − c0와 KV ≤ pool로 이루어집니다(w_r은 step 하나에 요청 r이 더하는 시간) | 우리 영역은 B_min이 어느 클래스가 있느냐에 따라 바뀌므로 **볼록이 아닙니다.** chat 하나가 들어가면 경계가 안쪽으로 옮겨집니다. 그래서 "경계까지의 거리" 같은 단일 지표가 클래스 구성에 따라 불연속입니다(추론) |
| T7 | Shadow price, bid price, 쌍대 분해 | Kelly, Maulloo, Tan, "Rate control for communication networks: shadow prices, proportional fairness and stability", *J. Oper. Res. Soc.* 1998. Talluri & van Ryzin, "An analysis of bid-price controls for network revenue management", *Management Science* 1998. LLM 쪽은 Chen, Ye, Zhou, ICML 2026, 그리고 PARK(Miao 외, arXiv 2611.34584, 제출 이후) (`related1127/` 조사에서 확인) | 손실 = Σ_k p_k × (자원 k 사용량). p_k는 자원 k의 쌍대 변수 | LP 목표(수익, 처리량) | **서로 다른 자원을 한 수로 합치는 환율을 데이터가 정합니다.** 자원이 부족하지 않으면 p = 0이므로 묶이는 자원만 남습니다. 지금 λ·μ가 이 형태입니다 | 가격 갱신 동역학에 숨은 파라미터(시간 상수 H, step 크기)가 있습니다. v0.61·v0.62에서 실제 결함도 나왔습니다: 빈 인스턴스에서 문턱이 고정되어 그 인스턴스가 잠긴 것(v0.62에서 수정), 그리고 자리를 못 찾은 요청이 그 요청을 거부한 인스턴스 수만큼 중복으로 세어지는 R35 |
| T8 | Vector bin packing의 휴리스틱 | Panigrahy, Talwar, Uyeda, Wieder, "Heuristics for vector bin packing", MSR 2011 (ESA'11판 PDF, 이번 세션 서지 확인). Grandl 외, "Multi-resource packing for cluster schedulers" (Tetris), SIGCOMM 2014 | 각 차원을 bin capacity로 나눠 정규화한 뒤 (i) dot product = 요청 수요 · 남은 capacity(Tetris의 alignment), (ii) 넣은 뒤 남은 벡터의 L2 norm 등을 씁니다. Microsoft VMM이 Dot-Product와 Norm-based Greedy를 쓴다는 문장을 확인했습니다 | 사용하는 bin 수 최소 | **capacity로 나누는 정규화는 파라미터가 없습니다.** "넣은 뒤 남는 모양이 균형인가"는 stranding(아래 T10)을 막는 직관과 같습니다 | item이 정적입니다(크기 고정, 떠나지 않음). Tetris는 alignment와 짧은 작업 우선을 가중치로 섞는데, 이것이 바로 사용자가 싫어하는 형태입니다. dot product는 남은 것이 많은 곳을 고르므로 요청을 흩뜨리는 쪽(worst-fit 성향)이라 클래스 분리와 충돌할 수 있습니다(추론) |
| T9 | Dominant Resource Fairness | Ghodsi 외, "Dominant Resource Fairness: fair allocation of multiple resource types", NSDI 2011 | dominant share = max_k (사용량_k / capacity_k) | 사용자 사이의 공정성 | **max로 합치므로 가중치가 없습니다.** "가장 빡빡한 자원이 얼마나 줄었나"를 손실로 쓰는 직접적 근거입니다 | 효율이 아니라 공정성을 위한 기준입니다. max는 지배적이지 않은 차원을 무시하므로, 그 차원에서 생기는 stranding을 보지 못합니다 |
| T10 | Stranded resource / fragmentation | Hadary 외, "Protean: VM allocation service at scale", OSDI 2020 (서지 확인; fragmentation 1 % 감소가 연 1억 달러 규모라는 서술 확인; 정확한 지표 정의는 미확인). Verma 외, "Large-scale cluster management at Google with Borg", EuroSys 2015 (점수에 stranding 감소가 들어간다는 것은 기억, 미확인). LAVA(arXiv 2412.09840)는 stranding을 "host에 남았지만 어떤 새 VM도 넣을 수 없는 자원"으로 정의함(검색 요약으로 확인) | 남은 capacity를 **"전형적인 요청을 몇 개 더 넣을 수 있는가"**로 셉니다. 손실 = 넣은 뒤 stranded 양의 증가 | 함대의 활용률 | 단위가 "요청 수"라서 우리 목표 단위와 같습니다. 클래스를 섞어 B_min이 내려가 GPU 시간이 남아도 못 쓰게 되는 상황을 stranding으로 그대로 표현할 수 있습니다 | 기준이 되는 요청 구성(reference mix)이 필요합니다. 그리고 이 값은 순간 capacity라서 처리 속도 기준의 손실보다 크게 나옵니다(0절 1번) |
| T11 | Packing constraint 아래의 대규모 서비스 시스템 | Stolyar & Zhong, "A large-scale service system with packing constraints: minimizing the number of occupied servers", SIGMETRICS 2013 (이번 세션 확인). 후속 GRAND(arXiv 1306.4991) | feasibility가 벡터 합이 아니라 **허용되는 server 구성의 집합**(monotone packing constraint)으로 정의됩니다. 도착 즉시 배치하고, "safety stock" 항이 들어간 Lyapunov 함수를 greedy하게 최소화합니다 | 사용 중인 server 수 최소 | 우리 feasibility 집합도 monotone입니다(요청 하나를 빼도 feasible이 유지됨). B_min처럼 구성에 따라 경계가 바뀌는 경우를 다루는 일반 틀입니다 | 거절이 없는 무한 server 모델이고 목표가 다릅니다. safety stock이 파라미터입니다 |
| T12 | Little 관계의 일반형 H = λG | Brumelle 1971, Stidham 1974 (가이드 2절의 인용). Nie, Si, Zhou, ICML 2026: 처리율 = KV capacity ÷ (batch 시간 × 일생 memory-time) (`related1127/SUMMARY.md`) | 처리 속도 = 묶이는 자원의 capacity ÷ 요청 하나의 평균 일생 사용량 | 처리 속도 | 파라미터가 없고, 우리 데이터에서 항등식으로 0.1 % 안에서 성립했습니다 | 정상 상태의 평균 관계라서 순간 결정 하나의 손실을 직접 주지는 않습니다. 아래 2.4절처럼 미분해서 써야 합니다 |

**이론 조사에서 얻은 힌트 정리 (추론)**

- 가중치 없이 여러 자원을 합치는 방법은 셋입니다: (가) 병목 하나만 보기(T9, T12), (나) 가격 쓰기(T2, T7), (다) 받을 수 있는 요청 수로 바꾸기(T6, T10).
- (나)의 가격은 대규모 극한에서 (가)와 이어집니다. 묶이지 않는 자원의 가격은 0이기 때문입니다. Kelly의 loss network 결과에서 capacity가 커지는 극한에서 implied cost가 LP의 쌍대 변수로 수렴한다는 것은 제 기억이며 **미확인**입니다.
- 우리 문제가 고전 이론과 다른 점은 두 가지이고, 문헌에서 바로 가져올 수 있는 정의가 없는 이유가 여기에 있습니다.
  - GPU 시간 capacity(1 − c0/B_min)가 처리 중인 요청의 클래스 구성에 의존합니다.
  - 요청 하나의 사용량이 시간에 따라 자라고 그 길이를 모릅니다.
- 가장 가까운 틀은 둘입니다. "구성에 따라 바뀌는 feasibility"는 Stolyar–Zhong(T11), "넣었을 때 앞으로 잃는 것"은 Kelly·Ott–Krishnan(T2, T3)입니다.

---

## 2. 우리 실험에서 capacity 정의에 쓸 수 있는 관찰

### 2.1 묶이는 자원이 조건마다 다르다 (단정, `evidence.md` §13)

| 조건 | 묶이는 자원 | 근거 |
|---|---|---|
| 8B 표준 budget | KV | GPU 시간 쪽 문턱만 둔 T는 76.47(1회), KV 쪽 문턱을 둔 A는 88.41 / 88.64(2회). T run에서 메모리 판정 하나 때문에만 막힌 평가가 1,141만 건 |
| 8B 절반 budget | GPU 시간(토큰 간격) | T 87.28과 두 쪽을 다 둔 D3 87.43(각 1회)이 같음 |
| 70B 섞인 trace | GPU 시간 | KV 사용률 평균 0.40, 메모리 판정 하나 때문에만 막힌 평가 약 2.5천 건 |

→ capacity 정의는 어느 자원이 묶이는지에 따라 저절로 다른 자원을 보게 만들어야 합니다. 고정 가중치로 두 자원을 섞으면 이 세 조건 가운데 적어도 하나에서 틀립니다(추론).

### 2.2 Little 관계 (단정, 가이드 2절, `revision.md` EXP-177)

- 함대가 평균적으로 쥔 KV ÷ step 시간 = 요청 처리 속도 × 요청 하나의 평균 c. 이 식의 두 변이 v0.6 8B 표준 run에서 0.1 % 안에서 같았습니다(10.22 M 대 10.23 M).
- 다만 이것은 같은 run의 측정을 시간 축과 요청 축으로 두 번 센 항등식 확인이지, 어떤 예측 모델을 검증한 것은 아닙니다.
- Little 관계로 계산한 오프라인 상한은 8B 표준 90~94, 8B 절반 88~91이고, A·D3가 그 바로 아래입니다.

### 2.3 운전점: 엔진을 SLO 한계 바로 아래에서 돌리는 것이 이득의 원천이다 (단정, `revision.md` 2026-11-20 분석)

- v0.6은 5분 구간마다 엔진의 토큰 간격이 budget에 붙어 있었습니다. chat 2.5배 trace에서 47~50 ms(budget 50 ms), 동시 처리 225~273이었고, swe만 있는 trace에서 77~82 ms(budget 75 ms)였습니다.
- 기준선은 두 방향으로 벗어났습니다.
  - PolyServe는 KV를 prefix 공유를 풀어 놓은 논리 토큰으로 세어(swe에서 논리/물리 2.43배) 물리 KV 38~62 %에서 멈췄습니다.
  - Llumnix SLO는 KV를 보지 않아 KV 99~100 %까지 받고 preemption이 9천~2만 회 났습니다.
- chat 2.5배에서 PolyServe·Llumnix SLO의 엔진 출력은 v0.6과 같은데(20.6~20.8k 대 20.6k tok/s) 마감을 지킨 비율은 37~39 % 대 97 %였습니다.

→ capacity는 **물리 KV와 실제 step 시간**으로 재야 합니다. 논리 KV나 예측이 체계적으로 짧은 step 모델로 재면 운전점이 한계에서 벗어납니다.

### 2.4 고정비 c0와 클래스를 섞는 비용 (단정한 계수 + 추론한 유도)

가이드 기호표에 나온 decode step 시간 식은 c0 + c_n × (요청 수) + c_kv × (쥔 KV 토큰)입니다. 8B는 c0 = 4.29 ms, 70B는 c0 = 16.4 ms입니다.

**유도 (추론, fluid 근사)**

1. GPU 시간이 묶인 포화 상태에서는 step 시간 T가 B_min에 붙습니다.
2. step마다 c0를 한 번 내므로, GPU 시간 가운데 고정비가 차지하는 비율은 c0/B_min입니다. 따라서 요청 작업에 쓸 수 있는 비율은 **1 − c0/B_min**입니다.
3. 요청 r이 일생 동안 쓰는 작업 시간(대략 L_r × w_r)은 배치 위치나 속도와 거의 무관합니다.
4. 그러므로 인스턴스의 요청 처리 속도 ≈ (1 − c0/B_min) ÷ E[a]입니다.
5. 빡빡한 요청 q(budget B_q)를 느슨한 인스턴스에 넣으면, q가 머무는 동안(L_q × B_q초) 고정비 비율이 c0/B_q − c0/B_min만큼 오릅니다.
6. 둘을 곱하면 잃는 GPU 시간 = **c0 × L_q × (1 − B_q/B_min)**입니다. 이것은 지금 `paceUse`의 ③항(조이는 비용)과 같은 식입니다. 즉 이 항은 휴리스틱이 아니라 이 모델에서 유도되는 값입니다.

이 유도로 계산한 두 모델의 차이입니다.

| 모델 | step 시간 = 50 ms일 때 사용 가능 비율 | 75 ms | 100 ms | deepresearch만 있는 인스턴스의 요청 처리 속도 ÷ chat 속도로 묶인 인스턴스의 속도 |
|---|---|---|---|---|
| 8B (c0 4.29) | 91.4 % | 94.3 % | 95.7 % | 1.047 |
| 70B (c0 16.4) | 67.2 % | 78.1 % | 83.6 % | 1.244 |

→ (추론) 클래스를 섞는 비용은 8B에서 약 5 %, 70B에서 약 24 %입니다. 이것은 다음 관찰들과 맞습니다: 8B에서는 KV가 먼저 묶이고 클래스 분리의 이득이 작다는 것, 그리고 70B에서 D3가 처리 토큰 총량은 그대로 두고 클래스 구성만 바꾼 것(§13.3).

**같이 적어야 할 한계**
- 위 c0는 decode만 하는 step의 모델 계수입니다. prefill이 섞인 step, 인스턴스별 보정 계수 corr, 시뮬레이터 식 `v6`의 값과는 다를 수 있습니다.
- 위 비교는 KV가 묶이지 않는다는 가정 아래의 값입니다.
- 순간 capacity로 보면 같은 70B 상황이 0.40배로 나옵니다(0절 1번). 어느 단위를 쓸지가 결과를 크게 바꿉니다.

### 2.5 prefix 공유 (단정)

- 물리 KV와 논리 KV는 swe에서 2.43배 차이가 납니다(2.3절).
- 시뮬레이터 보정(SIM-04)에서 공유 block을 다시 읽는 비용은 처음 읽는 비용의 0.41배였습니다(`revision.md`).
- SIM-09에서 판정 5는 같은 클래스 안에서도 prefix hit를 뺀 prompt가 긴 요청을 먼저 거절했습니다. 8B 표준 chat에서 거절된 요청의 평균 prompt는 1,739 토큰, 받은 요청은 704 토큰이었습니다. 판정 5를 끄면 796 대 694였습니다.
- 엔진이 계산한 prefill 토큰은 일곱 조건 모두 판정 5를 끈 쪽이 많았습니다(8B 표준 552.8 M 대 572.9 M).

→ prefix hit는 KV 사용량(c), prefill 작업, 이후 decode의 KV 읽기 비용(c_kv 항)을 동시에 줄입니다. 그래서 같은 요청이라도 **인스턴스에 따라 사용량이 달라지는 가장 큰 원인**이 prefix hit입니다(추론).

### 2.6 받은 뒤 자라는 KV (단정, EXP-180, `revision.md`)

- 자료 조사만 있는 70B trace에서 preemption이 약 6.7천 회 남았고 admitted는 97.4~97.8이었습니다.
- 지금 쥔 KV(stock)로 하는 판정은 앞으로 자랄 양을 보지 못합니다.

### 2.7 같은 미래 해제를 여러 결정이 각자 빼면 KV가 넘친다 (단정, EXP-177 공통 결론 ①)

- v0.6은 h step 안의 여러 결정이 아직 일어나지 않은 같은 유출을 각자 미리 빼서, 인스턴스가 상한보다 6~8 % 위에 머물렀습니다.
- 남은 capacity를 "앞으로 풀릴 양"까지 넣어 정의하면 같은 문제가 다시 생깁니다. 이 문제는 PARK가 짧게 유효한 admission offer를 쓰는 동기와도 겹칩니다(`related1127/`).

### 2.8 받는 판정이 처리량을 정한다 (단정)

- 실측 D0(문턱이 켜지지 않은 경우): 70.85(1회). A: 88.41 / 88.64(2회). 둘 다 8B 표준 budget입니다.
- SIM-09 8B 표준 budget: 판정 5를 켜면 89.95, 끄면 74.92(결정론적 1회씩).
- 70B 섞인 trace에서는 판정 5를 켜든 끄든 모든 도착이 같았습니다(84.84 / 84.53). 차이는 클래스 구성에만 있었습니다.

---

## 3. 후보 정의

공통 기호입니다. 인스턴스 i에 대해:
- 자원 k ∈ {KV, GPU}
- capacity: C_KV = 물리 KV pool, C_GPU = 1 − c0/B_min,i
- q를 i에 넣었을 때의 일생 사용량 g_k(q, i)
  - KV: c = (P_q − hit_i) × E[L] + E[L²]/2
  - GPU: a = prefill 작업(hit_i 반영) + decode 작업 + c0 × E[L] × (1 − B_q/B_min,i)⁺

이 값들은 이미 코드에 있습니다. 새로 정하는 것은 "어떻게 하나로 합치는가"뿐입니다.

### 후보 1: 병목 자원 사용률의 증가 (DRF 계열, 파라미터 없음)

손실(q, i) = max_k [ U_k,i(q를 넣은 뒤) ] − max_k [ U_k,i(넣기 전) ]. 여기서 U는 지금 쓰는 비율이고, GPU 쪽 U는 판정선 대비 step 작업 시간입니다.

- **장점**
  - 가장 단순합니다.
  - feasibility 판정과 같은 양을 씁니다.
  - 클래스를 섞으면 C_GPU가 줄어 U_GPU가 뛰므로 affinity가 저절로 반영됩니다.
- **단점**
  - 순간값이라 클래스를 섞는 비용을 크게 셉니다(70B에서 0.40배 쪽으로).
  - 묶이지 않는 차원을 무시합니다.
  - 넣기 전 상태가 빈 인스턴스는 손실이 작게 나와 요청을 흩뜨릴 수 있습니다.
- **필요한 측정**: 이미 있습니다(물리 KV, step 시간 모델, B_min).

### 후보 2 (추천): Little 관계 기준의 "처리 속도 손실", 환율은 묶이는 자원의 측정 비율

1. 클러스터의 요청 처리 속도 상한은 min_k (Σ_i C_k,i ÷ E[g_k])입니다.
2. q를 i에 넣는 것이 이 상한을 줄이는 양은 다음과 같습니다(1차 근사).

   손실(q, i) = Σ_k θ_k × g_k(q, i) / C_k

3. θ_k는 "지금 자원 k가 묶이는 정도"입니다. 두 가지로 얻을 수 있습니다.
   - 이미 로그로 남는 판정별 단독 거부 수(메모리 판정 하나 때문에만 막힌 경우 = memStockSole, 토큰 간격 판정 하나 때문에만 막힌 경우 = paceSole)의 비율을 씁니다.
   - 또는 θ를 0/1로 두고, 사용률이 더 높은 자원 하나만 봅니다. 이 경우 창 길이가 필요 없습니다.
4. routing은 feasible한 후보 가운데 이 값이 가장 작은 곳을 고릅니다. admission은 건드리지 않습니다.

- **장점**
  - 2.4절에서 보였듯 클래스를 섞는 비용(c0항)과 prefix 이득(hit 항)이 **같은 단위(묶이는 자원의 capacity 비율)**로 들어갑니다. 그래서 "affinity 최대 + 손실 최소"가 목표 하나로 합쳐집니다.
  - 이 값에서 q 자신의 기본 사용량은 인스턴스에 상관없이 같으므로, 실제로 비교되는 것은 인스턴스에 따라 달라지는 몫뿐입니다.
  - 8B(KV가 묶임)에서는 θ_GPU ≈ 0이 되어 prefix가 결정을 주도하고, 70B(GPU 시간이 묶임)에서는 클래스 분리가 결정을 주도한다는 예측이 나옵니다. 이 예측은 시뮬레이터에서 검증할 수 있습니다.
  - T2의 implied cost를 fluid 극한에서 1차 근사한 것이라는 이론적 설명이 가능합니다(그 수렴 관계는 미확인이라 원고에는 "같은 형태"까지만 씁니다).
- **단점**
  - θ를 비율로 추정하면 창 길이가 생깁니다. 0/1이면 경계에서 결정이 튈 수 있습니다.
  - 평균 사용량 기준이라 KV가 자라서 넘칠 위험(2.6절)은 담지 못하므로, 지금처럼 stock 판정과 preemption이 안전장치로 남아야 합니다.
  - 포화 가정(T = B_min) 밖에서는 c0항이 실제 손실보다 큽니다.
- **필요한 측정**
  - 인스턴스별 prefix hit. R36(prefix 인덱스가 인스턴스 32개까지만 기억하는 문제)을 먼저 고쳐야 33대 이상에서 의미가 있습니다.
  - c0와 corr.
  - 단독 거부 수.

### 후보 3: 남은 admissible 요청 수 (stranding 계열, 순간 capacity)

1. 인스턴스 i의 capacity N_i = 최근 도착 구성(측정값)대로 요청을 하나씩 더 넣었을 때 feasibility 판정이 몇 개까지 통과시키는가.
2. 손실(q, i) = Σ_j N_j(넣기 전) − Σ_j N_j(넣은 뒤).

- **장점**
  - 단위가 "요청 수"라서 목표 단위와 같습니다.
  - feasibility 판정을 그대로 재사용하므로, 판정과 capacity 정의가 완전히 일치합니다.
  - 클래스를 섞어 생기는 stranding을 직접 셉니다.
- **단점**
  - 순간 capacity라서 처리 속도 기준보다 클래스를 섞는 비용을 크게 셉니다(2.4절).
  - 도착 구성을 추정하는 창 길이가 생깁니다.
  - 계산 비용이 후보 하나마다 여러 번의 판정이라 R38(결정 비용이 함대 크기 N에 대해 N²로 느는 문제)을 악화시킵니다.
- **쓸 곳**: 결정 규칙보다는 진단 지표로 씁니다. 함대의 stranding이 시간에 따라 어떻게 변하는지 보는 데 좋습니다.

### 후보 4: implied cost (앞으로 거절될 요청 수의 기대값)

인스턴스마다 묶이는 자원을 "전형적인 요청 단위"로 센 Erlang 형태의 모델을 둡니다. 측정한 offered load로 "q를 넣으면 앞으로 이 인스턴스에서 거절이 몇 건 늘어나는가"를 계산합니다(Ott–Krishnan 형태).

- **장점**: 이론적으로 가장 정확한 "capacity 손실"이고, 단위가 거절 수입니다.
- **단점**
  - Markov 가정이 필요합니다.
  - 인스턴스별 offered load가 routing에 의존하므로 fixed point를 풀어야 합니다.
  - capacity가 클래스 구성에 따라 바뀌어 상태 공간이 다차원입니다.
  - admission에 쓰면 클래스를 차별하게 되어 원칙 (a)와 충돌합니다.
- **쓸 곳**: 후보 2를 정당화하는 논문 서술용 이론 근거로 씁니다. 구현은 권하지 않습니다(추론).

### 권하는 순서와 시뮬레이터 확인 방법 (아직 아무것도 실행하지 않았습니다)

1. SIM-09의 일곱 조건에서 판정 5를 끄고 routing만 후보 1 / 2 / 3으로 바꿔 돌립니다.
2. 모든 지표에 더해 인스턴스별 클래스 순도와 같은 세션의 후속 호출이 같은 인스턴스로 간 비율을 같이 봅니다.
3. **사전 예측**: 후보 2는 70B 섞인 trace에서 클래스 분리를 유지하고, 8B에서는 prefix 재사용 비율을 올리지만 모든 도착 74.92(판정 5를 끈 값)를 크게 넘지는 못합니다. 이유는 아래 4절입니다.

---

## 4. 사용자 생각과 다른 점

1. **판정 5를 빼는 것과 capacity 손실을 최소로 하는 routing은 서로 대신하지 못합니다.**
   - Little 관계상 처리 속도 = capacity ÷ admitted 요청의 평균 사용량입니다.
   - 도착 순서대로 받으면 그 평균은 도착 분포의 평균에서 크게 바뀌지 않습니다. routing은 인스턴스에 따라 달라지는 몫(prefix hit, 클래스를 섞는 비용)만 줄일 수 있습니다.
   - KV가 묶이는 8B 표준 budget에서 그 차이는 실측 약 17.7점(D0 70.85, 1회 대 A 88.41 / 88.64, 2회 평균 88.53)이고, 시뮬레이터에서는 15.03점(89.95 대 74.92, 1회씩)입니다.
   - 판정 5를 빼는 것은 "요청 수 최대"라는 목표 대신 "클래스 중립"을 택하는 **가치 선택**이므로, 원고에서 그렇게 밝혀야 한다고 생각합니다.
   - 반면 GPU 시간이 묶이는 70B 섞인 trace에서는 판정 5가 모든 도착을 바꾸지 않았습니다(84.84 대 84.53). 이 조건에서는 원칙 (a)의 비용이 거의 없습니다.
2. **"capacity 손실"을 순간 여유로 정의하면 클래스를 섞는 비용을 과대평가합니다.** 처리 속도 기준(후보 2)이 우리 목표와 맞는 단위라고 판단합니다. 순간 기준을 쓰면 클래스 분리를 필요 이상으로 강하게 밀게 되고, 그 결과 분리된 집단 사이의 부하 불균형이 생길 수 있습니다(추론, 미검증).
3. **KV와 GPU 시간 사이의 환율을 완전히 파라미터 없이 정하는 방법은 문헌에 없습니다.**
   - 남는 선택지는 셋입니다. (i) 병목 하나만 보는 방법(max, 0/1 θ)은 경계에서 결정이 튑니다. (ii) 쌍대 가격은 갱신 동역학에 시간 상수가 숨어 있습니다. (iii) 요청 수로 바꾸는 방법은 기준 구성을 추정하는 창이 필요합니다.
   - "새로 튜닝하는 가중치가 없다"까지는 가능하지만 "추정 창도 없다"는 어렵습니다.
   - 대신 2.4절처럼 클래스를 섞는 항과 prefix 항이 모델에서 유도된다는 점은, 가중치를 손으로 정한 정책(예: KV affinity와 load balancing을 곱해 합치는 방식)과 구별되는 근거가 됩니다.

---

Sources:
- [Stolyar & Zhong, SIGMETRICS 2013 (arXiv 1212.0875)](https://arxiv.org/abs/1212.0875v1), [Crossref 기록](https://api.crossref.org/works/10.1145%2F2465529.2465547), [GRAND 후속 arXiv 1306.4991](https://arxiv.org/abs/1306.4991v1)
- [Protean, OSDI 2020 (USENIX)](https://www.usenix.org/conference/osdi20/presentation/hadary), [Microsoft Research 페이지](https://www.microsoft.com/en-us/research/publication/protean-vm-allocation-service-at-scale/), [LAVA arXiv 2412.09840](https://arxiv.org/pdf/2412.09840)
- [Panigrahy et al., Heuristics for Vector Bin Packing (MSR)](https://www.microsoft.com/en-us/research/?p=161190), [PDF](https://microsoft.com/en-us/research/wp-content/uploads/2011/01/VBPackingESA11.pdf)
- [Key 1990, Optimal Control and Trunk Reservation in Loss Networks](https://scilit.com/publications/06e6d9450907824e5ddd1074c1bdfd69), [Cambridge](https://www.cambridge.org/core/product/E0B10EA538E95911F9B13BCCFFE58579)
- [Kelly 1988, Routing in circuit-switched networks (Cambridge)](https://www.cambridge.org/core/journals/advances-in-applied-probability/article/routing-in-circuitswitched-networks-optimization-shadow-prices-and-decentralization/CE141C277F5CA51C2FCF54D62A516501), [Implied costs in loss networks](https://resolve-he.cambridge.org/core/journals/advances-in-applied-probability/article/implied-costs-in-loss-networks/53C1BC3CFDB04B8558518DB1F8145738), [Fixed point models of loss networks](https://cambridge.org/core/services/aop-cambridge-core/content/view/FD5AA6764623CC6E4836E7893DFA1524/S0334270000006597a.pdf/fixed-point-models-of-loss-networks.pdf)
- [Separable routing 관련 특허(Krishnan 외)](https://image-ppubs.uspto.gov/dirsearch-public/print/downloadPdf/4788721), [Loss network (Wikipedia)](https://en.wikipedia.org/wiki/Loss_network)
- 내부 문서: `/home/nxclab/llumnix_reproduce/project/evidence.md` §13·§18, `/home/nxclab/llumnix_reproduce/project/revision.md` (2026-11-20 분석, EXP-177, EXP-180, R35~R38), `/home/nxclab/llumnix_reproduce/project/guide/fluidserve-v0.62-guide.html` (2절, 3절 기호표, `paceUse`), `/home/nxclab/scratch/related1127/SUMMARY.md`, `/home/nxclab/scratch/related1127/A_cluster.md`, `/home/nxclab/scratch/related1127/C_theory_overload.md`, `/home/nxclab/scratch/pitch/paper5/A2_related_recheck.md`