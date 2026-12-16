# 덱 검토: 전체 흐름(1~26쪽)과 1~9쪽 작성 지시

읽기만 했습니다. 덱이나 저장소 파일은 고치지 않았습니다. 확인할 때 쓴 파일은 아래와 같습니다.
- `/home/nxclab/scratch/ppt1217/v2/{BRIEF.md, slides.txt, p-01~26.png}`
- `/home/nxclab/llumnix_reproduce/project/evidence.md`: §2(모든 실험의 공통 조건), §3.1(ladder95 채점 규칙), §4.4(Azure trace 그림), §15(클래스가 하나뿐인 trace 표)
- `Agent_applications/agent_motivation_experiment/experiments/EXP-165_single-class-baselines.md`, `EXP-169_capacity-root-cause.md` §2 표
- `Agent_applications/agent_motivation_experiment/paper_figures/` 아래의 CSV 7개: `request_goodput_1x3.csv`, `admitted_rejection_1x3.csv`, `70b_admitted_rejection.csv`, `70b_reject_with_room.csv`, `70b_slo_headroom.csv`, `prefill_decode_plane.csv`, `70b_kv_batch_scatter.csv`
- 같은 디렉토리의 그림 스크립트 머리말
- 제출 논문 PDF의 참고문헌

발표 시간은 지시대로 **20~25분이라고 가정했습니다**(덱 어디에도 적혀 있지 않습니다).

---

## 먼저 바로잡을 것 다섯 가지

1. **8쪽: 8B 함대의 Llumnix SLO 값은 실측이 아니라 시뮬레이터(BLIS, SIM-19) 1회 값입니다.**
   - 근거: `admitted_rejection_1x3.csv`와 `request_goodput_1x3.csv`의 `source=sim` 열.
   - 실측하지 않은 이유: 8B 실측 run은 스케줄러가 결정 하나에 평균 899 ms를 써서 무효가 됐습니다. 그래서 사용자가 2026-12-15에 시뮬레이션 값을 쓰기로 정했습니다.
   - 그런데 `ppt_figures_20261216/request_goodput_1x2_baselines.png`, `admitted_rejection_1x2_baselines.png`, `combined_rejection_vs_attainment_v3_nohalf_baselines_connected.png`, `request_goodput_1x3.png`의 x축 이름표에는 "(sim)"이 없습니다.
   - 조치: 슬라이드에 "Llumnix SLO on 8B: simulation"이라는 각주를 반드시 넣습니다.

2. **8쪽 메모 "8instance에서 SLO 만족률로 보면 llm-d가 우수함"은 수치가 뒷받침하지 않습니다.**
   - 8B 표준 budget에서 admitted SLO 달성률은 PolyServe 99.1(2회), llm-d 99.7(1회)입니다. 차이 0.6점은 admitted 문턱 1점보다 작으므로 "차이 없음"입니다.
   - 두 정책이 실제로 다른 지표는 거절률입니다: PolyServe 21 %, llm-d 70 %.
   - 그래서 문장은 이렇게 바꿉니다: "8B에서 두 정책은 받은 요청을 똑같이 지키지만, llm-d는 도착의 70 %를 거절하고 PolyServe는 21 %를 거절한다."

3. **9쪽 위 표(request goodput, req/s)는 근거 기록을 찾지 못했습니다.**
   - Llumnix SLO와 PolyServe 값은 "모든 도착 기준 달성률 × 도착률"과 2 % 안에서 맞습니다.
   - 그런데 llm-d의 research 5.01과 coding 12.3은 두 반복의 평균이 아니라 r2 한 run의 값과 맞습니다. 평균으로 계산하면 각각 약 4.1과 약 11.6이어야 합니다. 이 판단은 역산이고 원자료로 확인하지는 못했습니다.
   - 더 큰 문제가 하나 있습니다. chat trace는 도착이 2.5배(249,234건)이고 다른 두 trace는 약 9.8만 건이라서, **req/s는 열(workload)끼리 비교할 수 없습니다.**
   - 조치: 아래 9쪽 지시대로 "모든 도착 기준 SLO 달성률 %"(evidence §15의 2회 평균)로 바꿉니다.

4. **9쪽 아래 표(admitted 달성률 / 거절률)는 evidence §15·EXP-165와 반올림까지 모두 맞습니다** ✓.

5. **7쪽 기준선 이름을 고칩니다.**
   - 측정한 것은 Llumnix의 부하 균등화 정책이 아니라 SLO 변형입니다. 그래서 "Llumnix"가 아니라 **"Llumnix SLO"**로 씁니다.
   - 그림의 "vLLM"은 정책 이름이므로 **"vLLM router"**로 씁니다.
   - "AR algorithms"는 **"AR policies"**로, 덱 전체에서 "A/R"과 "AR"이 섞여 있는 것은 **"admission and routing (AR)"** 하나로 통일합니다.

---

## (1) 덱 전체 흐름 비평

### 지금 구조와 문제

지금 순서는 다음과 같습니다.
- 1 제목 → 2 workload가 다양해진다 → 3·4 multi-instance serving → 5·6 AR이 왜 중요한가와 지표
- 7~9 기존 정책 측정 → 10~12 P1~P3 → 13·14 Challenges
- 15~17 FluidServe → 18~20 평가 → 21~24 요약·논의·계획·감사
- 25 숨긴 쪽, 26 맨 끝에 놓인 목차

문제는 다섯 가지입니다.

1. **hook이 없습니다.**
   - 2쪽은 "서비스가 많아졌다"는 로고 나열이라 듣는 사람이 문제의 심각성을 느끼지 못합니다.
   - 가장 강한 수치가 이미 있습니다(EXP-169 §2, 70B×4, chat만 있는 trace를 도착 2.5배로 재생, 정책마다 2회).

   | 정책 | 거절률 | 엔진이 만든 출력 토큰/s | 그중 마감 안에 나간 비율 |
   |---|---|---|---|
   | FluidServe(v0.6) | 31.8 % | 20,548 | 0.97 |
   | PolyServe | 31.3 % | 20,705 | 0.39 |
   | Llumnix SLO | 31.4 % | 20,629 | 0.37 |

   - 즉 **같은 GPU, 같은 거절률, 같은 처리량인데, 마감 안에 전달된 일의 양은 2.5배 차이**가 납니다. 마감을 지킨 토큰은 19,862 대 7,975 대 7,652 tok/s입니다.
   - 반대 방향 사례도 있습니다(EXP-169, coding agent만 있는 trace). PolyServe는 요청의 58 %를 거절하는데, 그 동안 엔진의 토큰 간격은 budget 75 ms에 대해 52.9 ms였고 KV 사용률은 38 %였습니다.
   - 이 두 사례를 2쪽 teaser로 씁니다.

2. **P1과 P2·P3은 같은 수준의 이야기가 아닙니다.** 10쪽 메모가 정확히 느낀 그대로입니다.
   - P1(과잉 수용과 과잉 거절)은 **증상**입니다. 7~9쪽 측정의 결론입니다.
   - P2(KV와 step 시간 중 어느 쪽이 먼저 한계에 닿는지가 요청 구성에 따라 바뀐다)와 P3(어디로 routing하느냐가 쓸 수 있는 capacity를 바꾼다)는 그 증상이 생기는 **이유**입니다.
   - 따라서 P1은 9쪽 바로 뒤의 "종합" 쪽으로 옮깁니다. 숨긴 25쪽의 내용(과잉 반응 → SLO를 놓치거나 capacity를 잃는다)을 여기에 합칩니다.
   - 섹션 제목도 바꿉니다: "Why do they over-react?" 아래에 원인 둘(P2, P3)을 둡니다.

3. **같은 말을 하는 쪽이 둘씩 있습니다.**
   - 3과 4는 같은 그림입니다. 애니메이션으로 한 쪽에 합칩니다.
   - 5와 6은 "왜 중요한가"와 "무엇으로 재나"입니다. 둘 다 짧게 유지하되 6쪽에 **2차원 평면**(x = 받은 요청의 SLO 달성률, y = 거절률)을 도입합니다. 이 평면을 8·9쪽과 평가 쪽에서 계속 다시 쓰면 그림의 언어가 하나로 통일됩니다.
   - 13과 14("tuning으로는 안 된다", "부하 신호로는 안 된다")는 "Why not just tune or use load signals?" 한 쪽으로 합칩니다.
   - 15와 16(설계 목표, 원칙)도 한 쪽으로 합칩니다.
   - 22와 23(논의, 계획)도 한 쪽으로 합칩니다.

4. **설계는 판정 다섯 개를 한 쪽씩 설명하지 않습니다.**
   - 17쪽 메모 "5가지 판정이었나?"에 대한 답: v0.7-alpha-6의 판정은 BRIEF 기준으로 네 개입니다. 토큰 간격 판정, 첫 토큰 판정, 메모리 예측 판정, 지금 쥔 양 판정입니다. 코드로 개수를 직접 확인하지는 않았습니다.
   - 소개 발표에서는 판정 이름을 나열하기보다 **세 기둥**으로 나눕니다.
     - P1: 받은 요청들이 이미 한 약속(마감 사다리)으로 판정한다.
     - P2: KV와 step 시간이라는 두 병목을 하나의 모델로 본다.
     - P3: 소비하는 capacity가 가장 작은 인스턴스로 보낸다.
   - 전체 개요 1쪽에 기둥 하나당 1쪽을 씁니다. 판정 네 개는 기둥 1·2 안에서 하는 일의 이름으로만 등장시킵니다.
   - P3은 구현했지만 **클래스 분리가 아직 측정으로 확인되지 않았습니다**(C20). P3 쪽에서는 측정된 이득을 주장하지 않습니다.

5. **목차(26쪽)가 맨 끝에 있고, 숨긴 25쪽은 내용이 좋습니다.**
   - 26쪽: 20분 발표라면 목차 쪽을 빼고, 각 쪽 오른쪽 위에 섹션 이름표를 작게 둡니다. 꼭 넣겠다면 hook 바로 뒤에 둡니다.
   - 25쪽: 10쪽 위치의 "종합" 쪽으로 살립니다.

추가할 것은 세 가지입니다.
- **섹션 끝마다 한 줄 결론**을 둡니다. 예: "Existing AR policies either waste GPU work on requests that will miss their SLO, or turn users away while GPUs have room."
- **why now**를 넣습니다. coding agent와 deep research가 chat과 같은 클러스터에 들어오면서, 입력 길이와 출력 길이가 서로 반대 방향으로 극단인 요청이 섞이게 됐습니다. `prefill_decode_plane.png`가 이것을 보여 줍니다.
- 20쪽 "Scalability (to do)"는 빼거나 "ongoing" 한 줄로만 남깁니다. 결과가 없는 쪽은 소개 발표에서 신뢰를 깎습니다.

### 제안하는 최종 순서 (약 24분, 가정)

| # | 원래 쪽 | 제목(영어) | 목적 한 줄 | 시간 |
|---|---|---|---|---|
| 1 | 1 | 제목 | — | 0.3 |
| 2 | 새 쪽 | Same GPUs, same throughput — 2.5× different useful work | hook: 과잉 수용은 GPU 일을 버리고, 과잉 거절은 GPU가 남는데도 사용자를 돌려보낸다 | 1.0 |
| 3 | 2 | LLM Workloads Are Getting Heterogeneous | why now: 입력 길이·출력 길이·SLO가 수백 배씩 벌어진 요청들이 한 클러스터에 섞인다 | 1.0 |
| 4 | 3+4 | Multi-instance LLM Serving | cluster scheduler가 admission과 routing 두 결정을 한다는 것 | 0.7 |
| 5 | 5 | Why Admission and Routing Matter | 너무 많이 받기, 너무 많이 거절하기, 잘못 보내기의 비용 | 1.0 |
| 6 | 6 | How We Measure: Goodput, Attainment, Rejection | 지표 정의와 2차원 평면 | 1.0 |
| 7 | 7 | How Do Existing AR Policies Behave? | 실험 구성과 trace | 0.7 |
| 8 | 8 | Mixed Workload: Every Policy Lands Somewhere Else | 순위가 함대에 따라 뒤집힌다 | 1.5 |
| 9 | 9 | Single Workloads: The Error Flips Direction | 같은 정책이 workload마다 다른 방향으로 실패한다 | 1.5 |
| 10 | 10+25 | Existing AR Over-reacts | 종합: 미래 SLO 위험을 부정확한 대용값(proxy)으로 판정하고, 그 오차의 부호가 정책마다 다르다 | 1.5 |
| 11 | 11 | Why (1): The Binding Resource Shifts | KV와 step 시간 중 어느 쪽이 먼저 한계에 닿는지가 구성에 따라 바뀐다 | 1.2 |
| 12 | 12 | Why (2): Placement Decides Capacity | 인스턴스가 허용하는 step 시간은 그 위의 가장 빡빡한 요청이 정한다 | 1.2 |
| 13 | 13+14 | Why Not Just Tune? | 한 구성에서 맞춘 margin은 다른 구성에서 틀린다(측정된 knob 민감도) | 1.2 |
| 14 | 15+16 | FluidServe: Goals and Principles | 성능에 민감한 knob 최소화, FCFS, best-effort 없음, migration 없음 | 0.8 |
| 15 | 17 | FluidServe Overview | 세 기둥 도식 | 1.0 |
| 16 | 새 쪽 | Pillar 1: Judge by Commitments, Not Load | 마감 사다리, 토큰 간격 판정, 첫 토큰 판정 | 1.5 |
| 17 | 새 쪽 | Pillar 2: One Model, Both Bottlenecks | step 시간 법칙과 KV 궤적, 메모리 예측 판정, 지금 쥔 양 판정 | 1.0 |
| 18 | 새 쪽 | Pillar 3: Route by Capacity Consumed | 상태를 정직하게: 구현했고 분리는 아직 | 0.8 |
| 19 | 18 | Evaluation: Goodput | `request_goodput_1x3.png` | 1.5 |
| 20 | 19 | Evaluation: Where Each Policy Operates | 평면 산점도 또는 `70b_slo_headroom.png` | 1.0 |
| 21 | 21 | Summary: Lessons and Novelty | 세 가지씩 | 0.8 |
| 22 | 22+23 | Discussion and Plan (ATC '27, Jan) | 공정성·multi-tenancy, PD-disaggregation | 0.8 |
| 23 | 24 | Thanks / Q&A | — | — |

합계는 약 24분입니다. 20분으로 줄여야 하면 11과 12를 한 쪽으로 합치고, 17과 18을 한 쪽으로 합칩니다.

---

## (2) 1~9쪽 상세 지시

### 1쪽 — 제목

- 질문·메모: 없음.
- 제목: 그대로 써도 됩니다. 다만 "capacity"가 무엇인지 부제에서 정해 줍니다.
  - 부제(영어): **"Admission and routing that serve more requests within their SLOs — without per-workload tuning"**
  - "zero-tuning"이나 "parameter-free"라고는 쓰지 않습니다. step 시간 모델의 계수는 엔진마다 측정해서 맞춥니다.
- 발표 메모: "오늘 이야기의 capacity는 GPU가 처리한 토큰 수가 아니라, SLO를 지키며 처리된 요청 수입니다."

### 2쪽(새 쪽) — hook

- 제목: **"Same GPUs, same throughput — 2.5× different useful work"**
- 그림 1(왼쪽): 쌓은 막대 3개.
  - 시스템별 막대 높이 = 엔진이 만든 출력 토큰/s: 20,548 / 20,705 / 20,629.
  - 아래 진한 부분 = 마감을 지킨 토큰/s: 19,862 / 7,975 / 7,652.
  - 위 옅은 부분 = 마감을 놓친 토큰.
  - x축: FluidServe, PolyServe, Llumnix SLO.
  - 막대 위에 "rejected 32 % / 31 % / 31 %"를 적습니다.
  - 데이터 출처: EXP-169 §2 표. 2회 평균이고, 세션이 다르며, FluidServe 값은 v0.6입니다.
- 그림 2(오른쪽): 문장 하나와 작은 게이지 둘.
  - 문장: "Another policy turns away 58 % of coding-agent requests — while its GPUs run at 52.9 ms per token against a 75 ms budget, with 38 % of KV cache in use."
  - 게이지 두 개: TBT 52.9/75, KV 38 %.
  - 출처: EXP-169 §2, PolyServe, coding agent만 있는 trace, 2회.
- 질문 한 줄(크게): **"Where did 60 % of the GPU work go — and why were users refused while GPUs had room?"**
- 발표 메모:
  - "세 scheduler가 같은 요청을 같은 비율로 거절하고 GPU는 같은 양의 토큰을 만들었습니다. 그런데 그중 마감 안에 사용자에게 간 양은 97 %와 37~39 %입니다."
  - "나머지는 이미 마감을 놓친 요청에 쓰였습니다. 너무 많이 받아서 batch가 커지고, 한 step이 길어져 모든 요청의 토큰 간격이 budget을 넘었기 때문입니다."
  - "반대로, GPU가 남는데도 거절하는 경우도 있습니다."
- 의도하는 효과: 첫 1분 안에 "admission을 잘못하면 GPU 일 절반이 버려진다"는 이야기를 숫자로 보여 줍니다.

### 3쪽(원래 2쪽) — LLM Workloads Are Getting Heterogeneous

- 질문·메모: 없음.
- 제목: 그대로 둡니다.
- 로고 줄은 위쪽에 작게 줄입니다.
- 본문에 `ms_dev/ppt_figures_20261216/prefill_decode_plane.png`를 넣습니다. 오른쪽 2/3 크기로 둡니다.
  - 그림이 보여 주는 것: 16개 workload, 9개 출처. x축은 평균 입력 토큰(prefill 부하), y축은 평균 출력 토큰(decode 부하)이고 둘 다 로그 축입니다. 타원은 log10(토큰)의 ±0.5 표준편차입니다.
- 본문(왼쪽, 세 줄):
  - "Mean input length spans ~1,000× (69 tokens, DeepResearch Bench → 69,728, Copilot coding agent)"
  - "Mean output length spans ~500× (28, Azure code → 14,895, OpenThoughts3 math)"
  - "Latency targets differ, too: chat (TTFT 5 s / 50 ms per token), coding agent (7 s / 75 ms), deep research (10 s / 100 ms)"
  - 수치 출처는 `paper_figures/prefill_decode_plane.csv`입니다.
  - 세 번째 줄의 SLO 값은 이 연구가 정한 budget(evidence §3.3)입니다. 산업 표준값이라고 말하지 않습니다.
- 주의 두 가지:
  - 점 하나의 단위가 출처마다 다릅니다. 요청 하나, agent 세션 안의 LLM 호출 하나, deep research 과제 하나, 학습 데이터 예제 하나가 섞여 있습니다. 그림에 "unit differs per source"라는 각주를 붙입니다.
  - 그림의 사분면 선은 저자가 아직 정하지 않은 임시 선입니다. 선의 의미는 말하지 않습니다.
- 발표 메모: "coding agent는 입력이 길고 출력이 짧고, deep research와 reasoning은 입력이 짧고 출력이 깁니다. 이런 요청이 이제 chat과 같은 클러스터에서, 서로 다른 지연 목표로 처리됩니다."
- 의도하는 효과: 이질성이 단순히 "앱이 많다"가 아니라, 자원을 쓰는 방식과 지연 목표가 수백 배씩 다르다는 뜻임을 보여 줍니다.

### 4쪽(원래 3·4쪽을 합침) — Multi-instance LLM Serving

메모에 대한 답:
- 3쪽 메모 "AI응용 요청은 GPU서버로 간다, 여러 GPU가 인스턴스로 묶여 있다, 요청은 그중 하나로 간다"는 맞습니다.
- 다만 **그 사이에 결정을 내리는 주체(cluster scheduler)가 그림에 없습니다.** 이 발표의 주인공이므로 반드시 그립니다.
- 4쪽 메모 "한 인스턴스에서 처리되며 응답이 실시간으로 stream됨"도 맞습니다. 여기에 **"한 번 보낸 요청은 끝날 때까지(수 초~수 분) 그 인스턴스에 머문다"**를 더합니다. 이것이 admission 결정이 어려운 이유입니다.

작성 지시:
- 제목: "Multi-instance LLM Serving"
- 본문 한 줄: "A cluster scheduler decides, for every arriving request, (1) whether to admit it and (2) which instance serves it."
- 도식(왼쪽에서 오른쪽):
  1. [AI Applications] 아이콘
  2. 화살표 "requests"
  3. 상자 **[Cluster scheduler]**. 상자 안에 두 칸: "Admission control: admit / reject", "Routing: which instance"
  4. 화살표 셋
  5. 인스턴스 상자 4개, 각각 "Instance = one model replica (vLLM), e.g. Llama-3.1-70B on 2 GPUs". 각 상자 안에 작은 "running batch" 막대와 "KV cache" 막대.
  6. 인스턴스에서 Applications로 돌아가는 점선 "tokens streamed back"
  7. 거절된 요청은 scheduler 상자 아래로 빠지는 빨간 화살표 "reject"
- 애니메이션: (1) 기존 그림 → (2) scheduler 상자 등장 → (3) 요청 하나가 인스턴스 하나로 가서 토큰이 흘러나옴. 원래 4쪽의 장면을 3단계로 흡수합니다.
- 본문 아래 한 줄: "Once placed, a request stays on its instance for seconds to minutes, sharing every decode step with the other requests there."
- 발표 메모: "admission은 받을지 말지, routing은 어디로 보낼지입니다. 받은 요청은 그 인스턴스의 모든 step을 다른 요청들과 같이 쓰기 때문에, 하나를 더 받는 결정은 이미 있는 요청 모두의 속도에 영향을 줍니다."

### 5쪽 — Why Admission and Routing Matter

메모 "AR이 중요함을 쉽게, 못하면 어떤 문제가 생기는지. 꼭 아래 3가지 아니어도 됨"에 대한 답:
- 세 가지는 그대로 둡니다. 다만 각 칸을 "무엇을 잘못하면 → 어떤 일이 일어나고 → 누가 비용을 내는가"의 구조로 씁니다.
- 지금 칸 제목의 위아래가 뒤섞여 있습니다(위가 증상, 아래가 원인). 위는 원인, 아래는 결과로 통일합니다.
- 제목: "Why Admission and Routing Matter"
- 부제: "Both directions of error cost capacity"

칸 1 — **Admit too many → everyone slows down**
- 그림: 인스턴스 하나. batch 막대가 커지면 step 시간 막대가 길어지고, 이미 받은 요청들의 토큰 간격이 budget 선을 넘습니다(빨간 표시).
- 본문: "Each extra request lengthens every decode step and grows KV cache; when KV fills, requests are preempted and recomputed. The cost is paid by requests already admitted."
- 예시 수치: "Llumnix SLO, chat: 77.6 ms per token vs 50 ms budget → 31 % of admitted requests meet SLO." 출처는 EXP-169 §2와 evidence §15, 2회입니다.

칸 2 — **Reject too many → GPUs idle, users refused**
- 그림: 인스턴스의 KV 막대가 38 %, 토큰 간격이 budget 선보다 한참 아래인데 요청이 빨간 X로 튕겨 나갑니다.
- 본문: "Conservative estimates refuse requests the cluster could have served."
- 예시 수치: "PolyServe, coding agent: rejects 58 % at 52.9 / 75 ms, KV 38 %." 출처는 EXP-169입니다.

칸 3 — **Route poorly → capacity lost**
- 그림: 인스턴스 둘의 비교.
  - (a) chat(50 ms)이 네 대 모두에 흩어지면 네 대 모두 50 ms 속도로 묶입니다.
  - (b) chat을 두 대에 모으면 나머지 두 대는 75~100 ms 속도로 batch를 더 크게 키울 수 있습니다.
- 본문: "An instance must run at the pace of its tightest resident; scattering tight-SLO requests slows every instance."
- 이 칸에는 측정 이득을 숫자로 적지 않습니다. 근거는 다음 정도입니다.
  - v0.4에서 인스턴스별 토큰 간격 중앙값이 두 대는 44 ms, 두 대는 70~75 ms로 갈렸습니다(n=1).
  - v0.7-alpha-6의 routing은 아직 이 분리를 만들지 못합니다.

- 발표 메모(숨긴 25쪽 메모를 흡수): "LLM에서 과잉 수용이 특히 위험한 이유는 요청이 오래 머물기 때문입니다. 한 번 과부하가 되면 그 요청들이 끝날 때까지 수십 초 동안 복구가 안 됩니다. 그래서 기존 정책은 보수적으로 margin을 크게 잡거나(과잉 거절), 반대로 제대로 판정하지 못하고 너무 많이 받습니다(과잉 수용)."

### 6쪽 — How We Measure

메모 "reliability와 efficiency는 goodput, SLO attainment, rejection rate로 평가. goodput과 attainment는 높아야, rejection은 낮아야 좋음"에 대한 답:
- 맞습니다. 여기에 **세 지표를 왜 같이 봐야 하는지**를 더해야 합니다.
  - 모두 거절하면 admitted 달성률이 100 %가 됩니다.
  - 모두 받으면 거절률이 0 %가 됩니다.
  - 즉 하나만으로는 속일 수 있고, goodput이 둘을 묶어 줍니다.
- 지금 쪽의 "Capacity / Goodput / SLO" 세 단어는 관계가 보이지 않으므로 아래 구조로 바꿉니다.

작성 지시:
- 제목: "How We Measure: Goodput, Attainment, Rejection"
- 왼쪽 — SLO 정의 도식: x축 시간, y축 출력 토큰 번호.
  - 계단 모양의 마감선(deadline ladder)을 그립니다: 첫 토큰 마감 = 도착 + TTFT budget, i번째 토큰 마감 = 도착 + TTFT + i × TBT budget.
  - 실제 토큰이 나온 시각을 점으로 찍습니다.
  - 이름표: "a request meets its SLO if ≥ 95 % of its tokens arrive before their deadlines". 이것이 ladder95 규칙입니다(evidence §3.1).
- 오른쪽 — 정의 세 줄:
  - **Goodput** = requests (or tokens) per second that meet their SLO — the capacity we maximize
  - **Admitted SLO attainment** = met / admitted — did we keep our promises?
  - **Rejection rate** = rejected / all arrivals — how many users did we turn away?
- 아래 — 평면 그림(이후 8·9·20쪽에서 다시 씁니다):
  - x축 "SLO attainment of admitted requests (%)" 0→100, y축 "Rejection rate (%)" 0→100.
  - 오른쪽 아래 모서리에 초록 별 "ideal".
  - 왼쪽 띠를 연한 빨강 "over-admit: admitted requests miss SLO".
  - 오른쪽 위 영역을 연한 파랑 "over-reject (if GPUs had room)".
  - 왼쪽 위 모서리를 보라 "both".
- 발표 메모:
  - "admitted 달성률과 거절률은 서로 바꿀 수 있는 양입니다. 많이 거절하면 받은 요청은 지키기 쉽습니다."
  - "그래서 goodput, 즉 SLO를 지킨 요청이 초당 몇 개인지로 둘을 합쳐 봅니다."
  - "거절이 많다는 것만으로 과잉 거절이라고 할 수는 없고, 그때 GPU에 여유가 있었는지를 같이 봐야 합니다."

### 7쪽 — How Do Existing AR Policies Behave?

메모 "뭐라고 전환하지? 못한다? 아니면 기존 애들이 어떤지 파악해봤다?"에 대한 답:
- **"파악해봤다"로 전환하는 것을 권합니다.** 측정을 먼저 보이고, 결론("과잉 반응한다")은 8~10쪽에서 데이터가 말하게 합니다.
- 소개 발표에서 첫 줄부터 "못한다"고 하면 청중이 "어떤 조건에서?"를 먼저 묻습니다.
- 전환 문장: **"So how do today's admission and routing policies behave when these workloads share a cluster? We measured four."**

"reference 필요"에 대한 답:
- trace: **Azure LLM Inference Trace 2024 (conversation + code)**, Microsoft Azure Public Dataset.
- 논문 참고문헌 [27]: J. Stojkovic, C. Zhang, Í. Goiri, J. Torrellas, E. Choukse, "DynamoLLM: Designing LLM Inference Clusters for Performance and Energy Efficiency", HPCA '25. 제출본 `ms_dev/submitted_version/nsdi27fall-paper515.pdf`의 참고문헌과 같습니다.
- 원본 파일: `Agent_applications/agent_motivation_experiment/traces/azure/raw/2024/AzureLLMInferenceTrace_{conv,code}_2024.csv`
- 변환 스크립트: `traces/azure/convert_azure.py`
- 재생 trace 이름: `dyn60_shift_m2Am1B_b1045`(evidence §2, §4.4)

**클래스를 어떻게 정했는지는 반드시 정직하게 적습니다.**
- Azure trace에서 가져온 것은 **도착 시각의 모양뿐**입니다. 4일치 분당 도착 수의 순서를 순위 변환해서 1시간 동안 10.8~45.0 req/s 범위에 옮겼습니다.
- Azure trace의 클래스는 대화와 코드 둘뿐이고, 우리 세 클래스 구성의 근거가 아닙니다.
- **클래스 구성은 합성 일정**입니다. 15분마다 바뀌고, chat 비중이 93.0 → 33.3 → 76.9 → 60.0 %로 움직입니다. 한 시간 전체로는 chat 65.4 %(98,240건 중 64,292건)입니다.
- 요청 내용은 세 데이터셋에서 가져왔습니다.
  - Chat: ShareGPT
  - Coding agent: SWE-bench(Jimenez et al., ICLR '24)
  - Deep research: Search Arena(Miroyan et al., ICLR '26)

작성 지시:
- 제목: "How Do Existing AR Policies Behave?"
- 왼쪽 — Setup
  - "Llama-3.1-70B × 4 instances (TP=2) and Llama-3.1-8B × 8 (TP=1), vLLM, 8× NVIDIA B200"
  - "Arrivals: Azure LLM inference trace 2024 [DynamoLLM, HPCA '25], one hour, 10.8–45 req/s (scaled 6.2× for 8B)"
  - "Three applications with different SLOs: Chat (ShareGPT; TTFT 5 s, 50 ms/token), Coding agent (SWE-bench; 7 s, 75 ms), Deep research (Search Arena; 10 s, 100 ms)"
  - "Mix changes every 15 min (synthetic schedule; chat 33–93 %)"
- 오른쪽 — 기준선 넷, 한 줄씩. 하는 일로 설명합니다.
  - **vLLM router**: cache-aware routing, no admission control
  - **Llumnix SLO**: admit if predicted next-step decode time < 0.9 × tightest TBT budget
  - **PolyServe**: per-SLO-class instance partitions; admit by step-time and KV-cache projection
  - **llm-d**: learned p90 TTFT/TPOT predictor; admit if prediction ≤ SLO
- 아래 — "Case 1: mixed workload (all three classes)", "Case 2: one class at a time (chat at 2.5× rate)"
- 발표 메모에 한계를 적어 둡니다: "기준선은 서로 다른 날짜의 세션에서 잰 run이고, 대부분 2회 반복입니다."

### 8쪽 — Case 1: Mixed Workload

메모에 대한 답:
- "Llumnix and vLLM": 이 두 정책을 묶어 말하려면 내용을 다음처럼 정확히 씁니다.
  - vLLM router는 아무것도 거절하지 않고(0 %), 받은 요청의 22~25 %만 SLO를 지킵니다.
  - Llumnix SLO는 15 %(70B)와 38 %(8B, 시뮬레이션)를 거절하면서도 받은 요청의 52~66 %만 지킵니다. 거절도 하고 놓치기도 하는 것입니다.
- "polyserve and llm-d different at different points": 맞습니다.
- "Goodput이 같은 상황에서도 크게 다름": 맞습니다. 70B에서 goodput이 비슷한데 운전점이 전혀 다릅니다.
  - PolyServe 14.8 req/s, llm-d 15.6 req/s(llm-d 반복 범위 15.1~16.1).
  - PolyServe는 덜 거절하지만(18 %) 받은 요청의 34 %가 SLO를 놓칩니다(admitted 66 %).
  - llm-d는 받은 요청을 거의 다 지키지만(99 %) 42 %를 거절합니다.
- "8instance에서 goodput은 polyserve, SLO 만족률은 llm-d가 우수": 앞의 "바로잡을 것" 2번대로 고칩니다.

작성 지시:
- 제목: "Mixed Workload: Every Policy Lands Somewhere Else"
- 지금 붙어 있는 EMF 두 개는 LibreOffice에서 그려지지 않아 어떤 그림인지 확인하지 못했습니다. 이름표로 보아 1x2 기준선 그림으로 추정합니다.
- 왼쪽: `ms_dev/ppt_figures_20261216/request_goodput_1x2_baselines.png`
  - 막대는 request goodput, 빗금 막대는 거절률입니다.
  - (a) 70B×4: 5.7 / 11.9 / 14.8 / 15.6 req/s, 거절 0 / 15 / 18 / 42 %
  - (b) 8B×8: 39.9 / 69.4 / 132.4 / 50.8 req/s, 거절 0 / 38 / 21 / 70 %
  - CSV(`paper_figures/request_goodput_1x3.csv`)와 모두 맞습니다 ✓.
- 오른쪽(권장 교체): `admitted_rejection_1x2_baselines.png` 대신 **`combined_rejection_vs_attainment_v3_nohalf_baselines_connected.png`**
  - 6쪽에서 도입한 평면입니다. 원은 70B, 네모는 8B이고, 같은 정책의 두 점을 선으로 잇습니다.
  - 정책마다 함대가 바뀌면 어느 방향으로 움직이는지가 한눈에 보입니다.
  - 6쪽과 같은 배경색 영역(over-admit 빨강, over-reject 파랑)을 PowerPoint 도형으로 그림 뒤에 깝니다.
  - admitted 달성률 값: 70B 22 / 52 / 66 / 99, 8B 25 / 66 / 99 / 100. CSV와 맞습니다 ✓.
- 각주(필수): "Llumnix SLO on 8B: simulator (BLIS), 1 run. 8B vLLM router and llm-d: 1 run; others 2 runs. Runs from different sessions. vLLM router 70B: requests unfinished at the end (≈52 % of arrivals) counted as failed."
- 한 줄 결론: **"No policy wins on both fleets: llm-d leads on 70B, PolyServe on 8B — and each pays with either rejections or SLO misses."**
- 발표 메모: "PolyServe와 llm-d는 70B에서 goodput이 거의 같지만, 하나는 받은 요청의 1/3을 놓치고 하나는 도착의 42 %를 돌려보냅니다. 8B로 바꾸면 llm-d는 70 %를 거절합니다."
- 의도하는 효과: "어떤 정책이 제일 좋다"가 아니라, 정책마다 다른 방향으로 틀리고 그 방향이 환경에 따라 바뀐다는 인상을 남깁니다.

### 9쪽 — Case 2: Single Workload

메모에 대한 답:
- "결과가 workload마다도 다름. 서빙 환경·워크로드에 따라 over-admit하거나 over-reject함. …뭘 하기 어렵다?"
  - 이렇게 완성합니다: **"하나의 safety margin이나 설정으로는 모든 구성을 맞출 수 없다. 오차의 방향 자체가 workload에 따라 바뀌기 때문이다."**
- 노란 상자 "결과가 서빙환경과 평가 지표에 heterogeneous함"은 틀린 말은 아닙니다. 하지만 원인 쪽으로 한 걸음 더 갑니다(아래 한 줄 결론).

표 1 교체 — request goodput(req/s)을 **모든 도착 기준 SLO 달성률(%)**로 바꿉니다.
- 이유는 두 가지입니다. 열끼리 도착 수가 달라서 req/s를 비교할 수 없고, 지금 값의 출처를 확인하지 못했습니다.
- evidence §15의 2회 평균을 씁니다.

| | Chat | Research | Coding |
|---|---|---|---|
| Llumnix SLO | 21.5 | 0.5 | 2.7 |
| PolyServe | 19.9 | 31.7 | 42.1 |
| llm-d | 61.2 | 15.1 | 42.5 |
| (평가 쪽에서 보일 경우) FluidServe | 72.2 | 43.6 | 65.2 |

FluidServe 행은 chat이 v0.62, 나머지가 v0.61 값입니다. 9쪽에서는 빼고 평가 쪽에 두는 것을 권합니다.

표 2 — admitted 달성률 / 거절률. 값은 유지하되, 2회 평균을 소수 한 자리로 씁니다.

| | Chat | Research | Coding |
|---|---|---|---|
| Llumnix SLO | 31 / 31 | 1 / 51 | 5 / 45 |
| PolyServe | 29 / 31 | 100 / 68 | 100 / 58 |
| llm-d | 99.5 / 38 | 87 / 83 | 94 / 55 |

**칸 색칠로 읽기 쉽게 만듭니다(권장).** 칸마다 배경색과 작은 이름표를 넣습니다.

색칠 규칙은 슬라이드 각주에 그대로 적습니다.
- **빨강 "Over-admit"**: admitted 달성률이 95 % 미만.
- **파랑 "Over-reject"**: 두 조건을 모두 만족할 때.
  - 거절률이 같은 trace의 FluidServe보다 4.6점 이상 높다. FluidServe 거절률은 chat 27.6, research 55.0, coding 34.5입니다. 이것은 참고점이지 증명된 하한이 아닙니다.
  - 그 run에서 엔진에 여유가 있었다: 엔진 토큰 간격이 budget보다 작고 KV 사용률이 0.7 미만. 값은 EXP-169 §2입니다.
- **보라 "Both"**: 두 조건을 모두 만족.

칸별 판정:

| 칸 | 판정 | 근거 |
|---|---|---|
| Llumnix SLO × 세 workload | 모두 빨강 | chat은 엔진 77.6/50 ms, coding은 117.3/75 ms·KV 0.99·preemption 9.3천 회, research는 KV 1.00·preemption 2.1만 회 |
| PolyServe × Chat | 빨강 | 엔진 71.4/50 ms. 거절 31.4는 FluidServe보다 3.8점 높아 문턱 미만 |
| PolyServe × Research | 파랑 | 엔진 49.1/100 ms, KV 0.60 |
| PolyServe × Coding | 파랑 | 52.9/75 ms, KV 0.38 |
| llm-d × Chat | 파랑 | 44.2/50 ms, KV 0.32, 거절 +10.8점 |
| llm-d × Research | 보라 | admitted 86.7, 거절 +27.6점, 엔진 63.9/100 ms, KV 0.49 |
| llm-d × Coding | 보라 | admitted 93.6(반복 89.7~97.6이라 빨강 쪽은 약함), 거절 +20점, 63.6/75 ms, KV 0.48 |

Llumnix SLO coding의 거절률은 FluidServe보다 10점 높습니다. 그런데 그때 엔진은 이미 포화(KV 0.99)였습니다. 그래서 이 거절은 과잉 거절이 아니라, 과잉 수용한 뒤 gateway가 5초 기다리다 포기한 결과입니다. 이 내용은 발표 메모에 적습니다.

이렇게 칠하면 행마다 색이 바뀝니다.
- Llumnix SLO는 늘 빨강입니다. 다음 step의 decode 시간만 예측해서 늘 과소 추정하기 때문입니다.
- PolyServe는 빨강 → 파랑 → 파랑입니다. step 시간은 낙관적으로, KV는 비관적으로 추정하기 때문입니다.
- llm-d는 파랑 → 보라 → 보라입니다. p90 예측으로 margin을 크게 잡기 때문입니다.
- 이것이 이 쪽에서 말하고 싶은 바로 그 메시지입니다.

대안(시간이 있으면): 평면 산점도.
- x축 admitted 달성률, y축 거절률. 점 9개, 색은 정책, 모양은 workload(원 = chat, 세모 = research, 네모 = coding).
- 6쪽과 같은 배경 영역을 깝니다.
- 같은 정책의 세 점을 선으로 이으면 "같은 정책이 workload마다 평면 위를 가로지른다"가 보입니다.
- 이 그림의 파일은 없으므로 위 표의 값으로 새로 그려야 합니다.

한 줄 결론(노란 상자 교체): **"The same policy over-admits on one workload and over-rejects on another: the direction of its error depends on the workload, so no fixed margin or setting fits all."**

발표 메모: "실제로는 이 세 workload가 섞여 들어오고 그 비율이 15분마다 바뀝니다. 한 구성에서 맞춘 margin은 다른 구성에서 반대 방향으로 틀립니다. 다음 쪽에서는 왜 그런지를 봅니다."

한계는 각주로 적습니다: "Baselines measured in different sessions, 2 runs each; llm-d research rejection varied 79–86 % across runs."

---

## 10쪽 이후, 흐름에 필요한 것만

- **10쪽(종합, 숨긴 25쪽 흡수)**
  - 메모 "over-reject는 capacity가 있음을 어떻게 보이지? TTFT, TBT로?"에 대한 답: TTFT와 TBT로 보이는 것이 맞습니다.
  - 그림: `paper_figures/70b_slo_headroom.png`. 섞인 trace의 70B에서, 받은 요청의 TBT/budget 중앙값이 llm-d는 약 0.65로 budget이 남았고, Llumnix SLO는 1.29, PolyServe는 1.15로 budget을 넘었습니다.
  - 숫자 하나 더: `70b_reject_with_room.csv`에 따르면 llm-d 거절의 98.5~98.8 %, PolyServe 거절의 99.5~99.6 %가 "KV가 남고 토큰 간격이 budget 아래인 엔진이 하나라도 있던 순간"에 나왔습니다.
  - 단 FluidServe도 같은 지표가 80 %입니다. 그래서 이 숫자만으로 과잉 거절을 증명할 수는 없고, 앞의 headroom 그림과 같이 보여야 합니다.
  - 도식: 정책별 판정 오차의 부호.

  | 오차 | 해당 정책 | 결과 |
  |---|---|---|
  | 없음(판정 자체가 없음) | vLLM router | 모두 받음 |
  | 늘 작게 추정 | Llumnix SLO | 과잉 수용 |
  | 늘 크게 추정(margin) | llm-d | 과잉 거절 |
  | 부호가 섞임 | PolyServe(step 시간은 작게, KV는 크게) | 어느 자원이 먼저 한계에 닿느냐에 따라 달라짐 |

- **11·12쪽**: BRIEF 4·5항의 근거를 씁니다.
  - 11쪽: EXP-169의 chat 2.5배 trace에서는 토큰 간격이 먼저 한계에 닿았고(49.0/50 ms, KV 0.37), research만 있는 trace에서는 KV가 먼저 닿았습니다(KV 0.99, 72.9/100 ms).
  - 12쪽: 70B의 decode capacity는 대략 (1 − c0/B)에 비례하고 c0 = 16.4 ms입니다. budget B가 50 ms이면 0.67, 100 ms이면 0.84입니다.
- **13쪽(13+14 합침)**: 측정된 knob 민감도를 씁니다.
  - llm-d의 예측을 p90에서 p50으로 바꾸면 거절은 줄지만, coding admitted가 93.6에서 67.6으로 떨어집니다(EXP-166/167).
  - FluidServe의 옛 예측 지평 h를 바꾸면 모든 도착 기준 달성률이 34.8 / 82.8 / 74.5 / 49.2로 움직입니다. 이 값은 다른 채점 규칙(평균 규칙)으로 냈으므로 각주에 적습니다.
- **평가**:
  - 19쪽 goodput: `request_goodput_1x3.png`. FluidServe는 23.2 / 151.5 / 148.5 req/s이고, 70B와 8B 절반 budget은 1회 측정입니다.
  - 20쪽: 같은 평면 그림이나 `70b_kv_batch_scatter.png`.
  - 둘 다 "(sim)"과 n 각주가 필요합니다.

---

## 확인하지 못한 것

- 8쪽 EMF 두 장의 실제 내용(LibreOffice에서 빈 그림으로 변환됨).
- 9쪽 request goodput 값의 출처. llm-d 값은 한 run의 값으로 보입니다(역산에 따른 추정).
- v0.7-alpha-6의 판정 개수(BRIEF 기준 네 개, 코드는 보지 않음).
- 발표 시간 20~25분은 가정입니다.

발표 하루 전에 쪽 수가 많아 보이지만, 데이터는 이미 거의 다 있어서 대부분은 위치와 문장만 다시 놓으면 됩니다.