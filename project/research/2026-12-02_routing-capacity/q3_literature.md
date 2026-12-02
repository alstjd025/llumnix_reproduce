# 질문 3 보고서: 문헌의 routing 방식과 비교한 FluidServe의 차별점, 그리고 capacity 정의가 갖춰야 할 성질

## 0. 질문을 어떻게 이해했는가, 그리고 결론

질문을 이렇게 읽었습니다. 기존 방식들은 "KV를 가장 적게 쓰는 곳", "KV가 가장 많이 맞는 곳(prefix)", "예상 latency가 가장 작은 곳"으로 요청을 보냅니다. 사용자가 구상하는 방식은 "feasibility 판정에서 정의한 capacity를 최대로 남기는 곳"으로 보냅니다. 그렇다면 차별점은 결국 capacity를 어떻게 정의하느냐에서 나와야 하지 않느냐는 질문입니다.

결론은 셋입니다.

1. **"capacity 정의에서 차별점이 나와야 한다"는 생각에 동의합니다.** 다만 이유는 사용자가 예상한 것과 조금 다릅니다.
2. **"기존 방식 대부분은 요청 하나의 latency를 최소화하고(greedy, myopic), 우리는 앞으로 올 요청이 받을 수 있는 용량을 본다(opportunity cost)"는 구분은 반만 맞습니다. 이 부분에는 동의하지 않습니다.**
   - prefix 계열과 부하 균등화 계열(Llumnix, SGLang, Preble, Dynamo, LMetric, Mooncake)에는 맞습니다.
   - SLO 인식 계열은 이미 "가능한 인스턴스 가운데 가장 꽉 찬 곳에 넣어 다른 인스턴스를 비워 둔다"는 packing으로 미래 용량을 보존합니다. PolyServe가 그렇고, llm-d의 predicted-latency scorer가 SLO 헤더가 있을 때 그렇습니다. llm-d 블로그는 그 목적을 "keep other servers free for future requests"라고 직접 적습니다.
   - shadow price 계열(Chen–Ye–Zhou ICML '26, PARK)은 opportunity cost를 명시적으로 계산합니다. shadow price가 곧 "자원 한 단위를 지금 쓰면 미래에 잃는 가치"입니다.
   - LLM 밖의 클러스터 스케줄링에서는 FGD(ATC '23)가 "목표 workload에서 무작위로 뽑은 task를 받을 수 없게 되는 기대량"을 정의하고, 그 증가가 가장 작은 곳에 배치합니다. 사용자의 생각과 거의 같은 구조입니다.
3. **지난 답변에서 제가 제안한 후보는 차별점이 되지 않습니다.** 그 후보는 "자원별 남은 여유를 한계에 대한 비율로 두고, 가장 빡빡한 자원의 여유가 줄어드는 양을 손실로 쓴다"였습니다. 이 저장소의 PolyServe 이식 코드가 이미 거의 같은 양으로 packing합니다(`util = max(TTFT 예측 ÷ TTFT budget, step 시간 예측 ÷ TPOT budget)`, `pkg/scheduler/policy/polyserve.go` 540~560행). 이것을 그대로 쓰면 리뷰어에게 "PolyServe의 best-fit에 KV 차원을 하나 더한 것"으로 읽힙니다.

차별점이 성립하려면 capacity 정의에 다음 성질이 있어야 합니다(§4에서 자세히).

- **(P1) 비가법성**: 인스턴스의 capacity가 남은 자원의 양만이 아니라, 거기서 처리되는 요청 집합의 가장 빡빡한 TBT budget에 따라 바뀌어야 합니다. 그래야 "요청 하나가 자기 몫 이상의 capacity를 없앤다"는 효과가 계산에 들어갑니다.
- **(P2) 미래 도착을 기준으로 한 측정**: 손실을 "앞으로 올 요청 혼합을 기준으로, 받을 수 있는 요청 수가 얼마나 줄었나"로 셉니다.
- **(P3) 요청 수라는 공통 단위**: KV와 시간을 요청 수로 바꾸면 가중치 하이퍼파라미터가 사라집니다. 채점도 요청 수를 셉니다.

내가 확인한 범위에서는 (P1)과 (P2)를 함께 쓰는 LLM routing 문헌을 찾지 못했습니다. 다만 "찾지 못했다"는 것이지 "없다"는 단정은 아닙니다.

---

## 1. 문헌별 인스턴스 선택 기준

표기 규칙은 이렇습니다. **[확인]**은 이번 세션에 원문(논문 HTML, 공식 문서)을 열어 확인한 것입니다. **[조사 파일]**은 `/home/nxclab/scratch/related1127/`의 조사 에이전트가 초록이나 본문을 확인한 것입니다. **[저장소]**는 이 저장소의 이식 코드에서 확인한 것입니다. **[기억, 미확인]**은 이번에 다시 확인하지 않은 것입니다.

### 1-A. "이 요청 하나"의 latency·부하·cache를 보는 계열

이 계열에서는 미래 용량 보존이 명시적이지 않습니다.

| 시스템 | 서지 | 고르는 기준 | 확인 |
|---|---|---|---|
| **Llumnix** | Sun et al., "Llumnix: Dynamic Scheduling for Large Language Model Serving", OSDI '24 | freeness = (M − ΣV) ÷ B가 가장 큰 인스턴스로 dispatch합니다. M은 KV 용량, V는 virtual usage(우선순위 headroom 포함), B는 batch 크기입니다. 이후 migration으로 균등화합니다. 결과적으로 **가장 비어 있는 곳으로 흩는(spreading) 방식**입니다 | [기억, 미확인] |
| **Llumnix SLO** (이 저장소의 `slot75inc`) | 위의 SLO 변형 | 예측 TPOT를 min(자기 budget, 처리 중 요청의 가장 빡빡한 budget) × 0.9와 비교해 불가능한 곳을 거른 뒤 freeness로 고릅니다 | [저장소, CLAUDE.md] |
| **SGLang router** (cache-aware) | Zheng et al., SGLang, NeurIPS '24의 router 구성요소 | 부하 불균형이 절대·상대 문턱을 넘으면 shortest queue로 보냅니다. 그렇지 않으면 prefix 일치율이 문턱 이상인 곳 중 가장 많이 맞는 곳으로, 문턱 미만이면 cache tree가 가장 작은 곳으로 보냅니다 | [기억, 미확인]. 문서 페이지 404로 재확인 실패 |
| **Preble** | Srivatsa et al., "Preble: Efficient Distributed Prompt Scheduling for LLM Serving", ICLR '25 | E2(exploit/explore) 방식입니다. cache된 prefix가 새로 계산할 부분보다 길면 그 GPU로 보내고(exploit), 아니면 부하 비용(prefill 이력 + eviction 비용 + 새 요청 비용)이 가장 작은 GPU로 보냅니다 | [기억, 미확인] |
| **Mooncake Conductor** | Qin et al., "Mooncake: Trading More Storage for Less Computation", FAST '25 | prefill 인스턴스마다 TTFT = (원격 prefix 전송 시간) + queue 시간 + prefix를 뺀 prefill 시간을 추정해 **argmin TTFT**로 고릅니다. decode 인스턴스는 부하 균등화로 고릅니다. 고른 곳의 TTFT나 TBT가 SLO를 넘으면 거절합니다(HTTP 429). 수동 문턱으로 hot prefix를 복제합니다 | [확인] arXiv 2407.00079 Algorithm 1 |
| **NVIDIA Dynamo KV router** | 산업 오픈소스 문서 | cost = `kv_overlap_score_weight` × (새로 prefill할 block) + (활성 decode block)이고 최소인 곳으로 보냅니다. **가중합이고 가중치 기본값은 1.0**이며, 문서가 workload에 따라 조정하라고 안내합니다. 0.2.1판의 식은 `2 × score − gpu_cache_usage − normalized_waiting`이었고, 최신판은 이름이 `--router-kv-overlap-score-credit`으로 바뀌었습니다 | [확인] docs.nvidia.com 여러 판. 판마다 식과 이름이 다름 |
| **llm-d** (기본 프로필) | llm-d 프로젝트 문서 | `prefix-cache-scorer`(가중치 3)와 `queue-scorer`(가중치 2)의 가중합입니다 | [확인] Red Hat OpenShift AI 3.4/3.5 문서 |
| **AIBrix** | AIBrix Team, arXiv 2504.03648 | prefix 인식, least-request, least-KV 등 여러 routing 전략 가운데 하나를 고르는 구조입니다 | [조사 파일] (초록 수준) |
| **DistServe** | Zhong et al., OSDI '24 | prefill/decode 분리 배치를 계획합니다. 요청 dispatch는 queue가 짧은 곳입니다 | [기억, 미확인] |
| **Splitwise** | Patel et al., ISCA '24 | 단계별 machine pool에 대한 JSQ류 dispatch입니다 | [기억, 미확인] |
| **DualMap** | Yuan et al., arXiv 2602.06502 | 해시 함수 두 개로 후보 두 곳을 정한 뒤 하나를 고릅니다(power of two choices로 affinity와 균등화를 함께 얻음) | [조사 파일] |
| **SkyWalker** | Xia et al., EuroSys '26 | region 사이에서 KV locality를 지키며 대기 요청 수로 균등화합니다 | [조사 파일] |

### 1-B. 사용자가 말한 OSDI '26 논문 (질문 5와도 연결)

- **제목**: "Simple Is Better: Multiplication May Be All You Need for LLM Request Scheduling", 시스템 이름 LMetric.
- **저자**: Dingyan Zhang, Jinbo Han, Kaixi Zhang, Xingda Wei, Sijie Shen, Chenguang Fang, Wenyuan Yu, Jingren Zhou, Rong Chen (상하이교통대 IPADS, Alibaba).
- **학회**: OSDI '26. papers.cool의 OSDI 2026 목록과 arXiv 2603.15202v3에서 확인했습니다. **제출본 참고문헌 [35]에 이미 인용되어 있습니다**(`nsdi_refs_compact.txt`).
- **식 [확인]**: `argmin_i  P-token_i × BS_i`
  - P-token은 그 인스턴스로 보냈을 때 KV cache hit를 빼고 새로 prefill할 토큰 수입니다.
  - BS는 그 인스턴스의 현재 batch 크기입니다.
  - 정규화나 +1 항은 본문에 서술되지 않았습니다.
- **곱을 쓰는 이유**: 논문의 주장은 "선형 결합과 비슷하게 두 목표를 함께 보지만, 원래의 하이퍼파라미터가 비교에서 소거된다"입니다. 논문 스스로 정성적 논증이라고 하고, 점수를 latency 모델에서 유도하지 않습니다.
- **알려진 실패 조건**: 인기 prefix가 소수 인스턴스에만 있을 때 생기는 KV hotspot입니다. 조건식은 x/x̄ > |M|/|M̄|이고, 2단계 탐지기로 그 인스턴스를 거르고 부하 균등화로 물러섭니다.
- **다루지 않는 것**: SLO 인식 routing, admission, 거절, 우선순위 클래스. 여기서 "클래스"는 같은 prefix를 공유하는 요청 묶음을 뜻합니다.
- **비교 대상**: vLLM-v1, Bailian(Alibaba 운영 선형 결합), Dynamo, llm-d(예측 TTFT 최소), Preble, PolyServe. 지표는 TTFT와 TPOT입니다.

LMetric과 우리 방향의 관계(추론): LMetric의 P-token은 "이 요청을 이 인스턴스에 넣으면 prefill 작업이 얼마나 새로 생기나"입니다. 사용자의 "capacity 손실" 안에서 prefix 효과가 들어가는 항과 같은 양입니다. 그래서 질문 5의 답은 대체로 이렇게 됩니다. **"곱이냐 가중합이냐"가 본질적 차이가 아닙니다. 두 신호(prefill 토큰, batch 크기)가 SLO와 무관한 부하 지표라는 점이 차이입니다.** 우리 쪽 capacity는 SLO 클래스에 따라 같은 batch 크기라도 다른 값을 가져야 합니다(§4 P1).

### 1-C. 가능한 곳 중에서 packing해 미래 용량을 보존하는 계열

**사용자의 차별점 주장에 가장 직접 걸리는 계열입니다.**

| 시스템 | 서지 | 고르는 기준 | 확인 |
|---|---|---|---|
| **PolyServe** | 제출본 기준선 | 클래스별로 인스턴스를 나눈 뒤, **SLO를 지키는 인스턴스 가운데 가장 부하가 큰 곳**(best-fit)으로 보냅니다. 부하는 `max(TTFT 예측 ÷ TTFT budget, 최대 step 시간 ÷ TPOT budget)`로, **먼저 묶일 차원의 정규화 이용률 하나**로 셉니다. 손님 클래스로 들어갈 때는 숙주 tier의 budget으로 판정합니다 | [저장소] polyserve.go 530~610행. LMetric 논문도 같게 서술 [확인] |
| **llm-d predicted-latency scorer** (SLO 헤더 있음) | Mitra, Braun, Gharaibeh, Coleman (Google), llm-d 블로그 2026-03-13 | XGBoost로 후보마다 TTFT와 TPOT를 예측합니다. headroom = SLO − 예측이고, TTFT 80 %와 TPOT 20 %의 가중 결합(기본값)입니다. **headroom이 양수인 곳 가운데 가장 작은 곳**으로 보냅니다(`HEADROOM_SELECTION_STRATEGY` 기본값 `least`, `most`는 spreading). 블로그 원문은 "packing requests into servers that can still meet SLOs", 목적은 "다른 서버를 더 큰 요구의 미래 요청을 위해 비워 둔다"입니다. prefix affinity gate(`affinityGateTau` 0.80, 탐색 확률 `epsilonExploreSticky` 0.01, `affinityMaxTTFTPenaltyMs` 5000)가 있고, 예측 실패 시 KV 이용률·queue·prefix 합성 점수로 물러섭니다 | [확인] llm-d 블로그, GKE·GIE 문서. 음수 headroom 처리는 문서마다 다름 |
| **llm-d TPOT 판정선** | 위와 같음 | 이 저장소 이식 코드 주석에 따르면 llm-d의 predicted-latency filter는 `podMinTPOTSLO`(인스턴스에 있는 요청들의 가장 빡빡한 TPOT SLO)로 판정합니다. **우리 판정선과 같은 형태**입니다 | [저장소] filters.go 108행 주석, revision.md 197행. **upstream 원문 미확인** |
| **PackServe** | Tan et al. (CUHK-Shenzhen, Ant Group), arXiv 2609.33224 [제출 이후] | admission 뒤 TPOT(prefill 간섭 항 포함)가 pool 목표 아래인 인스턴스 가운데 적은 수로 모읍니다(packing). 없으면 cache 인식 균등화로 물러서며 거절하지 않습니다. TPOT 목표는 하나입니다 | [조사 파일] 본문 HTML 확인 |
| **Aladdin** | Nie, Fonseca, Liu, "Aladdin: Joint Placement and Scaling for SLO-Aware LLM Serving", arXiv 2405.06856 | SLO를 지키는 최소 자원을 추정하고, batch latency 모델로 worker 이용률을 높게 유지하도록 배치합니다. bin packing의 세부 규칙은 초록에 없습니다 | [확인] 초록만. 세부 **미확인** |

### 1-D. opportunity cost(shadow price)를 명시적으로 쓰는 계열

| 시스템 | 서지 | 기준 | 확인 |
|---|---|---|---|
| **OLP routing** | Chen, Ye, Zhou, "Online Linear Programming for Multi-Objective Routing in LLM Serving", ICML '26 (PMLR 306) | batch 크기와 KV 제약에 shadow price를 붙여 "SLO 가중 이득 > Σ shadow price × 자원량"일 때만 받습니다(bid-price). 가격은 projected first-order로 online 갱신합니다. Vidur 시뮬레이터로 평가했습니다 | [조사 파일] |
| **PARK** | Miao, Nie, Zhou et al., arXiv 2611.34584 [제출 이후] | endpoint별 계산·메모리 shadow price와 session continuation value로 bid를 만들고 최대인 곳을 고릅니다. 모두 0 이하이면 거절합니다. H200 16장과 128장에서 실행했습니다 | [조사 파일] 본문 일부 |
| **Gate-and-route** | Lin et al., arXiv 2602.02987 | prefill 간섭이 있는 다중 클래스 queueing network의 fluid 정상상태 LP로 클래스별 routing 비율을 정합니다 | [조사 파일] |

### 1-E. 엔진 수준 SLO 시스템 (routing 기준 자체는 약함)

- **SLOs-Serve** (Chen, Jia, Khan, Krishnamurthy, Gibbons, arXiv 2504.08784, 제출본 인용): 엔진 안에서 DP로 토큰을 배분하고 admission합니다. replica 사이 routing 규칙의 세부는 **미확인**입니다.
- **QoServe/Niyama** (Goel et al., ASPLOS '26): 엔진 안 chunking과 relegation입니다. [조사 파일]
- **Scorpio** (Tang et al., WISE '26): 엔진 하나의 TPOT Guard, 즉 "가장 빡빡한 TPOT 이하"입니다. [조사 파일]
- BanaServe, SkyServe는 이번에 확인하지 않았습니다.

### 1-F. LLM 밖의 클러스터 스케줄링: capacity 손실 정의의 선행

- **FGD**: Weng et al., "Beware of Fragmentation: Scheduling GPU-Sharing Workloads with Fragmentation Gradient Descent", USENIX ATC '23, pp. 995–1008. [확인] USENIX 발표 페이지.
  - fragmentation을 "**목표 workload에서 무작위로 뽑은 task에게 할당할 수 없는 GPU의 기대량**"으로 정의합니다.
  - 그 증가가 가장 작은 노드에 배치합니다.
  - packing 기반 스케줄러 대비 할당되지 않은 GPU를 최대 49 % 줄였습니다(1,200여 노드 에뮬레이션).
  - **사용자 아이디어의 가장 가까운 선행입니다.** "미래 도착 분포를 기준으로 한 capacity 손실 최소화"라는 원리 자체는 여기에 있습니다.
- **Tetris**: Grandl et al., SIGCOMM '14. 수요 벡터와 남은 자원 벡터의 내적(alignment)으로 packing하고 SRPT 항과 가중합합니다. 그 가중치는 하이퍼파라미터입니다. [기억, 미확인]
- **Bid-price control**: Talluri & van Ryzin, "An Analysis of Bid-Price Controls for Network Revenue Management", Management Science 1998. opportunity cost를 자원별 가격의 합으로 근사하는 고전입니다. [기억, 미확인]

---

## 2. 기준을 축 세 개로 나누면

| 축 | 1-A (prefix·부하) | 1-C (SLO packing) | 1-D (shadow price) | 1-F (FGD) | 사용자 구상 |
|---|---|---|---|---|---|
| 무엇을 최소화/최대화하나 | 이 요청의 TTFT, 부하, 새 prefill | 가능한 곳 중 남은 headroom (작은 곳) | 이득 − 자원의 기회비용 | 미래 task에 대한 할당 불가 기대량의 증가 | 미래 요청이 받을 수 있는 capacity의 감소 |
| 미래를 보나 | 아니오 | 암묵적으로 (best-fit 휴리스틱) | 예 (가격으로 요약) | 예 (목표 분포로) | 예 |
| 자원 소비가 요청 집합에 따라 바뀌나 | 아니오 | 판정에는 반영(PolyServe 숙주 tier, llm-d `podMinTPOTSLO`), **점수에는 반영 안 됨** (추론, §3) | 아니오 (선형·가법) | 아니오 (GPU 수, 가법) | **예가 되어야 함** |
| 여러 자원을 합치는 방법 | 가중합(Dynamo, llm-d), 곱(LMetric) | max 비율(PolyServe), 가중합 80/20(llm-d) | 가격 × 양의 합 | task 할당 가능 여부(자연스럽게 하나) | 요청 수로 환산 (제안) |

---

## 3. "우리는 opportunity cost를 본다"가 문헌에 없는가: 확인 결과

**단정(확인한 사실)**

1. 미래 용량 보존을 목적으로 하는 routing은 이미 있습니다. llm-d는 이것을 목적으로 명시하고, PolyServe는 best-fit 규칙으로 구현합니다.
2. opportunity cost를 명시적으로 계산하는 LLM routing도 있습니다(OLP, PARK).
3. 미래 workload 분포에 대한 capacity 손실 증가를 최소화하는 배치는 GPU 클러스터에서 있습니다(FGD).

따라서 **"우리는 opportunity cost를 보고 남들은 myopic이다"는 문장으로는 차별점을 주장할 수 없습니다.** 리뷰어가 llm-d의 `least` 전략과 PolyServe의 best-fit을 바로 제시할 것입니다.

**추론(확인하지 않은 부분이 섞임)**

내가 본 범위에서 아래 결합을 하는 문헌은 찾지 못했습니다. 차별점의 후보입니다.

- 1-C의 점수는 판정선이 내려가는 효과를 세지 않습니다.
  - PolyServe 이식 코드는 util을 "요청 자신의 budget"으로 잽니다. 주석에 "Deliberately measured against the request's own UNSCALED budgets"라고 적혀 있습니다.
  - llm-d의 headroom은 새 요청의 예측과 새 요청의 SLO 차이입니다(문서 기준).
  - 그래서 chat(50 ms)을 deepresearch(100 ms) 인스턴스에 넣는 경우를 생각하면, 판정을 통과하기만 하면 그 인스턴스에 이미 있는 deepresearch 요청들과 앞으로 그 인스턴스로 올 요청들이 모두 50 ms 판정선에 묶이게 된다는 손실이 점수에 들어가지 않습니다.
  - llm-d가 `podMinTPOTSLO`를 headroom 계산에도 쓰는지는 **미확인**입니다.
- 1-D는 자원 소비를 가법적이고 요청 사이에 독립인 것으로 둡니다(LP의 열 벡터). 그래서 "인스턴스의 용량 자체가 거기 있는 클래스 구성에 따라 바뀐다"는 구조가 없습니다.
- FGD는 목표 분포를 쓰지만, 용량이 GPU 개수처럼 정적이고 가법적입니다. step 시간과 SLO 판정선처럼 요청 집합에 따라 비선형으로 바뀌는 용량은 다루지 않습니다.

---

## 4. 차별점이 성립하려면 capacity 정의가 가져야 할 성질

**P1. 판정선 의존성(비가법성)이 정의 안에 있어야 합니다.**
- 인스턴스 i의 capacity를 남은 KV와 남은 step 시간만으로 정의하지 않습니다. "현재 요청 집합 S_i가 정하는 판정선 B_min(S_i) 아래에서 추가로 받을 수 있는 양"으로 정의합니다.
- 요청 q를 넣으면 B_min이 min(B_q, B_min)으로 내려갈 수 있습니다. 그러면 그 인스턴스의 남은 step 시간 여유가 q 자신의 몫보다 훨씬 크게 줄어듭니다.
- 이 손실이 정의에서 바로 나와야 합니다. 지금 판정 5의 "조이는 비용" 항(c0 × E[L] × (1 − B_q/B_min))이 이 생각의 일부지만, 지금은 μ > 0일 때만 결정에 영향을 줍니다(v0.62 해설 §9).
- **이 성질이 없으면 사용자 구상은 PolyServe/llm-d packing과 구분되지 않습니다.**

**P2. 미래 도착 혼합을 기준으로 재야 합니다.**
- 손실 = Σ_k π_k × (q를 넣기 전과 후에 i가 받을 수 있는 클래스 k 요청 수의 차이). π_k는 측정한 클래스별 도착 비율입니다.
- FGD와 같은 구조입니다. 여기서 클래스별로 다른 판정선 때문에 "어느 클래스 기준으로 남은 용량인가"가 달라진다는 점이 LLM 쪽 고유의 요소입니다.
- 예를 들어 chat 도착이 많을 때는 deepresearch 인스턴스에 chat을 넣는 손실이 작게 계산됩니다. 어차피 chat이 올 것이기 때문입니다. deepresearch 도착이 많을 때는 크게 계산됩니다.
- 이 차이가 클래스 분리의 정도를 workload에 따라 자동으로 정합니다. 사용자가 말한 "격리를 유연하게"의 정의가 될 수 있습니다(추론).

**P3. 단위는 요청 수로 합니다. 가중치 하이퍼파라미터를 없애는 경로입니다.**
- KV(토큰)와 시간(ms)을 각각 "받을 수 있는 요청 수"로 바꾸고, 둘 중 작은 값을 capacity로 둡니다.
- 그러면 두 자원을 합치는 가중치가 필요 없습니다. 채점(ladder95)도 요청 수를 세므로 목적과 단위가 일치합니다.
- PolyServe의 max 비율이나 LMetric의 곱도 "가중치 없음"을 주장하지만, 그 양은 SLO와 무관한 부하 지표입니다. 요청 수 환산은 판정과 같은 모델에서 나온다는 점이 다릅니다.
- 남는 입력은 π_k(측정값)와 클래스별 대표 요청 크기(이미 판정 5에서 쓰는 클래스 분포)입니다. 둘 다 조정해야 하는 값이 아니라 측정하는 값입니다.

**P4. 시간축을 정해야 합니다(열린 질문).**
- 지금 시점의 capacity(snapshot)로 셀지, 요청이 끝날 때까지의 capacity × 시간으로 셀지 정해야 합니다.
- deepresearch는 오래 남으므로 판정선을 내리는 손실도 오래 지속됩니다. 그러니 손실에는 지속 시간(E[L] step)이 곱해져야 합니다.
- 이는 shadow price 계열의 일생 자원량과 같은 방향입니다.
- 반대로 KV는 Service-Induced Congestion(Ao et al., arXiv 2606.15555)이 지적한 대로 받은 뒤에 자랍니다. 그래서 snapshot만 세면 KV 쪽 손실을 작게 봅니다.

**P5. prefix와 affinity가 별도 항이 아니라 정의 안에서 나와야 합니다.**
- 이력이 있는 인스턴스는 새 prefill 토큰이 적습니다. 그래서 KV 손실과 step 시간 손실(prefill 간섭)이 작게 계산됩니다. LMetric의 P-token과 같은 양이 손실 안에 들어갑니다.
- 같은 클래스 인스턴스는 판정선이 내려가지 않으므로 P1 손실이 0입니다.
- 이렇게 되면 지금 정렬 1번인 "같은 클래스 수"(가중치 1.0)와 판정 5의 priceCharge 정렬을 하나의 양으로 대체할 수 있습니다.

---

## 5. 지금 구현과의 관계, 그리고 주의할 점

**지금 v0.62의 정렬은 packing과 반대 방향입니다** (v0.62 해설 §10, `sortCandidates` 2036행).
- 가능한 후보의 순서는 (1) 같은 클래스 수가 많은 곳, (2) priceCharge가 작은 곳, (3) **KV 여유(room)가 큰 곳**입니다.
- 3번은 worst-fit, 즉 흩는 방향입니다.
- capacity 손실 최소화로 바꾸면 이 기준의 방향이 바뀔 수 있습니다. 그 영향을 따로 봐야 합니다.

**FGD 방식 greedy의 한계(추론)**
- 매 결정에서 손실이 가장 작은 곳을 고르는 방식은 최적이 아닙니다.
- 빈 인스턴스는 판정선이 ∞라서 손실이 0으로 보입니다. 그 결과 클래스를 흩뜨릴 수 있습니다(지난 답변에서 적은 우려).
- P2를 넣으면 이 문제가 일부 줄어듭니다. 빈 인스턴스에 chat을 넣으면 "deepresearch 기준 용량"이 크게 줄어드는 것으로 계산되기 때문입니다. 실제로 그런지는 시뮬레이터로 확인해야 합니다.

**차별점을 증명하는 실험의 형태(제안)**
- feasibility 판정은 같게 두고 routing 점수만 바꾼 네 arm을 비교합니다.
  - (a) PolyServe식 max 비율 best-fit
  - (b) llm-d식 least headroom
  - (c) P1만 넣은 capacity 손실
  - (d) P1과 P2를 넣은 capacity 손실
- (c)와 (d)가 (a)·(b)보다 나은 조건을 보여야 "capacity 정의가 차별점"이라는 문장이 성립합니다.
- 결정적인 BLIS 시뮬레이터로 먼저 하는 것이 맞고, 새 모델링 요소이므로 추가 전에 사용자 확인이 필요합니다.

---

## 6. 확인하지 못한 것

- llm-d upstream에서 `podMinTPOTSLO`가 headroom 계산에도 쓰이는지. 지금은 이 저장소 이식 코드의 주석으로만 확인했습니다.
- Llumnix, SGLang router, Preble, DistServe, Splitwise, Tetris, Talluri–van Ryzin의 세부 식. 기억에 의존했고, 이번에 원문을 다시 열지 않았습니다. SGLang 문서는 404였습니다.
- SLOs-Serve의 replica 사이 routing 규칙, Aladdin의 배치 규칙 세부, BanaServe·SkyServe.
- LMetric이 OSDI '26 최종본에서 식을 바꿨는지. arXiv v3와 papers.cool 목록 기준입니다.
- "(P1)과 (P2)를 함께 쓰는 LLM routing 문헌이 없다"는 판단. 조사 파일과 이번 검색 범위 안에서 찾지 못했다는 뜻입니다.

방향 자체는 좋다고 봅니다. 다만 리뷰어 앞에서 버티려면, 이름(capacity 손실 최소화)이 아니라 정의(판정선 의존성 + 미래 도착 혼합 + 요청 수 단위)가 기여라는 점을 처음부터 분명히 해야 합니다. 이번 조사로 그 경계가 어디인지는 꽤 선명해졌다고 생각합니다.

## 참고한 파일

- /home/nxclab/scratch/related1127/SUMMARY.md
- /home/nxclab/scratch/related1127/A_cluster.md
- /home/nxclab/scratch/related1127/nsdi_refs_compact.txt
- /home/nxclab/llumnix_reproduce/project/guide/fluidserve-v0.62-guide.html (§9, §10)
- /home/nxclab/llumnix_reproduce/pkg/scheduler/policy/polyserve.go (530~610행)
- /home/nxclab/llumnix_reproduce/pkg/scheduler/policy/filters.go (85~140행)
- /home/nxclab/llumnix_reproduce/project/revision.md (197행)

## 웹 출처

- [Simple is Better: Multiplication May Be All You Need for LLM Request Scheduling (arXiv 2603.15202)](https://arxiv.org/html/2603.15202)
- [papers.cool OSDI 2026 목록](https://papers.cool/venue/OSDI.2026)
- [llm-d: Predicted latency based scheduling for LLMs (블로그)](https://llm-d.ai/blog/predicted-latency-based-scheduling-for-llms)
- [llm-d latency predictor 문서](https://llm-d.ai/docs/architecture/advanced/latency-predictor)
- [GKE Inference Gateway predicted-latency routing](https://docs.cloud.google.com/kubernetes-engine/docs/how-to/use-predicted-latency-based-routing)
- [Gateway API Inference Extension latency-based predictor](https://gateway-api-inference-extension.sigs.k8s.io/guides/latency-based-predictor/)
- [llm-d predicted-latency 설치 가이드](https://llm-d.ai/docs/guide/Installation/predicted-latency-based-scheduling)
- [Red Hat OpenShift AI 3.5 llm-d scheduler 설정](https://docs.redhat.com/en/documentation/red_hat_openshift_ai_self-managed/3.5/html/deploy_models_using_distributed_inference_with_llm-d/configuring-llm-scheduler)
- [Red Hat Developers: intelligent inference scheduling with llm-d](https://developers.redhat.com/articles/2026/06/11/intelligent-inference-scheduling-llm-d-red-hat-ai)
- [NVIDIA Dynamo KV Router (latest)](https://docs.nvidia.com/dynamo/latest/components/router/README.html)
- [NVIDIA Dynamo routing concepts v1.1.1](https://docs.nvidia.com/dynamo/v1.1.1/components/router/routing-concepts)
- [NVIDIA Dynamo KV router tuning 0.2.1](https://docs.nvidia.com/dynamo/archive/0.2.1/guides/kv_router_perf_tuning.html)
- [NVIDIA Dynamo configuration and tuning](https://docs.nvidia.com/dynamo/knowledge-base/modular-components/router/configuration-and-tuning)
- [Mooncake (arXiv 2407.00079)](https://arxiv.org/html/2407.00079)
- [Aladdin (arXiv 2405.06856)](https://arxiv.org/abs/2405.06856)
- [FGD, USENIX ATC '23](https://www.usenix.org/conference/atc23/presentation/weng)
- [DualMap (arXiv 2602.06502)](https://arxiv.org/pdf/2602.06502)
- [CacheRoute (arXiv 2608.19677)](https://arxiv.org/html/2608.19677)
- [Randomization Boosts KV Caching (arXiv 2601.18999)](https://arxiv.org/pdf/2601.18999)
- [Vesta (arXiv 2610.14686)](https://arxiv.org/html/2610.14686)
- [SMetric (arXiv 2607.08565)](https://arxiv.org/pdf/2607.08565)