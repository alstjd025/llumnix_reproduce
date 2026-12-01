## 질문 1-4 (판정 4: 메모리) 점검 보고: v0.62, 코드 `exp180-v062` `4983f00`

판정 4의 코드는 v0.61(`3ba37e7`)에서 v0.62(`4983f00`)로 오면서 바뀌지 않았습니다. 두 커밋 사이 `git diff`에서 바뀐 것은 `nextKvPrice`(빈 인스턴스의 문턱 변수를 0으로 두는 수정)와 `kvPricePaced` 일반화, 그리고 `time` 모드 허용뿐입니다. 그래서 아래에서 v0.61로 잰 카운터도 같은 판정 4 코드의 값입니다. 다만 λ·μ의 움직임이 조금 다르므로 횟수 자체는 v0.62에서 약간 다를 수 있습니다.

### 0. 요약

- **v0.62의 판정 4는 두 조건의 OR이고, 하나라도 참이면 그 인스턴스를 불가로 판정합니다.**
  - (a) `memStock`: 물리 KV + 아직 계산되지 않은 prompt + 이 요청의 (prompt − prefix hit) > **pool**. 한계는 엔진이 보고한 전체 용량 그 자체이고, 0.95를 곱하지 않습니다.
  - (b) `paceKv`: h step 끝점의 논리 KV 예측 `proj` + prompt + min(h, E[L]) > **capKv**.
- **(b)는 메모리 한계가 아닙니다.** capKv는 토큰 간격 판정선(B_min × 1.0)을 지키는 최대 논리 KV이고, step 시간 식을 KV에 대해 거꾸로 풀어서 얻습니다. 즉 속도에서 나온 KV 상한입니다.
- **v0.62 구성에서는 (b)가 참이면 판정 1(gate)도 반드시 참입니다.** 그래서 (b)가 혼자 거절하는 일은 없습니다. 코드에서 이렇게 유도되고, 실측 15 run(8B·70B, stock/dual 모드 전부)과 시뮬레이터 1 run 모두에서 "혼자 막은 횟수"가 0입니다.
- **(b)에도 남은 효과가 하나 있습니다.** (b)가 참인 후보는 μ에 들어가는 "받지 못한 GPU 시간 수요"에 기록되지 않습니다. 그래서 (b)를 빼면 결정이 바로 바뀌지는 않지만 μ의 입력이 바뀝니다(3.8절).

---

### 1. 코드가 하는 일

#### 1.1 어느 분기가 도는가

`FS_KV_PRICE=dual`이면 `kvPriceStockLike`가 참입니다(`fluidserve_price.go:112-114`: `mode == kvPriceStock || mode == kvPriceDual || mode == kvPriceTime`). 이 경우 `capMem`을 쓰는 옛 메모리 판정은 덮어씌워집니다.

```go
// fluidserve.go:2382-2397
memLimit := f.capMem
if p.cfg.memoryUsesPaceCap { memLimit = math.Min(f.capKv, f.capMem) }
overMemory := memKv > memLimit                       // ← dual에서는 아래에서 덮어씀
if kvPriceStockLike(p.cfg.kvPrice) {
    memStock = f.kvCapacity > 0 &&
        f.kvPhysical+math.Max(0, f.pendingPrefill)+c.prefillRaw > f.kvCapacity
    paceKv = p.cfg.memoryUsesPaceCap && memKv > f.capKv
    overMemory = memStock || paceKv
}
```

#### 1.2 첫 조건 `memStock` (코드 사실)

- **kvPhysical, kvCapacity**: 엔진 보고값 그대로입니다(`fluidserve.go:1212-1213`: `kvPhysical: float64(st.NumUsedGpuTokens)`, `kvCapacity: float64(st.NumTotalGpuTokens)`).
- **pendingPrefill**(`fluidserve.go:1226-1229`)은 세 값의 합입니다.
  - 엔진 대기열 prefill의 미계산 토큰
  - 엔진이 실행 중인 prefill의 미계산 토큰
  - scheduler가 보냈지만 아직 엔진 보고에 나타나지 않은 prefill. scheduler가 dispatch할 때 직접 더합니다(`pkg/cms/instance_status_local_account.go:220-222`). 그래서 엔진 보고와 보고 사이에 내려진 결정들도 서로가 보낸 prompt를 봅니다.
- **prefillRaw** = prompt − prefix hit입니다(`fluidserve.go:2133-2148`). prefix 보정 계수 κ를 곱하기 전 값입니다.
- **한계는 kvCapacity 그 자체입니다.** 0.95는 쓰이지 않습니다.
  - `effectiveMemorySafety`는 기동 줄 출력(`fluidserve.go:3631`)과 `limit` 모드의 부족도(`fluidserve_price.go:335-336`)에서만 씁니다.
  - dual 모드의 부족도 u는 `limit := f.kvCapacity`(`:334`)를 씁니다.
- **이 조건에 들어가지 않는 것**: 처리 중 요청과 q의 decode 성장, h step 안의 유출(outflow), 앞으로의 도착, h, z.
- **λ와의 연결**: route되지 못한 결정에서, 이 조건 하나 때문에만 불가였던 인스턴스(`memStockSole`, `:2413`)에는 그 요청의 prefillRaw가 KV 쪽 받지 못한 수요로 기록됩니다(`:1781-1782`). 이 값이 λ의 부족도 u에 더해집니다(`fluidserve_price.go:365`).

#### 1.3 둘째 조건 `paceKv` (코드 사실)

- **비교하는 KV**: `memKv := newKv`(`:2244`), `newKv := f.proj + cost`(`:2219`). `--fluidserve-mem-level-test`는 기본 false입니다(`config.go:891`).
- **proj**: `f.proj = f.kvLogical + f.inflow + f.arrivals - f.outflow`(`:1415`).
  - `inflow = nDecode × h`(`:1351`)입니다.
  - `arrivals`는 `--fluidserve-arrival-horizons` 기본값이 0이라 0입니다(`config.go:923`, `:3294-3297`).
  - oracle-flux, kv-slope, peak-forecast는 모두 기본 false라 쓰이지 않습니다.
- **outflow**(`:1487-1517`): `mean += q*kvTokens; variance += q(1-q)kvTokens²; out := mean - zSafety*√variance`.
  - `q = completionProb(j, h) = (S(j) − S(j+h)) / S(j)`이고, 생존함수에서 나옵니다(`fluidserve_profile.go:91-107`).
  - `--exact-progress`가 켜져 있어 엔진 대기열에 있는 요청은 outflow에서 뺍니다(`:1490`).
  - `kvTokens = prompt + j`(`fluidserve_registry.go:939`)는 prefix를 빼지 않은 논리 단위입니다.
- **cost**(`:2169-2170`): `growth := math.Min(h, req.expectedToks); return promptTokens + growth`.
  - prompt는 prefix를 빼지 않은 전체 값입니다.
  - `expectedToks = prof.expectedRemaining(0)` = E[L]이고, 생존함수의 합으로 계산합니다(`fluidserve_registry.go:995`).
- **capKv**(`:1426-1428`, `fluidserve_capacity.go:452-468`):

```go
f.capKv = maxKvForAllowance(id, f.gateAllowance*p.gateUtil(), f.nDecode, f.effectivePrefill, chunk, 100)
// capacity.go: allowanceMs /= corr; overhead := c0 + cN*nDecode (+ f*(t_pre - c0)); return (allowanceMs - overhead)/cKv
```

  - `gateAllowance` = B_min, 즉 구할 수 있는 처리 중 요청들의 명목 budget 최솟값입니다(`:1330`). 처리 중 요청이 없으면 ∞이고, 그러면 capKv도 +∞가 되어 이 조건은 절대 걸리지 않습니다.
  - **정리하면 둘째 조건은 이렇게 묻습니다.** "h step 뒤의 논리 KV(처리 중 요청의 성장을 더하고, 끝날 요청의 유출 하한을 뺀 값)에 q의 prompt와 h 안의 성장을 더한 것이, **지금의 decode 요청 수와 지금의 prefill 몫으로 계산했을 때** B_min을 지킬 수 있는 최대 논리 KV 이하인가."

---

### 2. 사용자 이해와 질문에 대한 답

**(1) "물리 kv, logical kv pool을 안 넘겠나?"**
- 첫 부분이 물리 KV를 본다는 것은 맞습니다.
- 둘째 부분은 **다릅니다.** 논리 KV pool이 아니라 속도에서 나온 KV 상한(capKv)을 봅니다.
- 논리 단위로 환산한 pool인 `capMem = kvCapacity × 0.95 ÷ (물리/논리)`(`:1458-1462`)는 v0.62의 가능 판정 어디에도 쓰이지 않습니다. 남은 곳은 정렬의 KV 여유 `room = (min(capKv, capMem) − newKv) ÷ capMem`(`:2250`, `:2523`)과 gauge뿐입니다.

**(2) "이 한계가 몇이지? 최대의 95%인가?"**
- **다릅니다. 한계는 pool의 100 %입니다**(`> f.kvCapacity`). 8B 엔진 하나의 pool은 해설 페이지 §3 기준 1,037,648 토큰입니다. 이 값은 제가 따로 확인하지 않았습니다.
- 0.95는 위의 `room`(정렬의 세 번째 기준)에만 남아 있습니다.

**(3) "proj + P_q + min(h, E[L])는 뭐지? 여기서도 생존함수가 쓰이나?"**
- 생존함수는 **두 곳에서** 쓰입니다(코드 사실).
  - outflow의 완료 확률 p_r과, 거기서 1.65σ를 뺀 하한
  - E[L] = Σ S(x)/S(0)
- n × h 성장은 확률적인 값이 아닙니다. decode 중인 요청이 step마다 한 토큰씩 자란다는 **결정적인** 양입니다.
- 내 추론으로 덧붙일 세부 사항이 두 가지 있습니다.
  - h 안에 끝나는 요청도 h만큼 성장한 것으로 셉니다. 그런데 유출은 지금의 kv_r만 뺍니다. 그래서 끝나는 요청 하나마다 최대 h 토큰을 많게 잡고, 이는 보수적인 방향입니다.
  - n(`decodeBatchOf`, `:823-837`)에는 엔진 대기열로 돌아간 decode 요청이 포함됩니다. outflow는 이들을 뺍니다.
  - min(h, E[L])은 E[min(L, h)] 이상입니다(min(·, h)가 오목 함수이므로). 이것도 보수적인 방향입니다.

**(4) "처음에는 prefill만 더한 거고, 뒤 항은 h-step 동안 자라나도 괜찮겠냐를 보는 건가?"**
- 첫 부분은 **맞습니다.** 정확히는 지금의 물리 KV에 미계산 prompt 전부와 q의 (prompt − hit)를 더한 값입니다.
- 뒤 항은 **반만 맞습니다.**
  - 성장을 더하는 것은 맞습니다. 하지만 유출 하한을 빼므로 "자라나도 괜찮나"만 보는 식은 아닙니다.
  - 묻는 것도 메모리가 아니라 **토큰 간격**입니다.

**(5) "아직 일어나지 않은 유출은 안 본다고 했는데 이걸 보는 건 괜찮나?"**
- **지적이 맞습니다.** "유출을 미리 빼지 않는다"는 원칙은 첫 부분(memStock)에만 적용됐습니다.
- 둘째 부분은 유출을 하한으로 미리 빼고, 도착은 0으로 둡니다. EXP-114가 지적한 것과 같은 비대칭입니다(`:2231-2236` 주석: "It prices departures and not arrivals, so it forecasts a drain that the arrivals then fill").
- 같은 `newKv`(proj + cost)가 판정 1·2의 `meanAfter`(`:2249`)와 정렬의 `room`에도 들어갑니다.
- 둘째 부분은 혼자 거절하지 않으므로(아래 (6)), **결정에 실제로 영향을 주는 불일치는 판정 1·2의 step 시간 계산 쪽에 있습니다.** 코드 주석은 이를 의도한 것으로 적었습니다(`:2239-2241` "proj is untouched everywhere else, because the pace ceiling is a different question"). 질문 2(h step 정보의 일관성)에서 다룰 지점입니다.

**(6) "투영은 자랄 양만 추가되니 첫 번째보다 무조건 큰 값이 나올 것 같은데"**
- **다릅니다.** 이유는 세 가지입니다.
  1. proj는 유출을 빼므로 지금 KV보다 작아지는 경우가 많습니다. EXP-170(8B × 8, v0.6, 2회)에서 논리 KV가 capMem의 0.95배 이상인 표본만 모으면, proj ÷ 논리 KV 중앙값이 0.936 / 0.937이고 outflow ÷ 논리 KV가 0.081 / 0.081이었습니다(`EXP-170_8instance-standard-budget.md:71`). EXP-114는 "proj − 한 h 뒤 실제 KV" 중앙값이 −81,240 토큰(−5.3 %)이었습니다(`fluidserve.go:2223-2228` 주석).
  2. 단위가 다릅니다. 첫 부분은 물리 KV(공유 prefix block을 한 번만 셈), 둘째 부분은 논리 KV(공유 block을 요청마다 셈)입니다. EXP-16에서 논리 7.0M 대 물리 약 0.6M, 비율 약 0.09였습니다(`:1440-1442` 주석).
  3. 비교하는 한계가 다릅니다(pool 대 capKv).
- **항상 성립하는 관계는 따로 있습니다. paceKv가 참이면 판정 1(gate)도 참입니다.** 코드에서 이렇게 유도됩니다.
  - gate가 불가 판정을 내리는 조건(`:2332-2340`, `gateSlack=1.0`(`config.go:964`), `ownBudgetGate=false`): `corr·(c0 + cKv·newKv + cN·(n+1) + f'·(t_pre' − c0)) > min(B_q, B_min)·1.0`
  - paceKv가 참이 되는 조건: `corr·(c0 + cKv·newKv + cN·n + f·(t_pre − c0)) > B_min·1.0`
  - gate 쪽 좌변이 항상 더 크고 우변은 항상 같거나 작습니다. 좌변이 큰 이유는 세 가지입니다.
    - 요청 수가 n+1이다.
    - prefill 몫에 q의 prefillCharge가 더해져 f' ≥ f이다.
    - t_pre가 chunk 크기에 대해 증가한다고 가정했다. 이 가정은 프로파일의 성질이라 코드로 증명되지는 않습니다.
  - 해설 페이지는 capKv를 "판정 1을 지킬 수 있는 최대 KV"라고 적었지만, 정확히는 **판정 1보다 느슨한 같은 종류의 제약**입니다.

**(7) "이 조건에 걸려서 막히는 경우가 실제로 얼마나 되나?"**

카운터의 단위부터 정리합니다. 단위는 **"결정 1회 × 인스턴스 1대 평가"**입니다. 요청 수가 아닙니다.
- pend된 요청이 500 ms마다 다시 물으면, 그때마다 모든 인스턴스를 다시 평가하고 다시 셉니다.
- 예를 들어 8B r1에서 결정 수 1,440,682(route 555,118 + pend 825,448 + shed 60,116)에 8을 곱한 값이 평가 수 11,525,456과 정확히 같습니다.
- "sole"은 판정 7개(unpredictable, gate, incumbents, memory, pace_kv, deadline, price) 가운데 그것 하나만 걸린 평가입니다(`:2500-2507`).
- 값은 각 run의 `server_metrics/scheduler.jsonl` 마지막 줄에서 읽었고, tier 합계입니다.

| run (실측, ladder 채점과 무관한 scheduler 카운터) | 함대 | 후보 평가 | memory 걸림 | memory 단독 | pace_kv 걸림 | pace_kv 단독 |
|---|---|---|---|---|---|---|
| EXP-178 r1 `261123_1907_exp178hr1_fsxdual_shift62` (v0.61) | 8 × 8B | 11,525,456 | 1,966,624 | 865,965 | 1,015,018 | 0 |
| EXP-178 r2 `261123_2017_…` (v0.61) | 8 × 8B | 11,274,032 | 1,856,990 | 774,215 | 939,232 | 0 |
| EXP-177b r1 `…fsxdual_shift62h` (v0.61, 절반 budget, 1회) | 8 × 8B | 7,502,280 | 172,951 | 57,576 | 1,161,613 | 0 |
| EXP-178b r1 / r2 `…fsxdual_shift` (v0.61) | 4 × 70B TP2 | 988,576 / 1,010,684 | 8,706 / 7,218 | 3,317 / 3,012 | 190,685 / 206,630 | 0 / 0 |
| EXP-180 자료 조사만 r1 / r2 (v0.61) | 4 × 70B | 1,823,408 / 1,880,264 | 589,962 / 612,360 | 209,024 / 205,915 | 182,157 / 171,867 | 0 / 0 |
| EXP-180 대화만 r1 / r2 `…fsxdual62_onlychat25` (**v0.62**) | 4 × 70B | 1,999,076 / 1,946,374 | 0 / 0 | 0 / 0 | 514,766 / 501,118 | 0 / 0 |
| 시뮬레이터 `finite_check/k1_fsmetrics.jsonl` 마지막 줄 (v0.62, BLIS, shift trace, 결정적 1회) | 4 × 70B | 1,003,044 | 2,674 | 1,297 | 205,058 | 0 |

- 위에 없는 stock/dual run(EXP-177 A 2회, EXP-180 coding agent만·대화만 v0.61)까지 합쳐 **실측 15 run 전부 pace_kv 단독이 0입니다.**
- **memStock이 실제로 막는 함대는 8B 표준 budget**입니다. 단독 거절이 평가의 7.5 % / 6.9 %입니다.
- 70B 섞인 trace에서는 거의 막지 않습니다(평가 약 100만 중 약 3천). 70B 자료 조사만에서는 다시 큽니다(약 21만).
- 참고로 λ에 기록되는 `memStockSole`은 판정 5(price)를 따지지 않습니다. 그래서 카운터의 "memory 단독"보다 넓은 집합입니다.

**(8) "이 조건이 어떤 의의가 있어서 여기 있나?"**
- **이력(코드 사실)**: 이 플래그는 v0.3부터 기본으로 켜져 있었습니다. 도입 근거는 EXP-98입니다. 보정 계수를 인스턴스마다 따로 두는 변경과 함께 켰을 때 76.2, 이것만 켰을 때 67.8, 둘 다 껐을 때 68.9였습니다(`config.go:689-704`).
  - 당시 근거 주석(`:2359-2381`)의 요지는 이렇습니다. capMem(0.95)은 pool이 거의 찰 때까지 아무것도 거절하지 않는다. capKv는 계산은 되지만 `room`에만 쓰인다. 그래서 속도 상한을 가능 판정에 넣으려고 이 조건을 넣었다.
  - 도입 커밋 `a6f0d95`에서도 capKv와 gate 식은 지금과 같고, 기본값도 `gateSlack=1.0`, `ownBudgetGate=false`였습니다. 그때 arm들이 gate 관련 플래그를 다르게 줬는지는 확인하지 않았습니다.
- **v0.62에서 남은 효과는 두 가지입니다.**
  1. 가능 판정에는 효과가 없습니다(위 유도와 15 run의 0).
  2. **μ의 입력을 바꿉니다.** `c.paceSole = (overGate || overIncumbents) && !unpredictable && !overMemory && !overDeadline`(`:2415`)에서 `overMemory`가 paceKv를 포함합니다. 그래서 paceKv가 같이 걸린 후보는 route되지 못하더라도 `noteUnmetPace`(`:1784-1786`), 즉 시간 쪽 받지 못한 수요에 기록되지 않습니다.
- 그 결과, 해설 페이지 §16의 E1(이 조건 제거)과 EXP-178의 "결정이 바뀌지 않을 것"이라는 예측은 **그대로는 성립하지 않습니다.** 조건을 빼면 paceSole인 후보가 늘고, 부족도 s가 커지고, μ가 오를 수 있습니다. 그 크기는 기존 카운터로 알 수 없습니다. 결정을 사유 조합별로 세는 mask 카운터는 `--fluidserve-shadow-variants`를 켜야 나오는데, 꺼져 있습니다.

---

### 3. 사용자 의견에 대한 내 판단

- **이 조건을 빼는 것**: 서술은 단순해집니다(판정 4가 메모리만 묻게 됨). 하지만 위 2번 효과 때문에 결정 규칙이 바뀌는 변경이므로 버전 후보로 재야 합니다. 정말로 결정이 안 바뀌는 정리를 원하면 순서가 둘입니다.
  1. paceSole 정의에서 paceKv를 빼는 것(즉 memStock만 보게)을 먼저 하고,
  2. 그 다음 조건을 지웁니다.
  - 1단계만으로도 μ가 바뀌므로, 어느 쪽이든 측정이 필요합니다.
- **메모리 쪽에 비어 있는 것은 성장입니다.**
  - 기록: EXP-180 자료 조사만(4 × 70B, v0.61, 2회)은 preemption이 6,807 / 6,636, admitted가 97.78 / 97.44였습니다. v0.62 명세 §3도 원인을 "받은 뒤 자라는 KV를 세지 않는다"로 적었습니다.
  - 내 추론: 원칙을 "이미 받아들인 요청이 확실히 쓸 양(성장)은 세고, 일어날지 모르는 유출은 미리 빼지 않는다"로 다시 쓰면 일관성이 생깁니다. 성장을 더하면 인스턴스가 한계보다 그만큼 아래에 머무는 안전한 방향이고, 유출을 미리 빼면 한계보다 그만큼 위에 머무는 위험한 방향이기 때문입니다.
  - 다만 창을 h로 잡으면 h가 다시 들어옵니다.
  - 과하게 예약하면 pend가 늘어 첫 토큰을 놓치는 경로가 생깁니다. EXP-172 후보 2는 메모리 불가 판정 1,200만 회, admitted 84.51로 실패했습니다.
  - 그래서 이 방향은 제안으로만 둡니다.

---

### 4. 해설 페이지(v0.61 guide)와 코드의 차이

1. **§8 capKv 정의**: "판정 1을 지킬 수 있는 최대 KV / meanAfter = B_min이 되는 KV"라고 적었습니다. 코드는 n(n+1이 아님), effectivePrefill(q의 prompt를 더하지 않음), B_min(min(B_q, B_min)이 아님)으로 역산합니다. 그래서 판정 1보다 **느슨하고**, 혼자 거절하지 않습니다(실측 15 run 모두 0). §16 ③도 "더 느슨한 같은 종류의 제약이라 판정 1이 항상 같이 걸린다"로 고쳐야 합니다.
2. **§16 E1의 예측 "어느 지표도 다르지 않다"**(그리고 EXP-178:154): paceSole을 거쳐 μ가 바뀌므로 확실하지 않습니다(`:2415`, `:1784`).
3. **§9.3 장부 규칙**: "unmetKV: 다른 판정에도 함께 걸린 경우는 세지 않습니다"라고 적었습니다. 코드는 판정 5(price)가 같이 걸려도 셉니다(`:2413`). "unmetTime: 판정 1·2 하나 때문에만"도 정확히는 "1·2 중 하나에 걸리고, 3과 4(**둘째 부분 포함**)에는 안 걸림, 5는 따지지 않음"입니다.
4. **§8 "엔진이 preemption을 일으키는 조건도 정확히 이 합이 pool을 넘을 때"**: 과한 서술입니다. memStock은 성장을 세지 않으므로 그 안에서도 preemption이 납니다(EXP-180 자료 조사만 약 6.7천/run). vLLM에서는 실행 중인 요청이 다음 step의 block을 못 얻을 때 preemption이 나고, 대기 prefill은 block이 없으면 기다릴 뿐이라고 이해합니다. 이것은 제 이해이고, 이 저장소 코드로 확인하지는 않았습니다.
5. **§8·§5·§17 "첫 부분에서 h, z, 0.95가 빠졌다"**: 첫 부분에 대해서는 맞습니다. 하지만 **정렬의 KV 여유 `room`(세 번째 기준)에 capMem(0.95), proj(h, z), cost(min(h, E[L]))가 그대로 남아 있습니다**(`:2250`, `:2523`). §17 "h가 남은 곳" 목록에도 정렬을 더해야 합니다.
6. **§5(b) s_p = prefillSteps(effectivePrefill + "q의 prompt")**: 코드는 `prefillCharge` = (P_q − hit) × κ(prefix 보정 계수)를 씁니다(`:2216-2217`).
7. **§4 그림 "4 메모리: 지금 stock + 새 prompt ≤ pool"**: 둘째 부분(capKv)이 빠져 있고, "새 prompt"는 정확히 prompt − prefix hit입니다.
8. **§9.3 "처리 중 요청이 없으면 λ를 그대로 둡니다"**: v0.62에서는 0으로 둡니다(`nextKvPrice`, 커밋 `4983f00`). 속도를 아직 못 잰 경우만 이전 값을 유지합니다.
9. **§8 "1,100개 순간 중 1,099개에서 지금이 최대"**: 출처가 `evidence.md`가 아니라 `/home/nxclab/scratch/idea1124/synthesis_draft.md:23`(에이전트 종합 초안)입니다. 수치를 싣는 곳의 규칙에 맞춰 `evidence.md`에 근거를 옮기거나, 페이지에서 출처를 밝혀야 합니다.
10. **행 번호**: `fluidserve.go`의 인용 행(buildFlux 1202, expectedOutflow 1487, memStock 2392~2397, sortCandidates 2036)은 `4983f00`에서도 같습니다. `fluidserve_price.go`는 nextKvPrice 뒤로 **7행씩 밀렸습니다**(updateKvPrice 323 → 330, priceCandidate 399 → 406, lifetimeKvCost 291 → 298, computeHalfSecondMoment 275 → 282).

**관련 파일**
- `/home/nxclab/tools/wt-exp177-dual/pkg/scheduler/policy/fluidserve.go`
- `/home/nxclab/tools/wt-exp177-dual/pkg/scheduler/policy/fluidserve_price.go`
- `/home/nxclab/tools/wt-exp177-dual/pkg/scheduler/policy/fluidserve_capacity.go`
- `/home/nxclab/scratch/simreplay/finite_check/k1_fsmetrics.jsonl`
- `/home/nxclab/llumnix_reproduce/Agent_applications/agent_motivation_experiment/results/*/server_metrics/scheduler.jsonl`
- `/home/nxclab/llumnix_reproduce/project/guide/fluidserve-v0.61-guide.html`

참고: `project/guide/fluidserve-v0.62-guide.html`이 이미 있는데, v0.61 페이지와 바이트 크기와 수정 시각이 같습니다. 내용을 아직 고치지 않은 사본으로 보입니다.