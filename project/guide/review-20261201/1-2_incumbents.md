# 질문 1-2 점검: 판정 2, 처리 중 요청 보호 (v0.62)

**확인한 코드**: `/home/nxclab/tools/wt-exp177-dual`, 브랜치 `exp180-v062`, 커밋 `4983f00`. 아래 파일:행은 모두 `pkg/scheduler/policy/` 기준입니다.

**v0.62에서 이 경로에 걸리는 플래그 값**

| 플래그 | 값 | 출처 |
|---|---|---|
| `incumbentBalance` | true. 컴파일 기본값이고 arm이 설정하지 않음 | `cmd/config/config.go:874` |
| `slackProtect` | false | `config.go:528` |
| `ladderGate` | false. 게다가 `slackProtect` 안에서만 읽힘(1429-1434, 2347-2353) | `config.go:524` |
| `gateUtil`, `gateSlack` | 각각 1.0 | `gateSlack`은 `config.go:964` |
| `ownBudgetGate` | false | |
| horizon | 100. `paceHorizon`이 0이라 이 값을 따름 | `pkg/consts/consts.go:236` |
| `arrivalHorizons` | 0, 즉 도착 항 없음 | `config.go:923` |
| budget 형식 | 세 클래스 모두 decode(토큰당) 형식: `25:decode:75`, `50:decode`, `100:decode` | `set_scheduler_profiling.py:234-243` |

budget이 모두 토큰당 형식이므로 allowance 계산의 end-to-end 분기는 v0.62에서 쓰이지 않습니다.

---

## 1. 판정 2가 코드에서 하는 일

**판정 조건** (`fluidserve.go:2341-2345`):
```go
c.incumbentAfter = f.tightestAllowance
if !p.cfg.incumbentBalance { c.incumbentAfter = math.Inf(1) }
overIncumbents := c.meanAfter > c.incumbentAfter
```

**`tightestAllowance`를 만드는 곳** (`buildFlux`, `fluidserve.go:1312-1349`):
```go
if f.live[i].allowanceMs < floor { f.live[i].unachievable = true; ...; continue }   // 1317-1326
... gateAllowance = min(nominalMs) ...                                              // 1327-1332
if f.live[i].allowanceMs < f.meanStep { continue }                                   // 1343-1345
if f.live[i].allowanceMs < f.tightestAllowance { f.tightestAllowance = ... }         // 1346-1348
```

**요청 r의 allowance A_r** (`fluidserve_registry.go:896-917`):
```go
remaining = prof.expectedRemaining(j)                                  // 896
allowance = spec.perTokMs            // decode 시작 전 (909)
spent := float64(nowMs - rec.decodeStartMs)                            // 911
total := spec.perTokMs * (float64(j) + remaining)                      // 912
allowance = (total - spent) / remaining                                // 913
```

계산에 들어가는 값은 다음과 같습니다.

- **R_r**: `expectedRemaining(j)` = E[L − j | L > j] (`fluidserve_profile.go:109-112`). 생존함수로 구한 조건부 기댓값입니다. 하한(z)도 분위수도 아니고, h에서 자르지도 않습니다.
- **j**: 엔진 step 번호에서 다음을 뺀 값입니다(`registry.go:657`): dispatch 때 step, 추정 prefill step 수, `FS_EXACT_PROGRESS`로 센 대기 step(`registry.go:651`). 즉 토큰 수를 직접 받은 값이 아니라 step 수로 추정한 값입니다.
- **decode 시작 시각** `decodeStartMs`: 엔진 상태에서 j > 0이 처음 보인 시각입니다(`registry.go:666`).

**식을 정리하면 (내 추론, 대수 전개)**: A_r = B_r + (B_r·j − spent)/R_r = **B_r + (decode 시작 기준 budget 여유)/R_r**. 여기서 괄호 안의 분자는 코드의 `slackDecode`(`registry.go:927`)와 같습니다. 늦어진 요청은 A_r < B_r, 앞선 요청은 A_r > B_r입니다.

**사용자 이해에 대한 판정: 맞습니다.** 다만 다섯 가지를 보태야 정확합니다.

1. 비교하는 "새 요청이 들어온 뒤 예상 TBT"는 `meanAfter`입니다. 앞으로 **100 step 평균** step 시간이고, 대기 prefill과 q의 prefill을 100 step에 나눠 얹은 값입니다(`fluidserve.go:2240`, `fluidserve_capacity.go:401-428`).
2. "지금 돌고 있는 속도"는 관측값이 아니라 **모델이 예측한 값**입니다. `f.meanStep`(`fluidserve.go:1309-1310`)으로, q를 넣지 않은 지금 상태(`kvLogical`, `nDecode`, `effectivePrefill`)의 100 step 평균에 보정 계수를 곱한 것입니다. 관측 step 시간은 `observedStep`라는 별도 값입니다.
3. 제외 규칙 두 개는 적용 범위가 다릅니다.
   - "빈 인스턴스 속도(c0 × corr)보다 작은 A_r"은 판정 1의 B_min에서도 빠집니다. 코드에서 `continue`가 `gateAllowance` 갱신보다 앞에 있기 때문입니다.
   - "meanStep보다 작은 A_r"은 **판정 2에서만** 빠집니다. 그 요청의 명목 budget은 판정 1의 B_min에 그대로 남습니다.
4. 기준선이 채점 규칙과 다릅니다. A_r은 **decode 시작 시각부터** 셉니다. ladder95(도착 + TTFT budget + i × TBT budget, 토큰의 95 %)와 달리 첫 토큰에서 남긴 TTFT budget을 여유로 세지 않고, 5 % 허용도 쓰지 않습니다. 대신 "마지막 토큰까지의 평균 간격 ≤ B"를 요구합니다.
   - ladder95 기준 여유 `slackLadderMs`도 계산은 됩니다(`registry.go:921-935`). 그러나 이것을 읽는 곳은 `fluidserve_forecast.go:243,283`(slackProtect), `fluidserve_ledger.go`, `fluidserve_variants.go`뿐이고 v0.62에서 셋 다 꺼져 있습니다.
   - 주석 `registry.go:162, 207`의 "Read only by the shadow ledger"는 forecast·variants도 이 값을 읽으므로 낡은 설명입니다.
5. 이름 문제: 이 판정은 "SLO attainment(성공 비율)"를 보는 것이 아닙니다. **요청마다 따로 계산한 남은 토큰당 허용 시간**을 봅니다. "slack 기반"이라는 표현은 위 식 때문에 맞습니다.

---

## (a) h step만 보나, 전체를 보나

**코드상 사실**
- A_r 쪽은 **전체**입니다. R_r = E[L − j | L > j]이고 h가 들어가지 않습니다(`registry.go:896`, `profile.go:112`).
- 비교 대상 `meanAfter`는 **100 step 평균**입니다(`paceHorizonSteps()`, `fluidserve.go:2187-2192`).

**내 추론: 두 시간 길이가 섞입니다.** 판정은 "다음 100 step 동안 낼 평균 속도가 r의 남은 수명 전체 동안 이어진다"고 암묵적으로 가정합니다. 이 차이가 가장 크게 나타나는 곳은 q 자신의 prefill처럼 한 번만 생기는 지연 D입니다.

- r이 decode 시작 기준 마지막 마감을 지키는 정확한 조건은 지속 속도 + D/R_r ≤ A_r입니다.
- 코드는 D를 R_r이 아니라 h로 나눕니다: `(k−sp)*dec + sp*(pre+dec−c0)) / k`.
- 그래서 R_r > 100인 요청에는 실제보다 엄격하고, 끝나 가는 요청(R_r < 100)에는 실제보다 느슨합니다.
- chat의 평균 출력은 386 토큰입니다(EXP-180 `run_config.json`의 `out_len`). 따라서 막 시작한 chat 요청에게는 대략 R_r/h ≈ 3배 엄격합니다.

**R_r이 평균이라는 점도 영향이 있습니다.** 앞선 요청(여유 > 0)이 실제로 평균보다 길면 B + 여유/R_true < B + 여유/R이므로 A_r이 실제보다 느슨합니다. 같은 구조(B + 여유/기대 길이)를 쓴 v0.6-후보2에서 이것이 관측됐습니다(EXP-157 추가 분석, 70B × 4, 2회).
- 받은 chat 중 마감 실패 168건은 긴 요청이었습니다. 출력 중앙값이 837로, TBT를 넘었지만 성공한 요청의 454보다 깁니다.
- 기록의 설명은 "허용치가 클래스 평균 길이(약 428)로 계산돼 긴 요청에게 느슨했다"입니다.

## (b) 남은 decode 동안 생길 prefill, 새 도착, 끝나는 요청이 반영되나

| 항목 | A_r(허용치) 쪽 | meanAfter(비교할 속도) 쪽 |
|---|---|---|
| 지금 쌓인 prefill | — | 반영. `effectivePrefill = max(pendingPrefill, arrivingPrefill)`(`fluidserve.go:1303`)에 q의 prefill을 더해 100 step에 나눔 |
| 100 step 동안 새로 올 요청의 **prefill 연산** | — | 부분 반영. 최근 잰 prefill 비중 × horizon 시간으로 추정(`carriedPrefillTokens`, 1175-1185). 지금 대기열과는 더하지 않고 max를 취함 |
| 새로 올 요청의 **KV와 batch 자리** | — | 반영 안 됨. `arrivalHorizons=0`이라 `f.arrivals=0`(1415, 3294-3298). 요청 수는 `newN := f.nDecode + 1`(2238) |
| 끝나는 요청 | r 자신이 끝날 가능성만 R_r의 조건부 기댓값으로 반영 | KV 회수만 반영. `proj`의 outflow, z 1.65 하한(1487-1517). batch 요청 수 n은 줄이지 않고, KV는 100 step **끝 시점** 값을 100 step 전체에 씀(`decodeStepLocked(kvTokens, …)` 한 번 계산) |
| 100 step 뒤 | — | 없음 |
| 모델이 못 잡는 것 | — | 인스턴스별 측정/예측 비율 `corr`(`FS_PER_INSTANCE_CORR=true`)가 과거 오차만큼 메움 |

**한 가지 더 (코드상 사실)**: 제외 판단에 쓰는 `meanStep`은 지금 KV(`kvLogical`, 1309)로 계산합니다. 반면 `meanAfter`는 `proj + cost`(2240)로 계산합니다. 같은 인스턴스의 속도를 두 개의 다른 KV 기준으로 예측하는 것입니다.

EXP-153(v0.5, 70B × 4, 1회)에서는 outflow가 decode 증가량보다 커서 `proj` < 지금 KV였습니다. 그 경우 **"이미 놓쳤다"는 판단(meanStep)이 q를 판정하는 예측(meanAfter)보다 비관적인 기준으로 내려집니다**(내 추론).

**판단**: 반영은 부분적입니다. 끝나는 요청은 KV 쪽에만, 새 요청은 prefill 쪽에만 들어갑니다. 그리고 100 step 예측을 R_r 전체에 그대로 적용합니다. 질문 2(미래 정보의 일관성)에서 이 비대칭을 다룰 가치가 있습니다.

## (c) 지금 속도보다 빠른 속도를 요구하는 요청을 왜 빼나, 의미가 있나

**코드에 규칙이 실제로 있습니다** (`fluidserve.go:1343-1345`). 주석(1335-1342)의 이유는 이렇습니다.
> "The protection is against CAUSING a miss. A request whose remaining budget per token is already below what the instance is delivering is being missed now, and refusing new work does not rescue it … Measured … instances sat at a tightest allowance of 28 ms against a delivered 32 ms and refused work while holding a third of their admissible occupancy."

**제외하지 않으면 무엇이 되나 (내 추론)**: 인스턴스가 B보다 느린 속도 p로 돌면 decode 시작 기준 여유는 토큰마다 (p − B)씩 줄어듭니다. 그래서 R_r이 크게 늘지 않는 한 A_r은 계속 내려갑니다. 이 요청이 판정 2에 남아 있으면 meanAfter ≥ meanStep > A_r이 되어 그 인스턴스는 이 요청이 끝날 때까지 새 요청을 받지 못합니다. 제외 규칙은 이 상태를 "그 요청은 최선 노력으로 처리하고 인스턴스는 계속 받는다"로 바꿉니다.

**판정 2가 실제로 보호하는 범위 (내 추론)**: 두 제외를 합치면 판정 2가 혼자 결정을 바꾸는 요청은 **meanStep ≤ A_r < min(B_q, B_min)인 요청**뿐입니다. 즉 "늦어졌지만 지금 속도로 돌면 마지막 마감까지 회복하는 요청"입니다. 판정 2는 q가 속도를 올려 이 요청을 "놓칠 요청"으로 바꾸는 것을 막습니다. 주석이 말한 "CAUSING a miss를 막는다"와 같은 내용입니다.

**의미가 있나: 필요한 규칙이지만 전제에 빈틈이 셋 있습니다.**

1. "구할 수 없다"는 판단은 모델 속도(meanStep)로 내립니다. meanStep은 끝나는 요청으로 batch가 줄어드는 것과 KV 회수를 넣지 않으므로, 실제로는 회복할 요청을 버릴 수 있습니다.
2. 채점 규칙과 맞지 않습니다. ladder95는 첫 토큰에서 남긴 TTFT budget과 5 % 허용을 셉니다. 그래서 A_r 기준으로 "놓친" 요청이 ladder95로는 성공일 수 있습니다. 또 token goodput은 마감 안 토큰 수이므로, 이미 늦은 요청을 더 늦추면 goodput이 더 줄어듭니다. "잃을 것이 없다"는 말은 A_r 정의의 요청 수 기준으로만 맞습니다.
3. **빈도를 모릅니다.** 이 제외에는 카운터가 없습니다. 빈 인스턴스 기준 제외는 `scheduler_fluidserve_unachievable_requests` gauge(735-736)가 있습니다.
   - 참고로 판정 2가 후보를 **혼자** 막은 횟수(`infeasible_sole_total{reason=incumbents}`, 후보 평가 단위, pend 중 재평가 포함)를 run 끝 값에서 읽은 것이 아래 표입니다.

| run | gate만 (chat / dr / swe) | 판정 2만 (chat / dr / swe) | 판정 2가 걸린 전체 (chat / dr / swe) |
|---|---|---|---|
| v0.61 70B × 4 섞인 trace, EXP-178b r1 | 10,038 / 1,180 / 402 | 3,673 / 1,714 / 843 | 25,110 / 190,312 / 37,248 |
| 같은 실험 r2 | 7,767 / 1,819 / 492 | 3,659 / 1,686 / 793 | 27,350 / 193,140 / 39,360 |
| v0.61 8B × 8 표준, EXP-178 r1 | 95,644 / 15,091 / 5,700 | 3,570 / 8,267 / 2,895 | 11,486 / 388,738 / 37,010 |
| 같은 실험 r2 | 76,475 / 13,879 / 5,641 | 1,805 / 9,756 / 2,364 | 8,056 / 335,990 / 30,364 |
| **v0.62** 70B × 4 대화만 2.5배, EXP-180 r1 | 58,327 (chat) | 8,345 | 445,089 |
| **v0.62** 같은 실험 r2 | 58,056 | 6,320 | 439,753 |

   - 출처: 각 run의 `server_metrics/scheduler.jsonl` 마지막 값.
   - 판정 2는 대부분 gate·`pace_kv`와 같이 걸리고, 혼자 막는 경우는 걸린 경우의 수 % 이하입니다.
   - **제안**: 이 제외가 결정을 바꾼 횟수(제외된 요청이 남아 있었다면 막혔을 평가 수)를 세는 카운터나 shadow 계산을 추가하는 것이 좋습니다. 그리고 "이미 놓쳤다"는 판단을 ladder95 기준 여유(`slackLadderMs`)로 하는 변형을 생각해 볼 수 있습니다.

## (d) negative slack만 보는데, positive slack도 보면 의미가 있나

**코드상 사실**: A_r 자체는 양쪽 부호의 여유를 다 담습니다(A_r = B_r + 여유/R_r). 그런데 gateUtil 1.0에서 gate = min(B_q, B_min) ≤ B_r입니다. 그래서 A_r ≥ B_r인(앞선) 요청은 판정 2를 혼자 걸리게 만들 수 없습니다. 그 요청 때문에 걸리면 gate도 반드시 같이 걸리기 때문입니다. **결과적으로 결정에 쓰이는 것은 음수 여유뿐이라는 사용자 이해는 실질적으로 맞습니다.**
- 양수 여유가 쓰이는 유일한 곳은 `harmToIncumbents`(2759-2779, `slack := r.allowanceMs - meanBefore`)입니다.
- 그러나 이 값은 **불가 후보끼리의 정렬**에만 쓰입니다(2072-2073). FS_FORCE=false에서는 pend와 거절 판단이 읽는 `best`를 고르는 데만 영향을 줍니다.

**같은 아이디어를 이미 시험한 기록이 있습니다.** 모두 70B × 4(TP2), 한 시간 trace `dyn60_shift_m2Am1B_b1045`, ladder95입니다. 모델은 run `261110_0133_exp157hr1_fsc2h100_shift`의 `run_config.json`으로 확인했습니다.

1. **EXP-156** (오프라인, v0.5 run 1개의 받은 요청 전부)
   - chat 51,553건의 실제 평균 간격은 중앙값 44.1 ms(p95 46.4)입니다.
   - ladder95 허용치(TBT budget + 남긴 TTFT budget/(토큰 수 − 1))는 중앙값 61.0 ms(p5 54.6)입니다.
   - 45 ms를 넘은 24.7 %도 100 % 마감을 지켰습니다. 즉 실제 경계는 명목 판정선보다 chat에서 약 16 ms 위에 있습니다.
2. **EXP-153 D2** (v0.5 shadow, 1회): 판정을 "지속 부하 + 한 번 생기는 prefill 지연 ≤ ladder95 기준 최소 여유"로 바꾸면 결정 수준에서 다음 비율만큼 더 받습니다.
   - swe 32.46 %, chat 9.90 %, deepresearch 45.64 %.
   - 이 증가는 **chat 인스턴스로 가는 deepresearch(33.3 %)·swe(29.6 %)**에 몰려 있습니다.
   - decode 시작 기준 여유로 바꾼 D1은 오히려 대부분 더 엄격해졌습니다(막힘 16.46 / 12.39 / 9.16 %).
3. **EXP-157, v0.6-후보2** (`ladderGate` + `slackProtect` + 정점 KV 예측 + KV 한도 0.98, 실측, v0.5와 같은 세션 각 2회)

| 지표 | v0.5 | 후보2 h100 |
|---|---|---|
| 모든 도착 | 79.34 | 67.29 |
| admitted | 99.96 | 99.67 |
| 거절률 | 20.44 | 32.32 |
| chat 모든 도착 | 83.87 | 69.69 |
| swe 모든 도착 | 74.15 | 58.24 |
| preemption | 636·690 | 3·9 |

   - 아홉 지표 중 넷이 나빴고 다섯은 차이가 없었습니다.
   - 기록의 분해에 따르면 초과 거절은 한 번 생기는 지연 시험 약 62~65 %, KV 시험 24~27 %, 토큰당 시간 판정 약 11 %에서 나왔습니다.
   - **여유는 써서 없어집니다**: 처리 중 요청의 최소 허용치는 v0.5 상태 76 ms에서 후보2 상태 52 ms로, 인스턴스별 최소 여유 중앙값은 3.86 s에서 1.08 s로 줄었습니다.
   - chat이 있는 인스턴스는 평균 2.0대에서 2.6대로 늘었고, 3대 이상인 시간은 18 %에서 45~48 %가 됐습니다.
   - 같은 구성에서 ladder gate만 없는 후보1(EXP-155)보다는 **약 +3점**이었습니다.
4. **실제로 택한 길**: EXP-158 shadow에서 판정선 0.9 → 1.0(G1.0)은 v0.5가 받아 마감을 지킨 요청을 0 % 더 거절했습니다. 이 방향이 판정선 1.0 + 첫 토큰 마감 판정을 넣은 v0.6이 되었습니다(EXP-161·162).
   - 단 EXP-161에서 판정선 1.0만 넣은 후보3은 swe admitted가 99.65에서 97.90으로 떨어졌습니다. 0.9의 10 %가 prefill 간섭 지연을 흡수하던 몫이었기 때문입니다.

**주의할 점: "양수 여유 판정선" 하나만 따로 잰 적은 없습니다.** 코드에서 `ladderGate`는 `slackProtect` 안에서만 작동합니다(1429-1434, 2347-2353). 그래서 EXP-157의 −12점은 네 변경을 묶은 결과입니다.

**내 판단**
- **근거는 있습니다.** EXP-156은 명목 판정선이 채점 경계보다 아래에 있음을 보였습니다.
- **위험은 넷입니다.**
  1. 여유를 쓰면 허용치가 명목값으로 돌아오므로 이득이 잠깐입니다. 받으면 늦어지고, 늦어지면 덜 받게 되어 결정이 출렁일 수 있습니다. 이것은 `gateAllowance` 주석(408-413)이 경고한 "남은 budget을 판정선에 쓰면 늦어짐이 용량을 줄인다"는 되먹임의 반대 방향입니다.
  2. v0.62의 포화 구간에서 양수 여유는 대부분 첫 토큰에서 남긴 TTFT budget에서 나옵니다. 그런데 지금 A_r은 이것을 보지 못합니다(decode 시작 기준). 그래서 이 아이디어를 구현하려면 `slackLadderMs`를 써야 합니다.
  3. 클래스 분리가 깨질 수 있습니다(EXP-153 D2, EXP-157).
  4. R_r이 평균이라 긴 요청에게 느슨합니다.
- **시험한다면 이 순서를 권합니다.**
  - 먼저 v0.62에서 shadow로 "gate 혼자 막았고 ladder95 허용치로는 통과" 평가 수를 셉니다. 이때 인스턴스의 판정선을 정하는 클래스가 q와 같은지로 나눕니다.
  - 상한은 작습니다. v0.62 대화만 run에서 gate 혼자 막은 평가가 run당 약 5.8만 회인데, 사용량 문턱 판정(카운터 라벨 `price`) 혼자 막은 평가는 66.7만·64.1만 회입니다.
  - gate나 판정 2로만 막힌 요청은 시간 장부에 기록되어 μ를 올립니다(`paceSole`, 2415; `noteUnmetPace`, 1784-1786). 그래서 판정선을 풀면 μ도 함께 내려간다는 점을 같이 봐야 합니다.

---

## 가이드 페이지(v0.61)와 코드의 차이: 판정 2 관련

1. **1072행** "명목 budget 없이 남은 허용치만으로 토큰 간격을 판정한 시도(EXP-157)는 70B에서 모든 도착이 12점 낮았습니다"는 원인을 잘못 묶었습니다.
   - −12는 정점 KV 예측, 한 번 생기는 지연 시험, ladder 판정선, KV 0.98 네 가지를 묶은 결과입니다.
   - 판정선 몫은 초과 거절의 약 11 %이고, 후보1 대비로는 +3점이었습니다.
   - 또 EXP-157의 허용치는 ladder95 기준(TTFT 여유 포함)이라 가이드의 A_r(decode 시작 기준)과 정의가 다릅니다.
2. **445-446행** "A_r < meanStep(지금 이미 내고 있는 step 시간)"에서 meanStep은 관측값이 아닙니다. 지금 `kvLogical`과 `effectivePrefill`을 100 step에 나눈 모델 예측값 × corr입니다. 또 `meanAfter`(proj + cost 기준)와 KV 기준이 다르다는 점이 빠져 있습니다.
3. **A_r 설명에 빠진 것이 넷 있습니다.**
   - decode 시작 기준이라 ladder95와 다르다는 점: TTFT 여유를 세지 않고 5 % 허용도 쓰지 않습니다.
   - A_r = B_r + 여유/R_r이라는 동치식.
   - j가 step 수 − 추정 prefill step − 대기 step으로 추정된다는 점(그래서 preemption된 요청의 A_r은 계속 줄어듭니다).
   - decode 시작 시각이 엔진 상태 주기(약 500 ms)로 잡힌다는 점. 내 추론으로는 이 때문에 A_r이 최대 약 0.5 s/R_r만큼 느슨하게 계산될 수 있으며, 확인이 필요합니다.
4. **R_r은 h에서 자르지 않는데 meanAfter는 100 step 평균**이라는 시간 길이 차이를 적어야 합니다. 특히 q의 prefill 지연을 h로 나누고 R_r로 나누지 않는 점입니다.
5. gateUtil 1.0에서 판정 2가 혼자 결정을 바꾸는 것은 **음수 여유 요청(meanStep ≤ A_r < min(B_q, B_min))**뿐이라는 점을 적으면 읽는 사람이 "왜 판정 2가 따로 있나"를 바로 이해합니다.
6. 코드 위치가 조금 어긋납니다.
   - "A_r 계산 `fluidserve_registry.go` (900~945)" → `liveViewLocked`는 887-950행, allowance는 896-917행.
   - "`buildFlux` 1314~1349행" → 1312-1349행.
7. 1046행 ①("1과 2는 meanAfter ≤ min(B_q, B_min, min_r A_r) 하나로 쓸 수 있다, 빼는 요청 규칙만 다름")은 코드와 맞습니다. 덧붙이면 두 판정은 시간 장부(`paceSole`)에도 똑같이 들어가므로, 합쳐도 μ 계산은 바뀌지 않고 진단 카운터만 합쳐집니다.
8. 참고: `project/guide/fluidserve-v0.62-guide.html`이 이미 있지만 v0.61 페이지와 md5가 같습니다(`65984cda…`). 아직 아무것도 고치지 않은 사본입니다. 다른 작업자가 만드는 중일 수 있습니다.