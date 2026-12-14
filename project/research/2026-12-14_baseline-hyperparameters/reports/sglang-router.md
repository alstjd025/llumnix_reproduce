# SGLang router: routing hyperparameters and SLO support (survey, 2026-12-14)

## 0. Which code this covers

There are two codebases, and the difference changes the answer.

- **Upstream HEAD** (`/home/nxclab/scratch/survey-20261214/src/sgl-project_sglang`, commit 1953fac, 2026-12-14, shallow clone). There is **no `sgl-model-gateway/` directory any more.** The router is now `sgl-router/`, a Rust rewrite described as a "Slim KV-aware OpenAI-compatible router for SGLang workers" (`sgl-router/Cargo.toml:5-10`). Its PyPI package `sgl-router` only ships the binary (`sgl-router/pyproject.toml`, `bindings = "bin"`), so there is no Python launcher or args file.
  - Old gateway flags are refused at startup with a migration message. `--cache-threshold`, `--balance-abs-threshold`, `--balance-rel-threshold`, `--max-tree-size`, `--eviction-interval`, `--bucket-adjust-interval-secs`, `--prefix-hash-load-factor`, `--max-concurrent-requests`, `--queue-size`, `--queue-timeout-secs`, `--rate-limit-tokens-per-second` and all `--health-*` flags are "Unsupported" or "Omit" (`sgl-router/src/config/gateway_flags.rs:58-195`).
  - It has two selection paths. `--chat-routing reorg` is the default bucket path; `legacy` is the pre-bucket path, kept "for one more release" (`src/config/cli.rs:263-267`, `src/config/types.rs:98-104`, `REFERENCE.md:898-915`).
- **Vendored gateway** (`/home/nxclab/llumnix_reproduce/lib/sglang/sgl-model-gateway`, commit 820e97d, 2026-01-06). This is the `sgl-model-gateway` / `sglang_router` design with `cache_threshold` and `balance_*_threshold`, and it is what the Llumnix fork links against. It is covered in Part B.

Paths are relative to each root unless written in full.

---

# Part A — upstream `sgl-router` (HEAD 1953fac)

## A1. Routing policies and defaults

**Reorg path (default).**
- Policies: `--policy` ∈ {`power_of_two` (default), `cache_aware`, `session_aware`}. Anything else needs legacy (`cli.rs:270-276`, `policies_reorg/factory.rs:145-154`).
- Decode groups always use `power_of_two`. `--decode-policy` must stay `power_of_two` (`factory.rs:159-162, 291-294`). Only `session_aware` can be put on decode, and only through a bucket file (`ARCHITECTURE.md:124-129`).
- `cache_aware` cannot serve decode (`policies_reorg/cache_aware.rs:291-293`).

**Request flow under reorg** (`ARCHITECTURE.md:42-49`, `server/routes/chat/reorg.rs:17-121`):
1. Collect the buckets the request's length fits. If none fits, return 400.
2. Order them by (SLO penalty, input capacity, rank, id) (`buckets_reorg.rs:399-443`).
3. Inside each bucket, the group policy picks among engines that pass admission. In P/D mode, prefill is picked first, then decode within the same version group (`buckets_reorg.rs:254-308`).
4. If no engine is admitted, move to the next bucket. If every bucket fails, return 503 `policy_selection_failed` (`server/error.rs:476`). **There is no request queue.**
5. If dispatch fails before any response and retries remain, exclude that engine and restart from the first bucket.

**How each reorg policy decides:**
- **`power_of_two`**: sample two distinct *admitted* engines and take the better-ranked one (`policies_reorg/power_of_two.rs:46-68`).
  - Prefill/plain engines compare, in order: `estimated_prefill_queue_ms`, waiting uncached tokens, waiting requests, running requests, then router in-flight count (`state/load_monitor/engine_ranking.rs:15-58`).
  - Decode engines compare, in order: waiting requests, running requests, KV usage ratio, used tokens, then in-flight count (`engine_ranking.rs:62-100`).
  - The comparison is lexicographic. **There are no score weights.**
- **`cache_aware`** (reorg): exact rule in A3 below.
- **`session_aware`**: a request with the session header (`x-session-id` by default) goes to the bound engine if that engine is admitted. Otherwise it falls back to `power_of_two` and rebinds (`policies_reorg/session_aware.rs`).

**Legacy path** (`--chat-routing legacy`):
- Policies: `round_robin` (the legacy default), `random`, `power_of_two`, `load_based`, `fused_score`, `score_policy`, `session_aware`, `cache_aware`, `sticky` (`config/types.rs:130-156`).
- Decode policies: `power_of_two` or `legacy_host_affinity` (`types.rs:160-166`).
- It also has a different bucket schema, with per-bucket SLO estimates (A4).

## A2. Every tunable parameter that affects routing or admission (upstream)

Category key: (a) performance prediction, (b) SLO, (c) score weights, (d) load/imbalance thresholds, (e) prefix cache, (f) timing, (g) randomness, (h) admission/queue/limits, (i) capacity/scaling, (j) other.

| Flag / config key | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--chat-routing` | `reorg` | cli.rs:263-267 | Selects the bucket path or the legacy path | j |
| `--policy` | `power_of_two` (`round_robin` under legacy) | cli.rs:270-276 | Policy for plain/prefill groups | j |
| `--decode-policy` | `power_of_two` | cli.rs:279-280 | Decode policy; `legacy_host_affinity` only under legacy | j |
| `--dp-aware`, `--dp-rank-policy`, `--decode-dp-rank-policy` | off; `least_in_flight` | cli.rs:283-296, types.rs:171-185 | Picks the data-parallel rank inside a worker: `least_in_flight`, `round_robin`, or `least_tokens` (KV tokens in use plus queued) | j |
| `--bucket-config` (reorg schema) | none: one plain bucket and one P/D bucket | cli.rs:300-301, factory.rs:123-142 | Buckets, each with `id`, `rank`, `min_input_tokens`, `max_input_tokens`, `max_context_tokens`, `ttft_ms`, `tokens_per_second`, and per-group `policy`/`admission`/`affinity` | j, b, i |
| bucket-file `ttft_slo`, `tps_slo` | `disabled` | factory.rs:35-39, buckets_reorg.rs:353-368 | `slo_first` / `best_effort` / `disabled`: how bucket order uses the request's SLO header (A4) | b |
| bucket `ttft_ms`, `tokens_per_second` | none | factory.rs:50-51, buckets_reorg.rs:174-176 | Static, operator-written service estimates, "used only for bucket ordering" | a, b |
| bucket `rank` | 0 | buckets_reorg.rs:168-169 | Tie-break between buckets after SLO penalty and capacity | j |
| `--max-inflight-requests` (alias `--max-in-flight`) | unset | cli.rs:315-316, 930-937; admission.rs:150-160 | Reject an engine once this router has N requests in flight to it | h |
| `--max-waiting-requests` | unset | cli.rs:329-330; admission.rs:139-161 | Reject at N engine-reported waiting requests | h |
| `--max-pending-prefill-tokens` | unset | cli.rs:333-334 | Reject at N engine-reported waiting uncached tokens | h |
| `--max-running-usage` | unset | cli.rs:325-326; admission.rs:163-185 | Reject at running/max_running ≥ F, F in (0,1] | h |
| `--max-kv-usage` | unset | cli.rs:320-321 | Reject at KV tokens/KV capacity ≥ F | h |
| `--affinity-mode` | `prefer` for cache_aware/session_aware under reorg | cli.rs:504-505, 597-603 | `prefer`: keep the affinity engine whenever it is admitted. `balanced`: compare it against an alternative engine | d |
| `--affinity-balanced-by` | `prefill-tokens` | cli.rs:509-510, types.rs:655-664 | Load metric for balanced mode: waiting uncached tokens + this request's uncached tokens, or running requests | d |
| `--affinity-load-factor` | 2.0 | cli.rs:513-514, types.rs:750 | Balanced mode switches only if load(A) > factor × load(B) | d |
| `--affinity-load-gap` | 1024 tokens or 4 requests | cli.rs:517-518, types.rs:669-674 | ...and load(A) − load(B) > gap | d |
| `--cache-affinity-min-matched-tokens` | 1024 | cli.rs:441-442, types.rs:758 | Minimum matched prefix tokens for an engine to count as a prefix owner | e |
| `--cache-affinity-min-match-ratio` | unset | cli.rs:445-446 | Minimum matched/prompt ratio for a prefix owner | e |
| `--cache-candidate-min-workers`, `--cache-candidate-ratio`, `--cache-candidate-max-workers` | 8, 0.05, 32 | cli.rs:449-458, types.rs:760-762 | Number of owners kept: min(n, max, max(min, ceil(ratio·n))) | e |
| `--cache-prefix-provider` | `radix_tree`, or `indexer` if an endpoint is set | cli.rs:357-358, 945-952 | Where prefix matches come from: the router's tree built from engine KV events, or an external indexer | e |
| `--cache-pending-prefix-ttl-ms` | 0 (off) | cli.rs:363-364, types.rs:591 | Counts a prefix as held by the engine it was routed to, before the engine's KV events confirm it | e, f |
| `--cache-pending-prefix-max-followers` | 0 (unbounded) | cli.rs:371-372 | Maximum requests one pending prefix may attract | e |
| `--cache-pending-prefix-consult-below` | unset (docs suggest 0.5) | cli.rs:404-405, REFERENCE.md:118-128 | Consult pending prefixes only when the confirmed match covers less than this share of the prompt | e |
| `--cache-media-affinity-ttl-ms` | 0 | cli.rs:392-393 | Affinity memory for chats that contain images | e, f |
| `--kv-indexer-endpoint`, `--kv-indexer-query-timeout-ms`, `--kv-indexer-query-max-inflight` | –, 100 ms, 32 | cli.rs:27, 409-420; types.rs:631 | External prefix indexer | e, f |
| `--kv-peer-selector`, `--kv-bootstrap-timeout-ms`, `--kv-bootstrap-fetch-timeout-cap-ms`, `--kv-bootstrap-seed-required` | –, 600000, 300000, off | cli.rs:252-253, 424-438; types.rs:603-621 | A new router replica copies the prefix tree from a running sibling | f |
| `--session-id-header`, `--session-idle-secs`, `--session-eviction-interval-secs` | `x-session-id`, 600, 60 | cli.rs:488-497; types.rs:628, 794-799 | Session binding and its expiry | f, j |
| `--retry-max-attempts` | 2 (includes the first attempt) | cli.rs:177-178, types.rs:69 | Retries on transport error, 5xx, 429 or timeout before any response | f |
| `--retry-initial-backoff-ms`, `--retry-max-backoff-ms` | 50, 2000 | cli.rs:181-185, types.rs:70-71, 44-57 | Delay is uniform in [d/2, d], d doubles per retry, capped | f, g |
| `--request-timeout-secs` | 300 | cli.rs:168-169, types.rs:60-62 | For streaming chat this bounds time to first token, queueing included (cli.rs:164-167) | f |
| `--stream-idle-timeout-secs` | 180 | cli.rs:171-172, types.rs:68 | Maximum gap between stream chunks | f |
| `--stale-request-timeout-secs` | 600 | cli.rs:207-208, types.rs:86-88 | Maximum request lifetime; returns 504 | f |
| `--cb-threshold`, `--cb-cool-down-secs`, `--disable-circuit-breaker` | 3, 30, off | cli.rs:341-351, types.rs:820-827, health/circuit_breaker.rs:32-39 | Opens after N consecutive failures (no time window); one successful probe closes it; if every breaker is open the router routes to all workers (REFERENCE.md:313-327) | f, h |
| `--decode-dispatch-limit` | unset | cli.rs:201-202 | P/D: at most N requests per prefill DP rank go to decode before their first token | h |
| `--pd-stream-after-prefill`, `--pd-one-token-on-prefill-only` | off | cli.rs:187-195 | P/D dispatch behaviour | j |
| Hard-coded: load-report freshness | 5 s | engine_reported_load.rs:311 | Older reports are ignored and the router falls back to its in-flight count | f |
| Hard-coded: prefill queue-time estimate | – | engine_reported_load.rs:537-560 | `est_ms = 1000 × waiting_uncached_tokens / measured_prefill_tokens_per_s` (rate from two monotonic counter samples). **The only performance model in the code; it has no tunable constant** | a |
| Hard-coded: power-of-two sample size | 2 | power_of_two.rs:54-60, factory.rs:177-180 | `--min-load-choices` other than 2 is rejected under reorg | g |

**Legacy-only parameters.** These are rejected under reorg (cli.rs:573-616):

| Flag | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--fuse term=w,...` | `prefix_cache,load_based`, each weight 1.0 | cli.rs:306-307; types.rs:502-536; scoring/mod.rs:46; scoring/prefix_cache.rs:16 | Weighted sum of score terms (`random`, `load_based`, `prefix_cache`) for `fused_score`/`score_policy` | c, g |
| `--filter overloaded,prefix_cache`, `--prefix-cache-min-share` | none | cli.rs:310-311, 337-338, 886-911 | Hard filters applied before selection | h, e |
| `--pressure-abs-threshold-tokens` | 1024 | cli.rs:550-551, types.rs:754 | Pressure guard, absolute part | d |
| `--pressure-rel-threshold` | 1.5 | cli.rs:558-559, types.rs:756 | Pressure guard, relative part | d |
| `--pressure-abs-threshold-ms` | unset | cli.rs:554-555 | Same guard computed on estimated prefill queue time | d, a |
| `--disable-pressure-guard` | guard on | cli.rs:542-543, types.rs:753 | Turns the guard off | d |
| `--cache-switch-margin-tokens` | 1024 | cli.rs:461-462, types.rs:763 | Owners whose uncached work is within this many tokens of the best are treated as tied, so the pressure guard may pick among them | e, d |
| `--worker-queue-limit`, `--saturation-queue-floor` | unset | cli.rs:467-475, policies/admission.rs:10-18 | Divert cache-affine requests away from engines with long queues | h |
| `--min-load-choices` | 2 | cli.rs:481-482, types.rs:636 | Sample size for the load fallback | g |
| `--route-by-uncached-tokens` | off | cli.rs:546-547 | Match buckets on uncached tokens instead of input length | j |
| `--stable-pair`, `--session-affinity-mode` | off, `bucket` | cli.rs:500-525 | Session affinity variants | j |
| `--affinity-mode strict/soft` | `soft` | types.rs:640-653 | Legacy affinity modes | d |
| `--routing-key-header`, `--sticky-fallback-policy`, `--sticky-idle-secs`, `--sticky-eviction-interval-secs` | header `x-sgl-routing-key` (constant `ROUTING_KEY_HEADER`), `round_robin`, 600, 60 | cli.rs:525-539 | Sticky routing | f, j |
| Legacy `--bucket-config` (per-bucket `stage`, `rank`, `worker_ids`, extend/sequence token ranges, `ttft_p95_at_capacity_ms`, `tps_p05_at_capacity`, `max_pending_prefill_tokens`, top-level `ttft_slo_policy`/`tps_slo_policy`) | – | types.rs:199-241 | Legacy buckets with SLO estimates | b, i, h |
| Hard-coded KV capacity check | – | policies/admission.rs:555-561 | `running+1 ≤ max_running` and `total_tokens + input ≤ max_total_tokens` | h |

**Not present upstream at all:** a router-side request queue, concurrency limiter, token-bucket rate limiter, or active health checks. "it runs no worker health checks, and its circuit breaker takes failing workers out of routing" (gateway_flags.rs:48-49, 153-157, 178-195).

## A3. Exactly how upstream `cache_aware` decides

**Reorg path** (`policies_reorg/cache_aware.rs`):
1. Look up prefix matches from the router's radix tree (fed by engine KV events) or from the external indexer. For each engine, `uncached = input − input·min(matched_blocks, query_blocks)/query_blocks` (lines 150-174).
2. **Owner filter.** An engine is an owner iff `matched > 0` and (`matched ≥ min_matched_tokens` (default 1024), or it holds a remembered image placement) and (`matched/input ≥ min_match_ratio` if that flag is set) (lines 233-240).
3. Sort owners by uncached tokens, then by prefill load (`compare_prefill_engines`), then by worker id. Truncate to `min(n, max_workers, max(min_workers, ceil(ratio·n)))` (lines 142-147, 247-255).
4. Check admission on the owners. A = the first admitted owner (lines 333-337).
5. **`prefer` mode**: if A exists, return A (lines 339-343).
6. **`balanced` mode, or no A**: B = `power_of_two` over the non-owner engines that pass admission (lines 344-371). If A does not exist, return B. If A exists, switch to B only when `load(A) − load(B) > load_gap` **and** `load(A) > load_factor × load(B)`. Here load = waiting uncached tokens + this request's uncached tokens on that engine (default), or running requests. If either load is unknown, keep A (`policies_reorg/affinity.rs:44-67`; ARCHITECTURE.md:92-103).

**Legacy path** (`policies/admission.rs`):
- Owners whose uncached work is within `cache_switch_margin_tokens` of the best owner are compared with the pressure guard (lines 352-370, 609-648).
- The guard prefers the other engine when, on waiting uncached tokens, `(P − Q) > pressure_abs_threshold_tokens` **and** `P > pressure_rel_threshold × Q`. If `--pressure-abs-threshold-ms` is set and both queue-time estimates exist, the same test is applied to estimated prefill queue time instead (lines 659-697, 773-806).
- This is the two-condition (absolute and relative) structure of the old `balance_abs/rel_threshold`, but it compares one pair of engines instead of the whole fleet's max and min.

## A4. SLO support (upstream)

**Verdict: per-request heterogeneous SLO *hints* exist, but only as a soft ordering of statically configured buckets.** There is no TTFT or TPOT prediction, no SLO-based admission or shedding, and no deadline- or priority-aware scoring inside an engine group.

**What exists:**
- Two request headers: `const X_SGL_TTFT_SLO_MS = "x-sgl-ttft-slo-ms"` and `const X_SGL_TPS_SLO = "x-sgl-tps-slo"` (`server/routes/chat.rs:45-46`). They are read only when the bucket file enables `ttft_slo`/`tps_slo` (`chat/reorg.rs:36-45`).
- **These headers are not mentioned in README, ARCHITECTURE or REFERENCE; only the code shows them.** The documented example only shows `"ttft_slo": "slo_first"` and `"ttft_ms": 300` (ARCHITECTURE.md:185-199).

**Ordering rule (reorg)** (`buckets_reorg.rs:353-368, 428-441`):
```rust
(Self::SloFirst, Some(false)) | (Self::BestEffort, Some(true)) => 1,   // penalty
...
let ttft_matches = ttft_ms.map(|target| bucket.ttft_ms.is_some_and(|estimate| estimate > 0 && estimate <= target));
let tps_matches  = tokens_per_second.map(|target| bucket.tokens_per_second.is_some_and(|e| e.is_finite() && e > 0.0 && e >= target));
let penalty = self.ttft_slo.penalty(ttft_matches) + self.tps_slo.penalty(tps_matches);
(penalty, bucket.input_capacity(), bucket.rank, &bucket.id)
```

What this means:
- **Separation is per bucket, not per engine.** Requests with a tight TTFT go first to buckets whose *operator-declared static* `ttft_ms` estimate is at or below the request's target.
- **It is a soft preference.** "nonpreferred buckets remain available for fallback" (line 352). A request whose SLO cannot be met is still served elsewhere and is never rejected for its SLO.
- `best_effort` does the opposite: requests *with* an SLO the bucket matches are pushed *later*, so best-effort traffic prefers buckets without an SLO tier (legacy version: `policies/buckets.rs:270-279`).
- The bucket estimate is static configuration. The code comment says "Optional service estimates used only for bucket ordering" (`buckets_reorg.rs:174-176`), and nothing updates it from measurements.
- Inside a bucket, the policies (`power_of_two`, `cache_aware`, `session_aware`) and the admission caps ignore SLO entirely. Their inputs are load, prefix and session only (`policies_reorg/admission.rs:85-188`, `power_of_two.rs`, `cache_aware.rs`).
- **Legacy path:** the same idea with `ttft_p95_at_capacity_ms` (prefill buckets) and `tps_p05_at_capacity` (decode buckets). Under `slo_first`, a cache candidate in a bucket that does not meet the SLO is dropped (`policies/buckets.rs:180-203, 237-280, 319-333`).

**What does not exist:** priority classes, per-class admission control, deadline-based shedding, or any TPOT model. A grep for `priority` in sgl-router/src finds no request-priority handling. *Unverified:* whether a request-body `priority` field reaches the engine unchanged. The body is forwarded, so it probably does, but I did not trace it.

## A5. Parameters most likely tuned per workload (upstream)

- **Admission caps**: `--max-waiting-requests`, `--max-inflight-requests`, `--max-kv-usage`, `--max-pending-prefill-tokens`. The docs' examples use 16/56, 0.9 and 32768 (ARCHITECTURE.md:133-148, 172, 198). README.md:210-211 says "Engine-reported caps lag by one load report, so a burst can pass them."
- **Cache affinity**: `--cache-affinity-min-matched-tokens` / `--cache-affinity-min-match-ratio`. The example uses ratio 0.2 (ARCHITECTURE.md:137, 143-145).
- **Balanced affinity**: `--affinity-mode balanced`, `--affinity-load-factor` (example 1.5, ARCHITECTURE.md:199), `--affinity-load-gap`.
- **Pending prefix**: `--cache-pending-prefix-consult-below` ("0.5 is a good starting point", REFERENCE.md:126-127). `--cache-pending-prefix-max-followers` is documented "only as a safety valve" (REFERENCE.md:136-137).
- **Timeouts**: `--request-timeout-secs`, "raise it for long-context or deeply queued fleets" (REFERENCE.md:276-279).
- **Queue gates** (legacy only): `--worker-queue-limit` and `--saturation-queue-floor`, "scale with engine --dp-size" (cli.rs:464-475).
- **Bucket file**: token ranges, `ttft_ms`, `tokens_per_second`, `rank`. These are deployment-specific by construction.

---

# Part B — vendored `sgl-model-gateway` (lib/sglang, 820e97d, 2026-01-06)

## B1. Policies and defaults

- **Python launcher** (`bindings/python/src/sglang_router/router_args.py`):
  - Default `policy = "cache_aware"` (line 28).
  - `--policy` choices are random, round_robin, cache_aware, power_of_two, manual (line 241). `--prefill-policy` also allows `bucket` (lines 248-255). `--decode-policy` uses the same five as `--policy` (line 262).
  - In P/D mode (`--pd-disaggregation`), prefill and decode policies default to the main `--policy` (help text, lines 242-263; `routers/http/pd_router.rs:693-771` uses separate prefill and decode policies).
- **Rust `smg` binary** (`src/main.rs:146`): choices are random, round_robin, cache_aware, power_of_two, prefix_hash, manual. `bucket` and `consistent_hashing` are not selectable there. The config enum has all eight (`config/types.rs:311-377`); `consistent_hashing` is reachable through config or the Python binding only (*partly unverified*).
- **Load signal.** `worker.load()` is a router-local in-flight counter (`core/worker.rs:671-686`). `power_of_two` uses token loads polled from `GET /get_load` (sum of `num_tokens`, `core/worker_manager.rs:249-272`) when both sampled workers have values, and otherwise the in-flight counter (`policies/power_of_two.rs`).
  - **The poll interval is `worker_startup_check_interval_secs` (default 30 s)** (`app_context.rs:514-525`). The hard-coded `load_check_interval_secs: 5` (`main.rs:688-689`) is only validated, never used for polling.

## B2. Tunable parameters (gateway)

| Flag | Default (Python / Rust binary) | Where | What it does | Cat |
|---|---|---|---|---|
| `--cache-threshold` | 0.3 / 0.3 | router_args.py:33, main.rs:150 | Prefix match-rate cutoff | e |
| `--balance-abs-threshold` | 64 / 64 | py:34, main.rs:154 | Imbalance test, absolute part (cache_aware, bucket) | d |
| `--balance-rel-threshold` | 1.5 / 1.5 | py:35, main.rs:158 | Imbalance test, relative part | d |
| `--eviction-interval-secs` / `--eviction-interval` | **60 / 120** (the two launchers disagree) | py:36, main.rs:162 | LRU sweep of the approximate tree; also the manual-policy sweep | e, f |
| `--max-tree-size` | 2^26 (67108864) | py:37, main.rs:166 | Maximum tree nodes before LRU eviction | e |
| `--max-idle-secs` | 14400 | py:38, main.rs:170 | Manual (sticky) policy key TTL | f |
| `--bucket-adjust-interval-secs` | 5 | py:40, lib.rs:616 | How often bucket boundaries are re-adjusted | f |
| `--prefix-token-count`, `--prefix-hash-load-factor` | 256, 1.25 | main.rs:174-178, types.rs:369-381 | prefix_hash: hash the first K tokens; walk the hash ring if load > (total+1)/n × factor (prefix_hash.rs:108, 123-124) | e, d |
| `--max-concurrent-requests` | −1 (off) | py:66, main.rs:292 | Token-bucket capacity (`app_context.rs:372-383`) | h |
| `--rate-limit-tokens-per-second` | = max_concurrent | py:72, main.rs:300-303 | Token refill rate | h |
| `--queue-size`, `--queue-timeout-secs` | 100, 60 | py:68-70, main.rs:296-300 | Waiting queue; 408 on timeout, 429 when full (middleware.rs:425, 583-589) | h |
| `--request-timeout-secs` | 1800 | py:62 | Request timeout | f |
| `--retry-max-retries`, `--retry-initial-backoff-ms`, `--retry-max-backoff-ms`, `--retry-backoff-multiplier`, `--retry-jitter-factor`, `--disable-retries` | 5, 50, 30000, 1.5, 0.2, off | py:76-81, main.rs:309-329 | Retry with exponential backoff and jitter | f, g |
| `--cb-failure-threshold`, `--cb-success-threshold`, `--cb-timeout-duration-secs`, `--cb-window-duration-secs` | 10, 3, 60, 120 | py:89-93, main.rs:334-350 | Circuit breaker with a time window | f, h |
| `--health-failure-threshold`, `--health-success-threshold`, `--health-check-timeout-secs`, `--health-check-interval-secs`, `--health-check-endpoint` | 3, 2, 5, 60, `/health` | py:83-87, main.rs:355-371; server.rs:823-826 | Active health checks | f |
| `--worker-startup-timeout-secs`, `--worker-startup-check-interval` | 1800, 30 | py:31-32 | Startup wait; **the check interval is also the `/get_load` poll period** | f |
| `--dp-aware` | off | py:41 | DP-rank-aware routing | j |
| Struct defaults used by `create_by_name` and tests | cache_threshold 0.5, abs 32, rel 1.1, eviction 30, tree 10000; bucket abs 32, rel 1.0001 | policies/mod.rs:93-117 | Differ from the CLI defaults | – |

## B3. Exactly how gateway `cache_aware` decides (`policies/cache_aware.rs:249-344`)

```rust
let (min_load, max_load) = workers.iter().fold(...w.load()...);           // all workers passed in, healthy or not
let is_imbalanced = max_load.saturating_sub(min_load) > self.config.balance_abs_threshold
    && (max_load as f32) > (min_load as f32 * self.config.balance_rel_threshold);
if is_imbalanced { return self.select_worker_min_load(...) }               // least in-flight healthy worker; text still inserted into tree
let match_rate = matched_char_count / input_char_count;                    // character-level approximate tree, not tokens
let selected_idx = if match_rate > self.config.cache_threshold { tenant with longest match }
                   else { healthy worker with min load() };
tree.insert(text, selected.url());
```

What this does:
1. **Imbalance test.** Imbalance is declared when (max − min in-flight count) > `balance_abs_threshold` **and** max > `balance_rel_threshold` × min, computed over the whole fleet. When imbalanced, the request goes to the least-loaded engine (shortest queue).
2. **Balanced case.** Look up the router's own approximate prefix tree. This tree is built from request text the router has routed; it does not see the engine's real KV cache. If the match rate > `cache_threshold`, route to the engine with the longest match; otherwise route to the least-loaded engine.

**Two discrepancies worth knowing:**
- **The header comment is wrong.** It says that below the threshold the request goes to the "worker with smallest tree size" (lines 29-30), but the code picks the minimum `load()` (lines 309-313).
- **min/max cover all workers.** They are taken over every worker passed in, not only the healthy indices (lines 262-266).

**The `bucket` policy** applies the same abs/rel test to accumulated characters per URL (`bucket.rs:234-239`).

## B4. SLO support (gateway)

**None.**
- There is no TTFT/TPOT/SLO/deadline logic in `policies/` or `routers/`. Matches for "ttft" are metrics only (`routers/grpc/*/streaming.rs`).
- The request `priority: Option<i32>` field is only passed through to the engine (`protocols/generate.rs:145`, `protocols/classify.rs:38-40`).
- Worker `priority` (default 50) is metadata. Using it in router selection is still a TODO: "Once routers expose worker stats, we can evaluate: Average worker priority vs priority_threshold" (`routers/router_manager.rs:379-382`).
- Admission is class-blind: one global token bucket and a queue.

## B5. Per-workload tuning (gateway docs)

- `docs/advanced_features/sgl_model_gateway.md:574-590` has a "Cache-Aware Policy Tuning" table: cache-threshold, balance-abs, balance-rel, eviction, max-tree-size. Its example uses 0.5/32/1.5.
- The same file's Tuning Recommendations table (around line 1376) says `--max-concurrent-requests` "2-4x worker count", `--queue-size` "2x max-concurrent", and `--request-timeout-secs` "Based on max generation length".
- Line 1675: under hot workers, "tune cache-aware thresholds (`--balance-*`, `--cache-threshold`)".

---

## Summary

- **SLO handling.** Neither codebase predicts per-request latency or admits/sheds requests by SLO class. Upstream HEAD only adds headers `x-sgl-ttft-slo-ms` / `x-sgl-tps-slo` that softly re-order static buckets. The comparison is against operator-written per-bucket estimates (`ttft_ms` / `tokens_per_second`, or legacy p95/p05 "at capacity"). Separation by SLO happens only if the operator splits engines into buckets by hand, and requests whose SLO cannot be met fall through to other buckets instead of being rejected.
- **Load handling.** Upstream ranks engines lexicographically on engine-reported load: estimated prefill queue time (waiting uncached tokens divided by measured prefill throughput), then waiting tokens, waiting requests, running requests, in-flight. The vendored gateway uses the router-local in-flight count plus the fleet-wide abs/rel imbalance test.
- **Where the old tuning knobs went.** `cache_threshold` / `balance_*_threshold` from the old gateway are gone upstream. Their roles are split across `--cache-affinity-min-*`, `--affinity-load-factor/gap` (balanced mode; reorg) and `--pressure-*` (legacy only), plus per-engine admission caps.

**Unverified:**
- Exactly how `consistent_hashing` is selected in the gateway.
- Whether a request-body `priority` passes through upstream unchanged.
- Upstream history between the two snapshots: the clone is shallow, so I could not see when `sgl-model-gateway` was replaced by `sgl-router`.
