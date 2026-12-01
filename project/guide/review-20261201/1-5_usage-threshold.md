# 질문 1-5: 판정 5, 사용량 문턱 판정 (λ·c + μ·a ≤ 1). v0.62 기준 코드 확인 보고

읽은 범위는 `/home/nxclab/tools/wt-exp177-dual`(브랜치 `exp180-v062`, 커밋 `4983f00`)의 `pkg/scheduler/policy/fluidserve_price.go` 전체와 `fluidserve.go`에서 이것을 부르는 곳입니다. 1a8ca1e에서 4983f00으로 오면서 바뀐 파일은 `fluidserve_price.go`와 그 테스트 둘뿐입니다.

v0.62에서 이 경로에 영향을 주는 플래그는 다음과 같습니다.
- `FS_KV_PRICE=dual`은 `--fluidserve-kv-price=dual`입니다(`set_scheduler_profiling.py:456`).
- `FS_INSTANCE_CAP=false`이므로 `applyInstanceCap`은 아무것도 하지 않습니다(`fluidserve_instancecap.go:245`).
- `FS_GATE_UTIL=1.0`, `FS_FORCE=false`, `FS_AFFINITY_METRIC=count`입니다.
- affinity 가중치는 컴파일 기본값 1.0입니다(`cmd/config/config.go:663`).

---

## 0. 결론 요약

1. **"KV 한계 문제를 판정 4만으로는 막기 부족해서 판정 5가 생겼다"는 이해는 코드와 다릅니다.** 판정 5는 KV를 넘치지 않게 지키는 장치가 아닙니다. 수요가 공급을 넘었을 때 **누구를 받을지 고르는 배분 장치**입니다.
   - 자원은 둘이고, 자원마다 "한계"를 지키는 판정과 "배분"을 맡는 문턱 변수가 짝을 이룹니다.
   - KV: 한계는 판정 4의 첫 부분(물리 KV stock ≤ pool), 배분은 λ입니다.
   - GPU 시간: 한계는 판정 1·2(gate, 처리 중 요청 보호), 배분은 μ입니다.
   - 사용자가 "괜찮다"고 하신 "batch(TBT) 한계에 닿아 막히는 경우"에도 μ 쪽이 똑같이 작동합니다. 8B 절반 budget에서 생긴 이득은 거의 전부 μ 쪽에서 나왔습니다. T(μ만, 1회) 87.28, D3(λ+μ, 1회) 87.43, v0.6(2회) 75.45입니다(evidence.md §13.2).
2. **받아들인 뒤에 자라는 KV 때문에 생기는 preemption은 판정 4도 판정 5도 막지 않습니다.** 근거는 EXP-180 자료 조사만(70B ×4, v0.61, 2회)입니다. preemption이 6,807·6,636회 남았고, admitted는 97.78·97.44였습니다.
3. **수요와 공급의 뜻**
   - 수요 = 지금 쓰는 양 + 직전 엔진 상태 이후 자리를 못 찾은 요청들의 양입니다.
   - 공급(KV) = 물리 KV pool 토큰 수입니다.
   - 공급(GPU 시간) = iteration 하나에서 요청 작업에 쓸 수 있는 시간, 즉 B_min − corr·c0입니다.
4. **판정 1~4와 판정 5가 묻는 것이 다릅니다.**
   - 판정 1~4는 "지금 이 요청을 넣으면 무엇이 깨지는가"만 묻습니다. 그래서 포화 구간에서는 도착 순서대로 거절합니다.
   - 판정 5는 "이 요청 하나가 수명 동안 쓰는 자원이, 그 자원으로 받을 수 있었던 다른 요청 여럿의 몫인가"를 묻습니다.
   - 판정 5는 판정 1~4를 대신할 수 없습니다. λ = μ = 0인 동안에는 아무것도 막지 않고, 문턱 변수는 시간 상수 H로 천천히 움직입니다.
   - 판정 5의 입력(받지 못한 수요)은 판정 1·2·4가 거부한 기록에서 나옵니다.
5. **v0.62의 변경**: decode 중인 요청이 없는 인스턴스에서는 λ = μ = 0으로 둡니다. v0.61은 이전 값을 그대로 두었고, 그 때문에 빈 인스턴스가 잠겼습니다(EXP-180).
6. **"v0.62에서 판정 5만 끈" ablation은 없습니다.** 코드에도 "물리 stock 메모리 판정 + λ = μ = 0" 모드가 없습니다. 효과의 근거는 서로 다른 것을 같이 바꾼 비교들을 맞춰서 읽은 것입니다(§5).

---

## 1. 코드가 실제로 하는 것

### 1.1 판정식과 두 사용량 c, a

`fluidserve_price.go:406-419` (priceCandidate):
```go
c.priceCost = p.lifetimeKvCost(req, c.prefillRaw)
c.priceCharge = f.kvPrice * c.priceCost
if kvPricePaced(p.cfg.kvPrice) {
    c.paceUse = p.paceUse(f, req, c.prefillRaw, c.priceCost)
    c.priceCharge += f.paceMu * c.paceUse
    return (f.kvPrice > 0 || f.paceMu > 0) && c.priceCharge > 1
}
```

**c는 KV × 시간입니다** (`lifetimeKvCost`, :298-307). 코드는 `return math.Max(0, newPromptTokens)*el + half`입니다.
- `newPromptTokens = prefillRaw` = prompt − 이 인스턴스의 prefix hit입니다(`fluidserve.go:2136-2144`). 그래서 c는 인스턴스마다 다릅니다.
- `el = req.expectedToks` = 클래스 길이 분포의 E[L]입니다(`fluidserve.go:637` `requestBudget`). 요청 하나하나를 따로 예측한 값이 아닙니다.
- `half` = 클래스 프로파일의 E[L²]/2 = ∫x·S(x)dx입니다(`computeHalfSecondMoment` :282-294). 프로파일이 없으면 E[L]²/2를 씁니다.
- 단위는 KV 토큰 × step입니다.

**a는 GPU 시간입니다** (`paceUse`, :167-182). 단위는 ms입니다.
```go
work = prefillSteps(newPrompt, f.chunk) * math.Max(0, tp-c0)        // ① prefill 작업 (corr 없음)
use := work + corr*(cN*el+cKv*kvCost)                                 // ② decode, kvCost = c
if b := req.nominalMs; b > 0 && !math.IsInf(f.gateAllowance, 0) && b < f.gateAllowance {
    use += corr * c0 * el * (1 - b/f.gateAllowance)                   // ③ 판정선을 조이는 비용
}
```
- ②에 c가 들어 있습니다. KV를 쥐고 있으면 매 step 시간이 길어지기 때문입니다. 그래서 c가 큰 요청은 두 문턱 모두에서 무겁게 매겨집니다.
- ③의 B_min은 `f.gateAllowance`입니다. 남은 허용치가 빈 인스턴스의 step 시간 이상인 처리 중 요청들 가운데 명목 budget의 최솟값입니다(`fluidserve.go:1317-1333`). 빈 인스턴스에서는 +Inf이므로 ③이 붙지 않습니다.
- (내 해석) ③은 이렇게 유도됩니다. q가 들어오면 iteration 길이의 상한이 B_min에서 B_q로 줄어듭니다. 그러면 iteration마다 고정 비용 c0이 차지하는 비율이 c0/B_min에서 c0/B_q로 늘어납니다. q가 머무는 E[L] iteration(각 약 B_q ms) 동안 고정 비용에 더 쓰는 시간은 E[L]·B_q·(c0/B_q − c0/B_min) = c0·E[L]·(1 − B_q/B_min)입니다.

**단위가 맞는 이유**: λ는 1/(토큰·step), μ는 1/ms입니다. 그래서 λc와 μa는 단위가 없는 수가 되어 더할 수 있습니다. 비교 기준 "1"은 요청 하나의 가치입니다(주석 :13-15 "value (1 per request: the scored metric counts requests)").

**이 식이 하는 일**
- 한 자원만 모자라면 다른 쪽 항은 0이므로 c ≤ 1/λ 또는 a ≤ 1/μ가 됩니다.
- 둘 다 모자라면 합으로 봅니다. 예를 들어 λc = 0.6, μa = 0.5이면, 각 문턱 하나만 보면 통과지만 합이 1.1이라 거절됩니다.

### 1.2 수요와 공급: 부족도 u, s

| | KV 쪽: u → λ | GPU 시간 쪽: s → μ |
|---|---|---|
| 공급(분모) | 물리 KV pool 토큰 수 `NumTotalGpuTokens` (`fluidserve.go:1213`) | iteration 하나에서 요청 작업에 쓸 수 있는 시간 `f.gateAllowance*p.gateUtil() - corr*c0` (:373). gateUtil = 1.0이므로 B_min − corr·c0 |
| 지금 쓰는 양 | 물리 KV 사용량 `NumUsedGpuTokens` + 아직 계산되지 않은 prefill 토큰(엔진 waiting + 처리 중 prefill + dispatch했지만 아직 보고되지 않은 것; `fluidserve.go:1226-1229`). 식은 `kvShortage` :266 | `f.meanStep - corr*c0` = corr·(c_kv·kv + c_n·n + f_pre·(t_pre − c0)). 모델로 계산한 지금 iteration 시간 가운데 요청에 따라 달라지는 부분입니다(`fluidserve_capacity.go:401-425`, `fluidserve.go:1309`) |
| 받지 못한 양 | 이 인스턴스에서 **판정 4의 stock 조건만으로** 막힌 요청들의 prompt − prefix hit (:359-366, `extra / f.kvCapacity`) | 이 인스턴스에서 **판정 1 또는 2만으로** 막힌 요청들의 a ÷ E[L], 즉 iteration당 사용량 (:375-381) |
| 식 | u = (kvPhysical + pendingPrefill + Σ unmetKV) ÷ pool | `s = (f.meanStep - corr*c0 + extra) / capPer`. capPer ≤ 0이거나 +Inf(빈 인스턴스)이면 s = 0 (:379-382) |

**받지 못한 양을 적는 곳** (`fluidserve.go:1777-1788`):
```go
if kvPriceStockLike(p.cfg.kvPrice) {
    for i := range cands {
        if cands[i].memStockSole { p.noteUnmetKv(cands[i].flux.id, req.id, cands[i].prefillRaw) }
        if kvPricePaced(p.cfg.kvPrice) && cands[i].paceSole && req.expectedToks > 0 {
            p.noteUnmetPace(cands[i].flux.id, req.id, cands[i].paceUse/req.expectedToks)
        }
    }
}
```
- 이 코드는 `if best.feasible { ... return }`(:1768-1775) 뒤에 있습니다. 그래서 **어느 인스턴스도 가능하지 않을 때만** 실행됩니다. 그 뒤에는 pend(:1793) 또는 reject(`FS_FORCE=false` → `case !p.cfg.enableForce: shedReason = "no_feasible"` :1843)가 이어집니다.
- `memStockSole`(:2413)은 `memStock && !paceKv && !unpredictable && !overGate && !overIncumbents && !overDeadline`입니다.
- `paceSole`(:2415)은 `(overGate || overIncumbents) && !unpredictable && !overMemory && !overDeadline`입니다.
- **둘 다 판정 5 자체가 거절했는지는 보지 않습니다.** 이 두 값은 priceCandidate(:2418)보다 먼저 계산되기 때문입니다.
- 기록은 인스턴스마다 요청 id를 키로 하는 map입니다(:155, :218). 이 map은 그 인스턴스의 엔진 상태가 새로 반영될 때 비워집니다(:364, :378).
  - 그래서 같은 요청은 상태 구간 하나에 한 번 세어집니다.
  - pend가 이어지면 다음 상태 구간에서 다시 세어집니다. 즉 들어온 흐름(flow)이 아니라 **지금 대기 중인 양(stock)**으로 세어집니다.
  - 그 요청을 같은 이유로 거부한 **모든 인스턴스에 각각** 적힙니다. 이것이 R35입니다(§7).

**판정 4의 둘째 부분(capKv, `paceKv`)으로 막힌 요청은 어느 기록에도 들어가지 않습니다.** memStockSole은 `!paceKv`를, paceSole은 `!overMemory`를 요구하기 때문입니다.

### 1.3 문턱 변수 λ, μ가 생기고, 움직이고, 0으로 돌아가는 규칙

`nextKvPrice` (:228-259). λ와 μ가 같은 함수를 씁니다. μ는 `nextKvPrice(st.mu, s, dtS, horizonS, residentPaceEntry(...))`(:383)입니다.
```go
if !(entryCost > 0) { return 0 }                         // v0.62: decode 중인 요청 없음 → 0
if !(horizonS > 0) || math.IsNaN(u) { return lambda }    // 속도를 아직 못 잼 → 유지
floor := 1 / entryCost
if lambda <= 0 { if u <= 1 { return 0 }; lambda = floor } // 처음 생김
if dtS > horizonS { dtS = horizonS }
lambda *= math.Exp((u - 1) * dtS / horizonS)
if lambda < floor { return 0 }                           // 0으로 돌아감
```

- **진입값의 E**
  - KV 쪽 E는 `residentEntryCost`(:312-325)입니다. decode 중인(waiting이 아닌) 처리 중 요청들의 `kv_r·R_r + R_r²/2` 가운데 최댓값입니다.
  - 여기서 kv_r = prompt + 지금까지 만든 토큰 수, R_r = 생존함수로 낸 기대 남은 길이입니다(`fluidserve_registry.go:887-940`).
  - 시간 쪽 E는 `residentPaceEntry`(:187-200) = corr·(c_n·R + c_kv·(kv·R + R²/2))의 최댓값입니다.
  - 그래서 처음에는 문턱 1/λ = "지금 처리 중인 어떤 요청이 앞으로 쓸 양보다도 큰 요청만 막는다"에서 시작합니다.
  - 처음 생긴 그 상태에서도 바로 exp((u−1)Δt/H)를 곱합니다.
- **0으로 돌아가는 기준인 floor**는 진입했던 때의 값이 아닙니다. **매 상태마다 그때 처리 중인 요청들로 다시 계산한 1/E**입니다.
- **H** = `horizonSteps × pace / 1000`(:339-343)입니다. h = 100이고, pace는 마지막으로 잰 평균 step 시간이며, 없으면 meanStep을 씁니다. Δt는 H에서 잘리지만(:251-253) u와 s에는 위 한계가 없습니다.
- **갱신 시점**: updateKvPrice는 결정 때 buildFlux에서만 불립니다(`fluidserve.go:1473`; buildFlux는 `fluidserve.go:561`에서만, 그 caller는 :689). 결정할 때 새 엔진 상태가 보이면 그때 갱신합니다. 타이머로 도는 것이 아닙니다.

### 1.4 결정에 들어가는 두 경로

1. **가능 여부** (`fluidserve.go:2418-2425`): `overPrice := kvPriceDecides(...) && priceRefuses`, `if overPrice { c.feasible = false }`. 거절 이유는 "price"로 셉니다.
2. **정렬** (`sortCandidates` :2062-2085): 순서는 가능 여부 → affinity 점수(w = 1, count 방식이므로 sameCount/maxN) → `if c[a].feasible && c[a].priceCharge != c[b].priceCharge { return c[a].priceCharge < c[b].priceCharge }` → room → id입니다.
   - (내 추론) 같은 클래스 수가 같은 후보끼리는 λ = μ = 0인 인스턴스(charge 0)가 문턱이 있는 인스턴스보다 먼저입니다. 그다음은 q가 가장 싸게 매겨지는 인스턴스입니다. prefix hit가 많으면 c와 prefill 작업이 줄고, corr와 B_min도 인스턴스마다 다릅니다.

---

## 2. "못 들어온 요청이 많아지기 시작하면" 무슨 일이 일어나는가 (코드 순서)

1. 요청 q에 대해 어느 인스턴스도 가능하지 않으면, q를 판정 4의 stock 조건만으로 거부한 인스턴스마다 prompt − hit를 적고, 판정 1·2만으로 거부한 인스턴스마다 a/E[L]을 적습니다. 그 뒤 q는 pend되거나 reject됩니다.
2. 그 인스턴스에 새 엔진 상태가 오면 u 또는 s에 그 합이 더해집니다. 1을 넘으면 λ 또는 μ가 진입값으로 생깁니다.
3. 받지 못한 수요가 남아 있는 동안 문턱 변수는 상태마다 exp((u−1)Δt/H)배로 커지고, 문턱 1/λ과 1/μ는 내려갑니다.
4. c나 a가 큰 요청부터 그 인스턴스에서 판정 5로 거절됩니다. **판정 1~4로는 지금 들어갈 수 있어도 거절됩니다.** 그러면 처리 중 요청이 끝나면서 생기는 빈자리를 c와 a가 작은 요청이 먼저 씁니다.
5. 판정 5만으로 거절된 요청은 받지 못한 수요로 적히지 않습니다. 그래서 받지 못한 수요가 줄고, u < 1이 되면 λ가 상태마다 줄어듭니다. 1/λ이 "지금 처리 중인 요청 가운데 남은 사용량의 최댓값"을 넘으면 λ = 0이 됩니다.
   - 단, 판정 5와 판정 4에 함께 걸린 요청은 계속 적힙니다. §7 (1)에서 다룹니다.
6. v0.62에서는 decode 중인 요청이 하나도 없으면 그 상태에서 바로 λ = μ = 0이 됩니다.

---

## 3. 설명용 숫자 예시 (8B 인스턴스 하나)

모든 숫자는 계산 과정을 보여 주려고 고른 값입니다. c 값은 가이드 9.1의 설명용 값(chat 약 34만, deepresearch 약 430만 KV토큰·step)을 그대로 썼습니다.

| 시각 | 상태 | 계산 | 결과 |
|---|---|---|---|
| 0 s | pool 100만, 물리 96만 + 대기 prefill 3만 | u = 0.99 | λ = 0, 판정 5는 모두 통과 |
| 0~0.5 s | 클러스터 어디에도 들어가지 못한 요청 20개가 이 인스턴스에서 판정 4만으로 거부되어 pend. prompt 합 6만 | 기록 합 6만 | (R35: 같은 20개가 다른 인스턴스들에도 각각 6만으로 적힘) |
| 0.5 s | 새 엔진 상태 | u = (96만 + 3만 + 6만)/100만 = 1.05. 처리 중 요청의 남은 c 최댓값 300만 → λ = 1/300만, × exp(0.05 × 0.5/4) = ×1.0063 | 문턱 1/λ ≈ 298만 |
| 직후 | deepresearch(c 430만), chat(c 34만) 도착 | λc = 1.44 / 0.11 | deepresearch는 판정 4로는 들어갈 수 있어도 이 인스턴스에서 거절, chat은 통과 |
| 4 s(= H) 동안 u = 1.05 유지 | | × e^0.05 = 1.051 | 문턱 ≈ 284만 |
| 같은 4 s 동안 u = 1.5였다면 | 예: 중복 기록으로 부풀려진 경우 | × e^0.5 = 1.65 | 문턱 ≈ 181만 |
| 수요가 사라져 u = 0.9 | | H마다 × e^−0.1 → 문턱 × 1.105 | 284만 → 300만을 넘는 데 약 0.56 H ≈ 2.2 s, 그 뒤 λ = 0 |

시간 쪽도 같은 구조입니다(역시 설명용 숫자). B_min = 50 ms(chat이 있음), corr·c0 = 15 ms이면 공급은 35 ms/iteration입니다. meanStep 46 ms이면 지금 쓰는 양이 31 ms이므로 s = 0.89입니다. 판정 1만으로 거부되어 pend된 요청들의 a/E[L] 합이 5 ms이면 s = 36/35 = 1.03이 되어 μ가 생깁니다. 그러면 a가 큰 요청(긴 prefill, 긴 decode)부터 막힙니다.

---

## 4. 판정 1~4는 왜 필요하고, 무엇을 못 하길래 판정 5가 필요한가

**판정 1~4가 하는 일**: "q를 지금 넣으면 처리 중 요청의 토큰 간격, q 자신의 첫 토큰, KV pool이 깨지는가"를 지금 상태와 q 하나의 즉시 영향으로 판정합니다. 이것이 SLO를 지키는 장치입니다.

**판정 1~4가 못 하는 일**: 같은 자원을 더 많은 요청이 쓸 수 있었는지를 보지 않습니다. 그래서 포화 구간에서는 "가득 찼을 때 도착한 요청"이 막히고, 거절이 도착 순서와 도착 비율대로 떨어집니다.
- 코드 주석이 이 논리를 그대로 적고 있습니다(:51-56): "the memory test refuses whichever request arrives when the projection is full, which on the 8B fleet is chat in proportion to its arrivals (EXP-114 section 13.42) … The price refuses by cost per unit of value".
- 측정: D0(문턱이 거의 켜지지 않음, 8B ×8, 1회)의 거절률은 chat 25.18 %, swe 48.47 %, deepresearch 28.31 %였습니다. A(2회 평균)는 2.47 / 6.13 / 40.30 %입니다(EXP-177, evidence §13.1).

**판정 5가 판정 1~4를 대신 못 하는 이유**
- λ = μ = 0이면 모두 통과시킵니다.
- 문턱 변수는 수명 동안 쓰는 양의 기댓값과 시간 상수 H(약 100 step)로 움직입니다. 이번 배치가 처리 중 요청의 토큰 간격을 지금 넘기는지는 보지 않습니다.
- 판정 5의 입력 자체가 판정 1·2·4의 거부 기록입니다.

**한쪽 자원의 배분만으로는 부족하다는 측정**: KV가 먼저 한계인 8B 표준 budget에서 μ만 둔 T(1회)는 76.47로, D3(2회 88.83 / 89.53)보다 낮았습니다(evidence §13.1).

**둘 다 못 하는 일**: 받아들인 뒤 자라는 KV입니다. stock 조건은 지금 쥔 양 + 미계산 prefill + q의 prompt만 셉니다. λ의 목표도 u = 1, 즉 수요 = pool입니다. 그래서 출력이 긴 요청만 오면 preemption이 남습니다(EXP-180 자료 조사만, 위 0.2).

---

## 5. 효과의 근거: 있고 없고가 어디서 드러났나

모든 run은 gateway `3590c1af`이고, 다른 세션과 비교할 때는 세션 간 문턱을 씁니다(모든 도착·거절률 4.6, admitted 1, goodput 5 %).

| 조건 | 비교 (무엇이 다른가) | 값 (모든 도착) | run 수 | 출처 |
|---|---|---|---|---|
| 8B ×8 표준 budget | D0(지금 논리 KV 메모리 판정, 문턱 단독 거절 16,726회로 사실상 꺼짐) vs A(stock 판정 + 받지 못한 수요로 오르는 λ) | 70.85 vs 88.41 / 88.64 | 1 vs 2 | evidence §13.1. 메모리 판정 정의도 다름 |
| 같은 조건 | T(λ 없음, μ만) vs D3(λ + μ) | 76.47 vs 88.83 / 89.53 | 1 vs 2 | 같은 곳. KV가 한계일 때 λ의 몫 |
| 같은 조건 | A vs D3(μ 추가) | 15개 지표 모두 차이 없음 | 2 vs 2 | evidence §13.1 |
| 같은 조건 | v0.6 vs D3 (cap, 메모리 판정, 문턱이 모두 다름) | 63.53 vs 89.18(평균) | 1(새 gw) vs 2 | evidence §10.1, §13.1 |
| 8B ×8 절반 budget | v0.6 / 후보 3 / PolyServe vs T / D3 | 75.45 / 75.50 / 74.88 vs 87.28 / 87.43 | 각 2 vs 각 1 | evidence §13.2. 토큰 간격이 한계일 때 μ의 몫 |
| 70B ×4 TP2 | cap만 끈 것 vs 후보 3(넘쳤을 때만 켜지는 λ), 같은 chain | 81.08 vs 82.62, 어느 지표도 다르지 않음 | 2 vs 2 | evidence §11.2 |
| 같은 조건 | v0.6 vs D3 | 80.69 vs 84.58. 모든 도착·admitted·거절률·goodput 차이 없음. chat 모든 도착 +11.19(좋음), deepresearch −17.06(나쁨), token goodput 11,763 vs 11,682 | 2 vs 2 | evidence §13.3 |

**판정 5만으로 불가가 된 평가 수**(요청 수가 아니라 평가 수이고, pend 중 다시 물을 때마다 셉니다):
- 8B 표준 D3 r1: deepresearch 4,465,535 · swe 264,879 · chat 218,216
- 70B D3 r1: deepresearch 296,269 · swe 48,628 · chat 28,615
- (EXP-178)

**읽는 법**
- 판정 5가 바꾸는 것은 받는 요청의 클래스 구성입니다. KV와 GPU 시간을 가장 많이 쓰는 deepresearch를 먼저 거절하고, chat·swe를 더 받습니다.
- 총 처리량이 오르는 것은 8B에서만 측정됐습니다. 70B에서는 같은 처리량에 구성만 바뀌었습니다.
- EXP-172에 옛 gateway에서 잰 "후보 3 대 cap만 끈 것"(76.00 대 66.49)이 있지만, evidence §10.3 규칙(대체 배치 20~54 %)에 따라 인용하지 않습니다.

---

## 6. v0.62에서 바뀐 것

- **diff** (`git show 4983f00`): `if !(entryCost > 0) || !(horizonS > 0) || math.IsNaN(u) { return lambda }`를 둘로 나눴습니다. decode 중인 요청이 없으면 `return 0`, 속도를 아직 못 쟀으면 유지합니다. 다른 파일은 바뀌지 않았습니다.
- **잠김의 메커니즘** (코드 + EXP-180 기록)
  1. v0.61에서는 문턱 변수가 오른 인스턴스의 처리 중 요청이 모두 끝나면 E = 0이 되어 μ가 그대로 남았습니다.
  2. 빈 인스턴스에서도 a는 prefill과 decode 항 때문에 0보다 크므로, μ·a > 1이 되어 모든 도착이 거절됐습니다.
  3. 그래서 처리 중 요청이 생기지 않았고, 갱신이 계속 앞의 return에서 끝나 μ가 다시 계산되지 않았습니다.
  - 빈 인스턴스는 capPer = +Inf라 s = 0이므로, 갱신이 실제로 돌았다면 μ는 줄었을 것입니다. 막힌 곳은 그 return 한 줄이었습니다.
- **수치** (70B ×4, 대화만 2.5배)
  - v0.61 r1 60.66: 엔진 8000의 출력 40,276 토큰, 다른 셋은 17.8~26.1 M
  - v0.61 r2 61.50: 한 인스턴스가 한 시간의 57 % 비어 있음
  - v0.62 2회 71.95 / 72.48(빈 시간 비율 0.08 이하), v0.6 68.42 / 67.89
  - v0.62와 v0.6은 token goodput(+5.2 %, 문턱 바로 위)을 빼면 차이 없음 (EXP-180, evidence §15)
- v0.61로 잰 나머지 결과는 다시 재지 않았습니다(2026-11-29 사용자 결정; 그 run들의 인스턴스별 빈 시간 비율은 0.00~0.01).

---

## 7. R35, 그리고 이번에 코드에서 더 본 것

**R35 (코드로 확인, 결함)**
- (가) :1779-1787은 모든 후보를 돌면서, memStockSole이나 paceSole인 인스턴스마다 그 요청의 전체 양을 적습니다. 요청 하나가 N대 클러스터에서 최대 N번 적히고, 인스턴스마다 u·s에 전체 양이 들어갑니다.
- (나) u·s에는 위 한계가 없습니다. 그래서 상태 하나에서 커지는 배율 exp((u−1)Δt/H)에는 제한이 없고, 줄어드는 배율은 최소 exp(−Δt/H)입니다.
- **SIM-06 근거** (결정론적 시뮬레이션, 70B TP2, 크기마다 1회)
  - 거절률: 4대 15.03 → 64대 26.57 → 128대 33.35 %
  - s의 p99: 4대 1.84, 64대 12.73
  - s > 1인데 엔진이 자기 허용치의 0.9 미만으로 돌던 비율: 10.6 % → 26.2 %
  - 인과는 아직 확인하지 않았습니다.
- 4대 실측에서도 같은 코드가 돕니다. 고치면(나눠서 적기, u·s를 [0, 2]로 자르기; revision.md R35) 4대 동작도 바뀝니다.

**추가로 본 것** (코드 사실 + 내 추론, 데이터로는 확인하지 않음)
1. **이미 문턱에 걸린 요청도 수요로 적힙니다.** memStockSole과 paceSole이 판정 5를 보지 않으므로(:2413-2418 순서), 그 인스턴스에서 이미 λc + μa > 1인 요청이 판정 4에도 걸리면 계속 u를 올립니다. 쌍대 변수 갱신에서 수요는 "지금 문턱으로 받을 수 있는 요청"이어야 하므로 일관되지 않습니다. 이 때문에 λ·μ가 계속 오를 수 있고, R35와 겹칩니다.
2. **pend 중인 요청은 상태 구간마다 다시 적힙니다.** u의 다른 항도 stock이라 단위는 맞습니다. 다만 첫 토큰 budget이 10 s인 deepresearch가 오래 기다리면 그동안 계속 들어가고, R35 때문에 m배가 됩니다.
3. **진입값을 계산하는 식이 도착 요청과 처리 중 요청 사이에서 다릅니다.** 도착 요청은 E[L²]/2를 쓰고 처리 중 요청은 (E[R])²/2를 씁니다. Jensen 부등식에 따라 (E[L])² ≤ E[L²]입니다. 그래서 막 시작한 처리 중 요청과 똑같은 요청이 도착해도, 진입하는 순간 이미 문턱을 넘습니다. 진입과 소멸 수준에만 영향을 줍니다.
4. **판정 2 거부가 다른 한계로 집계됩니다.** paceSole에는 판정 2(처리 중 요청 보호, 남은 허용치 기준)로만 막힌 거부도 들어가는데, s의 공급은 명목 B_min입니다. 다른 한계로 막힌 수요가 명목 한계 쪽 부족도에 더해지는 셈입니다.
5. **μ를 보여 주는 gauge가 없습니다.** 지금 남는 것은 s(`pace_shortage` :384), u(`kv_shortage` :389), 1/λ(`kv_price_threshold` :396)뿐입니다. 거절 counter도 λ와 μ를 나누지 않습니다(EXP-177 D3 r1 기록에 같은 지적).
6. **h가 들어가는 곳이 두 쪽에서 다릅니다** (질문 2와 연결됩니다). KV 쪽은 H를 통해서만 h를 씁니다. 시간 쪽 s는 meanStep을 쓰는데, meanStep은 effectivePrefill = max(대기 prefill, 관측한 prefill 비율을 h 동안 늘린 양)(:1303)을 h step에 걸쳐 평균한 값입니다. 그래서 μ는 h와 앞으로 들어올 prefill 추정에 의존합니다. A가 메모리 판정에 세운 "앞으로의 도착을 세지 않는다"는 원칙과 다릅니다. 정렬의 room도 proj(h step 예측)를 씁니다(:2219, :2523).
7. a의 prefill 항(①)에는 corr가 곱해지지 않고 decode 항(②)에는 곱해집니다. 영향은 작습니다.

---

## 8. 사용자 의견에 대한 판단

- **"KV 보호를 보완하려고 생긴 것인가"**: 그렇게 읽히기 쉬운 이력이 있습니다. 후보 3(EXP-172)의 u는 받지 못한 수요 없이 (물리 + 대기)/pool이라, 넘쳤을 때만 1을 넘었습니다. 그러다 D0(넘침을 없애자 선택도 사라짐)과 A(받지 못한 수요로 켜짐)를 거치면서 역할이 나뉘었습니다. 넘침은 stock 판정이 막고, 판정 5는 배분만 합니다. 이 분리가 v0.61·v0.62 설계의 핵심이므로 가이드에 이력으로 남기는 것이 좋겠습니다.
- **"batch 한계에서 막히는 건 괜찮다"**: 판정 1·2가 SLO를 지키는 점에서는 맞습니다. 그러나 요청 수를 목표로 두면, 도착 순서로 막는 것은 손해입니다. 8B 절반 budget(75 → 87)과 70B의 클래스 구성 변화가 그 근거입니다.
- **"1~4는 왜 필요한가"**: 좋은 질문이고, 논문 구성에도 바로 쓸 수 있습니다. 가이드 §16의 "자원 × (한계, 배분)"으로 쓰면, 판정 1~4는 primal feasibility, 판정 5는 그 쌍대 변수로 설명됩니다. 이렇게 놓으면 빈칸 두 개가 보입니다.
  - 판정 3(prefill 처리 능력)에는 짝이 되는 배분이 없습니다.
  - 받은 뒤 자라는 KV는 어느 쪽도 세지 않습니다.
- **같이 생각해 볼 것** (제안이며, 하나도 실행하지 않았습니다)
  1. **깨끗한 ablation**: "stock 판정만, λ = μ = 0"인 모드가 없습니다. 새 모드가 필요하므로, 결정론적 시뮬레이터로 먼저 돌리는 안을 사용자 결정 뒤에 할 수 있습니다.
  2. **gauge 추가**: μ gauge와 λ/μ별 거절 counter를 추가합니다. 결정은 바뀌지 않습니다.
  3. **R35 수정 때 같이 정할 것**: R35를 고칠 때 §7 (1)(이미 문턱에 걸린 요청은 수요에서 빼기)도 같이 정합니다. 둘 다 "무엇을 수요로 세는가"의 문제라서, 한 버전에서 함께 바꾸고 4대 실측 2회로 확인하는 편이 판정이 깔끔합니다.

---

## 가이드 페이지(v0.61)와 코드(v0.62)의 차이

참고: `project/guide/fluidserve-v0.62-guide.html`이 이미 있지만 v0.61 페이지와 바이트 단위로 같습니다(cmp 결과). 아직 고치지 않은 사본입니다.

1. **§9.3 "처음값의 뜻"**: "처리 중 요청이 없으면 … λ를 그대로 둡니다"는 v0.61 동작입니다. v0.62는 decode 중인 요청이 없으면 λ = μ = 0입니다(`fluidserve_price.go:229-236`). 값을 유지하는 것은 속도를 아직 못 쟀거나 u가 NaN일 때뿐입니다(:237-240).
2. **§9.3 "λ가 처음값보다 작아지면 → 0"**: 기준은 진입했던 때의 값이 아니라, 상태마다 그때 처리 중인 요청으로 다시 계산한 1/E입니다(:241, :255-257). 또 진입한 그 상태에서도 바로 exp((u−1)Δt/H)를 곱합니다.
3. **§9.3 unmet 정의 "다른 판정에도 함께 걸린 경우는 세지 않습니다"**: 판정 5 자체는 확인하지 않습니다(`fluidserve.go:2413-2415`가 :2418보다 먼저 계산됨). 또 "판정 4 하나"는 첫 부분(stock)만을 뜻합니다. capKv로 막힌 경우는 어느 기록에도 들어가지 않습니다.
4. **§9.3 "같은 요청이 500 ms 안에 여러 번 물어도 한 번"**: 정확히는 인스턴스마다, 엔진 상태 한 구간마다 요청 id로 한 번입니다. pend가 이어지면 다음 구간에 다시 세어집니다. 그리고 같은 이유로 거부한 **모든 인스턴스에 각각** 적힙니다(R35).
5. **§9.3 s의 분모**: 코드는 `B_min × gateUtil − corr·c0`입니다(:373). 지금은 FS_GATE_UTIL = 1.0이라 값은 같습니다. B_min은 "남은 허용치가 빈 인스턴스 step 시간 이상인 처리 중 요청의 명목 budget 최솟값"입니다(`fluidserve.go:1317-1333`).
6. **§9.3 "엔진 상태가 새로 올 때마다(약 500 ms) 잰다"**: 실제로는 결정할 때 새 상태가 보이면 갱신합니다(`fluidserve.go:1473`, :561, :689). 결정이 없으면 갱신도 없습니다.
7. **§9.4 시간 순서 예시**: 기록이 거부한 모든 인스턴스에 각각 들어간다는 점과, v0.62에서는 인스턴스가 비면 그 상태에서 바로 0이 된다는 점을 추가해야 합니다.
8. **§9 도입 "판정 5는 한계에 가까울 때 누구를 받을지"**: "u 또는 s가 1을 넘을 때, stock 판정 아래에서는 주로 받지 못한 요청이 생겼을 때"로 바꾸는 것이 정확합니다. 그리고 "KV를 넘치지 않게 지키는 장치가 아니며, 받은 뒤 자라는 KV는 판정 4·5 모두 세지 않는다"를 추가합니다(EXP-180 자료 조사만: preemption 6.7천 회/run, admitted 97.4~97.8).
9. **§4 그림 "4번 하나로만 막힌 곳 → KV 장부"**: "4번 첫 부분(stock) 하나로만"으로 고칩니다.
10. **§11 행 번호**: 기준이 1a8ca1e(exp177-dual)에서 4983f00(exp180-v062)으로 바뀌었습니다. `fluidserve_price.go`의 228행 뒤가 7행씩 밀렸습니다: lifetimeKvCost 291→298, computeHalfSecondMoment 275→282, updateKvPrice 323→330, priceCandidate 399→406. paceUse 167, nextKvPrice 228과 `fluidserve.go` 전체는 그대로입니다.
11. **§12 버전 표**: v0.62 행이 없습니다(판정 4·5는 v0.61과 같음, 빈 인스턴스에서 λ = μ = 0, 바이너리 `7617e00d`).
12. **§14.1 "시간 쪽 문턱은 거의 0에 머물기 때문입니다"**: 측정된 적이 없는 서술입니다. EXP-177에서 실행 전에 적은 예측이었고, μ gauge가 없으며 counter도 λ와 μ를 나누지 않습니다. 측정된 사실은 "A와 15개 지표 모두 차이 없음"뿐입니다.
13. **§17 "못 받은 수요가 여러 곳에 기록됨 … 크게 잡힐 수 있습니다"**: 이제는 코드로 확인된 결함 R35입니다. 부족도에 위 한계가 없다는 점과 비대칭 갱신을 포함하고, SIM-06 근거를 붙여야 합니다.
14. (가이드는 아니지만 같은 용어 문제) **evidence.md §13 머리말**의 "문턱 변수는 부족도 u가 1을 넘는 동안 내려가고(λ ← λ·exp((u−1)Δt/H)) 1 아래면 올라가 없어진다"는, 문턱 변수 = λ·μ라는 용어 정의와 반대입니다. u > 1이면 λ는 **오르고**, 내려가는 것은 문턱 1/λ입니다.