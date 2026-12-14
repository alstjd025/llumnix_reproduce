# Routing and admission hyperparameters and SLO support in Llumnix, PolyServe and LMetric

This is a read-only survey. I did not modify any repository. To read the LMetric code I cloned it into the new directory `/home/nxclab/scratch/survey_src/blitz-router`; nothing else was created.

Labels used throughout:
- **[code]** — I checked the source directly.
- **[paper]** — I checked the paper text through arXiv HTML.
- **[port doc]** — this repository's own documentation of its PolyServe port.
- **[unverified]** — I could not confirm it.

**What counts as upstream Llumnix.** `6e326a5` ("init commit", 2026-01-07) is only the first import. Alibaba authors kept committing after it, up to `aa9097c` (2026-05-26, "[CI] Disable nightly e2e test schedule"). At `6e326a5` there is no `slo` policy, and the flags still carry a `--llumnix-` prefix. The `slo` policy, `--ttft-slo`/`--tpot-slo`, the dispatch thresholds and Adaptive PD were all added in later Alibaba commits:
- `f10d856` (2026-02-06)
- `7625292` (2026-02-27)
- `b7e136e` "adaptive pd based on slo policy (#5)" (2026-03-10)

So in this report, upstream means the Alibaba-authored state at `aa9097c`. Everything from alstjd025 (the first commit is `1e7ff38`, 2026-06-24) is treated as this project's change. All file:line citations for upstream Llumnix are at `aa9097c`, read with `git show aa9097c:<path>`.

---

## 1. Llumnix

### 1.1 How it decides, and the defaults

**Code (upstream Go scheduler).**

- **Policy selection.** `--scheduling-policy` defaults to `load-balance`; the other values are `round-robin`, `flood` and `slo` (`cmd/config/config.go:195`, `pkg/consts/consts.go:40-43`). Full mode is on by default (`DefaultEnableFullModeScheduling = true`, consts.go:136).
- **Common pipeline** (`pkg/scheduler/policy/scheduling_policy.go:292-452`):
  1. Compute metrics for each instance.
  2. Apply single-instance filters (schedulability, staleness, a metric threshold) and global filters (failover).
  3. If no instance survives, run the filters again in a "fallback" pass. Filters whose `skipWhenFallback()` is true are dropped in that pass (`filters.go:24`, `:103`).
  4. A selector takes the instance with the smallest metric. With top-K > 1 it picks uniformly at random among the K best (`scheduling_selectors.go:26`, `:130`).
  5. When several instances have the same value, the winner depends on Go's map iteration order, so tie-breaking is effectively random.
- **`load-balance`, co-located (neutral) instances** (`scheduling_policy_registry.go:84-105`):
  - The metric is `all_prefills_tokens_num`: uncomputed tokens of waiting prefills + running prefills + prefills in flight to the instance − prefill tokens predicted to have been computed since the last status (`metrics.go:272-278`).
  - Instances whose value is ≥ 8192 are filtered out. That filter is dropped in the fallback pass, so this policy never rejects a request. It only orders instances by load.
  - For PD-disaggregated deployments, prefill instances use the same metric with threshold 2048. Decode instances use `kv_cache_usage_ratio_projected` = (used tokens + unallocated waiting tokens + tokens in flight) / total GPU tokens, with threshold 1.0 (`metrics.go:194-210`).
- **`slo`** (`scheduling_policy_registry.go:133-190`):
  - Defined only for prefill and decode instance types. A neutral request finds no policy entry, which this project's code comment describes as a nil dereference (current repo, `scheduling_policy_registry.go:170-175`).
  - Prefill: keep instances whose predicted TTFT < `ttft_slo × ttft_slo_dispatch_threshold`, then pick the smallest predicted TTFT. Decode: the same with TPOT.
  - These filters have `notSkipWhenFallback: true` (`:158`, `:183`). If no instance passes, the scheduler returns `ErrorNoAvailableEndpoint` (`scheduling_policy.go:242`).
  - The gateway then retries every `--wait-scheduling-retry-interval` (default 1000 ms) and returns 503 after `--wait-scheduling-timeout` (default 5000 ms) (`cmd/gateway/app/options/config.go:71-72`, `pkg/gateway/load-balancer/scheduler_client.go:146-166`, `gateway_service.go:152-153`). In practice this is admission control by polling.
- **How TTFT and TPOT are predicted** (`predict_utils.go:198-300`):
  - Offline profiling JSON files are interpolated. Only the **p50** column is used (`:216`, `:221`).
  - The TTFT table has one axis, tokens in the step. The TPOT table has two axes, batch size and tokens per request.
  - Predicted TTFT splits the queued prefill tokens plus this request into chunks of `max_num_batched_tokens`. Each step costs the prefill time from the table plus one decode step, and the time since the last status is subtracted (`metrics.go:413-470`).
  - Predicted TPOT is the table value at batch+1 with the KV plus this prompt. Tokens per request are clamped to at least 8 (`predict_utils.go:291`).
  - The optional "predictor-enhanced" mode fits a quadratic model online from step samples (warmup 20 samples) to estimate how much prefill each instance has finished since its last status (`predict_utils.go:17-88`; doc `docs/source/design/scheduler/predictor_enhanced_scheduling.md:17-21`).
- **Adaptive PD** (`--enable-adaptive-pd`, `scheduling_policy_registry.go:195-250`):
  - Decode requests are packed: the instance with the **highest** predicted TPOT that still meets the SLO.
  - A prefill instance is accepted only if its decode batch is < **0.1**, i.e. it has no decode requests. This constant is hard-coded (`:222`).
  - It always returns an instance (doc `adaptive_pd_scheduling.md:55`).
  - In the decode branch, predicted TTFT is compared against `TpotSlo × TpotSloDispatchThreshold` (`:246`). This looks like an upstream bug; I did not test it.
- **Rescheduling (live migration).** Off by default (`DefaultEnableRescheduling = false`, consts.go:197).
  - Load-balance migration pairs the highest-loaded source with the lowest-loaded destination. A pair is accepted only when source load − destination load ≥ 0.7 (`rescheduling_policy_registry.go:48-60`, `:148`).
  - With per-instance thresholds set, a source must be above the threshold and a destination below it (`:158-169`).
  - Adaptive PD's `binpacking_mitigation` moves requests out when predicted TPOT > `tpot_slo × 0.95`. `binpacking_consolidation` moves them when predicted TPOT < `tpot_slo × 0.60`. Both require the destination to stay under `tpot_slo × dispatch_threshold` (`:297`, `:312`, `:378`, `:398`).
- **Python llumlet.** Status is pushed every `LLUMNIX_STATUS_PUSH_INTERVAL` = 0.04 s (`python/llumnix/llumnix/envs.py:11`, `:55-56`). The scheduler pulls status from the CMS every 50 ms (consts.go:145).

**OSDI'24 paper (design, not this Go code)** [paper, arXiv 2406.03243v1]:
- The "virtual usage" of a request is its physical usage. For queued requests only the head of the queue counts. High-priority requests get extra headroom. A terminating instance gets a fake request with infinite usage (§4.4.2).
- Freeness F = (M − ΣV)/B, where M is memory, V the virtual usages and B the batch size. A request goes to the instance with the highest freeness; higher priority is dispatched first (§4.4.3).
- Migration runs periodically from instances below a freeness threshold to instances above one, pairing lowest with highest. The paper gives no numbers for these thresholds.
- Autoscaling keeps the average freeness within [x, y]. The evaluation default is [10, 60] (§6.5). The high-priority headroom target is 1,600 tokens (§6.4).
- The Go scheduler implements **none of** virtual usage, freeness or priorities. I checked this by reading the metrics list in `consts.go:52-63`.

### 1.2 Tunable parameters (upstream `aa9097c`)

Unless another file is named, flags are in `cmd/config/config.go` and defaults in `pkg/consts/consts.go`.

| Parameter | Default | Where | What it does | Category |
|---|---|---|---|---|
| `--scheduling-policy` | `load-balance` | config.go:195 | Selects the policy | j |
| `--enable-full-mode-scheduling` | true | config.go:194; consts:136 | Use engine-reported status (CMS) rather than gateway-side counts | j |
| `--dispatch-neutral-load-metric` | `all_prefills_tokens_num` | config.go:317; consts:168 | Load metric for co-located instances | c |
| `--dispatch-neutral-load-threshold` | 8192 | config.go:318; consts:169 | First-pass filter; dropped in the fallback pass | d |
| `--dispatch-prefill-load-metric` / `-threshold` | `all_prefills_tokens_num` / 2048 | config.go:319-320; consts:170-171 | Same, for prefill instances | c / d |
| `--dispatch-decode-load-metric` / `-threshold` | `kv_cache_usage_ratio_projected` / 1.0 | config.go:321-322; consts:172-173 | Same, for decode instances | c / d |
| `--dispatch-top-k` | 1 | config.go:316; consts:167 | K > 1 means uniform random choice among the K best | g |
| `--enable-cache-aware-scheduling` | false | config.go:299; consts:149 | Adds a prefix-hit metric as the primary sort key (`registry:112-120`) | e |
| `--cache-aware-scheduling-min-tokens` | 1024 | config.go:300; consts:150 | Skip prefix lookup for shorter prompts | e |
| `--dispatch-prefill-cache-locality-metric` | `cache_aware_all_prefills_tokens_num` (prefix-miss tokens + prefill queue, `metrics.go:356-367`) | config.go:323; consts:174 | Primary sort key when cache-aware routing is on | e / c |
| `--kvs-chunk-size`, `--kvs-enable-save-unfull-chunk`, `--kvs-hash-algo` | 256, false, sha256_cbor | consts:153-165 | Hash granularity for prefix matching | e |
| `--ttft-slo` | 6000 ms | config.go:332; consts:182 | One cluster-wide TTFT target | b |
| `--tpot-slo` | 50 ms | config.go:335; consts:183 | One cluster-wide TPOT target | b |
| `--ttft-slo-dispatch-threshold` | **0.85** (the example deploy yaml uses 0.9) | config.go:333; consts:184; `deploy/slo-aware/base/scheduler.yaml:91-94` | Filter threshold = SLO × factor | a |
| `--tpot-slo-dispatch-threshold` | **0.85** (yaml 0.9) | config.go:336; consts:185 | Same, for TPOT | a |
| `--tpot-migrate-out-ceil-threshold` | 0.95 | config.go:337; consts:186 | Adaptive PD: migrate out when predicted TPOT > 0.95 × SLO | a / d |
| `--tpot-migrate-out-floor-threshold` | 0.60 | config.go:340; consts:190 | Adaptive PD: consolidate when predicted TPOT < 0.60 × SLO | a / d |
| `--ttft-profiling-data-path`, `--tpot-profiling-data-path` | "" (required for `slo`) | config.go:331, 334 | Profiling tables; p50 only; interpolated | a |
| TPOT tokens-per-request floor | 8 (hard-coded) | predict_utils.go:291 | Lower clamp on the interpolation input | a |
| Adaptive PD "no decode on prefill instance" | 0.1 (hard-coded) | registry:222, 383, 403 | Decode batch must be < 0.1 | d |
| `--enable-predictor-enhanced-scheduling` | false | config.go:327; consts:178 | Online quadratic fit to estimate prefill progress | a |
| `--num-predictor-warmup-samples` | 20 | config.go:329; consts:180 | Samples needed before the fit is used | a |
| `--max-num-batched-tokens` | 65536 | consts:179 | Chunk size in the predictions; the predicted TTFT path uses the instance's reported value instead (`metrics.go:426`) | a |
| `--enable-instance-status-local-account` | true | config.go:324; consts:175 | Count tokens already dispatched but not yet reported | a |
| `--request-local-account-staleness-seconds` | 10 | config.go:325; consts:176 | Expiry of those local entries | f |
| `--instance-staleness-seconds` | 60 | config.go:343; consts:194 | Instances with older status are filtered out | f |
| `--cms-pull-status-interval-ms` | 50 (the slo-aware example yaml uses 5000) | config.go:296; consts:145; scheduler.yaml:82-83 | How often the scheduler pulls status | f |
| `--cms-pull-metadata-interval-ms` | 10000 | config.go:297; consts:146 | How often instance metadata is pulled | f |
| `LLUMNIX_STATUS_PUSH_INTERVAL` | 0.04 s | python `envs.py:11` | How often the engine pushes status | f |
| `--allow-concurrent-scheduling` | false | config.go:326; consts:177 | Lock behaviour | j |
| `--failover-domain` | instance-unit | config.go:342; consts:193 | Scope of the failover filter | j |
| `--enable-adaptive-pd` | false | config.go:339; consts:189 | Assign prefill and decode roles at run time | i |
| `--enable-rescheduling` | false | config.go:345; consts:197 | Turn on live migration | j |
| `--rescheduling-policies` | `decode_load,prefill_failover,decode_failover,neutral_failover` | config.go:346; consts:198 | Which migration policies run | j |
| `--rescheduling-interval-ms` | 500 | config.go:347; consts:199 | Migration period | f |
| `--rescheduling-*-load-metric` | `kv_cache_usage_ratio_projected` | config.go:348-351; consts:200-203 | Migration load metric | c |
| `--rescheduling-decode-load-threshold`, `--rescheduling-neutral-load-threshold` | 1.0, 1.0 | config.go:349, 352; consts:201, 204 | Source must be ≥ this, destination < this | d |
| `--rescheduling-load-balance-threshold` | 0.7 | config.go:356; consts:208 | Minimum source−destination load gap for a migration pair | d |
| `--rescheduling-load-balance-scope` | cluster | config.go:357; consts:209 | Cluster or unit | j |
| `--rescheduling-req-select-order` / `-rule` / `-value` | SR (shortest running) / TOKEN / 1024 | config.go:353-355; consts:205-207 | Which requests to migrate, and how much | j (h) |
| Gateway `--wait-scheduling-timeout` | 5000 ms | gateway config.go:71 | How long a request is held before 503 (effective admission for `slo`) | h |
| Gateway `--wait-scheduling-retry-interval` | 1000 ms | gateway config.go:72 | Re-scheduling period while held | f |
| Gateway `--max-queue-size`, `--wait-queue-threads` | 512, 5 | gateway config.go:66-67 | Gateway buffer | h |
| Paper: freeness thresholds, scaling range [x, y] | [10, 60] in the evaluation | OSDI'24 §4.4.3, §6.5 [paper] | Migration and autoscaling triggers; not in the Go code | d / i |
| Paper: high-priority headroom | 1,600 tokens in the evaluation | OSDI'24 §6.4 [paper] | Virtual-usage headroom | a |

### 1.3 SLO support

- **Upstream (`aa9097c`).** There is one cluster-wide TTFT and TPOT pair. There is no per-request SLO in upstream: `git grep requestTtftSloMs aa9097c` returns nothing.
  - The `slo` policy gives a binary feasibility filter against SLO × 0.85, then a minimum-latency choice.
  - The SLO does not change any score: every request is compared with the same pair.
  - Admission happens only through the gateway holding the request for up to 5 s and then answering 503.
  - Adaptive PD never rejects, but assigns prefill and decode roles to fit the TPOT SLO.
  - `load-balance` has no SLO.
- **OSDI'24 paper.** Two priority levels (high and normal), handled through headroom and dispatch order. There are no per-request latency targets (§4.4.1) [paper].
- **This project's changes (not upstream)**, which make up the "Llumnix SLO" arm:
  - `7239216` (2026-07-28): a neutral variant of `slo` that applies both filters and orders by TPOT, then TTFT.
  - `9e0d51d` and `b2dbb66` (2026-07-25/28): each request judged against its own budget.
  - `--slo-incumbent-tpot-gate` (`cmd/config/config.go:445`): the TPOT limit becomes min(own budget, tightest budget already on the instance) × 0.9.
  - Driver values: `--ttft-slo 5000`, `--tpot-slo 50`, and both dispatch thresholds 0.9 (`ms_dev/scripts/set_scheduler_profiling.py:53-58`).
  - Even with these changes there is no class separation. The SLO only acts as a feasibility filter; it does not change the score.

### 1.4 Parameters most likely tuned per workload

- The two dispatch thresholds (0.85 compiled default vs 0.9 in the example). Upstream's own doc says the TPOT dispatch, ceiling and floor thresholds "currently require manual tuning" (`docs/source/design/scheduler/adaptive_pd_scheduling.md:89`).
- `--ttft-slo` and `--tpot-slo`: with one pair, they must be set to the tightest class.
- The profiling tables, which depend on model and hardware.
- The neutral, prefill and decode load thresholds (8192 / 2048 / 1.0): they only matter in the first filter pass.
- `--dispatch-top-k`.
- The CMS pull interval (50 ms vs 5000 ms in the example yaml).
- The gateway hold timeout. This project's PolyServe code comment records that the gateway's hold window "has been measured to move this workload's attainment by more than ten points" (`pkg/scheduler/policy/polyserve.go:~703-706`).
- The migration gap of 0.7 and the request-selection value of 1024.

---

## 2. PolyServe

### 2.1 How it decides (paper) and code availability

[paper, arXiv 2507.17769]:
- **Binning (§4.2).** Requests are grouped by TPOT tier, and servers are split into clusters, one TPOT tier each. Co-located: both phases run in the tier's cluster. PD-disaggregated: prefill is scheduled across tiers by earliest deadline, decode in the tier's cluster.
- **Routing (§3.5, §4.5, §4.6).** Greedily send to the **most loaded** server that still meets the SLO. Admission requires predicted iteration time (plus the wait for the current iteration) < TPOT.
- **Lazy promotion (§4.4).** A looser request may use a tighter tier's server only when its own tier is full.
- **Autoscaling (§4.3).** A tier with pending requests takes a server from the idle pool. A server with no running requests goes back to the pool. Scale-up is assumed instantaneous.
- **Batch formation from profiles (§4.5).**
  - Table: (batch size, KV size) → iteration time. Prefill time is ignored below 10K tokens.
  - The router simulates forward to the maximum KV the batch will reach.
  - Output length = average decode length; the value is not given.
- **Chunked prefill (§4.7).** Co-located: admit only if the predicted chunk size can be held through the whole prefill. PD: when remaining prefill < 2× the token budget, finish it in one iteration.
- **SLO definition.** Deadline SLO: token i must arrive by TTFT + i × TPOT. It is used for scheduling; evaluation reports TTFT and TPOT.
- **Evaluation constants.** TPOT tiers 20/30/50/100 ms with probabilities 10/20/30/40 %. TTFT drawn uniformly from 300/500/1000 ms. 20 instances. Goodput is measured at 90 % attainment. Llama3.1-8B on H200, C++ simulator with a 1 ms timestep.
- **Not specified in the paper:** autoscaling check period, safety margins, queue limits, drop policy, and the average-decode-length value.
- **Code.** I found no public repository; the search found the paper pages only. The paper says only that it is implemented in C++. Treat as [unverified] that the code is unreleased.

### 2.2 This repository's port

Files: `pkg/scheduler/policy/polyserve.go`, `polyserve_pool.go`, `polyserve_repartition.go`. All by alstjd025, not upstream. Fidelity audit: `archive/llumnix_reproduce/ms_dev/notes/polyserve-fidelity.md` §1 and §9.

Decision ladder (`polyserve.go:748-800`), following the paper's Figure 5:
1. Greedy choice inside the request's own tier.
2. Lazy promotion to a tighter tier. The guest is judged against the host tier's TPOT budget (`:530-535`).
3. With `elastic`, claim a server from the idle pool.
4. Otherwise: force-place it on the least-loaded server (when admission does not bind), or hold it at the gateway and refuse it once the request's own TTFT budget can no longer be met (`deadlineGone`, `:708-729`).

Per-server admission test `judge` (`:523-590`):
- first token: predicted TTFT ≤ ttftSlo × multiplier;
- second token: TTFT + iterNow ≤ (ttftSlo + tpotSlo) × multiplier;
- steady state: iterMax ≤ tpotSlo × multiplier;
- optional KV check: projected KV ≤ the instance's total GPU tokens.

`iterMax` adds `batch × E[output length of the tier]` to the KV (`:137`).

Load score: `util = max(TTFT/ttftSlo, iterMax/tpotSlo)` against the request's **unscaled** budgets (`:545-562`). The ladder picks the most loaded server with `--polyserve-prefer-loaded`, otherwise the least loaded; ties break by instance ID (`:612-613`).

| Parameter | Default (and the paper arm `polyservept75`) | Where | What it does | From paper or port | Category |
|---|---|---|---|---|---|
| Tier identity = the request's TPOT SLO (ms) | per request; 25/50/100 in this workload (swe/chat/deepresearch) | polyserve.go:419 | Binning | paper §4.2 | b |
| `--ttft-slo` / `--tpot-slo` | 6000 / 50 compiled; driver 5000 / 50 | config.go; set_scheduler_profiling.py:53-54 | Used only when a request carries no SLO | port | b |
| `--ttft-slo-dispatch-threshold` / `--tpot-slo-dispatch-threshold` (reused as admission multipliers) | 0.85 compiled; driver **0.9** | registry (current) ~592-593; set_scheduler_profiling.py:56-57 | Admission margin | **port** (the paper gives no margin and relies on deadline slack) | a |
| `--polyserve-tier-decode-tokens` | ""; the driver derives it from per-class means in `fluidserve.json` | config.go:449; set_scheduler_profiling.py:180-193 | E[output length] per tier for iterMax and demand | paper says "average decode length" (§4.5); **the values are measured by the port** | a |
| `--polyserve-decode-tokens` | 463 | config.go:455; consts:226-230 | Fallback length (1:1:1 request-weighted mean of the old per-class means) | port | a |
| TTFT/TPOT profiling tables (p50, interpolated) | the fleet's tables | predict_utils.go | Iteration-time model; the same axes as the paper's (batch, KV) | paper §4.5 (axes); data from the port | a |
| Prefill-interference term (`predictPrefillStepLatency`, chunk ≤ max-num-batched-tokens) | on in iterNow; on in iterMax unless the next flag is set | polyserve.go:150-170; predict_utils.go:286 | Co-location chunk cost | paper §4.7 (concept); form chosen by the port | a |
| `--polyserve-steady-state-ignores-prefill` | false (paper arm: on) | config.go:466 | Remove prefill from iterMax, as §4.5 does | paper §4.5 | a |
| `--polyserve-admission-binds` | false (paper arm: on) | config.go:458 | Off = force-place; on = hold, then refuse by deadline | paper §4.3/§4.6; the refusal rule is the port's | h |
| `--polyserve-kv-admission` | false (paper arm: on) | config.go:492 | Projected KV ≤ capacity; no threshold | port (modelled by the paper's simulator, not in its text) | h |
| `--polyserve-lazy-promotion` | false (paper arm: on) | config.go:473 | §4.4 | paper | i |
| `--polyserve-partition` | `demand` (paper arm: `elastic`) | config.go:479 | `demand` = 10 s proportional split (port invention); `elastic` = idle pool (§4.3) | elastic from paper; demand from port | i |
| `--polyserve-prefer-loaded` | false (paper arm: on) | config.go:485 | Most loaded (paper §4.3) vs least loaded (port inversion) | paper (on) / port (off) | c |
| `repartitionPeriod` | 10 s | polyserve_repartition.go:35 | Period of the demand split and of fleet ticks (`polyserve_pool.go:57`) | port | f |
| `repartitionStableRounds` | 2 | polyserve_repartition.go:40 | Rounds a new split must persist before it is applied | port | f |
| `repartitionEwmaAlpha` | 0.5 | polyserve_repartition.go:42 | Demand smoothing | port | f |
| `maxProbeBatch` | 2048 | polyserve_repartition.go:45 | Largest batch probed for per-tier capacity | port | i |
| `poolReleaseStreak` | 2 ticks | polyserve_pool.go:38 | Empty ticks before a server returns to the pool | port; the paper only says "periodically check" | f |
| Rule "a tier already seen never keeps 0 servers" | always on | polyserve_pool.go:64-66 | Takes a server from the largest tier | port (small-scale deviation, fidelity §9.4) | i |
| `polyserveWaitLogSweepMs` | 120000 | polyserve.go:443 | Bookkeeping only; affects no decision | port | f |
| Gateway hold / retry (5000 / 1000 ms, inherited) | — | gateway config.go:71-72 | Re-asking period for held requests | Llumnix | f / h |

**Measured in this repo** [port doc, fidelity §9.8, EXP-108, 16 conditions (2 repetitions × 8 arrival rates)]:
- The KV check produced 79.9–100 % of refusals.
- The steady-state check produced 15.0–20.1 % of refusals at 45–70 req/s.
- The first-token and second-token checks produced 0.0–0.3 %.
- Elastic scale-up fired 2–6 times per run, while promotion outnumbered scale-up 50–380×.

So on this fleet, the decisions come from parts the port added or parameterised: the KV check and the decode-length table.

### 2.3 SLO support

- **Heterogeneous, per request.** TTFT and TPOT, using the deadline SLO for scheduling.
- **Routing separates instances by SLO class.** Each server belongs to one TPOT tier. Tier affinity is never relaxed (`polyserve.go:269-272`); only promotion to a tighter tier crosses it.
- Inside a tier it uses an SLO-normalised load (max of the two ratios) and packs in the paper's version.
- **Admission.** The paper has no drop path; it assigns an SLO only when it is achievable on an idle server. The port adds a hold-then-refuse rule tied to the request's own deadline.

### 2.4 Parameters most likely tuned per workload

- **The per-tier output-length table.** The fidelity doc §0/§2 records a stale value: deepresearch at 275 tokens against a measured 985.
- **The tier set and the TPOT budget per class.** The fidelity doc §9.5 records swe judged at 25 ms when its real target was different.
- **The SLO multipliers (0.9) and the profiling tables.**
- **`demand` vs `elastic` and least- vs most-loaded selection.**
- **LMetric's authors tuned PolyServe's τ to 20 ms** on their ChatBot trace (LMetric appendix "More on PolyServe", Fig. 34) [paper]. This shows the TPOT tier value is treated as a tuning knob in practice.

---

## 3. LMetric (OSDI '26, arXiv 2603.15202, "Simple is Better: Multiplication May Be All You Need for LLM Request Scheduling")

### 3.1 How it decides and the defaults

[paper]:
- **Score.** For each instance, P-token × BS; the minimum wins (§1, §5).
  - P-token = new prefill tokens this request would add after KV-cache hits, **plus** prefill tokens already queued (§5.1).
  - BS = the instance's batch size. A decode-only batch size gave similar results (§5.1).
  - Rejected alternatives: 1 − hit ratio, and total tokens.
  - The argument for multiplying: a weighted sum λA + (1−λ)B needs a λ tuned per workload (Bailian λ≈0.7 for ChatBot, 0.55 for API; sweep 0.4–0.9, §4.3). A product cancels each metric's scale constant.
- **Failure condition, "KV hotspot" (§5.2, Eq. 2).** x / x̄ > |M| / |M̄|, where:
  - x = share of arrivals in a window that belong to one prefix class, x̄ = 1 − x;
  - M = instances caching that prefix, M̄ = the rest.
- **Two-phase detector (§5.2).**
  - Phase 1: track the classes with the highest KV-cache hits in each **1-minute** window, check Eq. 2, and raise an alarm.
  - Phase 2: after an alarm, filter M out only if **2|M| consecutive** requests would score lower on a hotspot instance than on a non-hotspot one.
  - The fallback is to remove M from the targets, i.e. route by load alone (§1, §5.2).
- **Status.** Metrics are piggybacked on each instance's responses over long-lived connections (§3). There is no polling interval.
- **SLO.** None: no SLO target, no admission control, no SLO-aware scoring. The paper presents PolyServe as the SLO-aware baseline (§6.2) and evaluates TTFT and TPOT only as outcomes.

**Public code** [code: `blitz-serving/blitz-router`, commit `a005ceb`, 2026-05-22, cloned at `/home/nxclab/scratch/survey_src/blitz-router`]:
- `router/src/scheduler/policies/lmetric.rs:15-19`: `select_min_by(prefill_tokens(req,o) * (o.bs + 1))`. The `+1` is an **extra constant not in the paper**; per the file comment it keeps idle replicas from all scoring 0.
- `prefill_tokens` = queued tokens + (input tokens − hit blocks × block size) (`dsl_runtime.rs:116-145`).
- `bs` = running + queued (comment in `llm_d/least_bs.rs:20-22`).
- Ties go to the first instance in index order (`dsl_runtime.rs:361-374`, Rust `min_by`).
- **I found no hotspot detector in the public code**: grepping for `hotspot` and `alarm` across `.rs` and `.md` files returns nothing. [unverified whether it exists elsewhere.]
- The policy is chosen at compile time with the Cargo feature `lmetric-q` (`router/Cargo.toml:75-130`).

### 3.2 Tunable parameters

| Parameter | Value | Where | What it does | Category |
|---|---|---|---|---|
| Score form P-token × BS | fixed; exponent 1:1, no weights | paper §5.1; lmetric.rs:18 | Combines prefill work and congestion | c |
| `+1` added to BS | 1 | lmetric.rs:9-18 (code only) | Separates idle replicas | c |
| P-token definition (queued + new, net of hits) | — | paper §5.1; dsl_runtime.rs:143-145 | Prefix-aware prefill work | e / c |
| BS definition (running + queued) | — | least_bs.rs:21 | Congestion term | c |
| Prefix block size and hash | per engine block size | dsl_runtime.rs:116-119; Cargo features `radixtree-blockhash`, `default-hash-algo` | How hits are counted | e |
| Hotspot sampling window | 1 minute (top-hit classes) | paper §5.2 | Phase-1 statistics | f |
| Hotspot condition x/x̄ > \|M\|/\|M̄\| | derived; no constant | paper Eq. 2 | Alarm | d |
| Phase-2 confirmation | 2\|M\| consecutive requests | paper §5.2 | Guards against false alarms | d |
| Fallback | filter out M, i.e. load-only routing | paper §1, §5.2 | Hotspot handling | j |
| Tie-break | first index | dsl_runtime.rs:366-373 | Determinism (feature `determinent-schedule`) | g |
| SLO, admission | none | paper §6.2 | — | b / h |

### 3.3 SLO support

None. There is no SLO target, no per-request SLO, no admission and no class separation. The score is the same for every request.

### 3.4 Parameters most likely tuned per workload

The paper's claim is that there are none to tune. The effective choices are:
- the 1:1 exponent: argmin P×BS = argmin(log P + log BS), a fixed weighting in log space;
- the BS definition (running + queued, or decode-only);
- the code-only `+1`;
- the hotspot window (1 min) and the 2|M| confirmation count.

---

## 4. Comparison in one table

| | Llumnix (upstream code) | PolyServe (paper / port) | LMetric |
|---|---|---|---|
| SLO | One cluster-wide TTFT/TPOT pair (`slo` policy only); priorities only in the OSDI'24 paper | Heterogeneous per request (TTFT, TPOT, deadline SLO) | None |
| Admission | `slo`: filter at SLO × 0.85 with no fallback, then gateway hold 5 s → 503; `load-balance`: none | Paper: no drop path; port: hold, then refuse when the deadline can no longer be met, plus a KV check | None |
| Instances separated by SLO class | No | **Yes, TPOT tiers** (plus promotion and elastic pool) | No |
| SLO-differentiated score | No (binary filter, then minimum latency) | Utilisation normalised by the request's budget; guest judged by the host tier's budget | No |
| Constants with a safety-margin role | 0.85 / 0.9 dispatch, 0.95 / 0.60 migration, p50 tables | Multiplier 0.9 reused from Llumnix (port), decode-length table | `+1` (code), 2\|M\|, 1 min |

Sources:
- [Llumnix OSDI'24, arXiv 2406.03243](https://arxiv.org/html/2406.03243v1)
- [PolyServe, arXiv 2507.17769](https://arxiv.org/html/2507.17769)
- [PolyServe abstract](https://arxiv.org/abs/2507.17769)
- [LMetric, arXiv 2603.15202](https://arxiv.org/html/2603.15202)
- [blitz-router (LMetric code)](https://github.com/blitz-serving/blitz-router)
- Earlier notes I used as leads and checked against the sources above: `/home/nxclab/llumnix_reproduce/project/research/2026-12-02_routing-capacity/q3_literature.md`, `q5_lmetric-mooncake-scenarios.md`.

Three findings that differ from expectations:
1. The upstream compiled default for the dispatch thresholds is 0.85. The 0.9 comes from upstream's example yaml and from this project's driver.
2. Upstream `slo` supports neither co-located (neutral) instances nor per-request SLOs; this project added both.
3. LMetric's public code has no hotspot detector and multiplies by (BS + 1) rather than BS.
