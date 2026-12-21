번호: D4
제목: FluidServe를 Llumnix에서 분리해 독립 admission·routing proxy로 다시 구현한다
종류: 결정
상태: 작업중
상위: -
관련: D3, C13, C23, Q5
근거: 사용자와의 대화 2026-12-18~20; 설계 페이지 https://claude.ai/artifact/VrMt41ErTdMbezSBikFDCP (사본 /home/nxclab/FluidServe/docs/design-20261220.html); vLLM 0.34.0·0.35.0 릴리스 노트; llm-d v1.1.0 릴리스(2026-12-07); NVIDIA Dynamo v1.8.0 릴리스 노트
관련 페이지: https://claude.ai/artifact/VrMt41ErTdMbezSBikFDCP
갱신: 2026-12-20

## 배경

NSDI '27 리뷰(2026-12-18 도착)에서 두 리뷰어 모두 기여가 기존 기법(SLO 기반 그룹핑, lookahead 예측, admission control)의 조합으로 보인다고 했고,
리뷰어 B는 SGLang·Dynamo router를 관련 연구로 들며 더 강한 기준선과 더 큰 클러스터를 요구했다. 최신 기준선(llm-d, Dynamo)과 같은 엔진에서
비교하려고 검토해 보니, 지금 구현은 Llumnix fork 위에 있어 엔진이 Llumnix가 패치한 vLLM 0.12.1에 묶여 있다.
- Llumnix upstream이 제공하는 vLLM 패치는 0.12.0과 0.18.0 두 개뿐이다(약 1,000줄, 파일 23개, 대부분 엔진 core·scheduler·KV connector).
- Dynamo의 Sidecar(수정하지 않은 엔진 앞에 Dynamo를 세우는 방식)는 vLLM 0.32부터 들어간 gRPC frontend가 필요해서 0.12 엔진에는 붙지 않는다(엔진 이미지에서 확인).
- FluidServe가 Llumnix에서 실제로 쓰는 것은 엔진 상태 보고 통로와 gateway·scheduler 뼈대뿐이고, Llumnix의 본래 기여(KV migration 기반 재배치)는 쓰지 않는다(migration을 끄고 쓴다).

## 결정 기록

- 2026-12-20, 사용자 결정:
  - FluidServe를 **완전히 독립된 proxy**로 새로 구현한다. llm-d의 데이터 경로(Envoy + Endpoint Picker plugin)는 쓰지 않는다.
  - 엔진은 **stock vLLM 0.34.0**(2026-11-16, CUDA 13.0, llm-d v1.1.0과 같은 버전). 0.35.0은 CUDA 13.2라서 드라이버 580과의 호환을 따로 확인해야 하고, 나온 지 2주가 안 됐다.
  - 결정 로직은 **v0.7-alpha-6**(Llumnix fork `v07-alpha` `1c622b1`, arm `fsxv07af`)을 기준으로 옮긴다. v0.62 경로(예측 범위 h, 사용량 문턱 판정, instance cap 등)는 옮기지 않는다.
  - **Llumnix와 Llumnix SLO는 더 이상 기준선으로 고려하지 않는다.**
  - 엔진은 고치지 않는다. 엔진 상태는 proxy가 중계하는 응답 스트림, proxy 자체 집계, vLLM `/metrics`에서 얻고, 모자라면 vLLM 코드를 고치지 않는 plugin을 먼저 쓴다.
  - 저장소: `/home/nxclab/FluidServe`(사용자가 만듦). push는 사용자가 한다.
  - ATC 제출은 목표로 하지 않는다. 일정보다 연구의 깊이와 완성도를 우선한다.
- 2026-12-20, 사용자 결정(P2 엔진 상태 대체 규칙): 지표 수집 주기 100 ms, step 번호는 `vllm:iteration_tokens_total` 관찰 횟수, prefill 대기 토큰과 decode 중인 요청은 proxy 기록에서 계산,
  preemption은 보이지 않는 것으로 두고 정답과 비교해 영향을 잼, 보정 상수는 fork 값, 요청 도착 시각은 proxy가 받은 시각, 인스턴스는 이름순, tokenizer 없으면 기동 거부 등 16개.
  전체 목록은 실험 기록 SIM-20의 "규칙" 절. 4·8·11·12번은 진행하면서 정확히 확인한다(사용자 지시).
- 2026-12-20, 사용자 결정(P4 엔진 고정 인자, 지금 엔진과 같게): KV block 16, `max-num-batched-tokens` 8192, `max-num-seqs`는 0.12 엔진 로그의 실제 값,
  `gpu-memory-utilization` 0.9, custom all-reduce 끔, FlashInfer all-reduce 끔, `--generation-config vllm`. GPU 사용 허용.
- 2026-12-21, 사용자 결정(P4a에서 찾은 0.34 동작 차이): all-reduce+RMSNorm 합성 kernel 끔, CUDA graph 캡처 최대 512 토큰(0.12와 같게), 대기 요청을 받아들일 때 prompt 전체의 KV block을 요구하는 0.34 기본 동작은 그대로, KV pool(0.12보다 1.44 % 작음)은 그대로.
  성능에 영향을 줄 수 있는 설정은 전부 FluidServe `docs/settings-log.md`에 값·정한 사람·날짜·이유·적용 근거와 함께 적는다(사용자 지시 2026-12-21).

- 2026-12-22, 사용자 결정: 8B 엔진(8대, TP=1, vLLM 0.34)의 인자도 70B와 같은 원칙(옛 0.12 엔진과 같게, 2026-12-20·21 결정과 같은 항목)으로 둔다.
  기준선은 **llm-d와 NVIDIA Dynamo를 원본 그대로** 쓴다(같은 vLLM 0.34 엔진 위에). PolyServe는 아직 이식하지 않는다. Llumnix·Llumnix SLO는 이미 제외(2026-12-20).
  메모리 판정에 여유를 두는 방식은 쓰지 않는다(C6).

## P4b 프로파일 측정 — 사용자 결정 대기 항목 (2026-12-22 정리, 원문 FluidServe `docs/p4b-profiling-plan.md` 5절)
| # | 무엇을 정하나 | 제안 |
|---|---|---|
| 1 | decode step 시간 식을 재는 방법 | 통제된 격자(요청 N개 × context 길이 L, 엔진 수정 없음, 엔진의 토큰 간격 지표로 잼) |
| 2 | 격자의 요청 수 N | 1, 2, 4, 8, 16, 32, 64, 96, 128, 160, 192, 224, 256, 320, 384, 448, 512, 640, 768, 1024 |
| 3 | 격자의 요청당 context L | 512, 2k, 8k, 16k, 32k 토큰 |
| 4 | 칸마다 KV 한도 | N × (L + 생성 토큰) ≤ KV pool의 85 % |
| 5 | 칸마다 측정 시간 | 마지막 요청의 첫 토큰 뒤 20초 |
| 6 | 식을 맞추는 방법 | 칸마다 step 시간 중앙값 하나, 최소제곱(0.12와 같음) |
| 7 | prefill 시간 표의 길이·반복 | 0.12와 같음(길이 20가지 × 5회, 예열, 65,536까지 외삽) |
| 8 | 엔진 4대 중 어느 prefill 표를 쓰나 | 길이마다 4대의 중앙값 |
| 9 | 클래스별 출력 길이 확인의 부하와 시간 | 표준 섞인 워크로드, 용량의 10 %, 20분 |
| 10 | 0.12 출력 길이 분포를 그대로 쓸 기준 | 평균·p90 차이 3 % 이내, KS 거리 0.05 미만 |
| 11 | `tpot.json` | 0.12 파일 복사(코어는 읽지 않음, 형식 확인용) |
| 12~13 | (1번에서 워크로드 방식을 고를 때만) 부하 수준·시간, step 기록 방법 | — |
| 14 | BLIS 재보정용 step별 GPU 시각 기록(P6) | 0.12 때의 step 기록 plugin을 0.34로 옮김(vLLM fork 아님) |

## 지금까지 알게 된 것

- 설계: 입출력이 없는 결정 코어(`pkg/core`)를 proxy·시뮬레이터 host·테스트가 같이 부른다. 결정은 goroutine 하나(결정 루프)가 차례로 하고,
  응답 스트림 중계는 요청마다 goroutine을 따로 둔다. 자세한 구조와 입출력은 설계 페이지 1~7절.
- 이식이 맞았는지(결정 하나하나가 v0.7-alpha-6과 같은지)와 정보 출처가 바뀐 영향을 따로 확인한다(설계 페이지 7절 "동등성 확인").
- **P1 완료(2026-12-20)**: 이식한 결정 코어가 SIM-17 v0.7-alpha-6 녹화 두 개(70B 섞인 trace, 8B 표준)의 모든 결정에서 원래 binary와 같은 답을 낸다. 녹화는 원래 run을 바이트 단위로 재현하고, 같은 binary에 두 번 재생해도 같다. 건수와 경로: FluidServe 저장소 `docs/p1-equivalence.md`. v0.62 계산 일부(지연 보정 학습, 기다릴지 거절할지 고르는 후보, prefix index 조회 순서)는 v0.7-alpha-6이 아직 읽으므로 같이 옮겼다. arm에 켜져 있던 사용량 문턱 판정은 궤적 모드에서 결정에 영향이 없었다.
- **P3·연결 완료(2026-12-20)**: proxy 데이터 경로(지금 클라이언트가 base URL만 바꿔 동작, 거절 응답이 gateway와 바이트 단위로 같음, pure Go tokenizer가 실제 prompt 750개에서 vLLM tokenizer와 일치)와 실제 코어 연결. 엔진 상태 대체 규칙이 정해지기 전에는 실제 코어로 기동을 거부한다.
- **P2 준비**: 코어가 읽는 엔진 값 목록과 stock vLLM에서의 대체 방법은 FluidServe `docs/p2-field-inventory.md`. 규칙 12개와 질문 4개를 사용자에게 제안함(결정 대기).

## 다음에 할 일

- P1 결정 코어 이식과 동등성 확인, P2 관찰 기반 상태를 시뮬레이터에서 검증(실험 기록을 먼저 씀), P3 proxy 데이터 경로(가짜 엔진으로 시험),
  P4 vLLM 0.34 기동과 프로파일, P5 통합 smoke, P6 본 실험 준비. 2026-12-20 P1·P3와 동등성 비교 도구를 병렬로 시작했다.
- **아직 사용자가 정하지 않은 값**(설계 페이지 9절): 엔진 고정 인자(KV block 크기, batch당 토큰 상한, `max-num-seqs`, FlashInfer all-reduce, generation-config; P4 전),
  엔진 지표 수집 주기(제안 100 ms; P2에서 비교 후), stream chunk 간격으로 step 시간을 추정하는 통계(P2 후), 새 구현의 버전 이름.
  P1·P3는 v0.7-alpha-6의 값을 그대로 쓴다(재평가 500 ms마다, 최대 35초).
