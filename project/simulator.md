# 시뮬레이터 — 조사 결과와 설계안 (2026-11-25)

수백 인스턴스 규모에서 FluidServe를 평가하려고 GPU 없이 클러스터를 시뮬레이션하는 방법을 조사했다.
지금 쓸 수 있는 GPU는 많아야 16장(B200)이고 항상 쓸 수 있는 것도 아니어서, 실측은 Llama-3.1-70B TP=2 4대(GPU 8장)와
8B TP=1 8대가 한계다. 이 문서는 **조사한 것, 결정한 것, 다음 단계**를 적는다. **BLIS를 기반으로 쓰기로 했다(사용자 결정, 2026-11-25).** 아직 코드는 쓰지 않았고, BLIS는 속도를 재려고 합성 워크로드로만 돌렸다.

## 1. 규모를 키워서 알고 싶은 것 (사용자 확인, 2026-11-25)

1. **인스턴스가 많아지면 FluidServe와 PolyServe의 차이가 줄어드는가.** PolyServe는 클래스마다 인스턴스를 정적으로 나누는데,
   인스턴스가 많아지면 클래스별 부하의 합이 평균에 가까워져서 정적 파티션으로도 각 클래스의 부하를 맞추기 쉬워진다.
   그러면 FluidServe가 인스턴스를 클래스 사이에 유동적으로 쓰는 이점이 줄어들 수 있다.
2. **클래스 비율이 시간에 따라 바뀌면 그 차이가 오히려 커지는가.** PolyServe는 비율이 바뀔 때 파티션을 다시 나눠야 하고,
   다시 나누는 동안에는 옮겨지는 인스턴스가 요청을 받지 못하거나 이전 클래스의 요청이 끝날 때까지 기다려야 한다. 인스턴스가
   많을수록 옮겨야 하는 인스턴스 수도 늘어난다.

어느 쪽이 나오든 논문에 쓸 수 있는 결과다. 시뮬레이터의 정확도는 이 두 질문에 필요한 곳에 우선 들인다.
과부하 구간에서 KV가 포화되고 preemption이 일어나는 동작, 그리고 스케줄러가 보는 인스턴스 상태가 실제보다 늦게 도착하는 것이 그런 곳이다.

## 2. 이미 있는 도구

### 2.1 코드를 직접 읽고 확인한 것

| 도구 | 확인한 것 | 이 연구에 쓸 수 있는가 |
|---|---|---|
| **BLIS** (`inference-sim/inference-sim`, IBM·llm-d, Apache-2.0, 마지막 commit 2026-11-24) | Go로 작성된 discrete-event simulator. 엔진 모델 `engines/vllm`은 vLLM V1 scheduler(KV cache manager, chunked prefill, recompute preemption, prefix cache 포함)를 Go로 옮긴 것이다. CI가 같은 입력을 vLLM 자신의 Python 클래스(GPU만 mock)에도 넣어 **step마다 결정을 비교**한다(`engines/vllm/oracle/`). step 시간은 kernel 단위 cost model(`substrate/kernel`)이 정하고, 계수는 registry에서 읽는다. 우리 registry를 따로 덮어쓸 수 있다(`--registry-overlay`). catalog에 **B200, `llama-3.1-70b-instruct`, `llama-3.1-8b-instruct`가 있다**. 워크로드는 closed-loop multi-turn 세션(`sim/workload/session.go`)과 agentic trace replay(`agentx_replay.go`)를 지원한다. router는 llm-d router의 fork를 그대로 넣어 돌린다. fork는 시각, 타이머, goroutine을 전부 `blisembed.Runtime` interface(`Now`, `NewTimer`, `NewTicker`, `Go`, `Every`, `Park`)로만 쓰도록 고친 것이다 | **기반으로 쓴다(사용자 결정, 2026-11-25).** 엔진 interface `engine.Engine`(`Add`, `Schedule`, `StepTime`, `Complete`, `NextWake`)이 시간을 값으로 받으므로, 우리가 만든 event loop에서 엔진 모델만 가져다 쓸 수도 있다 |
| **Vidur** (`microsoft/vidur`, MLSys '24, MIT) | step 시간을 연산자 단위 프로파일과 RandomForest로 예측한다. 그러나 vLLM scheduler가 V0 방식이다(새 prefill을 먼저 넣고 chunking이 없다). prefix cache가 없다. 요청 길이는 4,096 토큰까지만 다룬다. 들어 있는 프로파일은 H100의 Llama-2와 A100의 Llama-3뿐이다. 워크로드는 open-loop뿐이고, global scheduler에는 admission, 늦게 도착하는 상태, 여러 SLO 클래스가 없다 | 쓰지 않는다. deepresearch·swe의 context가 길고 prefix 재사용이 많아서 맞지 않는다 |
| SGLang `debug_utils/schedule_simulator` (이 저장소의 `lib/sglang` 안) | step 하나가 모든 요청을 한 토큰씩 진행시킬 뿐이고 시간 모델이 없다 | 쓰지 않는다 |

### 2.2 논문과 문서로만 확인한 것

| 도구 | 내용 | 비고 |
|---|---|---|
| LLMServingSim 2.0 (KAIST, arXiv 2511.07229) | global router, 이기종 하드웨어, P/D disaggregation. ASTRA-Sim과 co-simulation한다 | 하드웨어 쪽이 중심이라 무겁다 |
| Frontier (arXiv 2508.03148, 후속 2605.21312) | co-located와 disaggregated, MoE. throughput 오차 4% 미만(H800 16장) | 엔진 쪽이 중심이다 |
| llm-d-inference-sim | vLLM HTTP API를 흉내 내는 Go 서버. TTFT와 토큰 간격을 설정할 수 있다. 실시간으로 동작한다 | 실제 컨트롤플레인을 그대로 돌리는 emulation 용도 |
| NVIDIA Dynamo mocker (DynoSim) | vLLM/SGLang batching, block KV, prefix cache를 흉내 내는 가짜 엔진. 시간을 빠르게 돌릴 수 있다(`--speedup-ratio`) | Dynamo router용 |
| Revati (arXiv 2601.00397) | 실제 vLLM을 돌리되 CUDA 호출을 가로채 virtual clock으로 넘긴다. 오차 5% 미만 | 공개 코드가 없다 |

## 3. 접근 방식 — BLIS를 기반으로 (사용자 결정, 2026-11-25)

**FluidServe의 Go 정책 코드를 다시 구현하지 않고, 시각을 바깥에서 넣어 주도록 고친 뒤 BLIS의 vLLM 엔진 모델과 같은 event loop에서 부른다.**
정책을 Python 같은 다른 언어로 옮기면 실제 구현과 결정이 어긋날 수 있고, 그 어긋남을 검증하는 일이 따로 생긴다.
BLIS가 llm-d router를 붙인 방식이 이것과 같으므로, 같은 구조를 Llumnix scheduler에 적용한다.

### 3.1 FluidServe를 붙이려면 바꿔야 하는 곳 (코드에서 확인)

- **시각**: `pkg/scheduler/policy`에서 `time.Now()`/`time.Since()`가 나오는 곳은 32곳이다. 그중 절반 정도는 결정 시간을 재서
  로그나 metric으로 내보내는 곳이라 결정에 영향이 없다(`scheduling_policy.go`, `prefix_cache_utils.go`). 결정에 영향을 주는 곳은
  `fluidserve_registry.go:1080` `nowMillis()`(FluidServe 장부의 현재 시각), `residency.go:83,107`(처리 중인 요청 목록),
  `filters.go:240`(인스턴스 상태가 오래됐는지 판정), `predict_utils.go:23`(마지막 상태 보고 이후의 prefill 진행 추정),
  `vllmcache.go`(4곳), `metrics.go:485`, `scheduling_policy_registry.go:525`이다. 이 약 10곳을 clock interface 하나로 바꾼다.
- **goroutine**: `fluidserve.go:3548` `reportLoop`(5초마다 gauge를 내보낸다. 시뮬레이션에서는 끄면 된다)와
  `rescheduling_policy.go:104`의 ticker(migration 정책. FluidServe 구성에서 켜져 있는지 확인해야 한다)가 있다.
- **입력** 네 가지:
  1. 인스턴스 상태(CMS `InstanceStatus`): FluidServe가 읽는 필드는 약 20개다. `TimestampMs`, `StepId`, `NumUsedGpuTokens`,
     `NumTotalGpuTokens`, `NumWaitingRequests`, `NumRunningRequests`, `NumUncomputedTokensAllWaitingPrefills`,
     `NumUncomputedTokensSchedulerRunningPrefills`, decode로 갈 요청·토큰 수들, 그리고 대기 요청 ID 목록 `waiting_requests`가 있다.
     BLIS 엔진의 공개 snapshot(`engine.State`)은 대기·실행 수와 KV block 수만 주므로, **이 필드들을 만들려면 엔진 모델의
     scheduler 내부 대기열을 읽는 accessor를 우리 fork에 더해야 한다.**
  2. 인스턴스 metadata: `MaxNumBatchedTokens`(8192), block size(16) 등.
  3. 게이트웨이의 완료 통지 `/complete`(`--exact-residency`가 쓴다).
  4. 요청: prompt 토큰 수, prompt token ID(prefix 판정에 쓴다), 클래스와 SLO.
- **상태가 늦게 도착하는 것**: 실제로는 Llumlet이 엔진에서 상태를 가져와 CMS(Redis)에 쓰고, scheduler가 그것을 읽는다.
  시뮬레이션에서도 이 주기와 지연을 그대로 event로 둔다. FluidServe의 `raw_step_ms`(상태 보고 사이의 시각 차 ÷ step 번호 차)가
  이 주기에 따라 달라지기 때문이다.

### 3.2 채점

BLIS의 SLO 판정은 요청별 평균 토큰 간격(TPOT)이라 우리의 ladder95(i번째 출력 토큰의 마감 = TTFT 예산 + i × TBT 예산, 토큰의
95% 이상이 마감 안이면 성공)와 다르다. **시뮬레이터가 토큰마다 시각을 기록하고, 기존 채점 스크립트를 그대로 쓴다.**
규칙이 다른 표가 섞이지 않게 하기 위해서다.

## 4. 위험과 미확인 항목

1. **vLLM 버전 차이 — 4.1절에 자세히.** BLIS가 더 새로운 버전을 모델링한다. 우리 엔진은 `releases/v0.12.0` 브랜치의 commit
   `4fd9d6a85`(2025-12-03)에 Llumnix patch를 붙인 빌드이고, BLIS(v0.19.0)는 `0.34.0+0fda86a35419`(2026-11-20)를 모델링한다.
   이 차이 가운데 FluidServe가 보는 값(KV 사용량, preemption, 엔진 대기열)을 바꾸는 것이 넷 있고, 모두 설정이나 작은 소스 수정으로 0.12에 맞출 수 있다.
2. **step 시간 모델의 보정 데이터가 부족하다.** 지금 run들은 step 단위 데이터를 남기지 않는다. 엔진 지표는 1초 간격이고,
   FluidServe의 `raw_step_ms`는 상태 보고 한 번 사이의 step 2~14개를 평균한 값이다. step 단위 데이터는 2026-07의 70B TP=2 run 13개
   (EXP-16, `/NHNHOME/storage/Agent_applications/agent_motivation_experiment/results/260723_*_exp16*/server_metrics/sched_steps.jsonl`)에만 있다.
   이 데이터에는 두 가지 한계가 있다. 첫째, `--async-scheduling`에서는 `interval_ms`(`schedule()` 호출 사이의 시간)가 약 0.5 ms와
   실제 forward 시간 두 값으로 갈려 forward 시간을 직접 재지 않는다. 둘째, preemption 필드가 없다. 8B의 step 데이터(`exp114prof`)는 남아 있지 않다.
   **필요한 것**: `InstrumentedScheduler`(`patches/vllm-sched/llumnix_sched.py:146`)가 step마다 다음 값을 엔진 포트별 파일에 쓰게 고친다.
   forward 시간(`model_output.step_duration`), prefill·decode로 나눈 토큰 수, prefill 요청의 context 길이, decode 요청의 context 길이 합,
   preemption 수, prefix cache hit 토큰 수, KV block 사용량이다. 그다음 모델마다 짧은 rate sweep을 돌린다. **GPU가 필요하다.**
3. **B200 step 시간 계수의 출처.** BLIS support matrix에서 B200의 `llama-3.1-70b-instruct`는 "runs"이지만, 각 수치의 출처를 세면
   측정 110개, 다른 구성에서 옮긴 것 4개, 문헌 1개, vendor spec 14개, 가정 43개다. matrix에서 B200의 이 모델은 TP=1 행만 있다(이 모델의 TP=2 시나리오는
   H100 FP8에만 있다). 그리고 BLIS는 TP all-reduce를 custom all-reduce kernel로 계산하는데 우리 엔진은 `--disable-custom-all-reduce`로 NCCL을 쓴다.
   host 쪽 계수도 대부분 가정값이다: 요청마다 TTFT에 더하는 40 ms(`host_admission_per_request`), 출력 토큰마다 더하는 45.9 µs(`host_output_token`).
   또 BLIS가 기록하는 토큰 간격에는 이 45.9 µs가 토큰마다 누적되어 들어가서, 1,000번째 토큰의 시각이 약 46 ms 늦게 기록된다(BLIS 쪽 조사, `sim/engine_driver.go:1050-1076`).
   **그래서 step 시간은 BLIS의 roofline 계수를 고쳐 쓰기보다, 2번의 데이터로 맞춘 우리 함수를 `vllm.Pricer` interface(`StepTime(engine.Batch)`,
   `engines/vllm/core/vllm/engine.go:65-87`)로 넣는 것을 제안한다.** batch에는 요청마다 이번 step의 토큰 수, 이미 계산된 토큰 수(context), prompt 길이,
   prefix cache hit 토큰 수가 있어 필요한 특징을 다 만들 수 있고, 바꾸는 코드는 약 20줄이다. host 계수는 overlay로 0으로 두고 우리 데이터로 다시 맞춘다.
4. **시뮬레이션 속도(2026-11-25 측정, 부하가 가벼운 합성 워크로드, 라우팅은 BLIS 기본값).** 70B TP=2 4대에 요청 2,000건(가상 시간 269초)이 3.5초,
   100대에 요청 5만 건(가상 시간 272초, 출력 토큰 약 2천만 개)이 122초 걸렸다. 비용은 대략 출력 토큰 수에 비례해 초당 약 16만 토큰을 처리했다.
   이 비율이면 4대 한 시간 trace는 수 분, 100대 한 시간 trace는 몇 시간이 걸릴 것으로 추정한다. 우리 워크로드는 요청이 더 길고 batch가 더 크므로 실제로 재야 한다.
   run 하나는 코어 하나를 쓰고 서버에 코어가 72개 있어, 반복과 조건을 병렬로 돌릴 수 있다.
5. **스케줄러의 CPU 비용은 virtual clock에서 0이다.** 수백 인스턴스에서 FluidServe가 결정 하나에 쓰는 시간은 Go 벤치마크로 따로 재서
   시뮬레이터의 결정 지연으로 넣거나 별도 결과로 보고한다.
6. **워크로드를 키우는 방법.** 도착률에 배수를 곱할지, 세션 수를 늘릴지, transcript를 재사용할 때 prefix가 실제보다 많이 겹치지 않는지를 정해야 한다.

### 4.1 vLLM 0.12(우리)와 0.34(BLIS)의 차이 — 소스로 확인 (2026-11-25)

두 버전의 `vllm/v1`, `vllm/config`, `vllm/engine/arg_utils.py`를 비교했다(`/home/nxclab/scratch/simulators/vllm-src/`).
우리 이미지의 scheduler 디렉토리 사본(`patches/vllm-sched/vendor-reference/sched/`)은 upstream `4fd9d6a85`와 Llumnix patch 부분만 다르다.
Llumnix patch(`patches/vllm/vllm_v0.12.0.patch`)가 scheduling에 닿는 곳은 migration과 P/D 분리 경로뿐이다. 우리 run은 `LLUMNIX_ENABLE_MIGRATION=0`이다.
그 밖에는 엔진 step 안에서 Llumnix가 인스턴스 상태를 갱신하는 호출(`update_instance_status`)이 들어가 있다.

**결정을 바꾸는 차이 (표에 적은 방법으로 0.12에 맞춘다)**

(2026-11-25 EXP-179에서 다섯 번째를 찾았다: **CUDA graph를 캡처하는 batch 크기 상한**이 0.12는 min(max_num_seqs × 2, 512) = 512 토큰(`vllm/config/vllm.py:994@4fd9d6a85`), 0.34는 B200에서 8192다. prefill이 섞여 512 토큰을 넘는 step이 우리 엔진에서는 CUDA graph 없이 실행된다. scenario에 0.12의 캡처 크기 목록을 넣어 맞췄고, 이것만으로 swe admitted가 D3에서 87.8 → 94.3, v0.6에서 84.2 → 93.8로 실측에 가까워졌다. HybridConnector 가정은 임시 pod로 이미지 안 소스를 읽어 확인했다: migration이 꺼져 있으면 외부 KV hit 0, block 해제 지연 없음, 요청을 붙잡지 않음.)

| 무엇 | 0.12 (우리) | 0.34 (BLIS) | 왜 중요한가 | 맞추는 방법 |
|---|---|---|---|---|
| 대기 요청을 받는 KV 조건 | 첫 chunk에 필요한 block만 비어 있으면 받는다(`kv_cache_manager.py:284`). KV가 모자라면 나중에 실행 중인 요청을 preemption해서 만든다 | `scheduler_reserve_full_isl=True`가 기본이고(`config/scheduler.py:226`), prompt 전체(prefix hit 제외)에 필요한 block이 비어 있어야 받는다. **BLIS는 이것을 `true`로 고정했다**(`engines/vllm/core/vllm/config.go:521`) | prompt가 최대 약 4만 토큰이고 토큰 예산이 8192라 차이가 크다. 그대로 두면 시뮬레이터는 실제보다 preemption이 적고 엔진 대기열에서 더 오래 기다린다. FluidServe의 KV 판정과 preemption 관련 결과에 직접 닿는다 | BLIS 소스에서 `false`로 바꾼다(한 줄) |
| `max_num_batched_tokens` 기본값 | B200에서 8192(`arg_utils.py:1827`). 실측 metadata도 8192 | GPU 메모리 160 GiB 이상이면 16384(`arg_utils.py:3003`) | step 하나에 넣는 prefill 토큰이 두 배가 되어, prefill과 decode가 같은 step에 있을 때 토큰 간격이 달라진다 | scenario에 8192를 명시한다 |
| block size 기본값 | 16 | `DEFAULT_BLOCK_SIZE = 64`(`config/cache.py:185`) | prefix hit가 block 단위로 내림되고, KV 사용량을 세는 단위가 거칠어진다 | scenario에 16을 명시한다 |
| KV block 수 | `gpu_memory_utilization=0.9`로 profile해서 정한다 | 다른 방식으로 정하고, BLIS는 non-torch 메모리를 빼지 않아 KV가 실제보다 크다고 스스로 경고한다 | KV가 차는 시점이 바뀐다 | `kv_cache_memory_bytes` = 우리 엔진이 보고한 block 수 × block 하나의 byte 수로 준다(70B TP=2는 GPU당 2,621,440 B, 8B TP=1은 2,097,152 B로 계산했다. BLIS의 값과 대조해야 한다). block 수를 직접 넣는 `num_gpu_blocks_override`는 BLIS에서 `not_modelled`다 |

**우리 구성에서 차이가 없거나 작은 것**

- 실행 중인 요청을 먼저 넣고 대기 요청을 다음에 넣는 순서, FCFS에서 KV가 모자라면 가장 나중에 받은 실행 중 요청을 recompute preemption하고 대기열 맨 앞에 되돌리는 것,
  preemption이 일어난 step에서는 대기 요청을 받지 않는 것은 같다.
- async scheduling에서 동시에 처리 중인 batch는 둘 다 2개다. 앞 step의 출력을 기다리지 않고 다음 step에 요청을 넣는 placeholder 규칙도 같다.
- 새로 생긴 admission 제한(`max_num_active_seqs`, `prefill_schedule_interval`, adaptive long-prefill threshold 등)은 기본값이 모두 꺼짐이다.
  `max_num_seqs` 기본값은 둘 다 1024이다(8B는 우리가 4096을 준다).
- 해제된 block을 다시 쓰는 순서: 0.34는 hash가 없는 마지막 부분 block을 free queue 앞에 넣어 먼저 재사용한다. 0.12는 전부 뒤에 넣는다.
  KV가 부족할 때 cached prefix가 0.34에서 요청 하나당 block 하나 정도 더 오래 남는다. 영향은 작지만 BLIS 소스에서 맞출 수 있다.
- prefix cache 통계: 0.12는 실패한 admission과 Llumnix의 조회까지 세어 hit rate가 부풀어 있다. 결정에는 영향이 없지만 hit rate를 그대로 비교하면 안 된다.

**KV connector**: 우리 엔진은 migration을 꺼 둔 채 Blade-KVT `HybridConnector`(`kv_role: kv_both`)를 켜 둔다. 0.34에서는 connector가 있으면
preemption된 요청의 block 해제가 한 step 늦어지는 경로가 생기는데(`scheduler.py:203,926`), 0.12에는 이 경로가 없다. **시뮬레이터는 connector가 없는 것으로 모델링한다.**
이것은 HybridConnector가 migration이 꺼진 상태에서 외부 KV hit를 0으로 보고하고 block 해제를 늦추지 않는다는 가정에 기댄다. 그 소스는 엔진 이미지 안에만 있어서
(호스트에서 containerd 저장소를 읽을 권한이 없다) **아직 확인하지 못했다.**

**Llumnix가 읽는 값**: Llumnix의 상태 수집기(`python/llumnix/llumnix/status_collector/vllm_v1/`)가 읽는 scheduler 속성
(대기·실행 목록, 요청의 `num_tokens`·`num_computed_tokens`·`num_prompt_tokens`, 빈 block 수 등)은 0.34에도 같은 뜻으로 있다.
시뮬레이터의 adapter는 이 수집기가 계산하는 방식을 그대로 따라 `InstanceStatus` 필드를 만든다.

**남은 검증**: 위 조정을 한 BLIS Go 엔진과 실제 vLLM 0.12 클래스에 같은 입력을 넣고 step별 결정(scheduling된 토큰 수, preemption, 완료)을 비교한다.
BLIS의 oracle 도구는 0.33을 대상으로 만들어져 있어 0.12로 옮기는 데 3~5일 정도 걸릴 것으로 추정한다(BLIS 쪽 조사). 대신 5절의 실측 대조(같은 구성의 기존 run 재현)가 같은 질문에 결과 수준에서 답한다.

## 5. 검증 계획 (시뮬레이터를 믿을 조건)

1. 보정한 시뮬레이터로 기존 실측 구성(70B TP=2 4대: 정적 35 req/s와 한 시간 trace의 FluidServe·PolyServe·Llumnix; 8B 8대)을 재현한다.
2. 지표마다 따로 판정한다. 대상은 모든 도착, admitted, 거절률, 클래스별 admitted와 클래스별 모든 도착이다. **시뮬레이터와 실측의 차이가
   실측의 반복 간 범위와 문턱보다 작은지** 본다. 문턱은 `CLAUDE.md`의 결과 판정 규칙과 같다(정적 2점, 한 시간 trace 4점, admitted 1점).
3. 절대값보다 **arm 사이의 순위와 차이의 방향이 실측과 같은지**를 먼저 본다. 규모를 키운 결과로 주장하는 것이 그것이기 때문이다.
   과부하로 KV가 포화되는 구간(preemption이 일어나는 구간)은 따로 확인한다.
4. GPU 16장을 쓸 수 있을 때 70B TP=2 8대를 한 번 실측해서, 4대 → 8대의 변화를 시뮬레이터가 따라가는지 본다.

## 5.1 엔진 단계 재현 결과 (EXP-179, 2026-11-25)

입력(요청마다 실제 토큰 ID, 실측 인스턴스, 스케줄러 결정 시각)과 채점 경로는 정확하고, 70B 4대 한 시간 trace 재생이 약 80초다. 그러나 BLIS의 step 시간을
배율 하나로 맞추면 실측을 재현하지 못한다(수치는 `evidence.md` §14). 틀리는 곳은 동시 decode가 많은 인스턴스의 step 증가, context가 긴 요청의 꼬리,
첫 토큰 시간, preemption이다. **다음은 step 단위 보정 데이터(GPU)로 step 시간 함수를 맞추는 것이다.**

## 6. 다음 단계 (제안 순서)

1. ~~(GPU 없이) BLIS의 vLLM 0.34 scheduler와 우리 0.12.1의 차이 중 결정에 영향을 주는 것을 정리한다~~ → 4.1절(2026-11-25). 남은 것: HybridConnector 소스 확인, oracle을 0.12에 대고 돌릴지 결정.
2. (GPU 없이) 별도 브랜치에서 `pkg/scheduler/policy`의 시각 호출을 clock interface로 바꾼다. 기본 구현은 `time.Now()`라 동작은 바뀌지 않는다.
   단위 테스트로 이를 확인한다.
3. (GPU 없이) BLIS fork에서 4.1절의 조정(대기 요청을 받는 KV 조건을 0.12처럼, 토큰 예산 8192, block 16, KV 용량)을 하고, 엔진 모델의 내부 대기열로
   Llumnix `InstanceStatus`를 만드는 adapter와 FluidServe·PolyServe·Llumnix 정책을 부르는 router host를 만든다. step 시간은 우리 `Pricer`로 넣는다.
4. (GPU 필요) step 단위 로깅을 켜고 70B·8B 보정 run을 돌린다. 그다음 5절의 검증을 한다.

## 출처

- BLIS: https://github.com/inference-sim/inference-sim , arXiv 2610.14255, https://llm-d.ai/blog/blis-evolving-llm-d-at-simulation-speed
- Vidur: arXiv 2405.05465, https://github.com/microsoft/vidur
- LLMServingSim 2.0: arXiv 2511.07229 · Frontier: arXiv 2508.03148, 2605.21312 · Revati: arXiv 2601.00397 · LLM-Emu: arXiv 2605.00616
- Dynamo mocker: https://docs.nvidia.com/dynamo/v1.3.0/user-guides/dynosim/mocker
- 조사에 쓴 사본: `/home/nxclab/scratch/simulators/{blis,vidur}`(shallow clone), vLLM 두 버전의 scheduler 파일 `/home/nxclab/scratch/simulators/vllmdiff/`
