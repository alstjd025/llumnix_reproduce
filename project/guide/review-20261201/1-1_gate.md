# 질문 1-1 보고: 판정 1 (토큰 간격 판정, gate)

코드 기준은 `/home/nxclab/tools/wt-exp177-dual`, 커밋 `4983f00`(v0.62)입니다. v0.62 커밋이 바꾼 파일은 `fluidserve_price.go`와 그 테스트 둘뿐입니다(`git diff --stat HEAD~1`). 그래서 판정 1의 경로는 v0.6, v0.61과 같습니다. 행 번호는 따로 적지 않으면 `pkg/scheduler/policy/fluidserve.go`입니다.

## 0. 요약: 사용자의 이해와 코드 비교

| 사용자 이해 | 판정 | 무엇이 맞는가 |
|---|---|---|
| 가장 작은 명목 TBT budget을 지키는지 본다 | **맞다. 다만 빠진 것이 둘 있다** | 판정선은 `min(q 자신의 budget, 인스턴스의 최소 명목 budget) × 1.0`입니다. ① q 자신의 budget도 min에 들어갑니다. ② "인스턴스의 요청"에는 남은 허용치가 빈 인스턴스의 step 시간보다 작아진 요청이 빠집니다. 반대로 아직 prefill 중인 요청과 엔진 waiting 대기열에 있는 요청(preempted 포함)은 들어갑니다 |
| q를 넣은 뒤 인스턴스의 TBT를 예측한다 | **맞다** | `meanAfter`는 q를 넣은 상태로 계산합니다. 요청 수 n+1, KV에 q의 prompt + min(h, E[L])을 더하고, prefill 대기량에 q의 prompt를 더합니다 |
| h step에 대해 예측한다 | **절반만 맞다** | 100 step "평균"의 형태를 갖춘 것은 **prefill이 섞이는 step의 비율뿐**입니다. decode step 시간은 **100 step 끝 시점의 KV 한 값**과 **지금 요청 수 + 1**로 한 번만 계산해서 100 step 전부에 씁니다 |
| prefill interference도 예측한다 | **맞다. 다만 방식이 다르다** | step마다 지연을 예측하는 것이 아닙니다. 100 step 가운데 chunk를 싣는 step의 비율 s_p/h로 **평균에 섞습니다**. 측정한 prefill duty에서 나오는 몫은 h가 약분되어 h와 무관해집니다(아래 4절) |
| (질문) h step 안에 끝날 요청이 반영되나 | **KV는 반영된다. 요청 수는 반영되지 않는다** | KV는 끝날 확률 × 그 요청의 KV를 빼고, 거기서 1.65σ를 다시 덜어 낸 하한으로 반영됩니다. 요청 수 n에서는 빼지 않습니다. 빠지는 시점도 모델링하지 않습니다(100 step 끝 값 하나를 처음부터 씁니다) |

---

## 1. 판정식 (코드)

```go
// fluidserve.go:2333-2340
gate := req.nominalMs
if !p.cfg.ownBudgetGate {
    if inst := f.gateAllowance * p.cfg.gateSlack; inst < gate { gate = inst }
}
c.gateAfter = gate * p.gateUtil()
unpredictable := math.IsInf(c.meanAfter, 0)
overGate := c.meanAfter > c.gateAfter
```

v0.62에서 쓰이는 값은 다음과 같습니다.
- `ownBudgetGate=false`: arm 값이고 컴파일 기본값도 같습니다(`cmd/config/config.go:866`).
- `gateSlack=1.0`: arm이 설정하지 않으므로 컴파일 기본값입니다(`config.go:964`).
- `gateUtil=1.0`: `FS_GATE_UTIL=1.0`입니다. 컴파일 기본값은 0.9입니다(`config.go:543`).
- `slackProtect=false`(`config.go:528`)이므로 `overGate`를 지속 step으로 바꾸는 분기(2347-2357)는 **v0.62에서 실행되지 않습니다.**

**코드상 v0.62의 판정 1**: `meanAfter ≤ min(B_q, B_min)`. 다섯 조건의 AND에 들어갑니다(2411: `c.feasible = !unpredictable && !overGate && !overIncumbents && !overMemory && !overDeadline`). 메모리 예측이 무한대가 되면(prefill 표 조회 실패) `unpredictable`로 그 인스턴스를 받지 않습니다.

**B_min = `f.gateAllowance`가 어느 요청에서 나오는가** (`buildFlux`, 1312-1333):
```go
floor := p.capacity.floorStepMs(f.id)            // corr × c0 (fluidserve_capacity.go:607-611)
for i := range f.live {
    if f.live[i].allowanceMs < floor { f.live[i].unachievable = true; ...; continue }
    if f.live[i].nominalMs > 0 && f.live[i].nominalMs < f.gateAllowance { f.gateAllowance = f.live[i].nominalMs ... }
```
- `f.live`는 scheduler registry의 기록이고 `reconcile`(`fluidserve_registry.go:609-750`)이 돌려줍니다. **waiting 요청을 거르지 않습니다.** 그래서 dispatch만 되고 아직 prefill 중인 요청이 들어갑니다. 이 요청의 허용치는 그 클래스의 토큰당 budget과 같습니다(`fluidserve_registry.go:909` `allowance = spec.perTokMs`). 엔진 waiting 대기열에 있는 요청(preempted 포함)도 들어갑니다.
- 처리 중 요청이 하나도 없으면 `gateAllowance=+Inf`이고 판정선은 q 자신의 budget이 됩니다.
- v0.62 budget은 chat 50, deepresearch 100, swe 75(decode 형태, `25:decode:75`)입니다(`set_scheduler_profiling.py:224-243`).

## 2. `meanAfter`의 정의

```go
// fluidserve.go:2217-2219, 2249
newPending := f.effectivePrefill + c.prefillCharge
newN := f.nDecode + 1
newKv := f.proj + cost
c.meanAfter = p.capacity.meanStepMs(f.id, newKv, newN, newPending, f.chunk, p.paceHorizonSteps())
```
```go
// fluidserve_capacity.go:401-425
dec := m.decodeStepLocked(kvTokens, nDecode)       // c0 + cKv·kv + cN·n  (:340)
sp := prefillSteps(pendingPrefill, chunk)           // pending ≤ chunk → 1, 아니면 pending/chunk (:382-391)
if sp > k { sp = k }
if sp <= 0 { return dec * corr }
pre := m.prefillStepMs(math.Min(pendingPrefill, chunk))
return corr * ((k-sp)*dec + sp*(pre+dec-c0)) / k
```

입력은 다음과 같습니다(v0.62 값).

| 입력 | 정의 (코드) | 뜻 |
|---|---|---|
| `k` | `paceHorizonSteps()`: `paceHorizon=0`(`config.go:553`)이므로 `horizonSteps=100`(`consts.go:236`) | 평균을 내는 step 수 |
| `newKv = f.proj + cost` | `f.proj = kvLogical + inflow + arrivals − outflow`(1415), 0 아래로는 내려가지 않음(1417) | **100 step 뒤의 KV 예측(끝 시점 값) + q의 청구** |
| `inflow` | `f.nDecode * horizonSteps`(1351). `oracleFlux=false`(`config.go:641`), `kvSlopeProjection=false`(`:951`), `enableFlux=true`(`:854`) | decode 중인 요청 전부가 100 step 동안 한 토큰씩 자란다고 봅니다. 남은 길이로 자르지 않습니다 |
| `arrivals` | `arrivalsPerHorizon`: `arrivalHorizons=0`(`config.go:923`)이면 0을 돌려줌(3295-3297) | **앞으로 올 요청의 KV는 넣지 않습니다** |
| `outflow` | `expectedOutflow`(1487-1515), 3절 | h 안에 끝날 요청이 풀어 줄 KV의 하한 |
| `cost` | `promptTokens + min(h, expectedToks)`(2155-2171). `chargePromptOnly`는 기본값 false | q의 prompt는 prefix 할인 없이 전부 셉니다(2214의 주석: 지연 모델이 logical KV로 맞춰져 있기 때문). 출력은 최대 100입니다 |
| `newN = f.nDecode + 1` | `decodeBatchOf`(823-838): 엔진의 decode 상태 요청 수(running·waiting-to-decode·loading) + 보냈지만 아직 엔진 보고에 없는 decode 요청 | **지금** 요청 수 + q |
| `newPending` | 4절 | 앞으로 100 step 동안의 prefill 양 + q의 prompt 가운데 계산할 부분 |
| `corr` | `corrLocked(f.id)`. `FS_PER_INSTANCE_CORR=true`이고 `latencyCorrection` 기본값은 true(`config.go:535`) | 5절 |

**"h step 평균인가, 지금 순간의 값인가"**: 코드의 구조는 "앞으로 k=100 iteration 가운데 sp개는 chunk를 싣고 나머지는 decode만 한다"는 **두 종류 step의 가중 평균**입니다. 그런데 두 종류 모두 `dec`를 **상태 하나**로 계산합니다. KV는 100 step 끝의 예측값(+ q)이고, 요청 수는 지금 값 + 1입니다. 정리하면 이렇습니다. prefill 쪽은 100 step 평균이고, KV 쪽은 100 step 끝 시점의 값이고, 요청 수 쪽은 지금 값입니다. 세 축이 서로 다른 시점을 씁니다.

참고로 같은 함수의 "q를 넣기 전" 값 `f.meanStep`(1309)은 KV에 **지금의** `kvLogical`을 씁니다. 그래서 `meanBefore`와 `meanAfter`는 KV의 기준 시점이 다릅니다(2248-2249).

## 3. 질문: "h step 안에 끝날 요청이 TBT 예측에 반영되나?"

**KV 항에는 반영됩니다(코드).**
```go
// fluidserve.go:1487-1515
for _, r := range live {
    if r.waiting { continue }                 // 엔진 waiting 대기열(preempted 포함)은 h 안에 못 끝난다고 봄
    q := prof.completionProb(r.j, horizon)    // (S(j) − S(j+h)) / S(j)   (fluidserve_profile.go:99)
    mean += q * r.kvTokens
    variance += q * (1 - q) * r.kvTokens * r.kvTokens
}
out := mean - p.cfg.zSafety*math.Sqrt(variance)   // z = 1.65
```
처리 중 요청 r이 지금까지 j개의 토큰을 만들었다면, 앞으로 100 step 안에 끝날 조건부 확률을 클래스 출력 길이의 생존함수로 계산합니다. 그 확률 × r의 KV(prompt + j)를 기댓값으로 더하고, 표준편차의 1.65배를 뺀 하한을 proj에서 뺍니다.

**요청 수 항에는 반영되지 않습니다(코드).** `newN = f.nDecode + 1`(2218)이고 끝날 요청 수를 빼는 코드가 없습니다.

**빠지는 시점은 모델링하지 않습니다(코드 + 내 추론).** `dec`는 KV 한 값으로 100 step 전부에 쓰입니다. 그래서 KV 항에서는 h 안에 끝날 요청이 **0 step부터 이미 없는 것처럼** 계산됩니다. 반대로 자라는 양(n × 100)은 **처음부터 다 자란 것처럼** 계산됩니다. 이로부터 나오는 방향은 내 추론입니다. KV가 순증하는 인스턴스에서는 실제 평균보다 크게(보수적으로), 순감하는 인스턴스에서는 작게(낙관적으로) 예측합니다.

**같은 자리의 작은 비대칭(코드 + 추론).** 끝날 요청이 자라는 몫 100 토큰은 `inflow`에 남아 있습니다. 반면 `outflow`가 빼는 것은 지금의 `kvTokens`(prompt + j)뿐입니다. 그래서 끝날 요청 하나마다 최대 100 토큰을 더 세게 됩니다. 보수적인 방향이고 크기는 작습니다.

**크기 (설명용 계산, 내 추론).**
- 70B 계수는 c_kv = 1.2822×10⁻⁵ ms/토큰, c_n = 0.07643 ms/요청입니다(`project/system.md:125`). 8B는 c_kv 6.775×10⁻⁶, c_n 0.031입니다(가이드 페이지 표).
- 70B에서 decode 중인 300개 가운데 30개가 100 step 안에 끝난다고 하겠습니다. 요청 수를 빼지 않아서 생기는 과대 예측은 30 × 0.07643 ≈ 2.3 ms입니다.
- KV 투영이 10만 토큰 틀리면 70B에서 1.28 ms입니다. 코드 주석에 적힌 측정(EXP-114, `fluidserve.go:2222-2229`)은 proj와 실제 KV의 차이가 중앙값 −81,240 토큰(처리 중 KV의 −5.3 %)이고, 부호가 틀린 표본이 86~98 %였다는 것입니다.
- 둘 다 budget 50~100 ms에 비하면 몇 ms 수준입니다. **판정 1에서는 KV 투영의 영향력이 작습니다.**

**같은 식 안에서 미래 정보를 쓰는 방식이 서로 다릅니다(질문 2에 그대로 이어지는 점).**

| 미래 사건 | prefill(시간) 항 | KV 항 | 요청 수 항 |
|---|---|---|---|
| h 안에 끝날 처리 중 요청 | 해당 없음 | **뺀다**(기댓값 − 1.65σ, 끝 시점) | **빼지 않는다** |
| h 안에 새로 올 요청(q 제외) | **넣는다**(측정 duty로, `arrivingPrefill`) | **넣지 않는다**(`arrivals=0`) | **넣지 않는다** |
| 이미 dispatch됐고 prefill 대기 중인 요청 | **넣는다**(`pendingPrefill`) | 넣지 않는 것으로 보임 | 넣지 않는 것으로 보임 |
| q 자신 | 넣는다(100 step에 나눠서) | 넣는다(prompt + 100) | 넣는다(+1) |

셋째 줄은 추론이고 엔진 필드 이름에 기대고 있습니다. `kvLogical`과 `nDecode`는 `*_to_decode_*`와 `loading` 필드만 더합니다(823-838, `cms.proto:52-73`). prefill 단계 요청은 `num_uncomputed_tokens_*`로만 셉니다. 그래서 그 요청들이 100 step 안에 decode로 넘어오며 더할 KV와 요청 수는 `dec`에 없습니다. 엔진 쪽 정의까지는 확인하지 않았습니다.

## 4. prefill 간섭이 들어가는 방식

```go
// fluidserve.go:1226-1229
f.pendingPrefill = max(0, NumUncomputedTokensAllWaitingPrefills + NumUncomputedTokensSchedulerRunningPrefills
                          + NumUncomputedTokensInflightDispatchPrefillRequests)
// fluidserve.go:1299-1303
f.horizonPaceMs = p.paceMs(f.id, f.kvLogical, f.nDecode)        // 측정한 평균 step 시간
f.prefillDuty = p.prefillDutyOf(f.id)                            // 엔진 시간 가운데 prefill에 쓴 비율(측정)
horizonMs := float64(p.paceHorizonSteps()) * f.horizonPaceMs
f.arrivingPrefill = p.carriedPrefillTokens(f.prefillDuty, horizonMs, f.chunk)  // duty·horizonMs/(t_pre(chunk)−c0)·chunk (1175-1187)
f.effectivePrefill = math.Max(f.pendingPrefill, f.arrivingPrefill)
```
- 대기 중인 prefill(`pending`)과 측정한 duty로 계산한 h 동안의 prefill(`arriving`)은 **더하지 않고 큰 쪽을 씁니다**(주석 386-398: 같은 작업을 두 번 세지 않기 위해서). duty는 "측정한 step 시간 − decode 법칙의 예측"을 prefill 시간으로 보고 EWMA를 낸 비율입니다(1078-1093).
- **q의 prefill 청구** `prefillCharge`(2133-2148): `(prompt − prefix cache hit) × 측정 잔차`입니다. `FS_PREFIX=true`이고 `prefixCalibration` 기본값은 true입니다(`config.go:823`). 잔차의 범위는 0.25~4입니다. KV 항의 `cost`는 prompt 전체를 쓰고, prefill 항은 prefix에 없는 부분만 씁니다.
- **h가 약분되는 경우(EXP-152의 발견, 수식으로 확인).** `arriving > pending`이고 `arriving > chunk`이면 sp/k × (t_pre(chunk) − c0) = duty × 측정 step 시간이 됩니다. 이때 h가 사라집니다. 그래서 prefill 항에서 h가 실제로 남는 것은 두 경우뿐입니다. ① 그 순간 대기 prefill이 실제로 쌓여 있을 때, ② **q 자신의 prompt를 1/h 비중으로 더할 때**입니다.
- **긴 prompt 하나의 영향.** prefill을 한 번 하는 동안 decode 요청 전부가 수백 ms 기다립니다. 그런데 판정 1에서는 이것이 "평균 + (그 지연)/100"으로 보입니다. EXP-152는 70B 4대, 한 시간 trace, v0.5 구성(판정선 0.9)에서 쟀습니다. deepresearch 3.8K prompt의 prefill 한 번(약 230 ms)이 분모 100이면 평균에 +2.3 ms, 25이면 +9.2 ms를 더합니다.
- **`FS_PREFILL_INTERLEAVE=true`는 판정 1에 들어가지 않습니다.** 첫 토큰 추정의 대기열 항만 늘립니다(3162: `if p.cfg.prefillInterleaveAware && f != nil { queued = p.queuedDrainMs(...) }`). `meanStepMs`는 이 플래그를 읽지 않습니다.

## 5. 보정 계수

- 보정 계수는 식 전체(decode 항과 prefill 항 모두)에 곱해집니다(`fluidserve_capacity.go:424`).
- 인스턴스마다 따로 갱신합니다. 호출 위치는 695 `p.capacity.noteResidual(f.id, f.meanStep, observed)`입니다. 비율 = 지난 상태 간격(약 500 ms)에 잰 평균 step 시간 ÷ `f.meanStep`(**지금 KV와 effectivePrefill로 낸 100 step 평균 예측**)입니다. 곱셈으로 갱신하고 가중치는 0.002, 범위는 0.5~3.0입니다(`:133`, `:91-96`).
- 내 추론: 보정은 "지금 KV로 낸 예측"을 기준으로 학습되고, 쓰이는 곳은 "100 step 끝 KV + q로 낸 예측"입니다. 기준이 다르지만 c_kv가 작아서 실제 차이는 작을 것으로 봅니다.
- 코드 주석에 적힌 측정은 두 가지입니다. 한 시간 trace에서 인스턴스별 계수는 p1~p99가 0.99~1.01이었습니다(EXP-154, `fluidserve_capacity.go:61-65`). 그보다 이른 EXP-97에서는 chat 인스턴스 1.07~1.15, deepresearch 인스턴스 0.76~0.96이었습니다(`:42-47`).

## 6. 명목 budget인가, 남은 허용치인가

- **명목 budget입니다(코드).** `req.nominalMs`, 그리고 `live[i].nominalMs = nominalAllowanceLocked(tier)`(`fluidserve_registry.go:942`)를 씁니다. 주석은 남은 허용치를 쓰면 "늦어질수록 용량이 줄어 더 늦어지는" 되먹임이 생긴다고 적고 있습니다(407-412).
- 남은 허용치가 끼어드는 곳은 한 군데뿐입니다. **어느 요청을 B_min 계산에 넣을지** 정할 때 `allowanceMs < floor`인 요청을 뺍니다(1317).
- 남은 허용치를 판정 기준으로 쓰는 것은 판정 2입니다(`c.incumbentAfter = f.tightestAllowance`, 2341). `incumbentBalance`는 컴파일 기본값 true입니다(`config.go:874`).
- 같은 B_min과 `f.meanStep`은 판정 5의 시간 쪽 부족도에도 다시 쓰입니다: `s = (f.meanStep − corr·c0 + Σunmet)/(gateAllowance·gateUtil − corr·c0)`(`fluidserve_price.go:373-381`).

## 7. 판단

1. **질문에 대한 판단.** "끝날 요청"은 KV로만 반영되고 요청 수로는 반영되지 않습니다. 그 KV마저 100 step 끝 값 하나로 처음부터 적용됩니다. 결과적으로 판정 1의 KV 투영은 **판정에 주는 영향이 작습니다.** 70B에서 투영 오차 10만 토큰이 약 1.3 ms입니다. 기록도 같은 방향입니다. EXP-151(70B 4대, 한 시간 trace, 2반복)에서 투영과 청구를 100으로 둔 채 prefill 분모만 25·50으로 바꿔도 h25·h50 효과의 87~107 %가 재현됐습니다. 모든 도착은 79.39에서 85.52·85.29가 됐고, deepresearch 모든 도착은 p25에서 −6.42였습니다.
2. **일관성을 위한 제안(아직 검증하지 않았습니다).** 판정 4의 첫 부분은 v0.61에서 "아직 일어나지 않은 유출은 미리 빼지 않는다"로 바뀌었습니다. 판정 1의 KV 항도 같은 원칙(지금 KV + 이미 dispatch된 prompt + q, 유출은 빼지 않음)으로 맞추면 정보를 쓰는 규칙 하나가 줄어듭니다. 결과에 주는 영향은 작을 것으로 예상합니다. 바꾸기 전에 같은 상태에서 판정이 얼마나 바뀌는지 먼저 세어야 합니다. 이미 있는 계측 `scheduler_fluidserve_flux_flips_total`(2526-2537, 지금 KV + q로 다시 판정)은 판정 1·2 비교로 쓸 수 있습니다. 다만 그 안의 메모리 조건이 옛 capMem 형태라서 순수한 판정 1 비교는 아닙니다.
3. **h가 판정 1에서 실제로 하는 일은 예측이 아니라 정책 선택입니다.** EXP-152의 결론("예측이 정확해져서가 아니라 chat 인스턴스에서 긴 prompt를 더 강하게 밀어내서")과 4절의 약분 관계를 합치면 이렇게 됩니다. h는 "q의 prompt 지연을 몇 step에 나눠 볼 것인가"를 정하는 값이고, 그 값이 클래스 분리 정도를 정합니다. 질문 3(h가 왜 필요한가)에서 이것을 따로 다뤄야 합니다.
4. **판정선 1.0의 알려진 위험.** v0.6 명세(`fluidserve-v0.6.md:37`)에 따르면 deepresearch·swe 인스턴스의 판정선이 swe budget 75 ms와 같아집니다. 그래서 긴 prefill이 만드는 step 출렁임을 흡수할 여유가 없고, 받은 swe의 0.25 %가 평균 토큰 간격을 넘었습니다(EXP-162 70~73건, EXP-161 19~44건). 판정 1의 "평균에 섞는" 구조가 남기는 몫입니다. 질문 4(admitted 100 %를 보장하지 못하는 이유)의 근거 하나입니다.

---

## 가이드 페이지(v0.61)와 코드의 차이 (판정 1 관련)

1. **s_p 식**: 페이지는 `prefillSteps(effectivePrefill + q의 prompt)`라고 적었습니다. 코드는 **q의 prompt에서 prefix cache hit를 빼고 측정 잔차를 곱한 값**입니다(2133-2148). t_pre의 인자도 `min(newPending, chunk)`입니다(`fluidserve_capacity.go:420`). KV 항의 `P_q`는 할인 없이 전체라는 점을 같이 적어야 합니다.
2. **meanAfter의 시점**: 페이지는 h step 평균이라고만 적었습니다. `t_dec`는 **KV를 100 step 끝 시점 값 하나로, 요청 수를 지금 값 + 1로** 100 step 전부에 쓴다는 점이 빠져 있습니다. "h 안에 끝날 요청은 KV에서만 빠지고 n에서는 빠지지 않는다"도 빠져 있습니다.
3. **B_min의 대상**: 페이지는 "처리 중인 요청"이라고 적었습니다. 코드에서는 registry에 있는 요청 전부(아직 prefill 중인 요청과 엔진 waiting 대기열의 요청 포함)에서 `allowanceMs < corr·c0`인 요청만 뺍니다. 또 판정선 min에 **q 자신의 budget**이 들어간다는 것이 식에는 있지만, 처리 중 요청이 없으면 판정선이 q의 budget이 된다는 설명이 없습니다.
4. **"h가 하는 일" 절**: EXP-152의 발견이 빠져 있습니다. 측정 duty에서 나오는 prefill 몫은 h가 약분되어 h와 무관하고, h가 남는 것은 그 순간 쌓인 대기 prefill과 q 자신의 prompt뿐입니다. 인용한 "5.7~6.6점 상승"(EXP-148)은 **v0.5 구성(판정선 0.9)**, 70B 4대에서 잰 값입니다. 같은 실험에서 h25는 deepresearch 모든 도착이 7.4점 낮았다는 것과, EXP-152가 그 이득을 "예측 정확도가 아니라 배분"으로 판정했다는 것을 같이 적어야 합니다.
5. **"70B에서 이렇게 나뉜 몫의 약 86 %가 이 판정에서 생겼습니다"**: 출처(`evidence.md:393`, archive EXP-132)는 클래스 선호 정렬을 켰을 때와 끈 때의 비교입니다(chat 없는 인스턴스 2.1/4 대 1.8/4, class cap은 둘 다 켬, 반복 1회, 2026-09 구성). 그러니 "판정 조건 전체(cap 포함)"가 만든 몫이지 **판정 1 하나가 만든 몫이 아닙니다.**
6. **"h가 남은 곳"(472행)**: 판정 1·2와 capKv 비교의 KV 항에 들어가는 **q의 청구 min(h, E[L])**이 목록에 없습니다. 지금 프로파일에서는 E[L]이 swe 494, chat 428, deepresearch 985이므로(`system.md:125`, 70B 프로파일) 세 클래스 모두 100이 됩니다.
7. **EXP-157 서술(465행)**: "명목 budget 없이 남은 허용치만으로 판정한 시도가 12점 낮았다"고 적었습니다. 실제 v0.6-후보2는 ladder 판정선, slack-protect의 지속 step 판정(prompt를 h에 나누지 않음), KV 한도 0.98을 **함께** 바꾼 구성입니다. 모든 도착은 79.34 대 67.29, −12.06이었습니다(`EXP-157_v06-candidate2.md:111`, 2반복). ladder 판정선 하나의 효과는 따로 재지 않았습니다.
8. **`FS_PREFILL_INTERLEAVE`**: 페이지에서 따로 오해를 부르는 서술은 찾지 못했습니다. 다만 이 플래그가 판정 1에는 영향이 없고 판정 3에만 들어간다는 것을 적어 두면 좋겠습니다.
9. (참고) `project/guide/fluidserve-v0.62-guide.html`가 이미 있습니다. 그런데 v0.61 파일과 md5가 같습니다(`65984cda…`). 이름만 바꾼 사본이고 내용은 v0.61 그대로입니다.