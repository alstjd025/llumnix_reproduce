# NVIDIA Dynamo: routing, admission, and scaling hyperparameters and SLO support (source survey)

**Source.** Clone `ai-dynamo/dynamo` at HEAD `469cf92` (2026-12-14), at `/home/nxclab/scratch/survey-20261214/src/ai-dynamo_dynamo`. All paths below are relative to that directory. I did not modify or delete anything. I did not fetch web docs; every claim comes from code or from the in-repo docs under `docs/fern/...`. Anything marked **[unverified]** is inference or memory, not something I read.

**Note on layout.** At this HEAD the router no longer lives in `lib/llm/src/kv_router`. It is split into crates under `lib/router/*` (see `lib/router/README.md`):
- `worker-selection`: the cost function plugin API.
- `admission`: queues, policy classes, EDF.
- `slot-tracker`: per-worker load and busy thresholds.
- `scheduler`: the kernel that runs the stages.
- `kv-router`: flat config and YAML policy file.
- `host`: request path, prefill router, conditional disaggregation.
- `plugins/builtin`: the production default cost function, two-tier, thunderagent.

---

## 1. Overview: which components make which decisions

| Component | Decision | Code | Default |
|---|---|---|---|
| **Frontend router mode** | Which router runs: `round-robin`, `random`, `kv`, `direct`, `least-loaded`, `device-aware-weighted` | `components/src/dynamo/common/configuration/groups/router_args.py:276-289`, `resolve_router_mode` `:400ff` | `round-robin`; switches to `kv` when `--router-policy-config` is given (`router_args.py:263-267`, `resolve_router_mode`) |
| **KV router worker selection** (the "default" policy, also registered as `dynamo-default-cost-fn` and `kvcr`) | Picks one worker or DP rank per request (prefill pool, decode pool, or aggregated) by an additive cost | Production scorer `lib/router/plugins/builtin/src/default/scorer.rs:123-191`. Reference copy `lib/router/scheduler/src/selector/reference.rs:206-361`. Picker `lib/router/worker-selection/src/reference_picker.rs:57-213` | Lowest cost, uniform random tie-break, temperature 0 |
| **Alternative selection policies** | `dynamo-two-tier-cost-fn` (load tier first, then cache tier), router modes least-loaded / random / round-robin / device-aware-weighted, `thunderagent` | `lib/router/plugins/builtin/src/two_tier_cost_fn.rs`, `.../router_modes/*`, `.../thunderagent/*` | Not active unless chosen in `worker_selection` of the policy YAML |
| **Admission stage** (`dynamo-admission`) | Per request: dispatch now, hold in a queue, or reject (HTTP 529). Per-policy-class queues (EDF / FCFS / WSPT; LCFS is accepted by the CLI flag but rejected in YAML classes), deficit round robin (DRR) across classes, queue limits, controlled-delay expiry | `lib/router/admission/src/profile.rs`, `lib/router/admission/src/queue.rs`, `lib/router/scheduler/src/queue/arrival.rs:28-135`, `lib/router/scheduler/src/queue/dispatch.rs:63-110` | **Queueing is off.** One synthetic class `default`, FCFS, no busy threshold (`profile.rs:178-199`). Every request is dispatched immediately |
| **Busy / reject thresholds** | A worker is "full" when prefill tokens or held KV blocks exceed a fraction of its capacity. When every eligible worker is full, the request is queued (class threshold) or rejected (frontend `--active-*-threshold`) | `lib/router/slot-tracker/src/busy.rs:42-81`, `router_args.py:344-385`, `lib/router/host/src/lib.rs:1102-1107` | All unset (off) |
| **Conditional disaggregation** | Per request in a disaggregated deployment: skip remote prefill and prefill locally on the decode worker | `lib/router/worker-selection/src/conditional_disagg.rs`, `lib/router/host/src/prefill_router/conditional_bypass.rs:139-192` | Off (`--router-conditional-disagg` default False) |
| **Session affinity** | Bind a session to a worker (hard or soft) | `router_args.py:290-341` | Off (TTL unset) |
| **Planner** (local, per DynamoGraphDeployment (DGD) or per pool) | Replica counts for prefill / decode / aggregated pools. Two loops: throughput-based (predicted demand divided by perf-model capacity under TTFT/ITL targets) and load-based (forward-pass-metrics (FPM) driven; thresholds or SLA-model checks) | `components/src/dynamo/planner/core/throughput_scaling.py`, `core/load_scaling.py`, `core/perf_model/engine_query.py`, config `config/planner_config.py`, defaults `config/defaults.py` | `optimization_target="throughput"` (static queue/KV thresholds, no SLA), `ttft_ms=500`, `itl_ms=50`, `max_gpu_budget=8`, `min_endpoint=1`. Throughput loop interval 180 s, load loop interval 5 s |
| **Global Router** | Routes each request to one of several **pools** (separate deployments) by a grid lookup on (ISL, TTFT target) for prefill, (context length, ITL target) for decode, or (TTFT, ITL[, ISL]) for aggregated. Per-request targets come from `nvext.router` | `components/src/dynamo/global_router/{README.md,pool_selection.py,handler.py}` | Separate component, used only in multi-pool deployments |
| **Global Planner** | Centralized execution of the local planners' scale requests; shared GPU budget across DGDs or pools | `components/src/dynamo/global_planner/README.md` | Separate component |
| **Planner retune** (experimental) | Periodically replays the last window and searches router parameters and planner runtime fields to maximise SLA goodput | `planner_config.py:1420-1570`, `planner/retune/*`; docs `.../planner/planner-guide.md:233-306` | Off |

---

## 2. Every tunable parameter that affects routing, admission, or scaling

**Path abbreviations used in the tables**
- `KRA` = `components/src/dynamo/common/configuration/groups/kv_router_args.py`
- `RA` = `components/src/dynamo/common/configuration/groups/router_args.py`
- `SC` = `lib/router/worker-selection/src/selection_config.rs`
- `KRC` = `lib/router/kv-router/src/scheduling/config.rs`
- `PC` = `lib/router/kv-router/src/scheduling/policy_config.rs`
- `PCfg` = `components/src/dynamo/planner/config/planner_config.py`
- `PD` = `components/src/dynamo/planner/config/defaults.py`
- `LS` = `components/src/dynamo/planner/core/load_scaling.py`
- `EQ` = `components/src/dynamo/planner/core/perf_model/engine_query.py`

**How router settings are given.** Each router flag also has an env var, as listed. Since v1.6 most scoring flags are **deprecated in favour of the policy YAML** (`--router-policy-config`: sections `router:`, `policy_classes:`, `worker_selection:`). YAML values override the flags (`KRA:271-276`; release note `docs/fern/pages/reference/general/releases/dynamo-v1-6-0.mdx:120`). Five weights and the temperature can also be changed at runtime with `POST /router_policy` (`configuration-and-tuning.md:806-911`).

### 2.1 KV router: worker-selection cost and picker

| Name (flag / env / YAML key) | Default | file:line | What it does | Cat. |
|---|---|---|---|---|
| `--router-kv-overlap-score-credit` / `DYN_ROUTER_KV_OVERLAP_SCORE_CREDIT` / `overlap_score_credit` | 1.0 | KRA:356-369; SC:109; KRC:663 | Multiplier on device-resident prefix-overlap blocks, subtracted from the prefill blocks. 0 = ignore the prefix cache | c |
| `--router-kv-overlap-score-credit-decay` / `..._CREDIT_DECAY` / `overlap_score_credit_decay` | 0.0 | KRA:371-385; SC:68-70 | Device credit is multiplied by `1/(1+decay·excess)`. `excess` = (this worker's active prefill tokens − minimum over eligible workers) / block_size / request_blocks. Trades cache locality for prefill balance | c (also d) |
| `--router-prefill-load-scale` / `DYN_ROUTER_PREFILL_LOAD_SCALE` / `prefill_load_scale` | 1.0 | KRA:403-415; SC:72-74 | Weight on the adjusted prefill blocks relative to the decode blocks | c |
| `--router-kv-overlap-score-weight` (hidden, deprecated) / `DYN_ROUTER_KV_OVERLAP_SCORE_WEIGHT` or `DYN_OVERLAP_SCORE_WEIGHT` | None | KRA:387-401; mapping `KRC:111-120` | Legacy name. The value is copied into `prefill_load_scale`; if it is 0, `overlap_score_credit` is also set to 0 | c |
| `--router-decode-active-request-weight` / `..._DECODE_ACTIVE_REQUEST_WEIGHT` / `decode_active_request_weight` | 0.0 (experimental) | KRA:417-431; SC:76-78 | Block-equivalent cost per active request on the candidate (models step time that depends on batch size) | c |
| `--router-host-cache-hit-weight` / `DYN_ROUTER_HOST_CACHE_HIT_WEIGHT` / `host_cache_hit_weight` | 0.75 | KRA:433-446; SC:80-82 | Credit per prefix block held in the CPU-offload tier. Inherited as 0 when `overlap_score_credit==0` (`plugins/builtin/src/default/parameters.rs:78-84,98-103`) | e/c |
| `--router-disk-cache-hit-weight` / `..._DISK_CACHE_HIT_WEIGHT` / `disk_cache_hit_weight` | 0.25 | KRA:448-460; SC:84-86 | Same, for the disk tier | e/c |
| `--shared-cache-multiplier` / `DYN_SHARED_CACHE_MULTIPLIER` / `shared_cache_multiplier` | None → 0.0, or 0.5 when `shared_cache_type=hicache` | KRA:783-798; `parameters.rs:104-111` | Credit per block held in an external shared cache beyond the worker's local prefix. Under `kvcr` it also credits blocks the worker can copy from a peer. Range 0-1 | e/c |
| `--shared-cache-type` / `DYN_SHARED_CACHE_TYPE` | `none` (choices `none`, `hicache`) | KRA:800-813 | Which external cache to query (SGLang HiCache / Mooncake) | e |
| `--router-temperature` / `DYN_ROUTER_TEMPERATURE` / `router_temperature` | 0.0 | KRA:462-474; SC:115 | 0 = argmin cost with uniform random tie-break. >0 = softmax sampling over min-max-normalized costs: `p_i ∝ exp(−(c_i−c_min)/((c_max−c_min)·T))` (`reference_picker.rs:162-213`; same in `plugins/builtin/src/default/picker.rs:11`) | g |
| Per-request override `nvext` `router_config_override` {`overlap_score_credit`, `prefill_load_scale`, `router_temperature`, `assume_kv_reuse`, `track_prefill_tokens`} | none | `lib/router/scheduler/src/config.rs:211-284` | The same knobs set per request. Decode routers normally force credit 0 through this override (`reference.rs:257-260`) | c/g |
| `worker_selection.{prefill,decode,aggregated}` in policy YAML; `--router-prefill-policy`, `--router-decode-policy` (deprecated) | `default` | KRA:693-725; docs `configuration-and-tuning.md:116-124` | Which selection policy each role uses | j |
| `dynamo-two-tier-cost-fn` parameters `cache_threshold`, `balance_abs_threshold`, `balance_rel_threshold` | 0.5, 32, 1.1 | `lib/router/plugins/builtin/src/two_tier_cost_fn.rs:43-45,140-155` | Load tier: if (max−min active requests) > 32 **and** max > 1.1·min, pick the least-loaded worker. Otherwise, if the best weighted overlap ratio > 0.5, pick the least-loaded worker holding it. (Ported from the SGLang `cache_aware` policy) | d/e |
| `thunderagent` classifier: `pause_threshold`, `pause_target`, `resume_hysteresis`, `resume_timeout_seconds`, `session_retention_seconds`, `acting_token_weight`, `acting_decay_tau_seconds`, `buffer_per_program`, `max_tracked_requests` | 0.95, 0.80, 0.10, 1800, 1800, 1.0, 1.0, 100, 10000 | `lib/router/plugins/builtin/src/thunderagent/config.rs` | Agentic-session pause/resume admission plugin. Opt-in | h/d |

### 2.2 KV router: load accounting, KV events, approximate mode, replica sync

| Name | Default | file:line | What it does | Cat. |
|---|---|---|---|---|
| `--router-kv-events` / `DYN_ROUTER_USE_KV_EVENTS` | True | KRA:475-488; KRC:670 | True: the index is built from engine KV events. False (`--no-router-kv-events`): approximate mode, where the router predicts cache contents from its own routing decisions | e |
| `--router-ttl-secs` / `DYN_ROUTER_TTL_SECS` | 120.0 s | KRA:594-604; KRC:680 | Block lifetime in approximate mode | e/f |
| `--router-approximate-cache-policy` / `..._APPROXIMATE_CACHE_POLICY` | `ttl` (or `lru`, experimental) | KRA:606-618 | Retention policy of the approximate index. `lru` bounds it by each rank's advertised KV capacity | e |
| `--router-predicted-ttl-secs` / `DYN_ROUTER_PREDICTED_TTL_SECS` | None (off) | KRA:815-826 | With KV events on, adds a predicted entry at routing time with this TTL. This covers the gap before the engine's first "block stored" event (docs suggest 5 s for burst / fan-out workloads, `configuration-and-tuning.md:779`) | e/f |
| `--router-track-active-blocks` / `..._TRACK_ACTIVE_BLOCKS` | True | KRA:500-512 | Count the KV blocks held by active requests (`decode_cost_blocks`) | e/d |
| `--router-track-output-blocks` / `..._TRACK_OUTPUT_BLOCKS` | False | KRA:513-527 | Also count blocks added during generation. With `agent_hints.osl`, output blocks are fractionally decayed | e/d |
| `--router-assume-kv-reuse` / `..._ASSUME_KV_REUSE` | True | KRA:528-541 | Assume the routed request's blocks are reused (hash vs random) | e |
| `--router-track-prefill-tokens` / `..._TRACK_PREFILL_TOKENS` | True | KRA:542-553 | Include prompt tokens in `active_prefill_tokens`. Feeds the cost, the queue, and the credit decay | d |
| `--router-prefill-load-model` / `..._PREFILL_LOAD_MODEL` | `none` (or `ais`) | KRA:580-592; `lib/router/scheduler/src/config.rs:166-210` | `ais` decays the oldest active prefill using the AISimulate-predicted duration instead of keeping it static until the first token. Experimental | a |
| `--router-replica-sync` / `DYN_ROUTER_REPLICA_SYNC` | False | KRA:489-497 | Best-effort sync of active-sequence state between router replicas | f/j |
| `--router-event-threads` / `DYN_ROUTER_EVENT_THREADS` | 4 | KRA:727-738 | KV indexer thread count (>1 = concurrent radix tree) | j |
| `--use-remote-indexer`, `--serve-indexer`, `--enable-session-prefix-index` | False | KRA:758-781; `components/src/dynamo/router/args.py:105-110` | Indexer placement. The session prefix index is "not consumed for routing yet" | e |
| `--kv-cache-block-size` (frontend) / `DYN_KV_CACHE_BLOCK_SIZE` | None (taken from the worker model card) | `components/src/dynamo/frontend/frontend_args.py:517-524` | Block size for hashing and cost units | e |
| `--router-block-size` (standalone `dynamo.router`) / `DYN_ROUTER_BLOCK_SIZE` | 128 | `components/src/dynamo/router/args.py:95-103` | Same, for the standalone router | e |
| `--load-aware` / `DYN_ROUTER_LOAD_AWARE` (deprecated) | False | KRA:336-354; preset `KRA:100-111` | Preset: credit 0, KV events off, no reuse assumption, load tracking only | j |
| Fixed: `DEFAULT_ACTIVE_REQUEST_EXPIRY_DURATION` / `CHECK_EXPIRY_FREQUENCY` | 300 s / 30 s | `lib/router/slot-tracker/src/single.rs:40,44` | Expiry of stale active-request bookings | f |
| Fixed: scheduler / frontend load publish interval | 1 s | `lib/router/state-sync/src/load/serving_load.rs:17,24` | Load-signal publish cadence | f |
| Fixed: replica batch window | 1 ms | `lib/router/slot-tracker/src/wire.rs:45` | Replica-sync batching window | f |
| Fixed: `DEFAULT_MAX_BATCHED_TOKENS` | 10,000,000 | `lib/router/protocol/src/worker.rs:40` | Prefill budget used when a worker reports none. With it, a fractional busy threshold effectively never fires | d |

### 2.3 Admission, queueing, busy thresholds

| Name | Default | file:line | What it does | Cat. |
|---|---|---|---|---|
| `--router-queue-threshold` / `DYN_ROUTER_QUEUE_THRESHOLD` (deprecated → `policy_classes[].prefill_busy_threshold_frac`) | None = queueing off | KRA:620-643; synthetic class `profile.rs:178-199` | Hold requests while **every** eligible worker has `active_prefill_tokens > frac × max_num_batched_tokens` | h/d |
| `--router-queue-policy` / `DYN_ROUTER_QUEUE_POLICY` | `fcfs` (CLI choices `fcfs`, `wspt`) | KRA:740-756; `profile.rs:26-36` | Queue order of the synthetic class. Score: FCFS = `priority_jump − arrival_offset`; WSPT = `(1+priority_jump)/scheduling_cost_tokens` (`queue.rs:1832-1847`) | h |
| `--router-policy-config` / `DYN_ROUTER_POLICY_CONFIG` → `policy_classes[]` | none | KRA:645-660; raw schema `PC:296-312`; resolve `PC:342-409` | Defines named classes, each with the fields in the following rows. `default_policy_class` is required when there is more than one class. Per-model profiles under `models:` replace the root class table | h |
| …`queue_policy` | **`edf` for YAML classes** (`PC:314-316`); `lcfs` is rejected (`PC:353-358`) | PC:299-301 | EDF orders by due time = explicit deadline, else ingress + `slo_ttft_ms`. Under EDF, strict priority and priority jump are zeroed (`queue.rs:1468-1478`) | h/b |
| …`quantum` | required, >0 | PC:302, 346-351; DRR `queue.rs:1640-1800` | Deficit-round-robin credit per class, charged in uncached tokens. Example 800:200 gives 80/20 sharing while both classes are backlogged | h/c |
| …`slo_ttft_ms` | None | `profile.rs:70-74,108-114`; PC:303, 377-385 | Per-class TTFT budget, used **only** to order the queue (EDF) and, with `controlled_delay`, to expire waiting requests | b |
| …`controlled_delay` | false (EDF only) | `profile.rs:75-79,95-97`; PC:359-364 | Reject a request still waiting in the queue once its due time passes (`arrival.rs:43-47`) | h/b |
| …`prefill_busy_threshold_frac` / `prefill_busy_threshold` (absolute, deprecated) / `decode_busy_threshold_frac` | None | PC:306-308; check `busy.rs:65-81` | Worker is full if `prefill_tokens > frac·max_num_batched_tokens` OR `tokens > abs` OR `held_KV_blocks > frac·total_kv_blocks`. The class queues only when ≥1 threshold is set **and** all eligible workers are full | d/h |
| …`request_queue_limit_per_worker`, `raw_isl_token_queue_limit_per_worker`, `cached_token_queue_limit_per_worker` | None | `profile.rs:82-84`; `queue.rs:1850-1887` | Queue cap = limit × discovered workers. Beyond the cap → reject (HTTP 529). Any limit = 0 → the class never queues and fails fast when every worker is full (`profile.rs:99-106`) | h |
| Policy-class selection per request | header `x-dynamo-meta-policy-class` (or a classifier plugin) | `examples/router/policy-class-queues.yaml:4-5`; `lib/router/kv-router/src/services/selection/server.rs:328` | An unknown class name fails the request | h |
| `nvext.agent_hints.priority` / header `x-dynamo-request-priority`; `strict_priority` / `x-dynamo-request-strict-priority`; deprecated `latency_sensitivity` | none | `lib/frontend/protocols/src/nvext.rs:41-68,465-505` | `priority` → `priority_jump` (reorders within FCFS/WSPT). `strict_priority` → absolute queue tier. Both are ignored by EDF | h |
| `--active-decode-blocks-threshold` / `DYN_ACTIVE_DECODE_BLOCKS_THRESHOLD`; `--active-prefill-tokens-threshold[-frac]` | None | RA:342-385; plumbed as reject thresholds `lib/router/host/src/lib.rs:1102-1107` | "Rejection check": a worker past the threshold counts as busy. When all eligible workers are overloaded → `AllEligibleWorkersOverloaded` → `ResourceExhausted` (`lib/router/host/src/lib.rs:683-700`). The exact interplay with the class queue is **[partly unverified]** | d/h |
| Runtime `POST /router_policy/busy_threshold` | n/a | `configuration-and-tuning.md:806-911` | Live update of model-level busy thresholds | d |
| Fixed: queue recheck interval | 60 s; 100 ms when `prefill_load_model=ais` with queueing | KRC:1155-1170 | Timer recheck of held queues without an event | f |
| `--migration-limit` / `DYN_MIGRATION_LIMIT` | 0 (off) | `frontend_args.py:705-719` | Retries on another worker after disconnect, timeout, or worker-local overload | j |
| `--router-min-initial-workers` | 0 | RA:246-259 | Startup wait for this many workers | j |

### 2.4 Conditional disaggregation (local vs remote prefill)

| Name | Default | file:line | What it does | Cat. |
|---|---|---|---|---|
| `--router-conditional-disagg` / `DYN_ROUTER_CONDITIONAL_DISAGG` | False (experimental) | KRA:662-675 | Allows bypassing remote prefill | j |
| `--router-conditional-disagg-config` JSON: `policy` | `isl_bounding` (also `prefill_load`, `isl_or_load`) | KRA:677-691; `conditional_disagg.rs:24-35` | Which bypass rule decides | j |
| `eff_isl_threshold` | 2048 tokens | `conditional_disagg.rs:18`; KRA:212 | `isl_bounding`: bypass only if net-new tokens (ISL − decode-worker cached tokens) < 2048 **and** … | d/e |
| `eff_isl_ratio_threshold` | 0.7 | `conditional_disagg.rs:22`; KRA:213; logic `:235-246` | … and net_new / ISL < 0.7 | d/e |
| `prefill_busy_threshold` | None; falls back to `--router-queue-threshold` (KRA:296-313) | `conditional_disagg.rs:83-84,284-289` | `prefill_load`: bypass when the chosen prefill worker is over this busy fraction | d |
| `decode_busy_threshold` | None | `conditional_disagg.rs:85-86`; gate `conditional_bypass.rs:147-157` | Deny the bypass when the chosen decode worker is over this fraction | d |

### 2.5 Session affinity

| Name | Default | file:line | What it does | Cat. |
|---|---|---|---|---|
| `--router-session-affinity-ttl-secs` | None (off) | RA:290-303 | Idle TTL of session→worker bindings | f |
| `--router-session-affinity-max-entries` | 131,072 | RA:49, 304-321 | Above this, new sessions are rejected with 529 | h |
| `--router-session-affinity-mode` | `hard` | RA:328-340 | `hard`: binding is an exact constraint. `soft`: binding is a preference visible to the policy | j |

### 2.6 Planner (local planner; one set of values per deployment or pool)

| Name (YAML / config key) | Default | file:line | What it does | Cat. |
|---|---|---|---|---|
| `optimization_target` | `throughput` (also `latency`, `load`, `sla`) | PCfg:2087-2099 | Non-`sla` targets use load-based scaling with static thresholds only. `sla` uses the perf model with `ttft_ms` / `itl_ms`. Per docs, non-`sla` targets disable throughput scaling (`choose-planner-mode.md:54`) | j |
| `mode` | `disagg` (also `prefill`, `decode`, `agg`) | PD:85 | Topology the planner scales | j |
| `ttft_ms` | 500.0 | PD:73; PCfg:2300-2305 | TTFT target. Used by throughput sizing (capacity search) and by SLA-mode load scaling | b |
| `itl_ms` | 50.0 | PD:74; PCfg:2306-2311 | ITL target | b |
| `isl`, `osl` | 3000, 150 | PD:71-72 | Default request shape **[where used besides bootstrap: unverified]** | a |
| `enable_throughput_scaling` / `enable_load_scaling` | True / False | PD:90-91; PCfg:2449-2450 | Which loops run (throughput runs only with `sla`) | j |
| `throughput_adjustment_interval_seconds` | 180 s | PD:29; PCfg:2101 | Throughput-loop period | f |
| `load_adjustment_interval_seconds` | 5 s | PD:94-96; PCfg:2453 | Load-loop period (also FPM tuning) | f |
| `scheduling.scale_interval_seconds` | 5.0 (recomputed as the GCD of the intervals) | PCfg:516-529, 2780-2783 | Pipeline tick | f |
| `max_throughput_scaling_replicas` | 8 | PD:30; PCfg:2108-2117 | Max replica change per throughput observation | i |
| `max_gpu_budget` / `min_gpu_budget` | 8 / −1 (off) | PD:31-37; PCfg:2154-2170 | GPU cap and floor per DGD | i |
| `min_endpoint`, `prefill_min_endpoint`, `decode_min_endpoint` | 1, None, None | PD:41-43; PCfg:2171-2197 | Replica floors | i |
| `prefill_engine_num_gpu`, `decode_engine_num_gpu` | 1, 1 | PD:47-48 | GPU cost per replica | i |
| `throughput_target_utilization` | 1.0 (range (0, 2]) | PD:112; PCfg:2130-2141 | `replicas = ceil(demand_rps / (util × engine_rps))` (`throughput_scaling.py:594-595`). <1 leaves headroom | a/i |
| `throughput_require_eligible_capacity` | False | PD:111; PCfg:2118-2129 | Do not size a pool from a capacity estimate that misses the SLA | b |
| `throughput_mode` | `floor` (or `feedforward`) | PD:113; PCfg:2142-2153 | How the throughput count interacts with load scaling | j |
| `load_predictor` | `arima` (also `constant`, `kalman`, `prophet`) | PD:77; PCfg:2314-2321 | Forecast of next-interval demand (rps, ISL, OSL) | a |
| `load_predictor_log1p`, `prophet_window_size`, `kalman_q_level`, `kalman_q_trend`, `kalman_r`, `kalman_min_points`, `load_predictor_warmup_trace` | False, 50, 1.0, 0.1, 10.0, 5, None | PD:78-83; PCfg:2318-2333 | Predictor hyperparameters | a |
| `load_scaling_down_sensitivity` | 80 (0-100) | PD:101; PCfg:2473-2475 | SLA mode. Prefill: scale down only if the queue-induced TTFT after consolidating N→N−1 workers is < `(ttft_ms − T_own)·0.80`. Decode: only if the predicted ITL after N→N−1 is < `itl_ms·0.80`, and post-consolidation KV is < `max_kv` (LS:817-887, 914-982) | b/d |
| `max_num_fpm_samples`, `fpm_sample_bucket_size`, `load_min_observations` | 64, 16, 5 | PD:97-102; PCfg:2467-2472 | Online regression of the FPM perf model (sample retention, ISL buckets, cold-start minimum) | a |
| `prefill_scale_up_queue_tokens` / `prefill_scale_down_queue_tokens` / `decode_scale_up_kv_rate` / `decode_scale_down_kv_rate` | None | PD:114-117; PCfg:2476-2510 | User thresholds for `optimization_target=load` | d |
| Fixed easy-mode thresholds (`throughput` / `latency` targets) | Prefill queued/context_length: up ≥1.0 / down <0.1 (throughput); up ≥0.1 / down ==0 (latency). Decode KV utilization: up >1.0 / down <0.6 (throughput); up >0.4 / down <0.1 (latency) | LS:26-36 | Static scale-up / scale-down rules, ±1 replica per tick | d |
| SLA-mode scale-up rule | fixed | LS:130-133, 1457-1523 | +1 replica when **every** engine's estimated TTFT (prefill) or ITL (decode) > target. −1 when the consolidation check passes | b |
| `load_agg_itl_estimate` | `worst_case` | PD:104; PCfg:2514 | Aggregated-mode ITL estimate used in the SLA check | a |
| `load_scale_cooldown_seconds`, `load_scale_down_min_completion_ratio`, `load_scale_down_spacing_request_factor`, `load_scale_down_hold_share_ticks` | 0, None, 0, 0 (all off) | PD:105-108; PCfg:2527-2574 | Damping gates against oscillation (docs give starting values 60, 0.5, 0.5, 0.25) | f |
| Fixed: `_INFLIGHT_VETO_MIN_ARRIVALS`, `_REQUEST_DURATION_CAP_S`, `_REQUEST_FLOW_GRACE_S` | 20, 600 s, 300 s | LS:55-61 | Gate internals | f |
| `speculative_nextn` | 0 | PD:121; PCfg:2575 | Discounts ITL by accepted tokens per forward pass | a |
| Fixed: `MAX_CAPACITY_SEARCH_CANDIDATES`, `MAX_KV_HIT_RATE_DISCOUNT` | 128, 0.95 | EQ:32-33 | Batch sizes searched per engine; cap on the KV-hit discount applied to prefill ISL (`EQ:915-923`) | a |
| `ais_perf_model`, `aic_interpolation`, `profile_results_dir`, `pre_deployment_sweeping_mode` | none / `profiling_results` | PCfg:2224-2240; PD:69 | Source of the forward-pass perf model (AISimulate native, profiler data, live-FPM regression fallback) | a |
| `burst_scaling.throughput.*`: `peak_demand` (window 10 s, history 180 s, quantile 1.0); `sla_feedback` (min util 0.5, miss_high 0.05, miss_low 0.01, decrease 0.07, increase 0.02, good_intervals 2, itl_threshold 1.0, feasibility_threshold 1.0, …) | all off | PCfg:1720-1858 | Sizes for the recent peak arrival rate; calibrates target utilization from **observed** SLA-miss share. Requires `optimization_target=sla` (PCfg:2802-2805) | b/i |
| `burst_scaling.load.*`: `scale_down_floor` (10 s / 300 s / q 1.0), `observed_latency` (window 20 s, `ttft_miss_share` 0.10, `itl_threshold` 1.1), `learned_capacity` (margin 0.95, window 60 s, hold 1800 s), `effect_check` (gain 0.25, tolerance 0.10, strikes 2, hold 1800 s) | all off | PCfg:1860-1990 | Scales up on the observed latency-miss share, learns capacity online, checks that scaling had an effect | b/a/f |
| `burst_scaling.signals.*` | (scrape interval etc.) | PCfg:1663-1718 | Scrape cadence and staleness of signals | f |
| `enable_power_awareness`, `total_gpu_power_limit` | False, None | PD:143-144; PCfg:2599-2626 | Power budget constraint | i |
| `advisory` | False | PD:124 | Compute and log only, do not scale | j |
| `retune.*`: `interval_seconds`, `objective` (default SLA goodput), `sla_ttft_ms`, `sla_itl_ms`, `min_improvement_percentage`, `max_candidates`, `router` (search domain), `planner` | off | PCfg:1420-1570 | Periodic search over router weights (credit, prefill_load_scale, temperature, +4) and planner runtime fields. `ttft_ms` / `itl_ms` are never searched (`planner-guide.md:253-263`) | j |

### 2.7 Global Router (multi-pool deployments)

| Name | Default | file:line | What it does | Cat. |
|---|---|---|---|---|
| `--default-ttft-target-ms` / `DYN_GLOBAL_ROUTER_DEFAULT_TTFT_TARGET_MS` | None → midpoint of `[ttft_min_ms, ttft_max_ms]` | README:94; `pool_selection.py:171-172`; `handler.py:238-240` | TTFT target used when the request carries none | b |
| `--default-itl-target-ms` | None → midpoint | README:95; `pool_selection.py:242-243` | Same, for ITL | b |
| `*_pool_selection_strategy`: `isl_min/max/resolution`, `ttft_min_ms/max_ms/resolution`, `context_length_*`, `itl_*`, `*_pool_mapping` | user-provided | README:101-161 | Grid buckets → pool index | b/j |
| `priority_overrides` [{min_priority, max_priority, target_pool}] | [] | README:209-238 | Route by `agent_hints.priority` | h/j |
| `enable_priority_retry`, `*_pool_priorities` | false, pool order | README:240-256 | Retry on faster pools before any response has streamed | j |

---

## 3. Exact KV-router cost formula at HEAD

**Production default policy:** `lib/router/plugins/builtin/src/default/scorer.rs:123-191`. The reference copy is identical in `lib/router/scheduler/src/selector/reference.rs:206-361`. Per candidate worker *w*:

```
decay_w   = 1 / (1 + overlap_score_credit_decay * ((active_prefill_tokens_w - min_w' active_prefill_tokens_w') / block_size) / max(1, request_blocks))
            (= 1 when decay = 0 or prefill tracking is off)
credit_w  = overlap_score_credit * decay_w * device_overlap_blocks_w
          + host_cache_hit_weight * host_overlap_blocks_w
          + disk_cache_hit_weight * disk_overlap_blocks_w
          + shared_cache_multiplier * shared_blocks_beyond_local_prefix_w
raw_prefill_blocks_w = (active_prefill_tokens_w + ISL) / block_size        # code: (active + uncached) + cached = active + ISL
cost_w = [ prefill_load_scale * max(0, raw_prefill_blocks_w - credit_w)
         + decode_cost_blocks_w                                           # active KV blocks held + this request's blocks not already active on w
         + decode_active_request_weight * active_requests_w ]
         * preferred_taint_multiplier_w (default 1)
```

**Decode-worker exception** (`scorer.rs:175-176`). It applies when the worker role is decode, prefill tracking is off, and credit > 0, which only happens with conditional disaggregation. Then:

`cost = max(0, decode_cost_blocks − credit) + decode_active_request_weight·active_requests`.

**Pick** (`reference_picker.rs:57-213`):
- T = 0: argmin of cost, uniform random tie-break.
- T > 0: softmax over min-max-normalized costs, `p ∝ exp(−(c−c_min)/((c_max−c_min)·T))`.

**Docs vs code.** The in-repo docs show this same new form: `cost = prefill_load_scale * adjusted_prefill_blocks + potential_decode_blocks + active_request_blocks` (`docs/fern/pages/developer-guide/knowledge-base/modular-components/router/routing-concepts.md:28-38`; `configuration-and-tuning.md:769`).

**Older formula.** Earlier releases used `logit = overlap_score_weight × prefill_blocks + decode_blocks`, with prefill_blocks = uncached prompt blocks and default weight 1.0. **[from memory, unverified at this HEAD]** What is verifiable here:
- `overlap_score_weight` survives only as a deprecated alias that sets `prefill_load_scale` (and sets credit = 0 when the value is 0) (`KRC:111-120`; `lib/router/scheduler/src/config.rs:151-160`; `configuration-and-tuning.md:767`).
- `prefill_load_scale` was introduced in v1.2 (`docs/.../releases/dynamo-v1-2-0.mdx:79`).

So older papers and blogs that quote "overlap_score_weight" describe a predecessor.

---

## 4. SLO support

**Summary: heterogeneous SLOs exist, but at three separate layers, and none of them enters the per-worker routing cost.**

### 4.1 Request routing inside one pool (KV router): no SLO term
The default cost has no TTFT/ITL term and no per-class weight (§3). The `SchedulingRequest` carries a `policy_class`, but the default scorer and picker never read it. In `lib/router/worker-selection/src` and the default plugin, it appears only in test fixtures (`reference.rs:581`, etc.).

Instances are not partitioned by SLO class inside a pool. The only instance-level constraints are routing constraints: `nvext.routing_constraints.required_taints` / `preferred_taints`, which give a multiplicative cost bias (`lib/frontend/protocols/src/nvext.rs:31-39`; `scorer.rs:189`). These can be used to steer requests to worker subsets, but they are not tied to SLOs.

### 4.2 Admission / queueing (router): per-class TTFT budgets, opt-in
Policy classes in `--router-policy-config` carry `slo_ttft_ms`, a DRR `quantum`, busy thresholds, queue limits, and `controlled_delay`. A request selects its class by header `x-dynamo-meta-policy-class` or through a classifier plugin. From `lib/router/admission/src/profile.rs:27-31,70-79`:

```rust
/// Earliest due time first, then enqueue order. A request's due time is its explicit
/// deadline, else its router ingress plus its class's `slo_ttft_ms`; ...
Edf,
...
pub slo_ttft_ms: Option<NonZeroU32>,
/// Controlled delay, EDF classes only: the online router rejects a request still waiting
/// for admission when its due time passes. ...
pub controlled_delay: bool,
```

Shipped example (`examples/router/policy-class-queues.yaml:13-25`):
- class `priority`: `slo_ttft_ms: 1000`, `controlled_delay: true`, `quantum: 800`.
- class `standard`: `slo_ttft_ms: 3000`, `quantum: 200`.

What the SLO does here:
- It orders the queue (EDF within a class, weighted DRR across classes).
- With `controlled_delay` it rejects (sheds) requests whose TTFT budget expires **while waiting in the router queue** (`lib/router/scheduler/src/queue/arrival.rs:43-47`).
- It only matters when queueing is enabled: at least one busy threshold set and every eligible worker full.

What the SLO does not do:
- No prediction of whether the request would meet TTFT after dispatch.
- No ITL / TBT budget in admission.
- No check on whether admitting a request harms requests already running.

Per-request explicit deadlines (`due_at`) can only be set by a request-classifier plugin (`lib/router/admission/src/classifier/mod.rs:129-135`), and they always expire.

### 4.3 Per-request priority (router queue only)
Header or body fields (`lib/frontend/protocols/src/nvext.rs:41-68,465-505`):
- `priority` → `priority_jump`, which shifts the FCFS / WSPT score (`queue.rs:1841-1845`).
- `strict_priority` → absolute queue tier.
- EDF ignores both (`queue.rs:1468-1478`).

Priority is also forwarded to engines that support it (SGLang / vLLM `priority` fields), but that is engine scheduling, not router routing.

### 4.4 Global Router: SLO-based separation by pool, per request
This is the only place where requests are separated by SLO class onto different instances, and the instances are whole pools (separate deployments).
- Per-request `nvext.router.ttft_target` / `itl_target` (README:258-273) select a pool through a static grid (ISL × TTFT target, or context × ITL target, or TTFT × ITL).
- The README states the intent: "Tight TTFT + tight ITL -> premium interactive pool … Relaxed TTFT + relaxed ITL -> batch/throughput pool" (README:177-181).
- Code: `pool_selection.py:153-194`, `handler.py:238-248`.
- The mapping is a fixed user-written table, not load-aware.

### 4.5 Planner: SLO-driven scaling, one target pair per planner
- `ttft_ms` / `itl_ms` are scalars per planner instance (`PCfg:2300-2311`). Throughput sizing searches per-engine capacity subject to those targets (`EQ:527-700`; `throughput_scaling.py:448-571`).
- Load-based SLA mode scales up when every engine's predicted latency exceeds the target (`LS:130-133, 1502-1510`).
- Heterogeneous SLOs at the scaling level are therefore possible only by running one planner per pool (each with its own `ttft_ms` / `itl_ms`) behind the Global Router, with the Global Planner enforcing a shared GPU budget (`global_planner/README.md`; `examples/global_planner/*.yaml`).
- The planner uses one request shape (predicted mean ISL / OSL) per pool, not a class mix.

### 4.6 Load shedding outside SLOs
Rejections with HTTP 529 or ResourceExhausted happen when:
- a queue limit per worker is exceeded (`queue.rs:1850-1887`);
- a class with any limit = 0 has every worker busy (`profile.rs:99-106`);
- every worker is over the frontend `--active-*-threshold` reject thresholds (`lib/router/host/src/lib.rs:683-700`);
- the session-affinity table is full (RA:304-321).

None of these looks at a request's SLO, except `controlled_delay` and explicit deadlines.

**Classification: heterogeneous.**
- Heterogeneous TTFT budgets per router policy class (queue order and expiry only).
- Heterogeneous TTFT/ITL targets per request at the Global Router (pool choice).
- One TTFT/ITL pair per planner (scaling).
- **No** SLO-aware per-instance scoring or admission inside a pool. In particular, no admission decision checks whether running requests' TBT/ITL budgets would be violated by adding a request.

---

## 5. Parameters most likely tuned per workload (with doc statements)

1. **`overlap_score_credit`** (cache vs load balance). Docs: "the primary knob for cache reuse… Higher values steer requests toward workers with better cache overlap and reduce TTFT… Lower values distribute load more evenly and reduce ITL. The default of `1.0` is a reasonable starting point" (`configuration-and-tuning.md:763`). It is also one of the knobs retune searches (`planner-guide.md:255`).
2. **`overlap_score_credit_decay`**: "helps prevent busy, cache-rich workers from repeatedly winning while newly autoscaled or lightly loaded workers receive too little traffic" (`configuration-and-tuning.md:765`).
3. **`prefill_load_scale`** and **`decode_active_request_weight`**: weight prompt-side vs decode-side load, and model batch-size-dominated step time (`configuration-and-tuning.md:769-771`).
4. **`router_temperature`**: "can help with load distribution" (`routing-concepts.md:66`). Also searched by retune.
5. **`--router-predicted-ttl-secs 5`** for fan-out / best-of-N workloads (`configuration-and-tuning.md:750, 779`). **`--router-track-output-blocks`** (+ `agent_hints.osl`) for output-heavy workloads (`:785`).
6. **`--router-queue-policy wspt`** "when your workload has a mix of short and long requests and you want to minimize average TTFT. Use the default `fcfs` when you want to minimize tail TTFT" (`configuration-and-tuning.md:802`).
7. **Queue thresholds and policy classes**: `prefill_busy_threshold_frac`, `decode_busy_threshold_frac`, queue limits, `slo_ttft_ms`, `quantum`. The SGLang caveat about the `max_num_batched_tokens` denominator is in KRA:630-641.
8. **Conditional disaggregation**: `eff_isl_threshold` (2048), `eff_isl_ratio_threshold` (0.7), busy thresholds (experimental).
9. **Planner**:
   - `ttft_ms` / `itl_ms` and `optimization_target`.
   - Replica floors and `load_scaling_down_sensitivity`. Docs: these "matter most because scale-down terminates a worker without draining in-flight requests" (`docs/fern/pages/kubernetes/auto-deployment/dynamo-planner.mdx:104`).
   - The symptom-driven gates table (`dynamo-planner.mdx:171-180`): `load_scale_cooldown_seconds` start 60, `throughput_target_utilization` start 0.85, etc. Docs: "The defaults are conservative on purpose, so leave a field alone until you see its symptom" (`:150`).
   - `load_predictor` and Kalman parameters (`planner-guide.md:57`).
10. **Global Router grid** (`ttft_*`, `itl_*`, `isl_*` buckets and `*_pool_mapping`). This is entirely user-specified per deployment.

**Unverified or open items:**
- Whether `--active-*-threshold` reject thresholds and class busy thresholds combine as "queue first, then reject", or reject directly, depends on code paths in `scheduler/src/queue.rs:3880-3930` that I did not fully trace.
- The exact use of the planner `isl` / `osl` defaults (3000 / 150).
- How `x-dynamo-meta-policy-class` is forwarded on the embedded frontend path. I found it only in the standalone selection server (`server.rs:328`) and the example YAML.
