# FluidServe v0.7-alpha 구현 검토 기록 (2026-12-07)

이 문서는 v0.7-alpha 1차 구현(브랜치 `v07-alpha`, 커밋 `f1bfed9`~`0cad66a`)을 네 가지 관점으로 나눈 검토자들이 낸 지적 30건을, 수정 담당이 코드에서 하나씩 확인한 결과다. 설계 명세는 연구 티켓 D3(`project/issues/D3_d-trajectory-judgment.md`), 버전 문서는 `project/versions/fluidserve-v0.7-alpha.md`다. 이 문서는 아직 커밋하지 않았다(본 세션이 검토한 뒤 커밋한다).

**여기 적힌 크기는 코드와 BLIS 소스를 읽어 낸 추정이며 측정값이 아니다.** 측정은 시뮬레이터 실험(SIM-10 이후, 사전 기록 후)에서 하고 수치는 `project/evidence.md`로 옮긴다.

## 0. 용어

| 용어 | 뜻 |
|---|---|
| 궤적(trajectory) | 한 인스턴스에서 지금 받아들인 요청들만 있다고 할 때(미래 도착 없음), step마다 기대 decode batch 크기·기대 KV·기대 step 시간이 어떻게 변하는지를 출력 길이 생존 확률로 가중해 계산한 것. `fluidserve_trajectory.go`의 `trajectory` |
| q | 지금 admission을 판정하는 새 요청 |
| 판정 A | prefill 간섭 판정. 이미 받은 요청 x마다, x가 decode를 시작한 step부터 prefill 구간 끝까지 prefill이 실린 step이 decode만 하는 step보다 더 걸리는 시간의 합 D_x가 x의 쌓인 여유 s_x 이하여야 한다 |
| 판정 B | decode 속도 판정. 요청마다 자기 기대 수명 동안의 평균 decode step 시간이 자기 명목 TBT(토큰당 시간 예산) 이하여야 한다 |
| 판정 C | q의 첫 토큰 시각이 q의 TTFT 예산 안에 드는지 |
| 판정 D | 궤적 위 기대 KV의 최댓값이 KV pool 안에 드는지 |
| stock 판정 | v0.62의 "지금 쥐고 있는 KV + 대기 prefill + q의 새 KV ≤ 물리 용량" 판정 |
| 규칙 ②b (`--fluidserve-traj-deadline first`, 기본값) | i번째 토큰의 마감 = 첫 토큰 시각 + i × TBT. 여유 s = 첫 토큰 시각 + j × TBT − 지금 (j는 지금까지 만든 토큰 수) |
| 규칙 ②a (`arrival`) | i번째 토큰의 마감 = 도착 시각 + TTFT + i × TBT |
| 늦은 요청 제외 | q 없이 지금 대기열만으로도 D_x > s_x인 요청은 무엇을 정하든 마감을 놓치므로 판정에서 빼는 규칙(D3 2절 0단계) |
| 대기열 구성원 | 궤적에서 아직 decode를 시작하지 않은 요청. 엔진이 보고한 대기 prefill 토큰 수를 이 구성원들에게 나눠 배치한다 |
| 익명 구성원 | 엔진 decode batch 가운데 스케줄러의 요청 기록(registry)이 어느 요청인지 알 수 없는 나머지를 한 덩어리로 넣은 구성원. 판정 대상이 아니다 |
| CMS local account | 스케줄러가 요청을 배치한 뒤 엔진 상태 보고에 그 요청이 나타날 때까지, 그 요청을 인스턴스의 대기 prefill과 decode 수치에 더해 두는 Llumnix CMS 클라이언트의 기능(`pkg/cms/instance_status_local_account.go`) |
| 그림자 모드 (`--fluidserve-traj-shadow`) | 새 판정과 routing 선택을 계산해 기록만 하고 결정은 v0.62가 하는 모드 |

## 1. 지적별 판정과 조치

판정: **CONFIRMED** = 코드에서 실제 경로로 재현되거나 확인됨, **REFUTED** = 반박됨, **DEFERRED** = 실제 문제이지만 사용자의 설계 결정이 필요하거나 이번 수정 범위 밖(2절에 필요한 결정을 적음). CONFIRMED 가운데 일부만 고친 것은 남은 부분을 2절에 적었다. 수정 커밋은 모두 `4dcfbcc`다.

| # | 관점 | 심각도 | 지적 | 판정 | 조치 / 커밋 |
|---|---|---|---|---|---|
| 1 | 상태 불일치 | blocker | `kvEngine`/`nEngine`이 prefill 대기열 전체를 포함해, 대기열 요청이 익명 decode 부하와 대기열 구성원으로 두 번 세어짐 | CONFIRMED | BLIS `sim/llumnixstatus/status.go`의 `updateWaiting`(대기 중인 모든 요청을 max_tokens>1이면 전체 num_tokens로 waiting-to-decode에 더함)과 `updateRunning`(chunked prefill 중인 요청도 전체 prompt로 running-to-decode에 더함)으로 확인. 궤적은 이제 running 수치만 읽고(`trajEngineView`), registry가 대기열에 두었지만 엔진 running 목록에 있는 요청(running prefill, 첫 토큰을 아직 못 본 요청)의 수와 prompt를 뺀다(`trajInputFor`). 시험 `TestTrajectoryInputReconcilesTheEngineView`, `TestTrajectoryEngineViewReadsOnlyTheRunningBatch` / `4dcfbcc` |
| 2 | 상태 불일치 | major | decode 중 요청의 여유가 수명 내내 크게 계산됨: `decodeStartMs`가 첫 토큰 시각이 아니라 감지한 결정 시각이고, `stepAtDispatch`가 오래된 상태 보고의 step 번호 | CONFIRMED | 코드로 확인(`fluidserve_registry.go` reconcile: `decodeStartMs = nowMs`, `stepAtDispatch = c.flux.stepID`). 두 필드는 v0.62의 decode 허용량 계산도 읽으므로 고치면 플래그 꺼진 경로가 바뀐다. 궤적 전용 추정값을 둘지, 2단계(gateway `/progress`)로 갈지 결정이 필요해 **DEFERRED**(2절 D-2) |
| 3 | 상태 불일치 | major | 규칙 ②b에서 배치했지만 아직 decode를 못 본 요청은 여유 0이라, 큰 prompt의 admission이 엔진 상태가 아니라 상태 보고 지연에 묶임 | CONFIRMED | 코드로 확인(`slackAtEntry`: queued && !started && first → 0). toy smoke에서 A 거절을 정한 요청의 절반 이상이 이 종류(5절). 설계 결정 필요 → **DEFERRED**(D-1). 남은 공간을 8,192로 계산하는 부분은 D-5. 관측 지표 `scheduler_fluidserve_traj_a_bind_total{kind}` 추가 / `4dcfbcc` |
| 4 | 상태 불일치 | major | q의 prefill 토큰이 v0.62의 보정된 charge(시간에서 유도한 0.25~4.0배 계수)인데 대기열은 엔진 토큰 수 | CONFIRMED | `prefillChargeFor`가 `raw × prefillFractionOf()`를 돌려주는 것을 확인. q의 토큰을 prompt − 예측 prefix hit의 정수 토큰(`prefillRaw` 올림, 최소 1)으로 바꿈. 시험 `TestTrajectoryArrivalTokensAreUncalibratedWholeTokens` / `4dcfbcc` |
| 5 | 상태 불일치 | minor | 대기열 순서와 preemption 처리가 vLLM V1과 두 곳에서 다르고, `--exact-progress` 없이도 켜짐 | CONFIRMED | (a) running prefill을 preemption된 요청보다 앞에 두도록 순서를 바꿈(running prefill → preempted → waiting → 배치 직후 요청). (d) `--exact-progress` 없이 궤적 경로(결정·그림자)를 켜면 기동 중 panic(`trajNeedsExactProgress`). (b) 여러 preempted 요청 사이 순서와 (c) recompute 양에서 prefix hit 빼기는 registry가 알 수 없어 **DEFERRED**(D-10) / `4dcfbcc` |
| 6 | 상태 불일치 | major | 대기열·엔진 입력을 실행하는 시험이나 smoke run이 없음. 그림자 일치는 정의상 성립 | CONFIRMED | `trajInputFor`를 BLIS 모양 상태(waiting, running prefill, preempted, local account의 배치 직후 요청)로 실행하는 시험 추가, smoke 드라이버를 waiting·running prefill을 보고하는 것으로 새로 씀(5절). BLIS 위 그림자 run과 BLIS 실제 상태 기록은 SIM 사전 기록이 필요해 **DEFERRED**(D-13) / `4dcfbcc` |
| 7 | 결함 | major | 기본 규칙에서 모든 대기열 요청의 여유가 0이라, 판정 A가 마지막 부분 chunk에 들어가지 않는 q를 모두 거절. 단위 시험은 대기열 요청을 여유 +Inf로 만들어 이것을 보지 못함 | CONFIRMED | 3과 같은 문제. 현재 동작을 고정하는 시험 `TestTrajectoryQueuedUnstartedRequestHasZeroSlackUnderRule2b`(2,192 토큰은 통과, 2,193 토큰은 A 거절, 규칙 ②a는 통과)를 추가해 규칙이 바뀌면 드러나게 함. 규칙 자체는 **DEFERRED**(D-1) / `4dcfbcc` |
| 8 | 결함 | minor | 캐시된 궤적의 suffix 합을 `D()`가 처음 호출될 때 채워서, 동시 결정이 같은 궤적을 읽으면 data race | CONFIRMED | suffix 합을 `buildTrajectory`와 `withArrival` 끝에서 미리 채우고(`finishSuffix`), `D()`는 쓰지 않음. 동시 판정 시험 `TestTrajectoryConcurrentJudgementsOnOneBase`를 `-race`로 실행해 경고 없음 / `4dcfbcc` |
| 9 | 결함 | minor | 마지막 step이 1토큰 미만의 소수이면 prefill 표가 0토큰으로 읽어 "예측 불가"로 거절 | CONFIRMED | `extraFor`가 토큰 수를 올림(최소 1)한 뒤 표를 읽음. q 토큰도 정수(4번). 같은 시험 / `4dcfbcc` |
| 10 | 결함 | note | 궤적 재생성 비용을 한 Schedule 호출이 전역 lock 안에서 부담 | CONFIRMED | `trajBaseOf`가 상태 보고 뒤 첫 결정에서 후보 인스턴스 전부의 궤적을 만드는 것을 확인. 시뮬레이터는 이 시간을 시뮬레이션 시간에 넣지 않음. 구조 변경이라 **DEFERRED**(D-11) |
| 11 | 결함 | note | 기동 줄에 궤적 플래그가 찍히지만 실측 arm 검증기(`set_scheduler_profiling.py`)가 확인하지 않음 | CONFIRMED | 본 저장소의 측정 경로 파일이라 이번 범위 밖. 실측 전 필수 → **DEFERRED**(D-12) |
| 12 | 설계 | major | 기본 모드가 인스턴스마다 admission을 하나씩으로 만듦: 마지막 대기열 요청은 여유 0이고 늦은 요청으로 빠지지도 않음 | CONFIRMED | 3·7과 같은 문제. 구현 보고의 우려 1("decode를 막 시작한 요청이 막는다")은 실제 경로와 다르다: decode 중인 요청이 여유 0이면 뒤에 prefill이 하나라도 있으면 늦은 요청으로 빠지므로, 막는 것은 거의 항상 대기열 요청이다. **DEFERRED**(D-1), 관측 지표는 3번과 같이 추가 |
| 13 | 설계 | major | 여유 과대 계산(2번)이 70B chat에서 최대 약 1 s로 chunk 하나의 간섭보다 큼 | CONFIRMED | 2번과 같음 → **DEFERRED**(D-2) |
| 14 | 설계 | major | CMS local account가 배치 직후 요청을 prefix 할인 없이 prompt 전체로 대기 prefill에 더해, decode 중 요청을 늦은 요청으로 잘못 빼고 C를 거절하게 함 | CONFIRMED | `addRequestLocalAccount`(cache-aware 기본 꺼짐)로 확인. 궤적은 이제 local account가 아직 엔진에서 찾지 못한 요청(`RequestLocalAccount.FoundInCMS == false`)을 registry가 기록한 prompt − 예측 hit으로 대기열 끝에 둔다. registry가 모르는 요청 몫만 local account 값으로 남긴다. stock 판정도 같은 대기량을 읽는다. 늦은 요청 제외가 과소 예측을 보호 상실로 바꾸는 일반 문제는 **DEFERRED**(D-3) / `4dcfbcc` |
| 15 | 설계 | major | 판정 D(기대 KV 최댓값 ≤ pool, 안전 계수 없음)가 실제 최댓값을 체계적으로 작게 봄 | CONFIRMED | 임의 경로에서 E[max KV] ≥ max E[KV]이므로 방향은 맞다. 기준을 분위수로 할지, 명시적 여유를 플래그로 둘지 결정 필요 → **DEFERRED**(D-4) |
| 16 | 설계 | minor | prefill 모드에서 B가 decode를 명목 TBT까지 허용하면 여유가 쌓이지 않아 A가 admission을 닫고, admission이 열림·닫힘을 반복할 것 | DEFERRED | 코드상 성립하는 설계의 귀결이며 결함은 아니다. 실험으로 확인할 질문 → D-13의 관측 항목 |
| 17 | 설계 | minor | D_x가 생존 확률로 가중되지 않아, 곧 끝날 요청도 남은 대기열 간섭 전체를 셈 | DEFERRED | D3 본문 그대로의 구현. 바꾸려면 D3 변경 → D-6 |
| 18 | 설계 | minor | 출력 길이 분포의 끝을 넘은 요청은 다음 step에 끝나는 것으로 모델링되어, 분포보다 긴 workload에서 B·D·판정선 항을 작게 셈 | CONFIRMED | `computeLife`가 j ≥ 마지막 격자점이면 1을 돌려주는 것을 확인. 꼬리 외삽 방식 결정 필요 → **DEFERRED**(D-7) |
| 19 | 설계 | note | 빈 인스턴스에서는 판정선 비용이 0이라 모든 클래스가 빈 인스턴스로 먼저 가서 클래스가 섞임. agentic 클래스는 prefix hit이 손실을 좌우 | DEFERRED | 코드 변경 없이 먼저 측정할 항목 → D-13 |
| 20 | 명세 충실성 | major | 기본 규칙 ②b와 "대기열 요청도 A에 넣는" 해석이 겹쳐 시작 전 대기열 요청이 q를 막음. registry가 늦게 감지한 요청(엔진은 prefill을 끝냈는데 j>0을 아직 못 본 요청)도 entry 0, 여유 0으로 막음 | CONFIRMED | 3·7·12와 같은 문제 → **DEFERRED**(D-1). 이번 수정으로 이런 요청이 엔진 running prefill이 0일 때 대기 토큰을 나눠 갖지 않고 entry 0에 놓이며 익명 부하로 두 번 세어지지 않게 되었지만, 여유 0이라 A를 막는 것은 그대로다 |
| 21 | 명세 충실성 | major | 늦은 요청 제외 때문에 대기열이 길수록 admission이 쉬워짐(대기열 길이에 대해 단조가 아님) | CONFIRMED | 구조상 성립(대기열이 길면 더 많은 요청이 제외되고, 모두 제외되면 A가 아무도 보호하지 않음). 설계 결정 필요 → **DEFERRED**(D-3) |
| 22 | 명세 충실성 | major | end-to-end routing 시험이 손실 정렬이 망가져도 통과 | CONFIRMED | 기존 시험은 v0.62 개수 정렬도 Y를 고르는 경우였다. 개수 정렬은 X(chat 셋, 곧 끝남), 손실은 Y(chat 둘, 남음)를 고르는 시험 `TestTrajectoryRoutingEndToEndLossAgainstCount` 추가(loss→Y, v062→X) / `4dcfbcc` |
| 23 | 명세 충실성 | major | all·none 모드, 규칙 ②a, C·D·stock·base 실패의 실패 쪽 판정을 결과로 확인하는 시험이 없음 | CONFIRMED | 손으로 계산한 시험 추가: all 모드 누적 검사(여유 100 ms 거절, 500 ms 통과), none 모드 허용량 상한, 규칙 ②a의 대기열 요청 여유 = 남은 TTFT − 첫 토큰까지 시간, C·D·stock 각각 유일한 거절, base 실패 표시, 공유 비율 0.5에서 D pool이 두 배가 되는 것. 확인 중 발견: none 모드에서 상한이 명목보다 낮아지는 것(음의 여유)은 decode 중 요청에게는 일어나지 않는다. 음의 여유는 대기열 간섭(0 이상)보다 작아 0단계에서 먼저 제외되기 때문이다 / `4dcfbcc` |
| 24 | 명세 충실성 | minor | 격자 반감 시험이 B를 경계 근처에 두지 않고, 고운 구간을 바꾸지 않음 | CONFIRMED | B의 비율과 D의 pool을 경계의 ±2 %에 두고 기본 격자, 굵은 간격 절반, 고운 구간 128 step의 세 격자에서 같은 판정임을 확인하는 시험 `TestTrajectoryGridNearTheBoundaries` 추가 / `4dcfbcc` |
| 25 | 명세 충실성 | minor | D_x가 요청 수명에서 끊기지 않는데 주석은 끊긴다고 씀 | CONFIRMED | 주석을 실제 동작(수명에서 끊지 않고 생존 가중도 없음, D3 본문 그대로)으로 고침. 동작 변경은 **DEFERRED**(D-6) / `4dcfbcc` |
| 26 | 명세 충실성 | minor | 그림자 routing 선택을 class pin·instance cap 전에 계산 | CONFIRMED | 그림자 선택을 두 필터 뒤의 후보 목록에서 하도록 분리(`trajShadowChoice`). 두 필터가 실행 가능 여부를 읽지 않는 것을 확인했으므로 결정 모드가 보는 목록과 같다 / `4dcfbcc` |
| 27 | 명세 충실성 | minor | registry가 늦게 감지한 요청이 대기열과 익명 decode 구성원으로 두 번 세어짐 | CONFIRMED | 1번 수정으로 해결(엔진 running 목록에 있는 대기열 구성원을 익명 몫에서 뺌) / `4dcfbcc` |
| 28 | 명세 충실성 | minor | D3 7절 2번이 요구한 그림자 관측(예측 step 시간·KV 대 실제)이 없음 | CONFIRMED | 상태 보고마다 첫 flux의 궤적을 보관했다가 다음 상태 보고에서, 그 사이 Δ step에 대한 예측 경과 시간 대 두 상태 timestamp 차이, step Δ의 예측 기대 KV 대 보고된 running KV를 누적 기록(`scheduler_fluidserve_traj_forecast_*`, 그 사이 배치가 없었는지 `clean` 표시). 첫 토큰 잔차에 섞인 감지 지연은 D-2 / `4dcfbcc` |
| 29 | 명세 충실성 | minor | routing 손실의 KV pool(물리 용량)과 판정 D의 pool(물리 용량 ÷ 공유 비율)이 다름 | CONFIRMED | 코드로 확인. 어느 pool이 D3의 뜻인지 결정 필요 → **DEFERRED**(D-8), 코드 변경 없음 |
| 30 | 명세 충실성 | note | 동점을 인스턴스 번호가 아니라 id 문자열 순서로 정하고, 같은 세션 규칙이 없음 | CONFIRMED | 끝 숫자만 다른 id는 숫자 순서로 비교(`trajIDLess`, "inst-2" < "inst-10"). 세션 규칙은 `SchedulingRequest`에 세션 id가 없어 **DEFERRED**(D-9) / `4dcfbcc` |

집계: CONFIRMED 27건(이 가운데 코드나 시험을 고친 것 16건: 1, 4, 5, 6, 7, 8, 9, 14, 22, 23, 24, 25, 26, 27, 28, 30. 이 중 5, 6, 14, 25, 30은 일부만 고침), CONFIRMED이지만 고치지 않고 결정으로 넘긴 것 11건(2, 3, 10, 11, 12, 13, 15, 18, 20, 21, 29), 판정 자체를 DEFERRED로 둔 것 3건(16, 17, 19), REFUTED 0건. 7번은 규칙은 그대로 두고 현재 동작을 고정하는 시험만 더했다.

## 2. 사용자 결정이 필요한 것 (DEFERRED)

| 번호 | 관련 지적 | 필요한 결정 |
|---|---|---|
| D-1 | 3, 7, 12, 20 (구현 보고 질문 1·2) | **규칙 ②b에서 시작 전 대기열 요청을 판정 A에 어떻게 넣을지.** 지금은 여유 0으로 넣어서, 인스턴스마다 마지막 대기열 요청의 마지막 부분 chunk에 들어가는 q만 통과한다(상태 보고 한 번에 chunk 경계를 넘는 admission 약 1건). 선택지: (a) D3 본문대로 decode 중 요청만 A에 넣는다(대기 중 요청은 첫 토큰 직후 q의 chunk에 한 번 밀릴 수 있음을 받아들인다). (b) 다음 토큰 기준 여유 TBT − 그 step의 시간을 쓴다. (c) q의 chunk가 그 요청의 처음 k 토큰 안에 떨어질 때만 센다. (d) 엔진의 대기 prefill에 더는 포함되지 않는 대기열 요청은 시작한 것으로 본다. D-2와 방향이 반대인 오차라서 하나만 고치면 결정이 다른 쪽으로 치우친다. 둘을 같이 정해야 한다 |
| D-2 | 2, 13, 28 일부 | **1단계 여유 추정을 어떻게 할지.** `decodeStartMs`를 감지 시각에서 j × 측정 step 시간만큼 앞당길지(또는 마지막으로 decode 전이었던 상태 보고 시각을 쓸지), `stepAtDispatch`를 상태 timestamp와 step 속도로 외삽할지, 아니면 바로 2단계(gateway `/progress`, BLIS에 progress 사건 추가)로 갈지. 두 필드는 v0.62 decode 허용량 계산도 읽으므로, 1단계에서 고치려면 궤적 전용 필드를 새로 둬야 플래그 꺼진 경로가 유지된다. 그대로 두면 오차는 허용하는 방향이며 SIM 실험 기록에 명시해야 한다 |
| D-3 | 14 나머지, 21 (구현 보고 질문 3) | **늦은 요청 제외의 형태.** 지금은 제외된 요청이 모든 판정에서 빠져서 (가) 경계에서 결정이 불연속이고 (나) 대기열이 길수록 admission이 쉬워지며 (다) prefill 과소 예측이 보호 상실로 이어진다. 선택지: 제외된 요청도 B에는 남긴다 / q가 제외된 요청에 더하는 간섭에 상한을 둔다 / 그 간섭을 routing 손실에 넣는다 / 지금대로 둔다 |
| D-4 | 15 (구현 보고 질문 7 일부) | **판정 D의 기준.** 기대값 최댓값 그대로 / 구성원별 Bernoulli 분산으로 만든 분위수 / 명시적 여유(예: v0.62의 0.95)를 플래그로. 그리고 대기열 요청의 KV를 decode 시작부터가 아니라 첫 prefill chunk부터 셀지 |
| D-5 | 3 (iii) (구현 보고 질문 7) | **chunk 크기를 8,192 − 기대 decode 수로 할지.** 판정 A의 통과·거절 경계가 바로 마지막 부분 chunk의 남은 공간이라 이 차이가 결정에 직접 들어간다 |
| D-6 | 17, 25 | **D_x를 요청의 수명에서 끊거나 생존 확률로 가중할지.** D3 본문을 바꾸는 결정 |
| D-7 | 18 | **출력 길이 분포 끝 너머를 어떻게 다룰지**(기하 꼬리 외삽 등). 그리고 run 중 실제 출력 길이와 프로파일의 차이를 기록할지 |
| D-8 | 29 | **routing 손실의 KV pool 정의.** 물리 새 블록 ÷ 물리 pool(지금)과, D와 같은 논리 pool 가운데 무엇을 D3의 정의로 할지 |
| D-9 | 30 | **같은 세션 동점 규칙.** `SchedulingRequest`에 세션 id를 더할지(gateway 변경), 동점 규칙에서 뺄지 |
| D-10 | 5 (b)(c) | preemption된 요청이 여럿일 때 순서(vLLM은 최근 것 먼저)와, recompute 양에서 prefix cache에 남은 부분을 빼는 것. registry가 알 수 없으므로 2단계 보고에 넣을지 |
| D-11 | 10 | 궤적 생성을 상태 수신 시점(결정 경로 밖)으로 옮기거나 인스턴스별로 병렬화할지. 최소한 SIM 실험에서 arm마다 `decide_ns`를 기록할지 |
| D-12 | 11 | 실측 전에 `ms_dev/scripts/set_scheduler_profiling.py`의 플래그–토큰 표에 `trajectory`, `trajshadow`, `trajslack`, `trajdeadline`, `trajrouting`을 더할 것(본 저장소, 실험이 돌지 않을 때) |
| D-13 | 6 나머지, 16, 19 | **BLIS 위 그림자 run을 SIM 번호로 사전 기록할지와 그 관측 항목.** BLIS가 아는 요청별 실제 상태(만든 토큰 수, 첫 토큰 시각, 대기열 위치, preemption 여부)를 정책 쪽 추정과 나란히 기록하려면 BLIS 변경이 필요하고, 그것은 다른 세션이 쓰는 `/home/nxclab/blis`가 아닌 별도 worktree에서 해야 한다. 관측 항목: A를 정한 요청의 종류(이미 추가), 예측 대 실제 step 시간·KV(이미 추가), 인스턴스별 열림·닫힘 전환 빈도, 클래스 구성 변화, prompt 크기 구간별 admission |

구현 보고에서 넘어온 결정(이번 검토 지적과 겹치지 않는 것): 질문 4(q 없이도 B가 실패하는 요청을 늦은 요청처럼 다룰지), 질문 5(대기/거절 경로도 궤적의 첫 토큰 추정을 쓸지), 질문 6(routing 손실 (나) 항의 KV 기준)은 그대로 남아 있다.

## 3. 스케줄러가 추론하는 상태와 엔진의 실제 상태가 다를 수 있는 곳

"방향"은 그 오차가 admission을 더 허용하는 쪽(허용)인지 더 막는 쪽(보수)인지다. "BLIS"는 BLIS 시뮬레이터에서 같은 불일치가 재현되는지다(BLIS는 Llumnix 상태 수집기를 필드 단위로 따라 하고, 상태를 40 ms마다 쓰며, 스케줄러는 500 ms마다 읽는다).

| # | 스케줄러가 추론하는 값 | 엔진 실제와 어떻게 다를 수 있나 | 영향받는 판정 | 크기와 방향 (코드 읽기 추정) | BLIS | 이번 조치 |
|---|---|---|---|---|---|---|
| S1 | 엔진 decode batch(수, KV) | waiting-to-decode 필드는 대기 중 요청 전부, running 필드는 chunked prefill 중 요청을 전체 prompt로 포함 | B, D, step 시간 전체, 손실 | 대기 prefill이 있는 모든 상태에서 대기열 토큰만큼 KV 과대(지적 1의 예: pool의 약 36 %). 보수 | 재현 | 고침(S1은 해소) |
| S2 | 대기 prefill 양 | CMS local account가 배치 직후 요청을 prefix 할인 없이 전체 prompt로 더함 | A, 늦은 요청 제외, C, stock | 긴 cached prefix를 가진 agentic turn 하나에 수 chunk. 늦은 요청 제외로는 허용, C로는 보수 | 재현(simhost가 local account를 그대로 씀) | 고침. 남는 오차는 S12 |
| S3 | 요청별 토큰 수 j (= step 증가 − ceil(prompt/chunk) − 대기 step) | `stepAtDispatch`가 최대 약 540 ms 오래된 step 번호라 도착 전 step을 진행으로 셈(+), prefix hit으로 실제 prefill step이 적으면 덜 셈(−), 대기 step을 상태 보고 단위로 나눠 셈(±) | A·늦은 요청 제외의 여유, 생존 확률 조건 S(j), KV | 30~50 ms step에서 +10~18 토큰까지. 대체로 허용. swe처럼 hit이 큰 요청은 반대 방향과 상쇄 | 재현 | D-2 |
| S4 | 첫 토큰 시각 `decodeStartMs` | j>0을 처음 본 결정 시각. 실제 첫 토큰보다 상태 쓰기 간격 + 읽기 간격 + 다음 결정까지 늦고, 그 시점 j는 이미 여러 토큰 | 규칙 ②b 여유(A, 늦은 요청 제외) | 수명 내내 최대 약 0.5 s 이상 여유 과대, S3과 더하면 70B chat에서 약 1 s. 허용 | 재현 | D-2 |
| S5 | 요청이 decode 중인지 대기열에 있는지 | j>0을 볼 때까지 대기열로 분류. 엔진은 이미 prefill을 끝냈을 수 있음 | 규칙 ②b에서 여유 0 → A | 배치마다 상태 보고 한 번(0.5~1 s) 동안 인스턴스가 마지막 chunk 남은 공간보다 큰 q를 거절. 보수 | 재현 | D-1. 이런 요청이 대기 토큰을 나눠 갖지 않고 익명 부하로 두 번 세어지지 않게만 고침 |
| S6 | preemption | waiting 목록 재등장과 KV 감소로만 보임. 여럿이면 엔진은 최근 것부터 처리하는데 스케줄러는 배치 순서. recompute 양에서 prefix cache에 남은 부분을 모름 | 대기열 위치 → 뒤 요청들의 A, C | 뒤 요청들의 entry가 수 chunk 이동할 수 있음. 방향 일정하지 않음 | 재현(recompute preemption, prefix cache) | 순서 일부 고침(running prefill 먼저). 나머지 D-10 |
| S7 | step당 prefill 토큰 | 모델은 8,192, 엔진은 8,192 − decode 수 | A의 경계(남은 공간), C | decode 200개면 prefill 구간 약 2.5 % 짧게 봄. 허용 | 재현 | D-5 |
| S8 | prefill step 시간 | 표는 빈 엔진에서 첫 chunk로 잰 값이라 긴 prompt의 뒤 chunk attention 비용과 여러 요청이 한 step을 나눠 쓰는 경우가 없음 | A, C, 손실 (가) | 긴 prompt에서 과소 예측. 허용(늦은 요청 제외와 겹치면 보호 상실, D-3) | BLIS step 시간 모델이 같은 표를 쓰는지는 이번에 확인하지 않음 | 없음 |
| S9 | 인스턴스별 보정 corr | v0.62의 h-step 평균 예측을 기준으로 학습. 궤적 예측의 오차가 아님 | 모든 step 시간 | 크기 미상. 이번에 궤적 자체의 예측 오차 지표를 추가 | 재현 | 관측 추가(`traj_forecast_*`) |
| S10 | 출력 길이 분포 | 정적 프로파일. 분포 끝 너머는 다음 step에 끝나는 것으로 처리 | B, D, 판정선 항 | workload 출력이 더 길면 과소(허용), 짧으면 과대(보수) | trace의 실제 길이를 쓰므로 프로파일과 다르면 재현 | D-7 |
| S11 | D의 pool 환산(물리 ÷ 공유 비율) | 지금의 공유 비율이 앞으로도 같다고 가정 | D | 공유가 줄면 허용 | 재현 | 없음 |
| S12 | 예측 prefix hit | prefix 인덱스가 엔진의 cache eviction을 모름 | q 토큰, 배치 직후 요청 토큰, 손실 | eviction이 잦으면 prefill 과소. 허용 | BLIS cache eviction이 있으면 재현 | 없음(기존 결함) |
| S13 | 다른 주체가 넣은 작업 | 엔진 대기열의 그런 몫이 비례 배분에 섞이고, running 중인 것은 익명 구성원 | A, B, D | 이 스케줄러만 배치하는 구성에서는 0 | 해당 없음 | 익명 구성원 계산을 S1에 맞게 고침 |
| S14 | 완료 시각 | `/complete`가 마지막 토큰보다 수 ms 늦음 | 거주 요청 목록 | 작음. 보수 | simhost가 완료 시점에 보냄 | 없음 |
| S15 | 상태 신선도 | 결정이 읽는 상태는 최대 읽기 간격(500 ms) + 쓰기 간격만큼 오래됨 | 전부 | 그 사이 진행분이 보이지 않음 | 재현 | 없음 |
| S16 | 첫 토큰 잔차 표본 | 감지 지연(S4)이 실제 첫 토큰 시간에 섞임 | C의 배치 지연 보정 | 보정이 커짐. 보수 | 재현 | D-2와 같이 결정 |
| S17 | q의 prefill 토큰 단위 | v0.62 보정 계수(0.25~4.0)를 q에만 곱했었음 | A, C, 손실 (가) | 최대 4배 과대·과소 | 재현 | 고침 |

## 4. 시험

| 항목 | 결과 |
|---|---|
| `go vet ./pkg/scheduler/policy/ ./cmd/simhost/ ./cmd/config/` | 출력 없음(통과) |
| `go test ./pkg/scheduler/policy/ ./cmd/simhost/ -count=1` | `ok llumnix/pkg/scheduler/policy 16.8s`(하위 시험 포함 PASS 355, FAIL 0), `ok llumnix/cmd/simhost 8.5s` |
| `go test -race -run TestTrajectory ./pkg/scheduler/policy/` | PASS 23, data race 경고 없음 |

추가한 시험(`pkg/scheduler/policy/fluidserve_trajectory_review_test.go`): `TestTrajectoryInputReconcilesTheEngineView`, `TestTrajectoryEngineViewReadsOnlyTheRunningBatch`, `TestTrajectoryArrivalTokensAreUncalibratedWholeTokens`, `TestTrajectoryConcurrentJudgementsOnOneBase`, `TestTrajectoryQueuedUnstartedRequestHasZeroSlackUnderRule2b`(현재 동작 고정), `TestTrajectoryModeAllCumulativeCheck`, `TestTrajectoryModeNoneAllowanceCap`, `TestTrajectoryArrivalSlackOfAQueuedRequest`, `TestTrajectoryEachJudgmentCanRefuseAlone`, `TestTrajectoryGridNearTheBoundaries`, `TestTrajectoryRoutingEndToEndLossAgainstCount`, `TestTrajectoryNeedsExactProgress`, `TestTrajectoryTiesFollowInstanceNumber`, `TestTrajectoryForecastRecordPerStatus`. 기존 (f) 시험은 바뀐 함수 형태(`trajJudgeCandidates`가 값을 돌려주지 않고 `trajShadowChoice`가 선택을 돌려줌)에 맞게 한 줄 고쳤다.

## 5. Smoke run (기능 확인이며 실험이 아님)

구현 담당의 smoke와 다른 드라이버를 새로 썼다(`/tmp/claude-3092/-home-nxclab-llumnix-reproduce/b0b225f9-4bb9-5e09-b1e7-0448acfb4194/scratchpad/smoke/driver.py`). 이 toy 엔진은 대기열, decode와 8,192 토큰 예산을 나눠 쓰는 chunked prefill, Llumnix 상태 수집기 모양의 waiting·running prefill 필드를 보고한다. step은 부하와 관계없이 40 ms로 고정이다. 70B 프로파일(`deploy/profiling/llama31-70b-b200-tp2`), 인스턴스 2대, 30초, 60 ms마다 chat·deep research·swe가 번갈아 도착한다. 구현 보고의 smoke 수치와는 드라이버가 달라 비교할 수 없다.

| arm (`cmd/simhost/testdata/*.args`) | 바이너리 | wait | route | reject | 결정 기록 md5 |
|---|---|---|---|---|---|
| `fluidserve_v061` (v0.62) | r1 | 389 | 60 | 356 | `04b00687267998375c989cbef1bd0ccd` |
| `fluidserve_v061` (v0.62) | r2 | 389 | 60 | 356 | `04b00687267998375c989cbef1bd0ccd` |
| `fluidserve_v07a_shadow` | r1 | 389 | 60 | 356 | `04b00687267998375c989cbef1bd0ccd` |
| `fluidserve_v07a_shadow` | r2 | 389 | 60 | 356 | `04b00687267998375c989cbef1bd0ccd` |
| `fluidserve_v07a` (궤적 결정) | r1 | 270 | 74 | 342 | `4400e64ceb2dc905c25c795d0f838d3c` |
| `fluidserve_v07a` (궤적 결정) | r2 | 219 | 81 | 335 | `dade1d1676f1cd1d3325b8d95d16f165` |

- 플래그를 끈 v0.62 arm과 그림자 arm은 수정 전후 바이너리에서 결정 기록이 바이트 단위로 같다. 플래그 꺼진 경로가 바뀌지 않았다는 확인이다.
- 궤적 결정 arm은 수정으로 결정이 바뀌었다. 이 엔진에서는 waiting·running prefill 필드가 실제로 채워지므로, 1번(두 번 세기)과 14번(local account 전체 prompt) 수정이 결정에 들어간 결과다. 어느 쪽이 나은지는 이 toy로 판단하지 않는다.
- toy에서 본 관측 지표(측정값 아님, 이 toy의 고정 40 ms step 때문에 생긴 값이 섞임): 판정 A를 정한 요청의 종류가 궤적 결정 arm에서 decoding 86건, queued_unstarted 117건, 그림자 arm에서 decoding 26건, queued_unstarted 55건이었다. 익명 구성원 수는 두 인스턴스 모두 0이었다. 예측 경과 시간이 관측보다 훨씬 컸는데, toy가 prefill step도 40 ms로 처리하기 때문이며 모델 검증이 아니다.

## 6. 바이너리

| 바이너리 | md5 | 빌드한 커밋 |
|---|---|---|
| `/home/nxclab/tools/staging/simhost-v07a-r1` | `fb57025c1ce7d52eea1c0f5f1e6c2ff6` | `0cad66a` (1차 구현) |
| `/home/nxclab/tools/staging/simhost-v07a-r2` | `2a95ee20180b53b8e3ca486b6f7e7b3f` | `4dcfbcc` (이 검토의 수정. 같은 커밋에서 다시 빌드해 md5가 같은 것을 확인) |

브랜치 `v07-alpha`(worktree `/home/nxclab/tools/wt-v07a`), push하지 않음. GPU와 클러스터는 쓰지 않았다(모든 셸에서 `CUDA_VISIBLE_DEVICES=""`).

## 7. 새 관측 지표 (`scheduler_fluidserve_traj_*`)

| 지표 | 뜻 |
|---|---|
| `a_bind_total{kind, tier}` | 판정 A가 거절한 후보마다, 거절을 정한 요청의 종류(decoding / queued_unstarted / preempted) |
| `forecast_samples_total`, `forecast_steps_total`, `forecast_predicted_ms_total`, `forecast_observed_ms_total`, `forecast_predicted_kv_total`, `forecast_observed_kv_total` {instance, clean} | 연속한 두 상태 보고 사이 Δ step에 대해, 앞 상태에서 만든 궤적의 예측 경과 시간과 두 상태 timestamp 차이, step Δ의 예측 기대 KV와 뒤 상태의 running KV. 합계이므로 평균은 합 ÷ samples. clean=true는 그 사이 그 인스턴스에 배치가 없던 구간이며, 그 경우 차이가 궤적 자체의 예측 오차다 |

## 8. 이후 처리 (2026-12-08)

사용자 결정: 기본 규칙을 도착 기준(②a)으로(D-1), 늦은 요청은 판정 A에서만 빼고 판정 B에는 남김(D-3). 구현 `e886603`, 바이너리 `simhost-v07a-r3` md5 `cafd1c6459c202ed0472a5bac882780d`.
진행 정보 추정(D-2)은 추정을 보정하지 않고 gateway의 정확한 보고로 바꾸는 방향으로 검토한다(사용자: 보정은 번거롭고 정확하지 않다).
나머지 항목은 연구 티켓(우려)으로 옮겨 시뮬레이터 실험으로 하나씩 해결한다(사용자 지시). 이 문서의 "D-n"은 검토 항목 번호이고 연구 티켓의 결정 티켓 D1·D2와 다르다.

| 검토 항목 | 연구 티켓 |
|---|---|
| D-1 | C3 |
| D-2 | C4 |
| D-3 | C5 |
| D-4 | C6 |
| D-5 | C7 |
| D-6 | C8 |
| D-7 | C9 |
| D-8 | C10 |
| D-9 | C11 |
| D-10 | C12 |
| D-11 | C13 |
| D-12 | C14 |
| D-13 | X2 |
| 지적 16 | C15 |
| 지적 19 | C16 |
| 구현 보고 질문 5 | C17 |
