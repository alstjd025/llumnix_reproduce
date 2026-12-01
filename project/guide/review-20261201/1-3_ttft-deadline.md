# 질문 1-3 (판정 3: 첫 토큰 마감) 코드 확인 보고

기준 코드: `/home/nxclab/tools/wt-exp177-dual`, 브랜치 `exp180-v062`, 커밋 `4983f00`(v0.62). 행 번호는 모두 이 worktree 기준입니다. 이 구성에서 꺼져 있는 플래그 뒤의 코드는 v0.62 동작으로 설명하지 않았습니다. 판정 3 경로에 걸리는 플래그 값은 아래와 같습니다.

- `deadlineFeasible`: true. `FS_DEADLINE_FEASIBLE`로 켭니다.
- `prefillInterleaveAware`: true. 기본값이 true이고 `FS_PREFILL_INTERLEAVE`로도 켭니다.
- `deadlineUsesDelay`: false(기본값).
- `prefillFullIteration`: false(기본값).
- `prefillResidentQueue`: false(기본값).
- `shedIgnoresFirstToken`: false(기본값).
- `slackProtect`: false(기본값).
- `prefixCalibrate`: true(기본값).
- Llumnix 쪽 `EnableCacheAwareScheduling`: false(기본값).

지금 스케줄러 deployment의 실행 인자에도 이 값들이 그대로 들어 있습니다(`kubectl -n llumnix get deploy scheduler`, `--fluidserve-deadline-feasible=true`, `--fluidserve-prefill-interleave-aware=true`).

## 요약

1. **판정 3은 새 요청 q 자신의 첫 토큰만 봅니다.** "인스턴스 안 요청들의 TTFT attainment"라는 이해는 코드와 **다릅니다**. 이미 있는 요청들은 q 앞에 놓인 작업량으로만 들어갑니다.
2. "앞에 쌓인 prefill"에는 사용자가 적은 것 외에 두 가지가 더 있습니다.
   - 엔진이 보고한 waiting queue 전체. preemption된 요청이 여기에 포함됩니다.
   - **h step(100 step) 동안 도착할 것으로 보는 prefill**(arrivingPrefill). 관측한 대기열과 max로 합쳐집니다.
3. **preemption된 요청의 재계산 prefill도 들어갑니다.** 다만 마지막 상태 보고(500 ms 간격) 시점에 이미 일어난 preemption만 들어가고, 아직 prefix cache에 남은 block은 빠집니다. 또 arriving 항이 더 크면 max에 가려져 결과에 영향을 주지 않습니다.
4. 첫 토큰 예측이 비관적이라는 기록은 맞습니다. 코드 주석에 남은 측정을 보면, 대기열이 0인 인스턴스에서 오차가 가장 크고 원인은 arriving 항입니다. 이를 고치는 플래그(`--fluidserve-prefill-full-iteration`)는 v0.62에서 꺼져 있습니다. 2026-09 측정에서는 이 비관적 예측이 KV 넘침을 막는 유일한 admission 제동 역할을 하고 있었습니다(EXP-118).

---

## 1. 판정 3의 정확한 식 (v0.62에서 실제로 실행되는 경로)

### 1.1 판정 함수 (코드)

`pkg/scheduler/policy/fluidserve.go:2583-2613`:

```go
if req.isE2E || req.ttftSloMs <= 0 { return false }        // 2586
if math.IsInf(c.prefillMs, 0) { return true }
waited := float64(req.nowMs - req.arrivedMs)
after := c.prefillMs
if p.cfg.deadlineUsesDelay { ... }                          // 2594, v0.62에서 false라 실행되지 않음
return waited+after > req.ttftSloMs                         // 2612
```

v0.62의 판정 3은 다음 한 줄입니다.

- **조건: `waited + prefillMs > TTFT budget`이면 그 인스턴스는 불가.**
- 배치 지연 여유(PlacementDelayBound)는 더하지 않습니다. 가이드의 "deadlinedelay=false" 서술은 맞습니다.

### 1.2 세 클래스 모두 이 판정을 받는다 (코드)

- 클래스 budget 설정은 `--fluidserve-class-budgets "25:decode:75, 50:decode, 100:decode"`로 셋 다 per-token 형태입니다.
  - 해석하는 코드: `fluidserve_registry.go:98-113`.
  - `requestBudget`은 `budgetE2E`일 때만 `isE2E=true`를 돌려줍니다(`fluidserve_registry.go:998`).
  - 따라서 v0.62에서는 swe도 판정 3을 받습니다.
- TTFT budget은 요청에 실려 오는 값입니다(`fluidserve.go:673` `ttftSloMs: float64(request.TtftSloMs)`). v0.62 run의 `run_config.json`(`261127_0726_exp180hr1_fsxdual62_onlychat25`) 기준으로 chat 5,000 ms, deepresearch 10,000 ms, swe 7,000 ms입니다.
- ⚠ 낡은 코드 주석이 하나 있습니다. `missesTtftDeadline` 머리말(`fluidserve.go:2578-2581`)과 테스트 `fluidserve_deadline_test.go:44`는 "swe는 end-to-end 형태라 빠진다"고 적고 있습니다. v0.62 구성에는 맞지 않는 서술입니다.

### 1.3 `waited`는 scheduler가 처음 본 시각부터 잰다 (코드)

- `arrivedMs`는 `registry.noteArrival`이 처음 본 시각을 저장한 값입니다(`fluidserve_registry.go:504-541`).
- gateway가 500 ms마다 다시 물어도 바뀌지 않습니다.
- 클라이언트가 보낸 시각이 아니므로, gateway에서 scheduler까지 걸리는 시간은 들어가지 않습니다. 보통 수 ms일 것으로 봅니다(내 추론).

### 1.4 `prefillMs = own + queued` (코드, `prefillEstimateParts`, `fluidserve.go:3057-3165`)

**자기 몫(own)**

```go
charge, _ := p.prefillChargeFor(req, id)               // 3073: (P_q − prefix hit) × κ
steps := prefillSteps(charge, chunk)
if steps <= 0 && !p.cfg.prefillResidentQueue { return 0, 0, 0 }   // 3075-3095
own = steps * prefillStepMs(min(P_q, chunk))           // 3103
```

- κ는 prefix 보정 계수(`prefillFraction`)입니다. prefix calibration이 기본 켜짐이고, 초기값 1.0, 범위는 [0.02, 1.0]입니다(`fluidserve_capacity.go:189-190, 306`).
- ⚠ **prompt 전체가 prefix에 있다고 판단되면 `prefillMs = 0`이 됩니다.** 인스턴스 대기열이 아무리 길어도 0입니다. 이 경우 판정 3은 사실상 `waited > TTFT`만 확인합니다.
  - 코드 주석(`fluidserve.go:3076-3087`, 2026-09 측정)의 기록:
    - 8대 한 시간 run 넷에서 placement의 1.50~1.95 %가 이 경로를 탔습니다.
    - 그 가운데 swe 1,470~2,038건은 첫 토큰 중앙값이 7,190~8,921 ms였고, 52.0~73.6 %가 budget을 넘겼습니다.
    - 70B 4대에서는 0.0 %로 해가 없었습니다.
  - 고치는 플래그 `--fluidserve-prefill-resident-queue`는 v0.62에서 꺼져 있습니다.

**쌓인 몫(queued)**

- 처음 값(`fluidserve.go:3125`): `queued = prefillSteps(E, chunk) × t_pre(min(E, chunk))`이고 `E = effectivePrefill = max(pendingPrefill, arrivingPrefill)`입니다(`fluidserve.go:1303`).
- 이어서 interleave가 켜져 있으므로 `queued = queuedDrainMs(...)`로 바뀝니다(`fluidserve.go:3163`). `queuedDrainMs`(`3219-3263`)의 v0.62 경로는 다음과 같습니다.

```go
if f.pendingPrefill <= 0 { return fallback }                 // 3222: 관측 대기열 0 → 위의 E 값(= arriving 항, 늘리지 않음)
if p.cfg.prefillFullIteration { ... }                         // 3229: v0.62에서 false라 실행되지 않음
duty := p.prefillDutyOf(f.id)
if duty <= fsMinPrefillDuty { return fallback }               // 3251: 0.05 이하이면 늘리지 않은 값
pend := prefillSteps(pending, chunk) * perPend / duty         // 3254
arriving := prefillSteps(arriving, chunk) * t_pre(min(arriving, chunk))
return math.Max(pend, arriving)                               // 3262
```

정리하면 v0.62의 쌓인 몫은 다음 셋 중 하나입니다.

| 상황 | queued |
|---|---|
| 관측 대기열 0 | arriving 항(늘리지 않음) |
| 대기열 > 0, duty > 0.05 | max(관측 대기열의 prefill 시간 ÷ duty, arriving 항) |
| 대기열 > 0, duty ≤ 0.05 | max(관측 대기열, arriving)의 prefill 시간(늘리지 않음) |

### 1.5 arriving 항의 크기 (코드, 그리고 내 계산)

코드:

- `arrivingPrefill = duty × horizonMs / (t_pre(chunk) − c0) × chunk` (`fluidserve.go:1175-1187`)
- `horizonMs = 100 step × 그 인스턴스에서 잰 평균 step 시간` (`fluidserve.go:1298-1302`)
- duty는 엔진 시간 가운데 prefill에 쓴 비중입니다. (잰 step 시간 − decode 모델 예측)을 시간으로 가중해 EWMA로 냅니다(`fluidserve.go:1073-1093`).

내 계산: arriving이 chunk보다 크면 판정 3에 들어가는 arriving 시간은 다음과 같습니다.

- `duty × (100 step의 시간) × t_pre(chunk)/(t_pre(chunk) − c0)`
- 즉 **"prefill 비중 × horizon 길이"보다 조금 큰 값이 h에 비례해서** 들어갑니다.

---

## 2. "앞에 쌓인 prefill"은 무엇으로 구성되나 (사용자 이해와 대조)

`pendingPrefill`(`fluidserve.go:1226-1229`):

```go
f.pendingPrefill = max(0, st.NumUncomputedTokensAllWaitingPrefills +
    st.NumUncomputedTokensSchedulerRunningPrefills +
    view.cmsView.NumUncomputedTokensInflightDispatchPrefillRequests)
```

| 구성 | 어디서 오나 | 무엇을 세나 |
|---|---|---|
| ① 엔진 waiting queue | 엔진 보고. `status_collector.py:179-196`, `226-246` | vLLM `scheduler.waiting`의 요청마다 `num_tokens − (prefix cache에 있는 토큰)`. 조건은 `num_tokens − num_computed_tokens > 1`. **preemption된 요청이 여기 들어갑니다** |
| ② 엔진 running 중 prefill | 엔진 보고. `status_collector.py:254-312` | running 요청 중 `num_computed_tokens < num_prompt_tokens`인 것의 **남은** 토큰만(chunked prefill 진행 중) |
| ③ scheduler가 보냈지만 엔진 보고에 아직 없는 것 | scheduler local account. `scheduling_policy.go:403-405, 425`, `instance_status_local_account.go:177-226` | prompt 전체(`request.PromptNumTokens`). 엔진의 recent waiting 목록에 나타나면 빠집니다(`instance_status_local_account.go:63-72`). `EnableInstanceStatusLocalAccount` 기본 true |
| ④ **h 동안 도착할 prefill** | scheduler 계산. `fluidserve.go:1302-1303` | 위 ①+②+③과 **max**로 합쳐집니다 |

**판정**: 사용자가 적은 "scheduler가 dispatch했고 decode로 가지 않은 요청들의 prefill 합"은 ③과 ②에 가깝습니다. 세 가지가 **다릅니다**.

- ①은 scheduler의 기록이 아니라 엔진이 잰 값이고, preemption된 요청과 prefix cache 할인이 함께 들어갑니다.
- ②는 남은 부분만 셉니다.
- ④는 사용자 서술에 없습니다. 이미 놓인 작업이 아니라 앞으로 올 작업의 추정치입니다.

---

## 3. 질문: "preemption된 요청의 예상 prefill도 들어가나?"

### 답: 들어간다 (코드 사슬)

1. vLLM 0.12.1.dev0의 preemption은 KV를 비우고 계산된 토큰 수를 0으로 되돌린 뒤 waiting queue **맨 앞에** 넣습니다.
   - 근거 파일: `/home/nxclab/llumnix_reproduce/patches/vllm-sched/vendor-reference/sched/scheduler.py:755-777`. 엔진 이미지에서 떠 온 읽기 전용 사본이고, 버전은 `VLLM_VERSION.txt`에 있습니다.

   ```python
   self.kv_cache_manager.free(request)
   request.status = RequestStatus.PREEMPTED
   request.num_computed_tokens = 0          # 771
   self.waiting.prepend_request(request)    # 777
   ```

2. vLLM에서 `num_tokens`에는 생성한 출력 토큰이 들어갑니다(같은 파일 209-210행 주석: `num_tokens_with_spec = len(prompt_token_ids) + len(output_token_ids) + ...`). 그래서 preemption된 요청은 ① 수집 코드에서 **`prompt + 지금까지 생성한 출력 − 아직 cache에 남은 block`**으로 잡힙니다.
3. Llumnix Go 쪽에는 이 값을 덮어쓰는 경로가 있습니다(`instance_status_local_account.go:96-119`). 이 경로는 주석에 "preemption된 요청은 0으로 본다"고 명시합니다. 그러나 `EnableCacheAwareScheduling`일 때만 실행되고, 그 기본값은 false(`consts.go:187`)이며 배포 인자에도 없습니다. **v0.62에서는 엔진 값이 그대로 쓰입니다.**
4. 엔진은 FCFS로 동작합니다(lws 설정의 `SCHED_EXTRA_ARGS`가 비어 있어 vLLM 기본 정책). `FCFSRequestQueue.add_request`는 뒤에 붙이고 `prepend_request`는 앞에 붙입니다(`request_queue.py:83-99`). 따라서 preemption된 요청은 실제로 q보다 앞에서 처리되고, q의 첫 토큰 앞 작업으로 세는 것은 순서상 맞습니다.

### 조건과 빈틈 (1~3은 내 추론, 4~5는 코드)

1. **이미 일어난 preemption만 들어갑니다.** 상태 보고 간격은 500 ms(`--cms-pull-status-interval-ms 500`)이고, q가 기다리는 동안 새로 생길 preemption은 예측하지 않습니다. 그 역할은 판정 4·5(KV 쪽)에 맡겨진 구조입니다.
2. **prefix cache 할인이 과하게 잡힐 수 있습니다.** preemption 직후에는 비운 block이 아직 cache에 남아 hit로 계산됩니다. preemption은 메모리가 모자랄 때 일어나므로, 재계산 전에 그 block이 밀려나면 실제 재계산량이 보고값보다 큽니다.
3. **재계산 도중 일부가 빠집니다.** 다시 running이 된 요청은 prompt 부분을 넘어 출력 토큰을 재계산하는 동안 ② 조건(`num_computed_tokens < num_prompt_tokens`, `status_collector.py:268`)을 만족하지 않아 세어지지 않습니다. 짧은 구간입니다.
4. **max에 가려집니다.** 관측 대기열은 ÷duty로 늘린 뒤 arriving 항과 max를 취합니다(`fluidserve.go:3262`). arriving 항이 더 크면 preemption된 요청이 대기열에 더해져도 판정 3의 값은 바뀌지 않습니다.
5. FluidServe 자체 장부(registry)의 `waiting` 표시(queued 또는 preempted, exact-progress)는 판정 3에서 쓰이지 않습니다. KV 유출 계산(`expectedOutflow`, `fluidserve.go:1489-1494`)에서만 쓰입니다.

같은 `pendingPrefill`은 판정 4의 물리 stock 비교(`fluidserve.go:2393-2394`, `f.kvPhysical + pendingPrefill + raw > pool`)와 판정 1의 step 시간에도 들어갑니다. 그래서 preemption된 요청의 재계산량은 판정 1·3·4에 같은 값으로 들어갑니다. 이 부분은 서로 맞습니다.

---

## 4. 이 판정은 누구의 TTFT를 보나: q 자신만 본다 (사용자 이해와 **다름**)

### 코드

- `missesTtftDeadline`이 읽는 값은 `req.nowMs`, `req.arrivedMs`, `req.ttftSloMs`, `c.prefillMs`뿐입니다. 전부 q 자신과 후보 인스턴스에 대한 값입니다.
- v0.62에는 처리 중 요청의 남은 첫 토큰 여유를 보는 판정이 없습니다.
  - 그런 계산은 있습니다. 아직 prefill 중인 요청의 `slackLadderMs = ttftMs − 도착 후 경과`(`fluidserve_registry.go:921-926`). 이 값을 판정에 쓰는 `slackTests`는 `slackProtect`일 때만 호출되고(`fluidserve.go:2347-2357`), 기본값은 false입니다.
  - v0.62에서 실행되는 처리 중 요청 보호(`overIncumbents = meanAfter > tightestAllowance`, `fluidserve.go:2342-2345`)는 토큰 간격만 봅니다. prefill 중인 요청은 `allowanceMs = 토큰당 budget`(`fluidserve_registry.go:907-910`)으로만 들어가고, 그 요청의 첫 토큰 마감은 보지 않습니다.

### 이렇게 해도 되는 이유 (내 추론)

- vLLM이 FCFS이므로 q는 이미 기다리는 요청들 **뒤**에 붙습니다. q를 받아도 그 요청들의 prefill 순서는 밀리지 않습니다.
- q가 그 요청들에게 줄 수 있는 영향은 두 가지입니다.
  - q가 decode에 들어간 뒤의 step 시간 증가. 판정 1·2가 봅니다.
  - KV 압박으로 생기는 preemption. 판정 4·5가 봅니다.
- 그래서 처리 중 요청의 첫 토큰을 따로 보지 않는 설계는 엔진 정책이 FCFS라는 가정 위에서 성립합니다. **엔진을 priority/EDF로 바꾸면 이 가정이 깨집니다.**

---

## 5. 결정 흐름에서 판정 3이 하는 일 (코드, 그리고 내 추론)

### 코드

- 가능/불가 조건에 AND로 들어갑니다(`fluidserve.go:2409-2412`).
- 가능한 인스턴스가 없으면 정렬 1위(`best`)에 대해 `canWait`를 봅니다(`fluidserve.go:1793`, `3013-3044`).
  - 조건: `waited < TTFT − (prefillMs + 배치 지연 여유) − 재질의 간격`.
  - 배치 지연 여유의 표본은 음수가 0으로 잘리므로(`fluidserve_registry.go:791-797`) 여유는 0 이상입니다.
- 거절 판정 `missesOwnBudget`도 판정 3을 포함합니다(`fluidserve.go:2625`).

### 내 추론

1. `best`가 판정 3에 걸리면 `waited + prefillMs > TTFT`입니다. 그러면 `canWait`의 부등식은 항상 거짓이므로 **pend가 불가능하고 바로 거절**(`cannot_meet`)됩니다. waited는 시간이 지나면 커지기만 하므로 판정 3은 "기다려서 다시 묻는" 대상이 아닙니다.
2. **정렬(`sortCandidates`)은 `prefillMs`를 읽지 않습니다**(`fluidserve.go:2036-2085`). 가능한 인스턴스들 사이에서 첫 토큰 여유가 큰 곳을 고르지 않습니다.
   - 가능한 인스턴스가 하나도 없을 때 pend·거절 판정이 정렬 1위의 `prefillMs`를 읽는 문제는 EXP-117 §4(2026-09-10, 결정 로그 분석)가 이미 지적했습니다. 그 인스턴스의 prefill 대기열이 함대 최소의 1.66배였고, 그 인스턴스가 함대 최소였던 것은 거절의 17.5 %뿐이었습니다(`archive/.../EXP-117_overnight-findings.md:71-81`). 당시 기록이라 지금 비율은 다를 수 있습니다.

---

## 6. "첫 토큰 예측이 비관적"이라는 기록: 확인과 원인

### 6.1 기록 확인

- v0.6 명세 `project/versions/fluidserve-v0.6.md:38`: "첫 토큰을 넘긴 swe에서도 예측이 실제보다 1.3~1.5 s 길었다 … chat 거절률이 약 3점 높다(EXP-161: 11.3 → 14.5 %)."
- 1.3~1.5 s의 출처는 EXP-160 사전 확인입니다(`EXP-160_gate1.0-ttft-deadline.md:13-14`). EXP-159 판정선 1.0 run 2회의 결정 로그를 Llama-3.1-70B 4대, 한 시간 trace로 맞춘 분석입니다.
  - TTFT 안에 들어왔던 chat 3,758·3,429건도 그 순간 판정 3이 켜져 있었다면 불가였을 것으로 나왔습니다.
  - 주의: 이 수치는 "TTFT를 넘긴 swe" 집단의 값입니다. 모든 요청의 평균 오차가 아닙니다.

### 6.2 원인: 코드 주석에 남은 측정

이 측정들은 2026-09-09~10에 했습니다. 해당 코드는 2026-09-10 이후 바뀌지 않았고(`git blame`), v0.62도 같은 플래그 조합입니다. 따라서 식은 같습니다. 부하 조건은 당시 버전의 것입니다.

| 측정 | 출처 |
|---|---|
| chat 예측에서 자기 몫은 중앙값 10.8 ms(예측의 0.8 %). 예측의 99 %가 인스턴스 쪽 항(queued)이다. 오차는 **대기열이 0인 인스턴스에서 3.06~3.63배로 가장 크고**, 대기열 5만 토큰 이상에서는 1.17~1.24배다 | `fluidserve.go:3153-3161`, 8대 한 시간 run |
| 두 번의 상태 보고에서 모두 대기열이 0이었던 placement(29.6~46.2 %)에서 예측 평균 1,619~2,275 ms, 실측 399~574 ms. 원인은 arriving 항이다. 이 항은 앞으로 h 동안의 처리량이지 q 앞의 작업이 아니다. 보고 사이에 보낸 요청은 이미 ③에 들어 있다 | `fluidserve.go:3193-3202`, 한 시간 run 6개, 함대 모양 2종 |
| 관측 대기열을 ÷duty로 늘리는 것: 실측으로는 prefill 1 ms가 실제 시간 0.35~1.03 ms인데 1/duty는 3.0~3.6배로 잡는다. duty 0.05 바닥을 넘는 순간 예측이 5.4~7.9배 뛴다 | `fluidserve.go:3176-3191`, 같은 run |

### 6.3 고치면 어떻게 되었나 (EXP-118·120 기록, 2026-09-10, 8B 8대, 정적 도착률, 조건당 1회)

| 정적 도착률 210 req/s의 arm | 거절률 | admitted |
|---|---|---|
| 대조군 | 21.5 % | 90.0 |
| `--fluidserve-prefill-full-iteration`(대기열 식 수정) | 16.9 % | 72.3 |
| 위 수정 + resident-queue | 18.5 % | 73.3 |

- 기록된 해석(`EXP-118_first-token-estimate-corrections.md:155-160`)은 이렇습니다. KV가 이미 넘치는 상태(`obs_kv/cap_mem` p50 1.027)에서 **예측이 과대한 덕분에 생기는 거절이 유일한 admission 제동**이었습니다. 예측이 정확해지자 더 받아들였고 KV가 더 넘쳤습니다.
- 첫 토큰 마감을 가능/불가 판정에 넣어도 같은 예측을 읽으므로 대신하지 못했습니다(EXP-119, admitted 74.1. `EXP-120_memory-brake.md:14-15, 30-31`).
- 160 req/s 이하에서는 모든 arm이 admitted 99.5 이상이었습니다.

---

## 7. 내 판단 (사용자 질문과 연결)

### 7.1 preemption 포함 여부

- 방향은 맞습니다. FCFS에서 preemption된 요청은 q 앞이고, 들어가 있습니다.
- 더 큰 문제는 들어가야 할 것이 빠진 쪽이 아니라 **들어가지 말아야 할 arriving 항이 들어간 쪽**입니다.
  - FCFS에서 h 동안 새로 도착할 prompt는 q **뒤**에 붙으므로 q의 첫 토큰을 늦추지 않습니다.
  - 이것은 가이드가 판정 4에 대해 세운 원칙("아직 오지 않은 도착은 미리 세지 않는다")과도 어긋납니다.

### 7.2 질문 2(h 정보의 일관성)에 쓸 사실 (코드 식에서 내가 유도)

같은 arriving 항이 판정마다 h에 다르게 반응합니다.

- **판정 1**: `meanStepMs`에서 arriving 항이 step당 평균에 더하는 몫은 `(A/chunk)(t_pre − c0)/h = duty × step시간`입니다. **h와 무관합니다.**
- **판정 1**: 관측 대기열의 몫은 h가 클수록 작아집니다. 즉 더 너그러워집니다.
- **판정 3·pend**: arriving 항이 **h에 정비례해서** 커집니다. 즉 더 엄격해집니다.

h=100이라는 하나의 값이 판정 1에서는 너그러운 쪽으로, 판정 3에서는 엄격한 쪽으로 작용합니다. 가이드 224행이 h를 "prefill 간섭을 얼마나 너그럽게 보는가"로 설명하는데, 판정 3에서는 반대 방향입니다.

### 7.3 질문 3(h가 필요한가)과의 연결

- 판정 3에는 h가 필요 없습니다. `--fluidserve-prefill-full-iteration`을 켜면 arriving 항이 빠지고, 관측 대기열을 "chunk가 실린 iteration의 비용(t_pre + t_dec − c0)"으로 계산해 **판정 3이 h에서 자유로워집니다.**
- 코드 주석(`fluidserve.go:3211-3216`)은 arriving만 빼고 ÷duty를 남기면 4대 함대에서 예측 순서가 무너진다고 경고합니다(Spearman 0.95 → 0.29·0.55). 그래서 두 수정을 한 플래그로 묶어 두었습니다.

### 7.4 이 수정을 v0.62에서 다시 재 볼 가치가 있다 (제안)

- EXP-118 때 이 수정이 해로웠던 이유는 KV 판정이 넘침을 막지 못하던 버전이었기 때문입니다. v0.61·v0.62는 판정 4를 물리 stock 비교로 바꾸고 사용량 문턱 판정을 더해 KV 쪽 제동을 따로 갖췄습니다.
- 지금도 비관적 예측이 숨은 제동인지는 **모릅니다**.
- 위험:
  - 고친 예측의 합계 비가 0.50(8대)·0.84(4대)로 반대 방향으로 낮게 잡습니다(`fluidserve.go:3209-3210`). 첫 토큰 초과가 늘 수 있습니다.
  - admitted가 무너지는지를 반드시 봐야 합니다.
- 새 버전 후보이므로 판정 규칙을 먼저 적은 EXP 기록과 반복 측정이 필요합니다.

### 7.5 채점 규칙과의 관계 (근거: evidence.md:64-72, 판단은 내 것)

- ladder95에는 첫 토큰에 별도 조건이 없습니다. 첫 토큰이 늦어도 뒤 토큰이 budget보다 빠르면 흡수됩니다.
- 판정 3은 TTFT를 hard deadline으로 다루므로 채점보다 엄격합니다.
- 다만 판정선 1.0(`FS_GATE_UTIL=1.0`)은 인스턴스가 budget 속도까지 돌도록 허용하므로, 흡수할 decode 여유가 0에 가까운 경우를 전제한 보수적 근사로 볼 수 있습니다.
- 채점 규칙에서 바로 유도한 판정은 가능합니다. 예: `첫 토큰 지각 ≤ 0.05 × 기대 출력 × (TBT budget − meanAfter)`. 위험은 두 가지입니다.
  - 짧은 출력은 흡수가 안 되는데 출력 길이 분포의 꼬리가 길다.
  - 판정이 평가 지표에 묶여 지표에 맞춘 설계로 읽힐 수 있다.
- 비슷한 것이 이미 코드에 있지만 방향이 반대입니다. `arrivingLadderAllowance`(`fluidserve_forecast.go:297-306`, `--fluidserve-ladder-gate`, 기본 꺼짐)는 남은 TTFT 여유를 토큰 간격 허용치로 바꾸는 것이고, TTFT 지각을 허용하는 것은 아닙니다.

---

## 가이드 페이지(v0.61)와 코드의 차이 (판정 3 관련)

`project/guide/fluidserve-v0.61-guide.html` 기준입니다. 참고로 `fluidserve-v0.62-guide.html`은 지금 v0.61 파일과 바이트 단위로 같습니다(`cmp`로 확인). 아직 갱신되지 않은 사본입니다.

1. **"쌓인 몫" 식이 다릅니다.**
   - 가이드: "prefillSteps(effectivePrefill) × t_pre(min(effectivePrefill, chunk)), 그 사이 끼어드는 decode step 시간까지 넣어 늘림".
   - 코드: 1.4절 표의 세 가지 경우입니다.
     - 관측 대기열에만 **÷duty**를 적용합니다.
     - arriving 항은 늘리지 않습니다.
     - 둘을 **max**로 합칩니다.
   - "decode step 시간을 넣는" 식(t_pre + t_dec − c0)은 꺼져 있는 `prefill-full-iteration` 쪽입니다. 플래그 표의 "FS_PREFILL_INTERLEAVE: decode가 끼어드는 몫을 넣습니다"도 "÷ 측정한 prefill 비중(duty)"으로 고쳐야 합니다.
2. **판정 3에 h 동안 도착할 prefill이 들어간다는 점을 7절에 명시해야 합니다.** 지금은 용어표(effectivePrefill)와 472행에만 있습니다. 또 그것이 FCFS에서는 q 뒤에 붙을 작업이라는 점, 대기열이 0일 때 쌓인 몫 전체가 이 항이라는 점을 적어야 합니다.
3. **자기 몫에 κ가 빠졌습니다.** 코드는 `prefillSteps((P_q − hit) × κ)`이고 κ는 prefix 보정 계수입니다(기본 켜짐).
4. **prompt 전체가 prefix에 있으면 prefillMs = 0이 되어 대기열을 무시한다**는 결함이 빠져 있습니다(`fluidserve.go:3075-3095`). 8대 swe에서 52.0~73.6 %가 첫 토큰을 넘겼다는 코드 주석의 측정도 함께 적을 만합니다.
5. **"1.3~1.5 초 비관적(swe 기준)"에 조건을 붙여야 합니다.** "TTFT를 넘긴 swe에서, EXP-160 사전 확인(EXP-159 결정 로그 2회, 70B 4대)"입니다. 비관의 주된 원인(대기열 0에서 arriving 항, 3.06~3.63배)도 같이 적는 것이 맞습니다.
6. **예시 "chat … prefillMs 0.3 초"는 설명용이지만 오해를 부릅니다.** 대기열이 0인 인스턴스에서도 arriving 항 때문에 이보다 큰 값이 흔했습니다(2026-09 측정, 대기열 0인 placement 평균 1.6~2.3 s).
7. **판정 3은 q 자신의 TTFT만 본다**는 점, 처리 중 요청의 첫 토큰은 어느 판정도 보지 않고 엔진 FCFS에 기댄다는 점이 빠져 있습니다.
8. **pend 절에 빠진 점이 있습니다.** 1위 인스턴스가 판정 3에 걸리면 canWait가 항상 거짓이 되어 바로 거절됩니다. 여유가 0 이상이기 때문입니다.
9. **용어표의 pendingPrefill "받았지만 아직 계산되지 않은 prompt 토큰"이 부정확합니다.**
   - preemption된 요청의 **prompt + 이미 생성한 출력**(재계산분)이 prefix cache 할인 뒤 값으로 들어갑니다.
   - running 중인 요청은 남은 부분만 들어갑니다.
   - 보낸 뒤 아직 보고되지 않은 요청은 prompt 전체가 들어갑니다(cache-aware 꺼짐).
10. **`waited`의 기준 시각**(scheduler가 처음 본 시각)을 적어 두면 좋겠습니다.

코드 주석 쪽의 낡은 서술(가이드와 별개): `missesTtftDeadline` 머리말과 `fluidserve_deadline_test.go:44`의 "swe는 end-to-end라 빠진다"는 v0.62 구성(`25:decode:75`)에서는 틀린 서술입니다.

---

참고 파일:

- `/home/nxclab/tools/wt-exp177-dual/pkg/scheduler/policy/fluidserve.go`
- `/home/nxclab/tools/wt-exp177-dual/pkg/scheduler/policy/fluidserve_registry.go`
- `/home/nxclab/tools/wt-exp177-dual/pkg/cms/instance_status_local_account.go`
- `/home/nxclab/tools/wt-exp177-dual/python/llumnix/llumnix/status_collector/vllm_v1/status_collector.py`
  - 저장소 사본입니다. 의미 있는 마지막 변경이 2026-02-03으로 엔진 이미지(2026-03-06)보다 앞서서 같은 코드로 보았지만, 이미지 안의 사본과 직접 대조하지는 못했습니다.
- `/home/nxclab/llumnix_reproduce/patches/vllm-sched/vendor-reference/sched/scheduler.py`
- `/home/nxclab/llumnix_reproduce/patches/vllm-sched/vendor-reference/sched/request_queue.py`
- `/home/nxclab/llumnix_reproduce/archive/Agent_applications/agent_motivation_experiment/experiments/EXP-118_first-token-estimate-corrections.md`
- `/home/nxclab/llumnix_reproduce/archive/Agent_applications/agent_motivation_experiment/experiments/EXP-120_memory-brake.md`