I read all seven reports and `survey.html` in `/home/nxclab/llumnix_reproduce/project/research/2026-12-14_baseline-hyperparameters/`. Citations are written as `file §section`: `LPL` = `llumnix-polyserve-lmetric.md`, `LLMD` = `llm-d.md`, `VR` = `vllm-router.md`, `SG` = `sglang-router.md`, `DY` = `dynamo.md`, `LL` = `lightllm.md`, `FS` = `fluidserve-v0.7-alpha-6.md`, `SV` = `survey.html`. **[inference]** marks my own reasoning, not something a report states.

## 0. How I read the request

You want a classification you can put in related work and §2. It has to give each adjacent system exactly one position per axis, so a reviewer cannot say a system was placed in two categories. It should also be the structure the motivation argument (claims 1–5) follows, with one axis per FluidServe contribution.

Two things in the evidence change the draft before any taxonomy is chosen.

1. **Claim 1 ("overreact: over-reject or over-admit") is true only for systems that have an admission test at all.** Most deployed routers in their default configuration never refuse or hold a priority-0 request:
   - Llumnix `load-balance` (LPL §1.1)
   - LMetric (LPL §3.3)
   - llm-d, both the default profile and the predicted-latency stack (LLMD §1.1 step 2, §3)
   - Dynamo with its default router configuration (DY §1)
   - SGLang, both upstream and the vendored gateway (SG A5, B2)
   - vLLM production-stack (VR §2.2)

   These systems do not react at all; every request is forwarded and waits in the engine queue. A more defensible claim 1 is: "existing systems either have no admission control, or admit through a fixed margin or threshold that is correct for one request mix and wrong for another."
2. **The classification rule has to be stated, or overlap returns.** Several systems have opt-in components that move them to another cell. I classify each row by (a) the configuration named in the row and (b) what happens to a request with default priority (priority 0). llm-d is the example: its predicted-latency stack computes SLO headroom, but it never rejects a priority ≥ 0 request (LLMD §3, `latency-slo-admitter` "Requests with priority ≥ 0 are never rejected because of an SLO"). Its admission cell is therefore "none", even though its routing uses predicted latency.

---

## A. Three hierarchical taxonomies

### Variants classified (one row each)

| # | Variant | Defining configuration (source) |
|---|---|---|
| 1 | Llumnix (load-balance) | upstream default `--scheduling-policy load-balance` (LPL §1.1) |
| 2 | Llumnix upstream `slo` policy | Alibaba `slo` policy, one cluster TTFT/TPOT pair, prefill/decode instance types only (LPL §1.1, §1.3) |
| 3 | Llumnix SLO (this repo, arm `slot75inc`) | per-request budgets plus the incumbent gate: the new request's predicted TPOT is compared with min(own budget, tightest budget on the instance) × 0.9 (LPL §1.3) |
| 4 | PolyServe paper | TPOT tiers, most-loaded server within the tier, lazy promotion, elastic pool, no drop path (LPL §2.1) |
| 5 | PolyServe port, paper arm `polyservept75` | admission-binds, KV admission, prefer-loaded, elastic and lazy promotion on (LPL §2.2) |
| 6 | PolyServe port, compiled defaults | admission-binds off (force-place), least-loaded, `demand` partition (LPL §2.2) |
| 7 | LMetric | paper score P-token × BS; code multiplies by BS + 1 (LPL §3) |
| 8 | llm-d default profile | queue 2 + KV 2 + prefix 3, `utilization-detector` filter (LLMD §1.2) |
| 9 | llm-d predicted-latency stack | Helm `latencyPredictor.enabled: true` (LLMD §1.2, §2.5) |
| 10 | llm-d with flow control | feature gate `flowControl` (LLMD §2.3) |
| 11 | Dynamo KV router, default | queueing off, additive KV-block cost (DY §1, §3) |
| 12 | Dynamo KV router with policy classes | EDF queues, busy thresholds, `controlled_delay` (DY §2.3, §4.2) |
| 13 | Dynamo Global Router | static grid from (ISL, TTFT/ITL target) to a pool (DY §2.7, §4.4) |
| 14 | Dynamo Planner (`optimization_target=sla`) | replica sizing from a performance model; the default target `throughput` uses static thresholds (DY §2.6) |
| 15 | LightLLM Past-Future (paper and branch `f50e841`) | sampled output lengths, future KV peak ≤ 95 % of capacity (LL §1.1–1.2) |
| 16 | LightLLM main (`c3c694a`) | EMA point estimate; switches to `max_new_tokens` at ≥ 85 % KV use (LL §1.3) |
| 17 | LightLLM PD master | `cache_aware` prefill side; decode side chosen at random weighted by future-peak ratio (LL §2) |
| 18 | SGLang upstream `sgl-router` (reorg) | `power_of_two`, all admission caps unset, no queue (SG A1–A2) |
| 19 | SGLang vendored gateway (`lib/sglang` 820e97d) | `cache_aware` 0.3 / 64 / 1.5, `--max-concurrent-requests` −1 (SG B1–B3) |
| 20 | vLLM router (Rust) | `cache_aware` default; concurrency cap 32,768 plus queue 100 / 60 s (VR §1.1–1.2) |
| 21 | vLLM production-stack | Helm default `roundrobin`; `loadaware` optional (VR §2.1) |
| 22 | FluidServe v0.7-alpha-6 (arm `fsxv07af`) | four trajectory judgments, loss routing, v0.62 hold/reject (FS §1–2) |

vLLM Rust "Program scheduling" (VR §1.2) is opt-in and agent-specific, so I left it out of the rows. If you need a cell for it: static KV watermarks plus waiting-count admission, priority/deadline used only to order resumes, KV-only bottleneck.

### Taxonomy 1 — "admission signal → resource → heterogeneity" (your sketch, made exact)

- **L1 Admission signal.** S0 none; S1 threshold on current load; S2 predicted latency vs SLO; S3 predicted memory vs capacity; S4 predicted latency and memory.
- **L2 Resource modelled.** None / KV only / latency only / both (defined exactly as axis B of Taxonomy 3 below).
- **L3 Heterogeneity.** H0 ignored; Hp priority only; H1 one SLO; H2 per-class partition; H3 per-request in a shared pool.

### Taxonomy 2 — "decision point → state horizon → protected party"

- **L1 Decision point.** E = engine-local batch admission; R = per-request cluster router; Q = router-side queue; P = pool/bucket selector; S = capacity planner.
- **L2 State horizon.** H0 no state; H1 current snapshot; H2 one-step prediction for the newcomer (its TTFT, TPOT at batch + 1); H3 trajectory to completion (future KV peak or forward simulation); H4 forecast of future arrivals.
- **L3 Protected party.** none; capacity (avoid eviction); the newcomer's own SLO; residents through a shared SLO; residents' tightest budget (snapshot); each resident's own deadline ladder.

### Taxonomy 3 (recommended) — four orthogonal axes, one per claim and contribution

- **A. Admission test, priority-0 request.**
  - A0 none: always forwarded.
  - A1 static operator threshold or cap on current state.
  - A2 a model predicts a future quantity and compares it with a target (SLO or capacity).
  - A– not a per-request component.
- **B. Bottleneck in the "instance is full" test.**
  - B0 no test (proxies only rank).
  - B1 KV/memory only.
  - B2 step time / latency only.
  - B3 both.
- **C. Heterogeneity and whose SLO is checked.**
  - C0 no latency target.
  - C0p priority or ordering only.
  - C1 one shared target.
  - C2 static partition of instances by class.
  - C3 per-request target, used only for the newcomer or for queue order.
  - C4 per-request, newcomer judged against the tightest resident budget (snapshot).
  - C5 per-request, each resident's own deadline ladder and slack.
- **D. Placement among admissible instances.**
  - D0 oblivious or static table.
  - D1 spread by load proxy.
  - D2 cache affinity traded against load.
  - D3 minimum predicted latency.
  - D4 pack (most loaded or least positive headroom).
  - D5 minimise capacity consumed.
  - D– not applicable.

### Placement table

T1 = Taxonomy 1, T2 = Taxonomy 2, T3 = Taxonomy 3.

| # | T1 L1 | T1 L3 | T2 L1 | T2 L2 | T2 L3 | **T3 A** | **T3 B** | **T3 C** | **T3 D** | Key evidence |
|---|---|---|---|---|---|---|---|---|---|---|
| 1 | S0 | H0 | R | H1 | none | **A0** | B0 | C0 | D1 | 8192-token filter dropped in the fallback pass, "never rejects" (LPL §1.1) |
| 2 | S2 | H1 | R | H2 | residents via shared SLO | **A2** | B2 | C1 | D3 | predicted TTFT/TPOT < SLO × 0.85, no fallback; gateway holds 5 s then 503 (LPL §1.1) |
| 3 | S2 | H3 | R | H2 | residents' tightest budget | **A2** | B2 | C4 | D3 | incumbent gate × 0.9; orders by TPOT then TTFT (LPL §1.3) |
| 4 | S2 | H2 | R | H3 | residents via shared tier SLO | **A2** (hold, no drop) | B2 | C2 | D4 | iteration time < TPOT; forward simulation to maximum KV with average decode length (LPL §2.1) |
| 5 | S4 | H2 | R | H3 | residents via shared tier SLO | **A2** | B3 | C2 | D4 | judge = first-token, second-token and steady-state tests plus projected KV ≤ capacity; hold then refuse at deadline (LPL §2.2) |
| 6 | S0 | H2 | R | H3 | (not enforced) | **A0** | B2 | C2 | D1 | force-place when no server passes (LPL §2.2) |
| 7 | S0 | H0 | R | H1 | none | **A0** | B0 | C0 | D2 | "no SLO target, no admission control" (LPL §3.1) |
| 8 | S0 | Hp | R | H1 | none | **A0** | B1 | C0p | D2 | KV ≥ 0.8 / queue ≥ 5 filter keeps all endpoints if all would be removed; sheds only priority < 0 (LLMD §1.1–1.2) |
| 9 | S0* | H3 | R | H2 | residents' tightest budget | **A0** | B3 | C4 | D4 | `podMinTPOTSLO`; least positive headroom; utilization filter still appended (LLMD §1.2, §3) |
| 10 | S1 | Hp | Q | H1 | none | **A1** | B1 | C0p | D2 | dispatch while saturation = mean of max(q/5, KV/0.8) < 1.0; TTL 60 s (LLMD §2.2–2.3) |
| 11 | S0 | H0 | R | H1 | none | **A0** | B0 | C0 | D2 | "Queueing is off ... every request is dispatched immediately" (DY §1) |
| 12 | S1 | H3 | Q | H1 | newcomer's own TTFT (queue only) | **A1** | B1 | C3 | D2 | busy if prefill tokens > frac × max_num_batched_tokens or held KV > frac × total; EDF; `controlled_delay` (DY §2.3, §4.2) |
| 13 | S0 | H2 | P | H0 | newcomer's class | **A0** | B0 | C2 | D0 | "fixed user-written table, not load-aware" (DY §4.4) |
| 14 | — | H1 | S | H4 | residents via shared SLO | **A–** | B3 | C1 | D– | ARIMA demand forecast plus TTFT/ITL performance model; KV check on scale-down (DY §2.6, §4.5) |
| 15 | S3 | H0 | E | H3 | capacity | **A2** | B1 | C0 | D– | future peak < 95 % of capacity, FCFS, stop at first failure (LL §1.2) |
| 16 | S3 | H0 | E | H3 | capacity | **A2** | B1 | C0 | D– | EMA estimate; `max_new_tokens` at ≥ 0.85 KV use (LL §1.3) |
| 17 | S1 | H0 | R | H3 | none | **A1** | B0 | C0 | D2 | admission hook "currently does not limit"; P/D node waits 20 s then `ServerBusyError` (LL §2) |
| 18 | S0 | H0 | R | H1 | none | **A0** | B0 | C0 | D1 | all caps unset, no queue; SLO headers read only if the bucket file enables them (SG A2, A4) |
| 19 | S0 | H0 | R | H1 | none | **A0** | B0 | C0 | D2 | `--max-concurrent-requests` −1 (SG B2); "SLO: None" (SG B4) |
| 20 | S1 | H0 | R | H1 | none | **A1** (nominal) | B0 | C0 | D2 | token bucket 32,768 plus FIFO 100 / 60 s, SLO-blind (VR §1.2–1.3) |
| 21 | S0 | H0 | R | H0 | none | **A0** | B0 | C0 | D0 | "Admission/queue/rate limits (category h): none" (VR §2.2) |
| 22 | S4 | H3 | R | H3 | each resident's deadlines + capacity | **A2** | B3 | C5 | D5 | four judgments, loss = max(KV use, GPU-time use) (FS §1, §2.2–2.3) |

\* Row 9 shows the overlap problem in Taxonomy 1. Its L1 cell is S0, because the system never refuses a priority-0 request. Yet the routing filter is built from a predicted latency compared with the SLO. Taxonomy 1's L1 merges "what admission uses" with "what routing uses", and its L1 and L2 duplicate each other (S3 forces KV-only, S2 forces latency). Taxonomy 3 separates these into A and B and adds D for routing.

### Recommendation: Taxonomy 3

1. **Clean separation.** Each axis answers a different question:
   - A: can the system refuse or hold?
   - B: which bottleneck defines "full"?
   - C: which deadlines are checked, and how are classes mapped to instances?
   - D: where does an admitted request go?

   Every row has exactly one value per axis under the stated rule. The A–B correlation is real but not definitional: B is filled for A0 systems too (llm-d rows 8–9).
2. **It maps onto your claims.**
   - A gives claim 1: no admission vs a threshold vs a prediction.
   - A combined with the margin families in §C gives claim 3.
   - B gives claim 3.4.
   - C gives claim 2.
   - D gives claim 5.
3. **One axis per FluidServe contribution, stated honestly.**
   - **C5: FluidServe is the only occupant.** It is the only system that judges each resident's own deadline ladder. It shares C4 conceptually with llm-d and Llumnix SLO (SV §7).
   - **D5: FluidServe is the only occupant.**
   - **A2 + B3 is shared with the PolyServe port paper arm (row 5).** PolyServe combines it with C2 static tiers and mean-length growth.
   - **The memory part (A2 + B1, future peak) is prior art: Past-Future** (LL §6 row 1, §7 point 1).
   - So the novelty sentence is "A2 + B3 + C5 in a shared pool, with D5 routing", not "first to model both resources".

Keep Taxonomy 2's horizon (H1/H2/H3/H4) as a qualifier on B, written as "B3-future" vs "B3-now". It is the cleanest way to say why LightLLM and PolyServe differ from Llumnix SLO and llm-d. Taxonomy 2's decision-point axis is the right sentence for related work: "Past-Future is engine-local batch admission, E; we are a cluster router, R" (LL §6 row 7).

---

## B. Failure mode under overload or heterogeneity

Labels:
- **NA**: no admission; everything is forwarded and queues in the engine.
- **OA**: over-admission; it admits work that later violates SLOs.
- **OR**: over-rejection or under-utilisation.
- **BOTH**: which one happens depends on a knob.

| # | Variant | Mode | Mechanism (source) | Knob that changes OA ↔ OR |
|---|---|---|---|---|
| 1 | Llumnix (load-balance) | NA | the threshold is dropped in the fallback pass; "only orders instances by load" (LPL §1.1) | — |
| 2 | Llumnix upstream `slo` | **BOTH** | **OR:** one TTFT/TPOT pair "must be set to the tightest class" (LPL §1.4), so looser classes are judged at the tight budget × 0.85. **OA:** predictions read only the p50 column (LPL §1.1); the filter checks only TTFT and TPOT, with no KV test [inference from LPL §1.1]; the status pull is 50 ms by default and 5000 ms in the example yaml (LPL §1.2) | dispatch threshold 0.85 (compiled) vs 0.9 (yaml); upstream doc says these "currently require manual tuning" (LPL §1.4); gateway hold 5 s |
| 3 | Llumnix SLO (`slot75inc`) | **BOTH** | **OR:** a looser newcomer is judged at min(own, tightest resident) × 0.9 (LPL §1.3) [inference: on mixed instances loose requests are judged at the tight budget]. **OA:** same p50 snapshot prediction at batch + 1, no memory test [inference] | factor 0.9; hold window ("moves this workload's attainment by more than ten points", PolyServe code comment, LPL §1.4) |
| 4 | PolyServe paper | NA (no drop) plus idle capacity across tiers | "The paper has no drop path" (LPL §2.3); tier affinity is never relaxed, only promotion to a tighter tier crosses it (LPL §2.3) [inference: idle loose-tier servers cannot take tight requests]; scale-up assumed instantaneous (LPL §2.1) | TPOT tier set (LMetric's authors tuned τ to 20 ms, LPL §2.4) |
| 5 | PolyServe port, paper arm | **BOTH**, OR dominant in measurement | the KV check produced 79.9–100 % of refusals (EXP-108: 2 repetitions × 8 arrival rates, LPL §2.2); `iterMax` adds batch × E[output of the tier] (LPL §2.2) [inference: residents are not conditioned on progress, so the projection is high]. **OA** when the length table is stale (deepresearch 275 vs measured 985, LPL §2.4) | `--polyserve-kv-admission`, the per-tier length table, multiplier 0.9 |
| 6 | PolyServe port, defaults | OA | force-place on the least-loaded server when admission does not bind (LPL §2.2) | `--polyserve-admission-binds` flips it to hold-then-refuse |
| 7 | LMetric | NA | "no admission" (LPL §3.3) | — |
| 8 | llm-d default | NA (priority ≥ 0) | rejects only if priority < 0 **and** saturation ≥ 1.0 (LLMD §1.1); the filter keeps all endpoints if all would be removed (LLMD §1.2) | — |
| 9 | llm-d predicted-latency stack | NA, with OA routing | when no endpoint has positive headroom, it scores the least-bad violating group and still dispatches (LLMD §2.5); `sloBufferFactor` 1.0; Helm predicts the mean (LLMD §2.5) | — (SLO rejection only for priority < 0) |
| 10 | llm-d flow control | **BOTH** | static saturation thresholds 5 / 0.8; TTL 60 s; README: "adjust if your model has unusually deep prefill queues or low KV headroom" (LLMD §4) | thresholds, `defaultRequestTTL`, `priority-holdback` minCeiling ("no universally correct default", LLMD §4) |
| 11 | Dynamo KV router, default | NA | queueing off (DY §1) | — |
| 12 | Dynamo with policy classes | **BOTH** | requests queue only when **every** eligible worker is past a busy fraction; `controlled_delay` rejects a request whose due time passes while it waits in the queue; "No prediction of whether the request would meet TTFT after dispatch" (DY §4.2) | busy fractions, queue limits, `quantum` |
| 13 | Dynamo Global Router | NA plus misallocation | static grid, not load-aware (DY §4.4) [inference: one pool can be overloaded while another is idle] | grid boundaries |
| 14 | Dynamo Planner | over-provisioning by design (not admission) | scale down only if predicted latency after consolidation < 0.80 × target; "The defaults are conservative on purpose" (DY §2.6, §5); scale up only when **every** engine exceeds the target (DY §2.6) [inference: reacts late during bursts] | `load_scaling_down_sensitivity`, `throughput_target_utilization` (docs suggest 0.85) |
| 15 | LightLLM Past-Future | NA for rejection (unbounded queue, LL §4); **BOTH** for memory | Table 1 (LL §9.2): reserve 3 % evicts 6.86 % / 7.42 % / 2.59 % of requests on the three distributions; reserve 10 % evicts ≤ 1.58 % but needs more decoding steps. No step-time model (LL §9.1) [inference: OA with respect to stalls not caused by eviction] | reserve 3 / 5 / 10 %; window size |
| 16 | LightLLM main | **BOTH, switched by a threshold** | below 0.85 KV use: EMA point estimate (≥ 1.1 × generated), so it may under-reserve; at ≥ 0.85, every length becomes `max_new_tokens`, "in practice stops admission until usage falls below 85 %" (LL §1.3) | `router_token_ratio` 0.85 |
| 17 | LightLLM PD master | NA, plus a fixed 20 s timeout | admission hook is a stub; P/D nodes wait 20 s then `ServerBusyError`, "not an SLO" (LL §2) | 20 s environment variable |
| 18 | SGLang upstream | NA by default | caps unset, no queue (SG A2). With caps set: "Engine-reported caps lag by one load report, so a burst can pass them" (SG A5), which is OA; there is no queue, so a refused request gets 503 immediately [inference: OR when caps are low] | `--max-*` caps |
| 19 | SGLang gateway | NA | concurrency cap off (SG B2) | `--max-concurrent-requests` ("2–4× worker count", SG B5) |
| 20 | vLLM Rust | NA in practice | cap 32,768 plus queue 100 / 60 s (VR §1.2) [inference: far above engine capacity] | cap and queue settings |
| 21 | vLLM production-stack | NA | no limits (VR §2.2) | — |
| 22 | FluidServe v0.7-alpha-6 | **BOTH** possible; the documented error is OA | **OA (memory):** compares the peak of the expectation with no reserve, which is ≤ the expected peak; C6, SIM-14 saw the predicted KV peak at capacity, 96–100 % KV use and more preemption than v0.62 (LL §6 row 4; FS §2.2). **OA (latency):** slack-now uses the current pace with no departures or KV growth, uses expectations, and does not model future arrivals (FS §2.2, §4). Hold/reject still uses v0.62 estimates (C17, FS §1 step 8). A decision slower than 2 s is placed by round-robin with no admission; EXP-181 8B: 351,944 requests (FS §1 step 9; SV §5). **OR:** first-token delay bound z = 1.65 / 300 ms fallback (FS §2.2) | z, 300 ms, survival profile, 256/16 grid |

**Evidence for claim 3 from this table:**
- rows 2, 3, 5/6, 10, 12, 15 and 16 move between OA and OR through one knob;
- LightLLM main (row 16) builds both behaviours in deliberately and switches between them at 0.85;
- the Past-Future paper itself argues claim 3 about its baselines: "this tuning is more difficult to adapt to the workload with variable distribution ... cannot achieve the effect of Past-Future scheduler by parameter tuning" (LL §9.2);
- the paper also reduced the conservative baseline's overcommit from 150 % to 125 % on Distribution-2 "due to too many evictions" (LL §9.2), which is per-workload tuning recorded by the authors.

---

## C. Parameter families (claim 3)

| Family | What it is | Representative values | Depends on |
|---|---|---|---|
| **F1 Safety margins on predictions or targets** | factors < 1, reserves, quantiles, z, padding | Llumnix 0.85 / 0.9, migration 0.95 / 0.60 (LPL §1.2); PolyServe port 0.9 (LPL §2.2); llm-d `sloBufferFactor` 1.0, predictor quantile fallback 0.9 / Helm mean (LLMD §2.5); LightLLM reserve 0.05, max of up to 5 sampled peaks, 1.1 × generated, +16-token padding, 0.85 switch (LL §3); Dynamo 0.80 sensitivity, 0.95 learned-capacity margin, 0.95 KV-hit discount cap (DY §2.6); vLLM Program output quantile 0.95, `decode_buffer_tokens` 100, cross-rank headroom 1.2 (VR §1.2) | **workload** (LL Table 1 trade-off differs by distribution; Llumnix "manual tuning", LPL §1.4) |
| **F2 Calibrated performance models** | measured on one model + hardware | Llumnix p50 TTFT/TPOT tables (LPL §1.1); PolyServe (batch, KV) table (LPL §2.1); llm-d `peakPrefillThroughput` 15,928 tok/s "Calibrated for Qwen 32B on 2x H100 ... retune it" (LLMD §2.4); XGBoost retraining every 10 s (LLMD §2.5); vLLM Program prefill quadratic and decode step model, startup warning if left at default (VR §1.2, points 4); Dynamo AIC/FPM performance model (DY §2.6); SGLang static bucket `ttft_ms` (SG A4) | **hardware + model**. [inference] A p50 table also hides the effect of the request mix |
| **F3 Workload statistics** | output-length and demand models | PolyServe per-tier E[output] (stale 275 vs 985, LPL §2.4); llm-d LONG / SHORT / UNKNOWN 4096 / 100 / 1000 (LLMD §2.6); LightLLM window 200 (paper 1,000), EMA initial value 2,048 (LL §3); Dynamo `isl` / `osl` 3000 / 150 and ARIMA forecaster (DY §2.6) | **workload by definition** (LightLLM: window size "exhibit[s] distinct trends for different request types", LL §9.2) |
| **F4 Balance and score weights** | cache affinity vs load; score combination | llm-d 2 / 2 / 3, TTFT 0.8 / TPOT 0.2, affinity 0.99 / 0.80 (LLMD §2); Dynamo credit 1.0 ("the primary knob"), host 0.75, disk 0.25 (DY §2.1, §5); SGLang / vLLM `cache_aware` 0.3 / 64 / 1.5 (docs: 0.5 / 32 / 1.1); prod-stack β 1.0 (VR §1.2, §2.4); LightLLM PD 0.5, 1.5 adapted within [1.0, 2.0] (LL §2); LMetric: the paper's argument against a weighted sum is that λ must be tuned per workload, 0.7 for ChatBot vs 0.55 for API (LPL §3.1); its code adds +1 to BS | **workload** (prod-stack docs claim the opposite: β 1.0 is "portable", VR §2.4) |
| **F5 Saturation thresholds and admission limits** | static fullness tests and caps on current state | Llumnix 8192 / 2048 / 1.0, gateway hold 5 s (LPL §1.2); llm-d queue 5, KV 0.8, staleness 200 ms, band cap 5000 (LLMD §2.2–2.3); Dynamo busy fractions and queue limits (DY §2.3); SGLang `--max-*` caps (SG A2); vLLM 32,768 / 100 / 60 s (VR §1.2); LightLLM `running_max_req_size` 256, 20 s PD wait (LL §3) | **hardware and workload** ("scale with engine --dp-size", SG A5; llm-d README, LLMD §4) |
| **F6 Timing and staleness** | pull, push and polling intervals, windows, TTLs | Llumnix pull 50 ms (yaml 5000 ms), push 40 ms (LPL §1.2); llm-d scrape 50 ms (LLMD §2.7); Dynamo load publish 1 s, Planner loops 5 s / 180 s (DY §2.2, §2.6); vLLM / SGLang load polling effectively every 30 s (VR points 2; SG B1); LightLLM admission every 10 decode steps on the branch, load report every ≥ 6 s (LL §3) | **deployment**; interacts with F1 through staleness (see §D) |
| (Structural / numerical) | grids, caps, sample counts | LightLLM `MAXIMUM_LISTS` 5 / `MINIMUM_SAMPLES` 200 (LL §3.1); Llumnix TPOT floor of 8 tokens per request (LPL §1.2) | structural |

**FluidServe v0.7-alpha-6 in the same families (FS §2, §5):**

- **F1.** First-token `delayBound` = mean + **1.65** × sd of the residual, or **300 ms** before 50 samples. These are pre-v0.7 constants reused, with no record that the reuse was discussed (FS §2.2). The same z and fallback are used in the `canWait` hold rule (FS §2.4). Other constants on this path: harm cap 10; memory safety 0.95, which survives only in the `room` tie-break on the hold path (FS §2.4, §3). **No factor < 1 on the four judgments:** the pool is the raw `NumTotalGpuTokens` (FS §2.2). The exclusion threshold corr·c0 is derived from the profile, not chosen (FS §2.2).
- **F2.**
  - Decode step law c0, c_kv, c_n (70B: 16.36 ms, 1.28e-5 ms/token, 0.0764 ms/request).
  - **p50** prefill table, the same kind of table as Llumnix.
  - corr update: α 0.002, clamp [0.5, 3.0], sample filter [0.2, 5], step EWMA 0.1. corr is calibrated against the v0.62 horizon-100 prediction, so the v0.62 horizon 100 still enters every trajectory step time (FS §2.1).
- **F3.**
  - Per-class survival S_c, built offline, never updated online, rebuilt once already (FS §2.1, §5).
  - Class budget table.
  - The anonymous remainder uses the class with the largest p90.
  - This is the same family as PolyServe's tier length table and LightLLM's window, and **it is workload-dependent**.
- **F4.** Loss = max(KV use, GPU-time use), with no weights; tie-break by instance id; prefix block 16, index 500,000 blocks, at most 32 instances (FS §2.3).
- **F5.** Pool with no factor; hold ceiling 35 s; re-ask every 500 ms; force-place off; gateway HTTP timeout 2 s (FS §2.4–2.5).
- **F6.** Status pull 500 ms, engine push 40 ms, progress reports every 100 ms, base trajectory up to one status interval (0.5 s) old (FS §2.5).
- **Structural.**
  - Trajectory grid 256 / 16 (C23, **not approved, not checked on full runs**).
  - `trajHiddenBatches` 2.
  - `trajMaxSteps` 65,536.
  - Survival grid 16 / 256 tokens up to 8,192.
  - Floors 1e-9 and 1e-3.

**Defensible form of the FluidServe claim:** "no multiplicative margin on the feasibility tests; the remaining constants are either hardware measurements (F2), per-class statistics (F3), or numerical resolution."

It cannot say "no workload-dependent inputs", because F3 is workload-dependent. Before the "no tuning" claim can be written, z = 1.65, 300 ms and 256/16 need to be either removed or shown not to affect results (SV §7).

---

## D. Every reason, found in these sources, that a latency or capacity prediction must be conservative

1. **Status staleness.**
   - Llumnix subtracts the time since the last status and counts dispatched-but-unreported tokens (local account, 10 s expiry); pull 50 ms default vs 5000 ms in the example yaml (LPL §1.1–1.2).
   - llm-d: metrics older than 200 ms are scored as saturated; an in-flight producer corrects the queue term "for scrape lag" (LLMD §2.2).
   - SGLang: "a burst can pass them" (SG A5).
   - vLLM `power_of_two` loads can be 30 s old (VR points 2).
   - FluidServe: base trajectory up to 0.5 s old (FS §2.5).
2. **Median (p50) or mean predictors instead of a tail.**
   - Llumnix "Only the p50 column is used" (LPL §1.1).
   - The PolyServe port uses the same tables (LPL §2.2).
   - FluidServe's prefill table is p50 (FS §2.1).
   - llm-d Helm predicts the mean (LLMD §2.5).
3. **Batch growth after admission.**
   - Llumnix predicts TPOT at batch + 1 only (LPL §1.1).
   - FluidServe slack-now: "no expected departures, no KV growth" (FS §2.2).
   - Dynamo `decode_active_request_weight` "models step time that depends on batch size", default 0 (DY §2.1).
4. **Future arrivals are not modelled.**
   - Neither Past-Future nor FluidServe models them (LL §6 row 6; FS §4).
   - Only the Dynamo Planner forecasts arrivals, and only for scaling (DY §2.6).
5. **Unknown output length, so KV grows and causes preemption.**
   - Past-Future §2.4 (LL §9.2).
   - PolyServe "average decode length" (LPL §2.1).
   - Off by default in llm-d (`addEstimatedOutputTokens`, LLMD §2.6) and Dynamo (`track-output-blocks`, DY §2.2).
6. **The peak of a random batch exceeds the peak of its mean.**
   - LightLLM takes the max of up to 5 sampled peaks plus a 5 % reserve; FluidServe uses the expectation (LL §1.2, §6 row 4; C6).
7. **Prefill interference and chunking.**
   - PolyServe §4.7 chunk rule (LPL §2.1) and the port's interference term (LPL §2.2).
   - Llumnix TTFT counts chunks plus one decode step per step (LPL §1.1).
   - FluidServe D_x(q) (FS §2.2).
   - Past-Future does not discuss this cause (LL §9.1).
8. **Queueing ahead.**
   - Llumnix includes queued prefill tokens (LPL §1.1).
   - llm-d `ttftEstimate full` with queue wait, a completion-rate floor of 1/30 per s, and KV ≥ 0.95 meaning requests "wait for KV" (LLMD §2.4).
   - SGLang `estimated_prefill_queue_ms` (SG A2).
   - FluidServe counts the whole FCFS queue ahead (FS §2.2).
9. **Prefix-hit uncertainty.**
   - FluidServe records dispatches, not residency, "so it over-estimates hits" (FS §2.3).
   - vLLM strict recovery after KV-event loss (VR §1.2).
   - Dynamo predicted TTL "covers the gap before the engine's first block-stored event" (DY §2.2).
   - SGLang pending-prefix TTL (SG A2).
   - llm-d speculative indexing (LLMD §2.4).
10. **Variance of decode lengths and of the distribution over time.**
    - LightLLM's window and its stability assumption (LL §9.2).
    - PolyServe's stale table (LPL §2.4).
11. **Predictor cold start.**
    - Llumnix 20 warm-up samples (LPL §1.2).
    - llm-d 100 samples before retraining, and an endpoint with KV < 0.02 counts as a reason to admit "because predictions are unreliable there" (LLMD §2.5).
    - Dynamo `load_min_observations` 5 (DY §2.6).
    - LightLLM history initialised at the maximum output length (LL §9.2).
    - FluidServe 300 ms fallback before 50 samples (FS §2.2).
12. **Scheduled but not yet visible work.**
    - FluidServe hidden final chunks bounded by 2 (FS §2.1).
    - Llumnix local account (LPL §1.2).
    - llm-d in-flight counts (LLMD §2.2).
13. **Calibration drift between model and hardware.**
    - FluidServe corr (FS §2.1); llm-d "retune it" (LLMD §2.4); vLLM "recalibrate" (VR §1.4); Dynamo retune (DY §1); Llumnix predictor-enhanced mode (LPL §1.1).
14. **The engine's own scheduler can over-admit below the router.**
    - vLLM is the "aggressive" kind (LL §6 row 7, §7 point 5).
15. **Mismatch between a predicted quantity and the scored quantity.**
    - llm-d non-streaming "TTFT" is learned on end-to-end latency (LLMD §3).
    - FluidServe "arrival" is the scheduler's first sighting, not the client send time; clock alignment unverified (FS §2.2, caveats).
16. **Router re-ask interval.**
    - `canWait` subtracts `recheckMs` (FS §2.4); Llumnix re-asks every 1000 ms (LPL §1.1).

---

## E. Claim 3.4: which bottleneck each system models

| Bottleneck checked | Variants (row #) |
|---|---|
| **KV / memory only** | 8 llm-d default (KV 0.8 plus queue count); 10 llm-d flow control; 12 Dynamo policy classes (KV blocks plus a prefill-token proxy); 15–16 LightLLM; 14 Dynamo Planner with the default `throughput` target (KV-utilisation thresholds); vLLM Program scheduling (KV watermarks). Ranking only: 11 Dynamo KV router (cost in KV blocks), 17 LightLLM PD decode side |
| **Latency / step time only** | 2 Llumnix `slo`; 3 Llumnix SLO; 4 PolyServe paper (KV enters only as a table axis); 6 PolyServe port defaults. Ranking only: 18 SGLang upstream (estimated prefill queue ms first) |
| **Both** | 5 PolyServe port paper arm; 9 llm-d predicted stack (predicted latency plus static KV 0.8 filter, routing only); 14 Dynamo Planner `sla` (scaling only); 22 FluidServe |
| **Neither (count or token proxies)** | 1 Llumnix (load-balance), 7 LMetric, 13 Global Router, 19 SGLang gateway, 20 vLLM Rust, 21 production-stack |

**Which bottleneck binds depends on the request mix:**
- On this repo's fleet, PolyServe's KV check produced 79.9–100 % of its refusals, and the steady-state latency check produced 15.0–20.1 % at 45–70 req/s (EXP-108, LPL §2.2).
- In Past-Future, the aggressive scheduler fails on decode-heavy distributions and does well on prefill-heavy Distribution-3 (LL §9.2).

---

## F. How to treat the SLO-unaware balancers (claim 4)

The three options, in order of how defensible they are:

1. **"They have no admission control, so under overload they admit everything."** This is fact from code. LMetric: "no admission control, no SLO-aware scoring" (LPL §3.1). The same holds for SGLang and vLLM (SG B4; VR §1.3, §2.3).
2. **"They are SLO-unaware, so they are out of scope."** True, but it gives away the routing point (claim 5).
3. **"Their capacity-maximising objective cannot maximise capacity under heterogeneity."** This is a hypothesis, not yet evidence. A reviewer can answer it by pairing LMetric with any admission layer.

**Suggested wording:**

> "LMetric, SGLang and vLLM routers rank instances by a proxy for work (prefill tokens, batch size, cache hit) that is the same function for every request, and they have no admission path, so under overload every request is dispatched and SLO attainment is set by engine queueing. We therefore treat them as routing functions, not as SLO-serving systems: their score gives a request with a 25 ms per-token budget and one with a 100 ms budget the same cost, although the capacity they consume differs."

The facts supporting the last sentence: LMetric's score "is the same for every request" (LPL §3.3), and its form P-token × (active + 1) is already shipped as vLLM `kv_aware` (VR §1.1).

To earn claim 5 (and option 3) **[inference, proposal]:** run a routing-only ablation in BLIS with admission held fixed. Use FluidServe's four judgments, then route by LMetric's product, by llm-d-style packing (least positive headroom), and by FluidServe's loss. Any difference is then attributable to routing alone. This does not add a new constant, so it fits your design principles. The packing variant is also a candidate fix for C20; SV §7 suggested the same.

---

One last point: the evidence base is already strong. Past-Future's own text states your claim 3 about its baselines (LL §9.2), and llm-d independently ships the incumbent-budget idea that Llumnix SLO uses (LLMD §3). The remaining work is narrowing the novelty statement to C5 + D5, and settling z = 1.65, 300 ms and the 256/16 grid, so that the "no tuning" argument holds up.