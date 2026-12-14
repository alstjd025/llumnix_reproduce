# vLLM router survey: routing hyperparameters and SLO support

Scope and sources. Everything below comes from the code in the two clones (code is the authority) plus the docs inside those repos. I did not fetch any web docs, so nothing here is web-confirmed. Items I could not check in code are marked **[unverified]**. Paths are relative to the repo root:
- **R** = `/home/nxclab/scratch/survey-20261214/src/vllm-project_router` (HEAD 6c23542, 2026-12-14)
- **P** = `/home/nxclab/scratch/survey-20261214/src/vllm-project_production-stack` (HEAD 405a2fa, 2026-11-06)

**Short answer:** neither router has a latency SLO. No TTFT or TPOT target, no deadline-based scoring, no shedding by SLO, and no separation of instances by SLO class. The nearest things are integer request priorities:
- The production-stack `priority` routing logic sends high-priority requests to the least-loaded engine.
- The Rust router's opt-in "Program scheduling" layer uses a per-request `priority` and `deadline` to order and time-bound resumes from its router-side queue.

---

# Part 1. vllm-project/router (Rust)

## 1.0 Relationship to the SGLang router
- The README says it directly (R `README.md:351`): "This project is a fork of SGLang Model Gateway (github.com/sgl-project/sglang/tree/main/sgl-model-gateway) … our fork includes only minimal changes to preserve the existing interface … We anticipate further divergence."
- The clone is shallow (`git rev-parse --is-shallow-repository` = true, 1 commit visible), so I could not see the fork point in history.
- The `cache_aware` policy, its five knobs, and the request-count load signal are the SGLang design. The vLLM fork has added several things since: `kv_aware` (driven by KV events), `sticky_least_loaded`, `least_load`, `rendezvous_hash`, hard session affinity, and a large "Program scheduling" layer for agent workloads.
- **[unverified]** That SGLang's own current defaults are 0.3 / 64 / 1.5 / 120 s and `max_tree_size` 2^26 (I did not open the SGLang repo).

## 1.1 Routing policies and the default
**Default `--policy cache_aware`** (R `src/main.rs:128-130`). Allowed values: `random, round_robin, cache_aware, kv_aware, power_of_two, consistent_hash, sticky_least_loaded, least_load, rendezvous_hash` (same line).

**Load signal.** Unless stated otherwise, "load" is the router's own count of in-flight requests per worker (`Worker::load()` = "number of active requests", R `src/core/worker.rs:68-69, 576-586`).

| Policy | How it chooses (code) |
|---|---|
| `random` | Uniform over healthy workers (R `src/policies/random.rs:22-40`). |
| `round_robin` | Cycles over healthy workers (R `src/policies/round_robin.rs`). |
| `power_of_two` | Picks 2 distinct random healthy workers and takes the lower load; ties go to the first (R `src/policies/power_of_two.rs:57-80`). The load comes from a cache filled by polling each worker's `/get_load`, falling back to the local in-flight counter (`:28-38`, R `src/routers/http/router.rs:3354-3375`). |
| `cache_aware` (default) | Keeps an approximate radix tree of past requests per worker. It first checks whether the cluster is "imbalanced": `max-min > balance_abs_threshold && max > min*balance_rel_threshold` (R `src/policies/cache_aware.rs:485-488`).<br>• If imbalanced, or the best prefix match rate ≤ `cache_threshold`, it routes to the least-loaded worker.<br>• Otherwise it routes to the least-loaded worker among those with the best match rate (`:378-435`, key line `:405`: `let use_prefix = !imbalanced && best_rate > self.config.cache_threshold`).<br>Ties are broken uniformly at random (`:490-515`). |
| `kv_aware` | Uses vLLM KV events to know, block by exact block, where prefixes live on each tier.<br>• Cost per worker = `ptoken × (active_requests + 1)`, where `ptoken` = new prefill tokens after cache credit plus the worker's active prefill tokens (R `src/policies/kv_aware.rs:1091-1132`).<br>• Reuse found in other tiers is discounted by a "transfer credit" (`:1048-1080`).<br>• The pick is the minimum cost, or a softmax sample when temperature > 0 (`:1139-1178`).<br>• In P/D mode, decode workers are ranked by context tokens (R `docs/load_balancing/README.md`, "P/D decode load"). |
| `consistent_hash` | Hash ring with 160 virtual nodes per worker (R `src/policies/consistent_hash.rs:21`). The key is taken from headers such as `X-Session-ID`/`X-User-ID`, then from body fields, then a hash of the body (R `docs/load_balancing/README.md`, "Hash Key Priority"). If the target is unhealthy it falls back to the first healthy worker (`consistent_hash.rs:422-428`). |
| `rendezvous_hash` | Highest-random-weight hash of `key:worker_url`. The code comment calls it "zero tuning knobs" (R `src/policies/rendezvous_hash.rs:1-26`). |
| `sticky_least_loaded` | A session keeps its replica. A new session goes to the replica with the fewest active sessions, ties broken by rendezvous hashing. Sessions expire after a TTL (R `src/policies/sticky_least_loaded.rs:1-24`). |
| `least_load` | Fewest in-flight requests, random tie-break, no session memory (R `src/policies/least_load.rs:1-12`). |
| Hard session affinity (`--session-affinity hard`) | A session pin placed in front of a stateless policy. The policy is consulted only when the pin is missing or expired (R `src/session_affinity.rs:1-8`). |
| P/D disaggregation (`--vllm-pd-disaggregation`) | Separate `--prefill-policy` and `--decode-policy`; decode defaults to `--policy` (R `src/main.rs:144-176`). With `kv_aware` and session affinity, decode keeps the session's worker only while that worker's load is below `ceil((Σload+1)/n)`; otherwise it rebinds (R `src/policies/kv_aware.rs:2741-2760`). |
| Program scheduling (opt-in, `--enable-program-scheduling`) | A layer in front of the policy for agent "Programs" (all requests of one agent task). It binds each Program to a rank (`binding_strategy`), runs admission into a router-side RequestPool, and keeps the Program's KV cache resident across tool calls ("Progress-TTL"), with pause/resume. Requests without the opt-in metadata use the normal policy (R `docs/program_scheduling/program-scheduling.md:1-9`). |

There is also an IGW multi-router mode. Its router selection reads headers `x-worker-priority` and `x-max-cost`, but the values are discarded (`_priority_threshold`, `_max_cost`); only `x-prefer-pd` affects the score, and a comment says "TODO" (R `src/routers/router_manager.rs:494-558`).

## 1.2 Every tunable that affects routing or admission (Rust)
Categories: (a) performance-prediction constants/models, (b) SLO targets/comparison, (c) score weights/combination, (d) load/imbalance thresholds, (e) prefix-cache parameters, (f) timing, (g) randomness/exploration, (h) admission/queue/rate limits, (i) capacity/scaling, (j) other. "HC" means hard-coded (no flag).

**Policy selection**

| Name | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--policy` | `cache_aware` | `src/main.rs:129` | Request-level routing policy | j |
| `--prefill-policy` / `--decode-policy` | none (decode inherits `--policy`) | `src/main.rs:171,175` | Per-stage policy in P/D mode | j |

**`cache_aware`**

| Name | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--cache-threshold` | 0.3 | `src/main.rs:187` | Minimum prefix match rate before the best-matching worker is preferred | e |
| `--balance-abs-threshold` | 64 | `src/main.rs:191` | Imbalanced if `max-min >` this (in-flight requests) | d |
| `--balance-rel-threshold` | 1.5 | `src/main.rs:195` | Also requires `max > min ×` this | d |
| `--eviction-interval` | 120 s | `src/main.rs:199` | Period of LRU eviction of the approximate trees | e |
| `--max-tree-size` | 2^25 chars | `src/main.rs:203` | Per-worker character budget, enforced at eviction | e |

Note on the `cache_aware` defaults: the struct default is different from the CLI default. `CacheAwareConfig::default()` = 0.5 / 32 / 1.1 / 30 s / 2^25 (R `src/policies/mod.rs:273-283`). That struct default is used when the policy is built by name (R `src/policies/factory.rs:85`), and it is also what `docs/load_balancing/README.md` lists as "Default". The CLI and the Python `RouterArgs` (R `py_src/vllm_router/router_args.py:46-50`) use 0.3 / 64 / 1.5 / 120.

**`kv_aware`**

| Name | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--router-temperature` | 0.0 | `src/main.rs:207`; used at `kv_aware.rs:1141-1178` | 0 = take the minimum cost; >0 = softmax sampling over `-(cost-min)/T` | g |
| `--kv-penalty-host` | 0.8 | `src/main.rs:255` | Fraction of host-memory KV reuse counted as work avoided | a |
| `--kv-penalty-external` | 0.6 | `src/main.rs:257` | Same, for external (shared pool) KV | a |
| `--kv-penalty-disk` | 0.3 | `src/main.rs:259` | Same, for disk KV | a |
| Cost form `ptoken × (batch+1)` | fixed, no weights | `kv_aware.rs:1124-1128` | Multiplies token work by the projected batch size | c (HC) |
| Device-tier credit | 1.0 (must be 1.0) | `kv_aware.rs:699-704` | Full credit for KV already on the GPU | a (HC) |
| `--kv-event-block-size` | 16 | `src/main.rs:243` | Hash block size for static KV event sources; must match the worker | e |
| `--kv-event-strict-recovery` | false | `src/main.rs:249` | After event loss, withhold cache credit until full recovery | e |
| `--kv-hybrid-layout`, `--kv-event-source`, `--pd-kv-events`, `--kv-event-replay-source`, `--kv-event-topic`, `--kv-event-model` | empty | `src/main.rs:164-252` | Where KV events come from and the KV layout | e |
| `--prefix-preparation-timeout-ms` | 1000 (1..60000) | `src/main.rs:231` | Shared deadline for workers' `/render` or `/tokenize`; a worker that misses it gets no cache credit (routed by load) | f |
| `KV_AFFINITY_MAX_RECORDS` | 10 000 | `kv_aware.rs:781` | Size bound of the session affinity table | j (HC) |
| P/D decode affinity yield `ceil((Σload+1)/n)` | fixed | `kv_aware.rs:2745-2750` | A sticky decode worker is kept only below the fleet's rounded-up mean load | d (HC) |

**Session affinity**

| Name | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--kv-aware-session-affinity-ttl-secs` | off | `src/main.rs:213` | Turns on `kv_aware` session affinity and sets its idle TTL | f |
| `--session-affinity` | `off` (`hard`) | `src/main.rs:220` | Hard pin in front of stateless policies | j |
| `--session-affinity-ttl-secs` | 7200 | `src/main.rs:225` | Idle TTL of a hard pin | f |
| env `VLLM_ROUTER_SLL_SESSION_EXPIRATION_IN_S` | 7200 | `src/policies/sticky_least_loaded.rs:41,44` | `sticky_least_loaded` session TTL | f |
| `SWEEP_INTERVAL_SECS` | 60 | `sticky_least_loaded.rs:47` | Minimum time between expiry sweeps | f (HC) |

**`power_of_two` and `consistent_hash`**

| Name | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `load_check_interval_secs` | 5 | `src/main.rs:502` | **Not used.** The `/get_load` polling actually uses `worker_startup_check_interval_secs` (see next row) | f (HC, dead) |
| `--worker-startup-check-interval` | 30 s | `src/main.rs:183` | Startup check period; also the `power_of_two` load polling period (`router.rs:643-655`) | f |
| `virtual_nodes` | 160 | `src/main.rs:505` | **Ignored** ("not currently used", `factory.rs:68-71`). The constant `VIRTUAL_NODES_PER_WORKER = 160` is used instead (`consistent_hash.rs:21`) | j (HC) |

**Topology**

| Name | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--intra-node-data-parallel-size` | 1 | `src/main.rs:280` | Creates one routable worker per DP rank behind a URL | i |
| `--pd-pair` | empty | `src/main.rs:157` | Restricts which decode workers each prefill worker may pair with | j |

**Admission at the HTTP layer**

| Name | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--max-concurrent-requests` | 32768 | `src/main.rs:376` | Token-bucket capacity. A token is taken per request and returned on completion, so this is a concurrency cap (`src/middleware.rs:519-525`, `src/server.rs:78-79`) | h |
| `queue_size` | 100 | Rust: HC `src/main.rs:706`. Python: `--queue-size`, `router_args.py:653` | Waiting queue when no token is free; 0 = immediate 429 | h |
| `queue_timeout_secs` | 60 | HC `src/main.rs:707`; Python flag `router_args.py:659` | Longest wait in that queue | h |
| `rate_limit_tokens_per_second` | None (= max_concurrent) | HC `src/main.rs:739`; Python flag `router_args.py:665` | Token refill rate | h |
| `--max-payload-size` | 512 MiB | `src/main.rs:263` | Request size limit | h |
| `--request-timeout-secs` | 1800 | `src/main.rs:360` | Per-request timeout | f |

**Retry and circuit breaker**

| Name | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--retry-max-retries` | 5 | `src/main.rs:385` | Retries | f |
| `--retry-initial-backoff-ms` | 50 | `:389` | Backoff start | f |
| `--retry-max-backoff-ms` | 30000 | `:393` | Backoff cap | f |
| `--retry-backoff-multiplier` | 1.5 | `:397` | Exponential factor | f |
| `--retry-jitter-factor` | 0.2 | `:401` | Backoff jitter | f/g |
| `--disable-retries` | false | `:405` | Turns retries off | f |
| `--cb-failure-threshold` | 10 | `:410` | Failures before the breaker opens; an open breaker removes the worker from the candidate set (`policies/mod.rs:288-294`) | h |
| `--cb-success-threshold` | 3 | `:414` | Successes before it closes | h |
| `--cb-timeout-duration-secs` | 60 | `:418` | Open duration | f |
| `--cb-window-duration-secs` | 120 | `:422` | Failure counting window | f |
| `--disable-circuit-breaker` | false | `:426` | | h |

**Health checks and discovery**

| Name | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--health-failure-threshold` | 3 | `src/main.rs:431` | Consecutive failures before unhealthy | f |
| `--health-success-threshold` | 2 | `:435` | Consecutive successes before healthy | f |
| `--health-check-timeout-secs` | 5 | `:439` | | f |
| `--health-check-interval-secs` | 60 | `:443` | | f |
| `--health-check-endpoint` | `/health` | `:447` | | f |
| `--worker-startup-timeout-secs` | 600 | `:179` | | f |
| K8s discovery check interval | 60 | HC `src/main.rs:636` | | f |
| vLLM ZMQ discovery ping | 5 s | HC `src/routers/http/vllm_service_discovery.rs:14` | | f |
| `--pool-idle-timeout-secs` | 2 | `src/main.rs:366`, `src/server.rs:820` | | f |

**Program scheduling.** These are all set through the single flag `--program-scheduling-config-json`, which requires `--enable-program-scheduling` (R `src/main.rs:134-141`). Defaults are in `src/config/types.rs` (lines below) and documented in `docs/program_scheduling/program-scheduling.md:53-131`.

| Key | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `prefill_cost_model.{intercept_seconds, linear_seconds_per_1k_tokens, quadratic_seconds_per_1k_tokens_squared, decode_throughput_alpha}` | 0.0660 / 0.0570 / 0.00441 / 0.15 | `src/program_scheduling/policy.rs:71-80` | Offline cold-prefill cost model used for TTL utility and batch-gain admission. Startup warns when these are left at default (`router.rs:947-985`) | a |
| `decode_throughput_model.{fixed_step_seconds, batch_step_seconds_per_request, context_step_seconds_per_token}` | 0.01064 / 4.19e-4 / 1.42e-7 | `policy.rs:94-102` | Decode step-time model for batch-gain admission | a |
| `prediction_profile.*` (mode `shadow`, `output_length_quantile` 0.95, `return_time_bucket_bounds_seconds` [1,2,5,10], `min_support` 20/100, `stability_tolerance` 0.15, …) | see code | `types.rs:192-254, 972-1022` | Workflow-level prediction of return time and output length. Only `active` mode changes the acting TTL (`types.rs:185-189`) | a |
| `token_capacity_per_dp_rank` | null | `types.rs:449` | Logical KV-token capacity per rank. null = fall back to the Program-count guard | i |
| `max_active_programs_per_target` | 0 → 64 (non-P/D) or `clamp(2×prefill_permits,4,64)` (P/D) | `types.rs:906-910`, `src/program_scheduling/scheduler_state.rs:131-168` | Cap on concurrently active Programs per rank | h |
| `admission_waiting_request_threshold` | 0 → 1 (non-P/D) or auto (P/D) | `types.rs:916-922`, `scheduler_state.rs:162-168` | Blocks admission when the engine's waiting-request count reaches this | h |
| `high_watermark_ratio` / `low_watermark_ratio` | 1.0 / 1.0 | `types.rs:952-958` | Capacity-repair trigger, and the admission/resume limit, as fractions of capacity | h |
| `decode_buffer_tokens` | 100 | `types.rs:944` | Output-growth allowance in admission demand | a |
| `enable_batch_gain_admission` | true | `types.rs:968` | Lets the modeled batch gain bypass the growth reserve | h |
| `queue_timeout_seconds` | 600 | `types.rs:924` | Maximum RequestPool wait | h |
| `force_resume_timeout_seconds` | 300 | `types.rs:928` | Anti-starvation force-resume bound | f |
| `paused_retention_ttl_seconds` | 1800 | `types.rs:932` | Releases idle paused Programs | f |
| `max_acting_ttl_seconds` | 10 | `types.rs:948` | Cap on automatic KV-retention TTL | f |
| `metrics_interval_seconds` | 1.0 | `types.rs:912` | Backend metrics polling and scheduling tick | f |
| `max_segment_rounds` | 14 | `types.rs:960` | Fairness yield after this many protected rounds | j |
| `stats_window_size` | 100 | `types.rs:964` | Samples needed before rolling estimates turn on | a |
| `cross_rank_headroom_ratio` | 1.2 | `types.rs:894` | Conservatism of cross-rank migration | d |
| `global_queue` | false (docs recommend true, `program-scheduling.md:37`) | `types.rs:665` | Allows resume on another rank | j |
| `binding_strategy` | `consistent_hash` | `src/program_scheduling/binding/mod.rs:16-29` | Initial Program-to-rank binding | j |
| `hash_virtual_nodes` | 160 | `types.rs:898` | Virtual nodes for that binding | j |
| `resume_order` | `mru` | `scheduler_state.rs:23-30` | Resume order within a tier | j |
| `capacity_repair_policy` | `legacy` | `policy.rs:12-18` | Which Program is paused first when over capacity | j |
| `shared_prefix_freshness_{warmup_seconds,kv_turnovers}` | 100 / 2.0 | `types.rs:936-942` | How long a shared-prefix observation stays valid | e |
| `CACHE_CONTINUITY_HIT_RATIO` | 0.9 | HC `src/program_scheduling/scheduler_lifecycle.rs:19` | | e |
| `pd.*` (`max_prefill_requests_per_target` 1, `prefill_kv_high_watermark` 0.85, `prefill_kv_window_seconds` 10, `ttl_gamma` 1.0, `ttl_min_samples` 16, `lease_margin_seconds` 1.0, …) | see code | `types.rs:330-361` | P/D variants of admission and TTL | h/a/f |

## 1.3 SLO support (Rust): none
- **No latency target anywhere.** There is no TTFT/TPOT/ITL target, flag, or config key. A search for `slo|ttft|tpot` in `src/` finds no routing use.
- **No routing decision uses latency.** `cache_aware`, `power_of_two`, `least_load` and `sticky_least_loaded` use request counts. `kv_aware` uses token work × batch size. Nothing separates instances by class.
- **Per-request `priority` is passed through to the engine, not used to route.** The body field `priority` is copied into the gRPC engine request (R `src/backend/preprocess.rs:1129-1136`). That only matters if the engine itself does priority scheduling.
- **Worker-level priority exists only as metadata.** A worker `priority` label (default 50, R `src/core/worker.rs:203-210`) is reported by the API but no policy reads it. The IGW headers `x-worker-priority` and `x-max-cost` are parsed and dropped (R `src/routers/router_manager.rs:494-505, 554-558`: "TODO … Average worker priority vs priority_threshold").
- **Program scheduling has per-request hints** `priority: i64` and `deadline: Option<Duration>` (R `src/program_scheduling/identity.rs:40-53, 461-462`; doc `program-scheduling.md:171`: "Priority affects resume ordering, deadline overrides the force-resume wait"). In code:
  ```rust
  // scheduler_admission.rs:694-696  (resume tier order)
  right_forced.cmp(&left_forced).then_with(|| right_priority.cmp(&left_priority))
  // scheduler_fairness.rs:43-48
  let timeout = state.runtime.front_request_hints(candidate)
      .and_then(|hints| hints.deadline).unwrap_or(estimate.timeout).min(self.config.queue_timeout);
  ```
  Both are about the order and time limit for leaving the router's RequestPool. Neither is a TTFT/TPOT objective, neither changes which instance is chosen, and the docs say priority "never grant[s] a new capacity bypass" (`program-scheduling.md:294`).
- **Admission is SLO-blind.** HTTP admission is a global token-bucket concurrency cap plus a FIFO queue that returns 429 when full or timed out (`src/middleware.rs:505-600`). Program admission works from KV-capacity watermarks and engine waiting count.

**Verdict for Rust: SLO = none.** The only per-request heterogeneity is a priority integer and a queue-wait deadline inside opt-in Program scheduling.

## 1.4 Parameters most likely tuned per workload (Rust)
- **`cache_aware`: `--cache-threshold`, `--balance-abs-threshold`, `--balance-rel-threshold`.** These are the only real policy knobs. The docs' own example uses 0.5 / 32 / 1.1 (`docs/load_balancing/README.md`, Cache Aware "Configuration"), which differs from the CLI defaults of 0.3 / 64 / 1.5. Also `--eviction-interval` and `--max-tree-size`, which trade memory against tree fidelity.
- **`kv_aware`: `--router-temperature`, the three `--kv-penalty-*`, `--prefix-preparation-timeout-ms`.** The docs say to raise the timeout "for example to 2000" if busy workers prepare slowly (`docs/load_balancing/kv_aware.md:27`). They suggest `--kv-aware-session-affinity-ttl-secs 1800` (`docs/load_balancing/README.md`, Session affinity).
- **Program scheduling.**
  - The docs say operators "generally only need to recalibrate `prefill_cost_model` and `decode_throughput_model`" (`program-scheduling.md:39`), measured on the deployed backend (`:300-315`).
  - `token_capacity_per_dp_rank` must match the hardware.
  - Then adjust "one admission control at a time" (watermarks, `admission_waiting_request_threshold`), only after fixing calibration (`:336-372`).
  - There is a worked tuning case in `docs/program_scheduling/ascend-a3-deepseek-v4-flash.md`.
- **Operational limits:** `--max-concurrent-requests`, queue size and timeout, retry and circuit-breaker settings.

---

# Part 2. vLLM production-stack router (Python, `src/vllm_router`)

## 2.1 Routing logics and the default
- **`--routing-logic` has no CLI default.** It is required, and the router exits if it is missing (P `src/vllm_router/parsers/parser.py:39-41, 237-249`).
- **The Helm chart default is `roundrobin`** (P `helm/values.yaml:577`).
- **Engine metrics are not used by any routing logic.** Per-engine stats are scraped (`engine_stats`), but routing uses only router-side request stats: QPS over a sliding window, and in-flight prefill+decode counts.

| Logic | How it chooses (code, P `src/vllm_router/routers/routing_logic.py`) |
|---|---|
| `roundrobin` | Sorted URL list, counter modulo n (`:173-229`). |
| `session` | Consistent hashing (uhashring `HashRing()`) on the value of the `--session-key` header or body field. With no session id it picks the engine with the lowest QPS (`:232-283`, `_qps_routing` `:96-118`). |
| `kvaware` | Tokenizes the prompt and asks the LMCache controller which instance holds the longest cached prefix. It routes there unless `matched_tokens < len(tokens) - kv_aware_threshold`; in that case it falls back to session hash or lowest QPS (`:372-480`, rule at `:462-466`). |
| `loadaware` | For each engine: `score = min(matched,prompt)/prompt − β·(load−mean)/max(1,mean)`, where load = in-flight prefill+decode requests. Picks the argmax, ties broken by URL (`:483-583, 603-633`). With no cache holder it falls back like `kvaware`. `kv_aware_threshold` is not applied (P `docs/source/use_cases/loadaware-routing.rst:47`). |
| `prefixaware` | A router-local hash trie over 128-character chunks. If the longest match is at least `--prefix-min-match-length`, it picks a random matching endpoint; otherwise the least-in-flight endpoint with a random tie-break (`:852-958`, P `src/vllm_router/prefix/hashtrie.py:37-57`). The code comment says it assumes the engine never evicts its prefix cache (`:856`). |
| `priority` | Reads the priority from header, then body field, then default. If `priority < threshold` (lower = more important) it sends the request to the least-loaded engine; otherwise round-robin over all engines. It writes the priority back into the body for vLLM's `--scheduling-policy priority` (`:961-1072`). |
| `disaggregated_prefill` | Client-driven 2-step: a request with `max_tokens==1` goes to the first prefill endpoint, otherwise the first decode endpoint (`:1075-1115`). |
| `disaggregated_prefill_orchestrated` | The router chains P→D itself, round-robin within each pool (`:1118-1224`). |
| Failover | On error, re-run routing over the remaining endpoints, up to N attempts (P `src/vllm_router/services/request_service/request.py:640-660`). |

## 2.2 Every tunable that affects routing or admission (production-stack)

| Name | Default | Where (P `src/vllm_router/parsers/parser.py` unless noted) | What it does | Cat |
|---|---|---|---|---|
| `--routing-logic` | required (Helm: `roundrobin`) | `:237`; `helm/values.yaml:577` | Selects the logic | j |
| `--session-key` | None (required for `session`) | `:272`; check `:107` | Header/body key hashed for session stickiness | j |
| `--kv-aware-threshold` | 2000 tokens | `:454`; `routing_logic.py:466` | Uses the cache holder only if its unmatched suffix is ≤ this many tokens | e |
| `--loadaware-beta` / env `LOADAWARE_BETA` | 1.0 | `:461`; `routing_logic.py:71-92` | Weight of the load penalty against cache benefit | c |
| Load normalisation `max(1, mean)` | fixed | `routing_logic.py:569-570` | Keeps a near-idle fleet from looking imbalanced | d (HC) |
| `--prefix-min-match-length` | 0 (off) | `:470` | Minimum trie match before prefix affinity is used | e |
| HashTrie `chunk_size` | 128 chars | HC `prefix/hashtrie.py:37` | Granularity of prefix matching | e (HC) |
| `--priority-header` | `x-request-priority` | `:484` | Where the priority is read | b* |
| `--priority-field` | `priority` | `:493` | Body field, also injected for vLLM | b* |
| `--priority-default` | 0 | `:503` | Priority when none is given | b* |
| `--priority-threshold` | None → `priority_default` | `:511`; `routing_logic.py:984-986` | Requests with priority < this go to the least-loaded engine | b* |
| `--request-stats-window` | 60 s (Helm 60) | `:329`; `helm/values.yaml:602` | Sliding window for QPS (used by session and kvaware fallbacks) and for TTFT/ITL stats | f |
| `--engine-stats-interval` | 30 s (Helm `engineScrapeInterval` 15) | `:323`; `helm/values.yaml:599` | Scrape period of engine `/metrics` (not used by any routing logic) | f |
| `--max-instance-failover-reroute-attempts` | 0 | `:521` | Re-routes after backend failure | f |
| `--lmcache-health-check-interval` | 5 s | `:528` | LMCache worker health (`kvaware`/`loadaware`) | f |
| `--lmcache-worker-timeout` | 30 s | `:535` | | f |
| `--lmcache-controller-port` / `-reply-port` / `-heartbeat-port` | 9000 / None / None | `:252-270` | Controller wiring | j |
| `--static-backend-health-checks` | off | `:190` | Health checks for static backends | f |
| `--static-backend-health-check-interval` | 60 s | `:195` | | f |
| `--static-backend-health-check-timeout-seconds` | 10 s | `:201` | | f |
| `--backend-health-check-timeout-seconds` | 10 s | `:231` | | f |
| `--k8s-watcher-timeout-seconds` | 0 | `:225` | K8s discovery watcher | f |
| `--timeout-keep-alive` | 5 s | `:134` | Client keep-alive | f |
| `--prefill-model-labels` / `--decode-model-labels` | None | `:440, 447` | Which endpoints are P vs D | j |
| `--semantic-cache-threshold` | 0.95 (experimental feature gate) | `src/vllm_router/experimental/semantic_cache_integration.py:66-70` | Similarity at which a cached response is returned without routing | j |
| `--dynamic-config-yaml` / `-json` | None | `:351-360`; `dynamic_config.py` | Reconfigure routing logic and parameters at runtime | j |
| `HashRing()` vnodes | library default | `routing_logic.py:244, 330` | Ring granularity. **[unverified]** uhashring default vnodes = 160 | j (HC) |
| `RoundRobinRouter._MAX_CACHE_SIZE` | 1024 | HC `routing_logic.py:179` | Endpoint-set cache bound | j |

`b*` means a per-request priority class compared with a threshold. It is not an SLO, but it is the closest thing in the table to category (b).

**Admission/queue/rate limits (category h): none.** A search of `src/vllm_router` for `rate.?limit|max_concurrent|semaphore|queue_size` finds nothing. The router only returns 503 when no endpoint exists (`request.py:581-583`).

## 2.3 SLO support (production-stack): none; priority only
- **TTFT and ITL are measured but never used to route.** `RequestStats` records `ttft` and `avg_itl` (P `src/vllm_router/stats/request_stats.py:36-52`). Routing reads only `qps` (`routing_logic.py:115-116`) and in-flight counts (`:540-551`, `:1018-1023`). There is no SLO target flag, no deadline, and no admission or shedding.
- **Per-request heterogeneity = integer priority, under `--routing-logic priority` only.**
  ```python
  # routing_logic.py:1061-1072
  priority = self.extract_priority(request, request_json)
  request_json[self.priority_field] = priority
  endpoint_urls = tuple(sorted(endpoint.url for endpoint in endpoints))
  if priority < self.priority_threshold:
      return min(endpoint_urls, key=lambda url: self._engine_load(url, request_stats))
  idx = self._next_index.get(endpoint_urls, 0) ...
  return endpoint_urls[idx % len(endpoint_urls)]
  ```
  So instances are not partitioned by class. The docstring says no engine is "ever reserved and left idle" (`:966-969`). The real preemption is left to the engine, and the router logs a warning that it cannot check the engine setting (`:1046-1054`).

## 2.4 Parameters most likely tuned per workload (production-stack)
- **`--loadaware-beta`, the documented "single tunable"** (P `docs/source/use_cases/loadaware-routing.rst:122-143`):
  - lower (e.g. 0.25) favours cache hits;
  - higher (e.g. 2.0) spills to idle engines sooner;
  - 0 = cache-only;
  - very large values approach least-loaded routing;
  - it can be changed at runtime through `LOADAWARE_BETA`.
  The docs call the default 1.0 "portable across hardware, models, and fleet sizes" because both terms are dimensionless.
- **`--kv-aware-threshold`** (2000 tokens, an absolute value, so it depends on prompt length) and **`--prefix-min-match-length`**.
- **`--priority-threshold` / `--priority-default`** and **`--session-key`**.
- **`--request-stats-window`**, which sets how quickly the QPS-based fallback reacts.

---

# Points to flag
1. **The Rust docs and code disagree on `cache_aware` defaults.** The docs table says 0.5 / 32 / 1.1 / 30 s; the CLI uses 0.3 / 64 / 1.5 / 120 s. When citing "vllm-router defaults", say which one: the CLI path is `src/main.rs:187-203`.
2. **Two Rust parameters exist but do nothing.** `power_of_two`'s `load_check_interval_secs` (5) and `consistent_hash`'s `virtual_nodes` are never used. Load polling actually runs every `--worker-startup-check-interval` (30 s), so `power_of_two` compares worker loads that can be up to 30 s old, falling back to the local count until the first poll.
3. **Queue size, queue timeout and refill rate are fixed in the Rust binary** (100 / 60 s / = max-concurrent) but exposed as flags in the Python launcher.
4. **The Rust Program-scheduling layer is the only part of either router with performance-prediction constants** (prefill quadratic model, decode step model, output-length quantile 0.95). Its docs warn that the built-in coefficients are reference values that must be recalibrated per deployment.
5. **Neither router has SLO-aware routing, admission, or instance separation.** As a baseline, each offers at most a request-count load signal plus prefix affinity, and an integer priority.
