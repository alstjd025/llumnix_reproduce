# LightLLM (ModelTC) and the Past-Future scheduler: admission, preemption and routing hyperparameters, SLO support, and comparison with FluidServe v0.7-alpha-6

**Sources.**
- **Paper.** R. Gong, S. Bai, S. Wu, Y. Fan, Z. Wang, X. Li, H. Yang, X. Liu, "Past-Future Scheduler for LLM Serving under SLA Guarantees", ASPLOS '25, pp. 798-813, DOI 10.1145/3676641.3716011. The venue is confirmed by the Crossref and Beihang records. The arXiv version is 2507.10150v1 (14 Jul 2025), with the comment "Accepted to ASPLOS 2025". I read the arXiv HTML. Figures, tables and equation numbers below refer to that version.
- **Code, main line.** Shallow clone at `/home/nxclab/scratch/survey-20261214/src/ModelTC_lightllm`, HEAD `c3c694a1cfb9138e482938776e5ec13e130215af` (2026-12-14 13:45 +08:00, "fix(pd): stabilize master health checks under long-prompt load (#1821)"). Paths written `L/` are relative to `lightllm/` at this HEAD.
- **Code, the paper's algorithm.** The paper's algorithm is **not on the main line**. It exists only on the branch `future_past_router`, at commit `f50e8413649d55ff45e079534afcba21925740a2` (2024-03-08, "feat: Implement future-past scheduler (#348)", co-authored by Siyu Wu, one of the paper's authors). I fetched it at depth 1 into the same clone. The GitHub API shows that PR #348 was merged with **base `future_past_router`**, not into the main branch. Paths written `PF:` are files at that commit.
- **Release check.** I also fetched tag `v1.0.0` (2025-02-18). That release, and HEAD, contain neither `FuturePastReqQueue` nor `history_output_len` (checked with `git grep`).
- **Labels.** [paper], [code-HEAD], [code-PF] (the branch), [doc] (in-repo `.rst`), [unverified].

**One-paragraph summary.** The Past-Future scheduler is an **engine-level (per-instance) batch admission rule** inside LightLLM's per-server "router" process. Its job is to avoid two failure modes in a continuous-batching engine:
- KV-cache overflow, which forces evictions (preemption with recomputation);
- over-reservation, which leaves requests queued while memory sits unused.

At each scheduling point it predicts the output length of every running request and of each queued candidate, using the empirical distribution of recently completed requests' output lengths (the "past"). From those predictions it computes in closed form the **peak KV-token occupancy the batch will reach in the future**, assuming no further arrivals (the "future"). It then admits queued requests in FCFS order while that peak stays below capacity. The scheduler has **no notion of request-level SLOs**: the "SLA" appears only in the evaluation metric (goodput = throughput of requests meeting P99 TTFT and P99 maximum inter-token time). The shipped LightLLM has since replaced the distribution sampling with a point estimate: an exponential moving average of output lengths, raised to 1.1 × the tokens already generated, plus a switch to `max_new_tokens` above 85 % KV usage. Both versions are described below.

---

## 1. What the scheduler decides

### 1.1 Paper version [paper]

- **Inputs** (Algorithm 1, §3.2):
  - L_h: the output lengths of the last w completed requests;
  - the running batch, with each request's prompt length l_p^i and generated count l_t^i;
  - the FCFS queue;
  - the memory capacity M (in KV tokens).
- **Output-length model** (Eq. 1). P(l) = C(l, L_h)/w is the empirical histogram of the sliding window.
  - w = 1,000 (§3.2: "a size of 1,000 balances both types effectively"; §4: sizes from hundreds to thousands all worked).
  - One distribution for all requests. There are no classes and no features of the prompt.
  - Figures 3-4 justify the window choice: adjacent windows of real traces (BurstGPT and others) have similar distributions.
  - At startup the history is initialised to the preset maximum output length, and the paper says it is "updated quickly in a few minutes".
- **Prediction is a random draw, not an expectation or a quantile.**
  - A running request i gets l̂_t^i sampled from P(l | l > l_t^i), conditioned on its progress (Algorithm 1, lines 5-8).
  - A queued request gets a draw from the unconditional P(l) (line 10).
  - §4 says that when the batch is small, "the sampling prediction is repeated several times to improve accuracy". The paper does not say how the repeated samples are combined.
- **Future peak memory** (Eqs. 2-4, §3.3).
  - Sort requests by predicted remaining length r_i = l̂_t^i − l_t^i in descending order.
  - The KV occupancy at the moment request i finishes is M_i = Σ_{j≤i}(l_p^j + l_t^j) + r_i · i. At that moment requests 1..i are still alive and each has grown by r_i tokens. Requests i+1..k have already finished and freed their KV.
  - The peak is M* = max_i M_i. Implicit assumptions: every running request emits one token per step, there are no new arrivals, and a request's whole KV is freed when it finishes.
- **Admission** (Algorithm 1, lines 9-18). Walk the queue in order, add each candidate's sample, recompute M*, and admit while M* ≤ M. Stop at the first candidate that does not fit (head-of-line blocking, no skipping).
  - Table 1 evaluates a "reserved" share of memory of 3 %, 5 % and 10 %. The text says the scheduler "incorporates a percentage of reserved memory", but gives no formula.
- **What it does on misprediction.** Not specified. The paper says only that evictions "require request re-queuing and recomputation" (or swapping). Table 1 reports the fraction of evicted requests. Example: Past-Future with 3 % reserved evicts 6.86 % of requests on Distribution-1 (decode-heavy), against 0 % for the oracle-length "theoretical optimum". The paper does not state which request is evicted.
- **Scope.** One serving instance. Cross-instance routing is mentioned only as future work (§7): forward requests to under-used services according to SLA constraints and load.

### 1.2 Branch implementation of the paper (`future_past_router`, 2024-03) [code-PF]

Selected by the flag `--future_past_scheduler` (`PF:lightllm/server/api_server.py:355-356`, help text: "override the above two options", i.e. `--router_token_ratio` and `--router_max_new_token_len`). The flag makes `RouterManager` build `FuturePastReqQueue` instead of `ReqQueue` (`PF:lightllm/server/router/manager.py:52, 89`).

| Element | Code | Differs from paper? |
|---|---|---|
| History window | `WINDOW_SIZE = 200`, a deque of the output lengths of finished requests (`PF:lightllm/server/router/req_queue.py:141, 148-149, 211-212`; fed at `manager.py:235-236, 268-269`) | **Yes: 200, not the 1,000 stated in §3.2/§4** |
| Initial history | 100 entries (WINDOW_SIZE // 2) equal to `max_req_total_len − max_req_input_len` (`req_queue.py:148-149`) | Consistent with "initialised to the preset maximum" |
| Conditional sample for a running request | `sample_range = [generated] + sorted history values > generated`, plus `max_output_len` appended if it is larger than all of them. Then a uniform position in that list, with **linear interpolation between neighbouring order statistics** (`req_queue.py:151-170`) | A smoothed version of sampling from P(l \| l > l_t). It always includes the request's own `max_new_tokens` as one support point, so the tail is slightly heavier than the window |
| Sample for a queued candidate | `random.choice(history_output_len)`, capped at the request's `max_new_tokens` (`req_queue.py:197-198`; cap in `PF:lightllm/server/io_struct.py:115`) | Same as the paper |
| Repeated sampling | `n_lists = min(MAXIMUM_LISTS = 5, int(MINIMUM_SAMPLES = 200 / batch_size) + 1)` independent sample sets; the peak used is the **maximum of the per-set peaks** (`req_queue.py:142-143, 187-188, 195-200`) | The paper does not say how samples are combined. The code takes the max, which is a conservative, quantile-like aggregate (roughly the largest of up to 5 draws of the peak). The number of sets depends on the running batch size: 5 sets up to 50 running requests, 4 at 51-66, 3 at 67-100, 2 at 101-200, and 1 above 200 |
| Peak formula | sort by −remaining; `(remaining × [1..k] + cumsum(prompt + generated)).max()` (`req_queue.py:172-181`) | Same as Eqs. 2-4 |
| Capacity test | `peak < max_total_token_num × (1 − REVERSED) − KV of paused requests − prompt-cache tokens`, `REVERSED = 0.05` (`req_queue.py:144, 206`); plus the request-count cap `running_max_req_size` (`:207`) | Reserve fixed at 5 % (the middle value of Table 1), hard-coded |
| Prefill-size cap | `batch_max_tokens` limits the prompt tokens of one new prefill batch (`req_queue.py:115`) | Not in the paper |
| How often admission runs | only every `max_wait_tokens = 10` decode steps while a batch is running (`manager.py:39, 182`) | Not in the paper (Algorithm 1 is written per step) |
| Overflow handling | Before each decode step `_can_decode` checks that free KV ≥ one token per running request (`manager.py:341-344`). If not, `select_paused_reqs` with the `Fcfs` strategy pauses **one** request, the one with the **largest request id (the newest)**. Its KV is dropped (`PAUSED_AND_OFFLOAD`, `cur_kv_len = 0`, i.e. recomputation) and it is put at the **front** of the waiting queue (`PF:lightllm/server/router/pause_strategy.py:13-20, 41-51`; `manager.py:202-205`). `Sfj` and `Hrnn` orderings exist but are not wired in | Paper silent; code = preempt newest, recompute, requeue at head |

### 1.3 Main-line LightLLM today (HEAD `c3c694a`) [code-HEAD]

The same closed-form peak test is used, but the lengths are **deterministic point estimates**.

- **Queue class.** `ChunkedPrefillQueue` for normal mode (`L/server/router/req_queue/__init__.py:8-21`). One queue per data-parallel rank; `DpQueue` assigns requests to ranks (§2).
- **Predicted total output length per request** (`L/server/core/objs/req.py:532-550`, `ChunkedPrefillReq.get_tuple_tokens`):
  - `max_new_tokens` if `ignore_eos` is set, or if the instance is "busy";
  - otherwise `min(max_new_tokens, max(int(1.1 × generated), ema_req_out_len))`.
  - Reserved remaining length b = max(0, predicted − generated − 1) + `page_size` + 2·(`mtp_step` + 1) + 16. The extra terms cover page alignment, two speculative steps, and the latency of stop/abort notifications (comment at `:541-546`).
- **Output-length statistic.** `RouterStatics` (`L/server/router/stats.py:7-21`, introduced by commit ff4eaa5d, #1235, 2026-03-18):
  - EMA initialised at 2,048 tokens, with an initial weight of 0.5 that decays by ×0.8 per completion to a floor of 0.04;
  - outputs are clamped to ≥ 64 tokens;
  - aborted requests are excluded (`L/server/router/batch.py:44-50`).

  Before #1235 the value was the fixed flag `--router_max_new_token_len`, default 1024 (still so in `v1.0.0`, `lightllm/server/api_cli.py:136`).
- **Busy switch.** `is_busy = used KV tokens (excluding unreferenced radix-cache tokens) / max_total_token_num ≥ router_token_ratio` (`L/server/router/req_queue/base_queue.py:101-107`; used-token count `L/server/router/manager.py:414-422`).
  - `router_token_ratio` defaults to `None`, which becomes **0.85** in normal and decode mode and 0.0 in prefill mode (`L/server/api_start.py:113-119`).
  - When busy, **every** request (running and candidate) is estimated at `max_new_tokens`. This is the paper's "conservative scheduler", which in practice stops admission until usage falls below 85 %.
  - With `router_token_ratio = 0.0` the instance is always busy, i.e. always conservative.
- **Peak and admission.** The same formula as PF, at `L/server/router/req_queue/chunked_prefill/impl.py:20-44`. Admission condition: `peak < max_total_token_num` and the number of requests ≤ `running_max_req_size`. There is **no reserve fraction**; the fixed per-request padding replaces it. Admission is FCFS with stop at the first failure (`impl.py:47-77`), apart from the high-priority insertion in `base_queue.py:77-96`.
- **Where the peak is also used.** The admitted peak / capacity is published as `dynamic_max_load` (`impl.py:37-41`; refreshed at least every 6 s, `L/server/router/token_load.py:69-74`; `manager.py:253, 267`). This is the load signal reported to the PD master (§2).
- **PD prefill and PD decode nodes** (`impl_for_pd_prefill.py:21-52`, `impl_for_pd_decode.py:13-63`). A request not yet in decode is added as prompt + full predicted output, a plain sum with no overlap credit. Only requests already decoding go through the sorted-peak formula.
- **When the router admits** (`L/server/router/manager.py:444-483`). It runs every loop, `--schedule_time_interval` 5 ms, but **only when no request is paused** (`:482`). The engine side decides when prefill runs: in aggressive schedule (the default) a prefill runs as soon as one exists; with `--disable_aggressive_schedule`, after `--router_max_wait_tokens` decode steps (`L/server/router/model_infer/mode_backend/chunked_prefill/control_state.py:9-51`).
- **Overflow handling (preemption)** in the inference backend (`L/server/router/model_infer/mode_backend/base_backend.py:771-900`):
  - Requests are classified in order: decode requests first, in their existing order, then prefill requests in `--prefill_queue_strategy` order (`.../prefill_queue_strategy/base.py:23-41`).
  - Each decode request reserves its next tokens from the free KV. Requests that do not fit are marked `wait_pause`, **at most 2 per round** (`pause_max_req_num = 2`, `:780`).
  - Pausing frees all of their KV (`L/server/router/model_infer/infer_batch.py:359-376`). This is recomputation, though the prefix may be re-matched in the radix cache on recovery.
  - Paused requests are retried for recovery every 100 engine steps (`control_state.py:53-54`), only if their full current length fits (`infer_batch.py:378-400`).
  - Because decode requests keep their order, the ones that fail are the later ones in that order, normally the most recently admitted [inferred from the ordering code, not traced through every path].
  - On a PD decode node, a request that does not fit is **force-finished** instead (`base_backend.py:814-830`).

---

## 2. Multi-instance layer (PD master, DP balancer)

LightLLM has no general multi-instance router for colocated (non-disaggregated) servers in this tree. There are two layers.

**(1) Data-parallel ranks inside one server.** `--dp_balancer`, default `bs_balancer` (`L/server/api_cli.py:316`). The balancer assigns each request group to the rank with the fewest running + queued requests, breaking ties at random (`L/server/router/req_queue/dp_balancer/bs.py:21-45`). The alternative is `round_robin`. No memory or SLO term.

**(2) PD master** (`--run_mode pd_master`). This is a separate HTTP process that picks one prefill node and one decode node per request. Strategy `--select_p_d_node_strategy`, default `cache_aware`, with choices random / round_robin / adaptive_load / cache_aware (`L/server/api_cli.py:137`; `L/server/httpserver_for_pd_master/pd_selector/pd_selector.py`).

- **`adaptive_load`**, and the decode side of `cache_aware`: a weighted random choice with weight = max(1 − `total_token_usage_rate`, 0.02) (`pd_selector.py:86-98`).
  - `total_token_usage_rate` is the node's **`dynamic_max_load`, the Past-Future-style estimated future peak / capacity** (`L/server/httpserver/pd_loop.py:395-416`), piggy-backed on token packets.
  - So the cluster layer does consume the future-peak estimate, as a load weight. It is not a feasibility test.
- **`cache_aware`**, prefill side (`.../pd_selector/cache_aware.py:38-265`):
  - The policy keeps a prefix tree of prompts dispatched to each prefill node, with characters sampled every `sample_stride` = 512.
  - Order of preference:
    1. the cache-hit node, if it is idle;
    2. otherwise any idle node (random choice);
    3. otherwise the cache-hit node if match rate > `cache_threshold` 0.5 and its projected dispatched prompt characters ≤ `balance_rel_threshold` (1.5, adapted within [1.0, 2.0] in steps of 0.05 according to the measured hit rate over windows of 1,000 requests) × those of the least-loaded node;
    4. otherwise the least-loaded node.
  - Long prefixes (≥ 65,536 characters, hit ≥ 0.8, record ≤ 180 s old, `LIGHTLLM_PD_LONG_PREFIX_AFFINITY_MAX_AGE_SECONDS`) may skip the idle-node preference.
- **Admission and rejection at the PD layer.**
  - The PD master's own admission hook is a stub: `_wait_for_pd_master_request_slot` "currently does not limit" (`L/server/httpserver_for_pd_master/manager.py:193-195`).
  - P/D nodes wait up to `LIGHTLLM_PD_NODE_RESOURCE_WAIT_TIMEOUT_SECONDS` (20 s) for a request slot, or for the request to enter inference before its first token, and then return `ServerBusyError` (`L/utils/envs_utils.py:389-403`; `L/server/httpserver/manager.py:595-625, 855-866`).
  - Retries on busy are off by default (`LIGHTLLM_PD_NODE_BUSY_RETRY_TIMEOUT_SECONDS` = 0).
  - A "fresh high cache hit" request (estimated hit > 0.8, record ≤ max age, prompt ≥ a minimum) is given high priority on the prefill node (`manager.py:385-400`; disable with `--disable_pd_cache_high_priority`).
  - None of these compares against a latency target.

---

## 3. Parameters that affect scheduling or admission

Category key (same as the other reports): a = prediction constants and safety factors, b = SLO targets and how they are compared, c = score weights and combination, d = load/saturation thresholds, e = prefix cache, f = timing, g = randomness, h = admission/queue/limits, i = capacity/scaling, j = other.

### 3.1 Past-Future branch (`PF:`), the paper's algorithm

| Parameter | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--future_past_scheduler` | off | `PF:api_server.py:355` | Selects `FuturePastReqQueue` | j |
| `WINDOW_SIZE` | 200 (paper: 1,000) | `PF:req_queue.py:141` | Sliding window of finished output lengths | a/f |
| Initial history | 100 × (`max_req_total_len` − `max_req_input_len`) | `:148-149` | Cold start at the maximum output | a |
| `MINIMUM_SAMPLES`, `MAXIMUM_LISTS` | 200, 5 | `:142-143, 187` | Number of independent sample sets = min(5, 200/batch + 1); the max of their peaks is used | a/g |
| `REVERSED` (reserve) | 0.05 | `:144, 206` | Capacity used = 95 % of `max_total_token_num` | a/i |
| Sampling | numpy / Python RNG, unseeded | `:162, 197` | Admission decisions are random | g |
| `--max_total_token_num` | 6000 | `PF:api_server.py:316` | KV capacity in tokens (M) | i |
| `--running_max_req_size` | 1000 | `:322` | Cap on concurrent requests | h |
| `--batch_max_tokens` | max(⅙ × `max_total_token_num`, `max_req_total_len`) | `:318, 394-397` | Cap on prompt tokens per new prefill batch | h/i |
| `--max_req_input_len` / `--max_req_total_len` | 2048 / 3072 | `:326-329` | Default `max_new_tokens` bound and initial history | h |
| `max_wait_tokens` | 10 decode steps, hard-coded | `PF:manager.py:39` | How often admission runs while decoding | f |
| Pause strategy | `Fcfs`: newest request first, one per failed decode step | `PF:pause_strategy.py:13-20, 41-51`; `manager.py:35` | Preemption victim; recomputation | h |
| `--splitfuse_mode`, `--splitfuse_block_size` | off, 256 | `:363-366` | Chunked prefill; changes b by the remaining prefill chunks | i |
| `--router_token_ratio`, `--router_max_new_token_len` | 0.0, 1024 | `:350-353` | Ignored by `FuturePastReqQueue` (it passes `is_busy=False`) | — |

### 3.2 Main line (HEAD `c3c694a`)

| Parameter | Default | Where | What it does | Cat |
|---|---|---|---|---|
| `--router_token_ratio` | None → 0.85 (normal/decode), 0.0 (prefill) | `L/server/api_cli.py:374`; `L/server/api_start.py:113-119` | KV usage at or above which all lengths are estimated as `max_new_tokens` (conservative mode). **[doc] `api_server_args.rst:341` still says default 0.0** | d |
| EMA of output length | initial 2,048; weight 0.5 × 0.8^n, floor 0.04; floor 64 tokens | `L/server/router/stats.py:9-21` | Point estimate of output length (replaced `--router_max_new_token_len` 1024 in #1235) | a/f |
| Running-request growth factor | 1.1 × generated | `L/server/core/objs/req.py:540` | Lower bound on a running request's predicted length | a |
| Per-request padding | `page_size` + 2·(`mtp_step`+1) + 16 tokens | `req.py:541-550` | Replaces a reserve fraction | a |
| `--max_total_token_num` / `--mem_fraction` | None (auto) / 0.8 | `api_cli.py:212, 218` | KV capacity M | i |
| `--running_max_req_size` | 256 (`--performance_mode personal`: 6) | `api_cli.py:290`; `api_start.py:126-129` | Cap on running requests per DP rank (divided across ranks for hybrid-attention models, `L/utils/config_utils.py:48-58`) | h |
| `--batch_max_tokens` | 16384 // dp (chunked); `max_req_total_len` (non-chunked) | `api_cli.py:225`; `api_start.py:278-292` | Tokens per prefill step | h/i |
| `--chunked_prefill_size` | `batch_max_tokens` // 2 | `api_start.py:291-292` ([doc] says 4096) | Chunk size | i |
| `--max_req_total_len` | from model config, else 16384 | `api_cli.py:323` | Default bound on `max_new_tokens` | h |
| `--schedule_time_interval` | 5 ms | `api_cli.py:909` | Router loop period | f |
| `--disable_aggressive_schedule` / `--router_max_wait_tokens` | off / 1 ([doc] says 6) | `api_cli.py:386-395`; `control_state.py:9-51` | When the engine interleaves prefill into decoding | f |
| `--enable_prefill_decode_mixed` | off | `api_cli.py:398` | Prefill and decode in one step | j |
| `--prefill_queue_strategy` | auto (prefill node: hrrn; others: FCFS) | `api_cli.py:417` | Order of prefill requests at the engine | h |
| High-priority requests | inserted before normal ones, FCFS among themselves | `base_queue.py:77-96` | Queue jump | h |
| `pause_max_req_num` | 2 per round | `base_backend.py:780` | Requests preempted per scheduling round | h |
| Paused-request recovery | every 100 engine steps | `control_state.py:53-54` | Retry for paused requests | f |
| Router admits only when no request is paused | — | `L/server/router/manager.py:482` | Back-pressure after a preemption | h |
| `dynamic_max_load` refresh | ≥ every 6 s (comment says 3 s) | `L/server/router/token_load.py:69-74` | Load reported to the PD master | f |
| `--page_size`, `--mtp_step` | 1, 0 | `api_cli.py:536, 891` | Enter the padding | i |
| Prefix (radix) cache | on unless `--disable_dynamic_prompt_cache` | `api_cli.py:407` | Unreferenced cached tokens are not counted as used in `is_busy` | e |

### 3.3 Multi-instance layer

| Parameter | Default | Where | Cat |
|---|---|---|---|
| `--dp_balancer` | `bs_balancer` (fewest running + queued; random tie-break) | `api_cli.py:316`; `dp_balancer/bs.py` | d/g |
| `--select_p_d_node_strategy` | `cache_aware` | `api_cli.py:137` | c |
| adaptive_load weight | max(1 − estimated-peak ratio, 0.02), sampled | `pd_selector.py:97-98` | d/g |
| `cache_threshold` | 0.5 | `cache_aware.py:43` | e |
| `balance_rel_threshold` (min, max, step) | 1.5 (1.0, 2.0, 0.05) | `cache_aware.py:45-52` | d |
| `cache_hit_rate_window_size` | 1,000 requests | `cache_aware.py:50` | f |
| `sample_stride`, `max_node_count`, `evict_node_batch` | 512 chars, 1,000,000, 10,000 | `cache_aware.py:54-58` | e |
| `long_prefix_min_chars`, `long_prefix_min_hit_rate`, max age | 65,536, 0.8, 180 s | `cache_aware.py:60-62`; `envs_utils.py:419-421` | e |
| P/D node resource wait / continuation wait / busy retry | 20 s / 60 s / 0 s | `envs_utils.py:389-403` | h/f |
| `--disable_pd_cache_high_priority` | off (policy on) | `api_cli.py:111` | e/h |
| PD heartbeat | 15 s | `L/utils/websocket_utils.py:14` | f |

---

## 4. SLO support

- **Kind: none at scheduling time.** No request carries a TTFT or TPOT target in either the paper or the code. I grepped the router, HTTP server and PD master for `slo`, `ttft` and `deadline`: the only hits are timeouts and comments. Every decision is memory feasibility (KV tokens and the request-count cap). There is no latency model, no comparison against a target, no per-class separation, and no SLO-dependent score.
- **What "SLA guarantee" means in the paper** (§2.5, §5.1, Fig. 9):
  - Two thresholds applied to all requests of a run: TTFT and **MTPOT, the maximum time between two consecutive output tokens of a request** (not the mean). The paper argues that a single stall is what a user notices.
  - Values: Llama-2 7B/13B: TTFT < 10 s and MTPOT < 1.5 s. 70B: TTFT < 15 s and MTPOT < 5 s.
  - Stated as P99 ("99 % of requests"; the Fig. 9 caption says P99 TTFT and P99 MTPOT).
  - Goodput = throughput counted only over requests that meet the SLA.
- **Homogeneous.** One SLA per experiment. There are no classes.
- **How the scheduler is supposed to help the SLA.** Indirectly:
  - fewer evictions, because an eviction causes a long stall and raises MTPOT;
  - less over-reservation, because over-reservation means longer queues and higher TTFT.
- **Rejection.**
  - Engine level: none. The queue is unbounded apart from `running_max_req_size` slots.
  - PD mode: a node returns "server busy" after a 20 s wait for resources. This is a fixed timeout, not an SLO.

---

## 5. What must be re-tuned per workload or hardware

- **[paper]**
  - Window size w ("distinct trends for different request types", Fig. 4; chosen as 1,000, and the authors report little gain from further tuning).
  - Reserved memory (3/5/10 % trade queueing against evictions; Table 1).
  - Repeated sampling for small batches.
  - The baselines' knobs: watermark 99/95/90 % for the aggressive scheduler; overcommit 150 % (125 % on Distribution-2 "due to too many evictions") for the conservative one.

  The paper calls the method essentially parameter-free beyond these, and relies on the assumption that adjacent windows have similar length distributions. It does not test robustness when that assumption fails.
- **[code-HEAD]**
  - `router_token_ratio` (0.85);
  - `max_total_token_num` / `mem_fraction` (hardware and model);
  - `running_max_req_size`, `batch_max_tokens`, `chunked_prefill_size` (hardware);
  - aggressive schedule versus `router_max_wait_tokens`.

  The EMA constants (2,048 initial, 0.5 → 0.04, ×1.1) are compiled in. The doc file is stale on several defaults (§3.2).
- **[code-PF]** `WINDOW_SIZE`, `REVERSED`, `MINIMUM_SAMPLES` and `MAXIMUM_LISTS` are class constants, not flags.
- **Self-adapting.** The length distribution (PF) or the EMA (HEAD) adapts online from completions. No offline profile is needed. That is the main operational difference from FluidServe (§6).

---

## 6. Comparison with FluidServe v0.7-alpha-6

FluidServe facts are from `reports/fluidserve-v0.7-alpha-6.md`, `project/versions/fluidserve-v0.7-alpha.md`, `project/issues/D3_d-trajectory-judgment.md` and `project/issues/C6_c-judgment-d-expected-peak.md`.

| # | Past-Future claim or mechanism | FluidServe mechanism | Verdict | Precise difference |
|---|---|---|---|---|
| 1 | Problem: memory estimates that are too conservative (`max_new_tokens`) cause queueing; estimates that are too aggressive (prompt only) cause evictions. Admit only if the **future KV peak** of the batch fits | **메모리 예측 판정 (memory prediction judgment)**: the peak over the trajectory of expected physical KV must be ≤ the engine pool. Together with **지금 쥔 양 판정 (current-holdings judgment)**: KV used now + queued prefill tokens + q's uncached prompt ≤ pool | **Same goal and same basic idea** | Past-Future (ASPLOS '25) is direct prior art for "predict the future KV peak of the admitted set from an output-length distribution conditioned on progress, and admit only if it fits". FluidServe should not claim that idea as new |
| 2 | Output length from the **past**: empirical histogram of the last w completed requests (paper 1,000; code 200), **one distribution for all requests**, updated online | Per-class empirical survival function S_c(j) built **offline** from completed requests of earlier runs (10^5-10^6 per class); class from the request's packed SLO key; no online update | **Different** | Online sliding window versus a static offline profile. A single distribution versus one per class. Theirs adapts to drift within minutes. Ours needs a profile rebuilt per workload (it was rebuilt once after the deepresearch output format changed), but separates classes whose lengths differ (70B profile means: swe 494, chat 428, deepresearch 985 tokens) |
| 3 | Condition the running requests on progress: sample from P(l \| l > l_t) | Conditional survival S(j+t)/S(j) for each resident | **Same principle** | Theirs samples (with interpolation between order statistics in the code); ours integrates |
| 4 | Estimator: **a random draw per request**; with small batches, repeated draws (code: max of up to 5 sampled peaks) plus a 5 % reserve | **Survival-weighted expectation** of each request's KV at every trajectory cell, then the peak of the summed expectation; **no reserve** | **Different** | Theirs estimates the peak of one realisation (and in the code, the largest of several), so it accounts for the fact that the KV peak of a random batch exceeds the peak of its mean. Ours compares the **peak of the expectation, which is ≤ the expected peak** (ticket C6: SIM-14 saw the predicted physical KV peak sit at capacity, 96-100 % KV use, and more preemption than v0.62). Theirs is non-deterministic; ours is deterministic. Table 1 shows that even their sampled peak with a 3 % reserve evicts 2.6-7.4 % of requests, so a quantile or reserve alone does not remove evictions |
| 5 | Closed-form peak: sort by remaining length, M_i = Σ_{j≤i}(prompt+generated) + r_i·i; every request advances one token per step; the candidate's whole prompt is counted at admission | Step-by-step trajectory: prefill queue cut into chunks of `max_num_batched_tokens` (FCFS), a request's private KV counted from the step its chunks are scheduled, prefix sharing (shared part constant, private part = prompt minus predicted hit), rounded to 16-token blocks, hidden final chunks bounded by 2 chunks; 256 single-step cells, then 16-step cells (C23) | **Same quantity, different model detail** | Theirs is O(k log k), exact for a given realisation under its assumptions, with no prefix sharing on the branch (HEAD subtracts radix-cache tokens only in the busy test). Ours models prefill timing and prefix sharing, but on a grid and in expectation |
| 6 | Future arrivals: not modelled; each new request is tested when it reaches the head of the queue | Not modelled; "future arrivals are checked by their own admission judgment" (D3) | **Same** | Neither protects against a later burst. Both rely on re-testing at each decision |
| 7 | Admission rule: per instance, FCFS, admit while the peak fits, **stop at the first that does not fit**; requests wait in the engine queue indefinitely | Cluster level: for each arriving request, evaluate every instance; admit to the feasible instance with the least loss; if none is feasible, **hold at the gateway** while the request can still meet its TTFT (v0.62 `canWait`), else **reject** | **Different** | An engine batch scheduler with head-of-line blocking versus a cluster router with admission control and rejection. FluidServe runs in front of unmodified vLLM engines, whose own scheduler is the "aggressive" kind in the paper's taxonomy. So FluidServe's memory judgment limits what reaches each engine, but the engine can still over-admit from its own waiting queue and preempt |
| 8 | Misprediction handling: preempt the newest request and recompute (branch: one per failed decode step; HEAD: up to 2 per round, recovery every 100 steps, no new admission while any request is paused) | No action after admission ("받은 뒤 버리거나 옮기는 사후 처리는 없다", D3; i.e. nothing is dropped or moved after admission); vLLM's own recompute preemption applies | **Different** | They own the eviction policy and the back-pressure after an eviction. FluidServe has no eviction choice and no back-pressure signal from engine preemptions other than what the next status shows |
| 9 | "SLA guarantee": a single P99 TTFT and P99 **maximum** inter-token time per run; the scheduler never compares against it | Per-class TTFT and per-token budgets carried per request; **첫 토큰 판정 (first-token judgment)** (waited + trajectory first-token time + delay bound ≤ TTFT) and **토큰 간격 판정, slack-now (token-interval judgment, current slack only)** (q must not push any judged resident off its per-token deadline ladder: prefill delay ≤ slack, decode step now ≤ required pace); scored with `ladder95` | **Absent in Past-Future** | Theirs is memory-only; latency is protected only indirectly through fewer evictions. Ours makes latency deadlines part of admission, for heterogeneous classes. Their metric (P99 of the maximum gap) is stricter on stalls than `ladder95` (95 % of tokens on the deadline ladder) |
| 10 | No step-time or batch-size latency model (only `running_max_req_size`) | Decode step law c0 + c_kv·KV + c_n·n and a prefill table, corrected online (`corr`) | **Absent in Past-Future** | — |
| 11 | HEAD only: above 85 % KV use, switch every estimate to `max_new_tokens` | No such switch | **Absent in FluidServe** | A coarse hysteresis that FluidServe does not have. Our 지금 쥔 양 판정 is the closest: it is a current-occupancy test, not a switch of estimator |
| 12 | Cross-instance placement: §7 future work only ("forward requests based on SLA constraints and load"). In code, the PD master samples decode nodes with weight max(1 − estimated-peak ratio, 0.02), and the prefill side is cache-aware with load-balance thresholds | Deterministic routing by loss = max(KV use, GPU-time use) (instance·ms), feasibility first, prefix hit from the scheduler's dispatch history | **Different** | Their cluster layer uses the future-peak ratio as a load weight in a random choice, with no feasibility test and no SLO. Ours uses the trajectory both as a per-instance feasibility test and as a cost |
| 13 | Evaluation baselines: conservative (TGI-style, `max_new_tokens`), aggressive (vLLM-style watermark), oracle-length "theoretical optimum"; frameworks TGI, vLLM, DeepSpeed-FastGen, TensorRT-LLM (versions from Dec 2023); Llama-2 7B/13B/70B on A100-80G; synthetic uniform length distributions, ShareGPT, ShareGPT-o1, TextVQA; "up to 2-3× goodput" under heavy load | Baselines: Llumnix, Llumnix SLO (`slot75inc`), PolyServe; Llama 3.1 8B/70B on B200; mixed-class agent traces | — | See §7 |

**Where they and we agree without either side claiming it:**
- a conditional output-length distribution beats both `max_new_tokens` and prompt-only accounting;
- future arrivals are left to their own admission test;
- the decision is re-evaluated at every scheduling point using current progress.

---

## 7. Points a reviewer might raise against FluidServe

1. **Prior art for the memory judgment.** Past-Future already published the idea of predicting the future KV peak from a progress-conditioned output-length distribution and admitting against it. FluidServe's memory novelty is at most:
   - per-class distributions;
   - prefill-chunk timing and prefix-sharing-aware physical KV;
   - use as one of several per-instance feasibility tests inside cluster routing.

   It should cite Past-Future and say this.
2. **Expectation versus realisation (C6).** A reviewer can point out that Past-Future evaluates the peak of sampled realisations (max of several, plus a 5 % reserve), whereas FluidServe compares the peak of the expectation with no reserve. That systematically under-states the expected peak. FluidServe's own SIM-14 analysis already shows this. Expect a request for either a quantile or reserve variant, or an argument for why the expectation suffices (for example, the latency judgments bind first).
3. **Online versus offline length model.** Past-Future adapts within minutes from a sliding window. FluidServe's survival profiles are built offline per workload and never updated. Expect questions on drift (a workload change, or a new class) and on the cost of building the profile. The paper's adjacent-window similarity analysis (Figs. 3-4) is a template for the evidence a reviewer will want.
4. **Missing baselines.**
   - An engine-level Past-Future admission (or simply LightLLM) as a baseline or as a component: "is cluster routing needed if each engine admits by future peak?"
   - The paper's conservative/aggressive taxonomy applied to FluidServe's memory judgment (`max_new_tokens`-based and prompt-only variants).
   - An oracle-length variant (FluidServe has `--fluidserve-oracle-length`, off in the measured arm).
5. **Engine scheduler underneath.** FluidServe sits on vLLM, whose scheduler is "aggressive" in the paper's terms. A reviewer may ask how many preemptions remain because the engine, not the router, admits from its own queue, and whether a Past-Future engine under FluidServe would change the result.
6. **Metric.** The paper uses P99 maximum inter-token time, which penalises a single stall, and P99 TTFT. A reviewer may ask for P99 TTFT and P99 maximum-gap numbers alongside `ladder95`, since preemption stalls are exactly what the maximum-gap metric captures.
7. **Fairness of comparison claims.** Their "2-3×" is against December 2023 framework versions, measured by the authors; it should not be cited as a current number. Equally, FluidServe should not claim to be "the first SLO-aware admission using output-length distributions". Past-Future uses length distributions without SLOs, and SLO-aware systems without length distributions exist; what is specific to FluidServe is the combination with heterogeneous per-token deadlines.

---

## Caveats

- **Paper text.** Read from the arXiv HTML through a fetch tool, with Algorithm 1 and Eqs. 1-4 transcribed from it. The equation's indexing is slightly inconsistent with the "descending" wording in the text; the code (`PF:req_queue.py:172-181`) resolves it as described in §1.1. I did not read the ACM version; page numbers 798-813 are from Crossref.
- **Which code the paper measured** is [unverified]. The branch dates from 2024-03; the paper's experiments may have used an internal version with w = 1,000.
- **Who is paused in HEAD** (most recently admitted) is inferred from the request ordering in `prefill_queue_strategy/base.py` and `base_backend.py`. I did not trace `infer_req_ids` insertion order through every path.
- **No code was run.** Docs (`docs/EN/source/tutorial/api_server_args.rst`) disagree with the code on the defaults of `--router_token_ratio`, `--router_max_wait_tokens` and `--chunked_prefill_size`; the tables give code values.

Sources (web): [arXiv 2507.10150](https://arxiv.org/abs/2507.10150), [arXiv HTML v1](https://arxiv.org/html/2507.10150v1), [Crossref record 10.1145/3676641.3716011](https://api.crossref.org/works/10.1145%2F3676641.3716011), [Beihang record](https://research.buaa.edu.cn/zh/publications/past-future-scheduler-for-llm-serving-under-sla-guarantees/), GitHub API for PR #348 and commit ff4eaa5d.

---

## 9. Follow-up: latency SLA and the conservative/aggressive argument (2026-12-14)

**Source for this section.** I re-downloaded the arXiv HTML of 2507.10150v1 into `/home/nxclab/scratch/survey-20261214/paper-pf/pf.html` and converted it to text (`pf.txt`). Quotations below are verbatim from that text, with section, figure, table and equation numbers. The comparison signs inside math were recovered from the HTML `alttext` attributes. Code references are to the same clone as above: `PF:` = branch `future_past_router` at `f50e841`, `L/` = main at `c3c694a`. **[inference]** marks my own reasoning, not the paper's or the code's.

### 9.1 Q1: how a memory-only admission rule is argued to meet a latency SLA

**How the SLA is defined.**
- §1: "SLA guarantees, which constrain the first response time of requests and the maximum response interval between outputs, are crucial to user experience."
- §2.5: "The key SLA metrics for LLM service include Time To First Token (TTFT), Time Per Output Token (TPOT), and Max Time Per Output Token (MTPOT). [...] MTPOT represents the maximum interval for users to receive each token, which is the maximum of TPOTs of a given request. Services that can guarantee SLA metrics for 99% of requests can always be seen as stable and available. Throughput under SLA is considered effective throughput, also known as goodput."
- §5.1, "SLA guarantee": "we only measure the throughput of requests that meet the SLA, which we refer to as goodput." Also: "For the average TPOT, it is generally accepted that it needs to be larger than the human reading speed, which is usually satisfied by existing frameworks. Equally important is the maximum TPOT in a request (MTPOT) [...] as soon as there exists one high TPOT, the user will observe a noticeable output stall, while the average TPOT or even the P99 TPOT can hardly reflect this occurrence."
- So the scored latency quantities are TTFT and MTPOT only. Mean TPOT is set aside as "usually satisfied".

**Which mechanism links the scheduler to each SLA metric.** The paper's whole argument rests on two links, stated together in §1 and §2.4 and shown in §5.2:

| Scheduler failure | Latency effect claimed | Quoted text |
|---|---|---|
| Over-reservation (conservative scheduler) | Requests wait in the queue → **TTFT** grows | §1: conservative schedulers "lead to considerably low memory utilization and long first response latency". §3.3 (Fig. 6): the conservative scheduler "not only results in high response latency, but also leads to low utilization of hardware resources". §5.2: "conservative schedulers waste a significant amount of memory, causing many requests to be queued and leading to first-token latency breaking the TTFT SLA limit" |
| Under-reservation (aggressive scheduler) | A request is evicted, re-queued and recomputed → output stalls → **MTPOT** grows | §1: the future peak exceeding capacity results "in more frequent request evictions. In such cases, it results in response interruptions". §2.4: "excessive request evictions due to insufficient memory during inference. This can severely break SLA constraints". §5.2: "aggressive schedulers suffer from repeated evictions, causing requests to violate the MTPOT SLA constraint". §5.3: "Request evictions not only violate the SLA of the requests, but also lead to a reduction in throughput performance due to the need for recomputation or swapping." |

- **Past-Future's claimed position between the two.**
  - §3.1: "it can flexibly schedule requests at the optimal time, achieving a reasonable trade-off between request queuing time and frequent request evictions, therefore maximizing system goodput."
  - §3.3: "By anticipating the memory resources released by future completed requests, it dynamically schedules queued requests at optimal time points, minimizing queuing delays while preventing frequent evictions during inference. This ensures high goodput while maintaining SLA guarantees."
- **The argument is indirect.** The paper never states a model linking the admission decision to a TTFT or MTPOT value. The SLA is reached only because memory is filled tightly, which shortens queueing, without evictions, which removes stalls. **[inference]** A stall caused by a prefill being inserted between decode steps, or by a slower step as the batch grows, is not discussed as a cause of MTPOT anywhere in the paper.

**Is there any latency prediction, step-time model, latency-linked batch limit, queueing-time threshold or SLA-aware knob?** I searched the whole text (§1-§7; the HTML version has no appendix).
- **Paper.** No.
  - No step-time or latency model.
  - The only per-step quantity is memory in tokens (Eqs. 2-4).
  - Algorithm 1 (line 13) tests "if M_t^* <= M then" admit, else "Return S". No other condition exists.
  - The words TTFT and MTPOT appear only in §1, §2.5, §5.1, §5.2 and the Fig. 9 caption. None of them appears in §3 or §4.
  - §4 lists only the window (1,000), repeated sampling at small batch, the initial distribution, and "low overhead (less than 1% of LLM model inference time)".
- **Branch `f50e841`.** No SLA input. `git grep` for ttft, slo, sla, latency, deadline and first_token in `lightllm/server` finds only HTTP keep-alive and multimodal-download timeouts.
  - The knobs that act on latency do so indirectly: `max_wait_tokens = 10` (`PF:lightllm/server/router/manager.py:39, 182`) and `--batch_max_tokens` (`PF:req_queue.py:115`).
  - **[inference]** Together these limit how often a prefill interrupts decoding and how many prompt tokens one prefill carries, which bounds the prefill-caused gap between tokens. The paper does not describe them.
  - `--running_max_req_size` (1000) is a count cap with no stated latency rationale.
- **Main `c3c694a`.** No SLA input either. A grep of `L/server/router` and `L/server/core` for slo, ttft, tpot and deadline finds only unrelated identifiers (`page_slot_ids`, `copy_slots`, a KV-page free deadline). The latency-shaped knobs are:
  - `--router_max_wait_tokens` / `--disable_aggressive_schedule` (§3.2 of this report);
  - `--prefill_queue_strategy` (FCFS, `promote_shortest`, `hrrn`);
  - PD mode only: a **fixed wait-for-resources timeout**. `has_timed_out_waiting_for_inference` returns true once a request has waited in the router ≥ `pd_node_resource_wait_timeout_seconds` (`L/server/httpserver/manager.py:1210-1222`; default 20 s from `LIGHTLLM_PD_NODE_RESOURCE_WAIT_TIMEOUT_SECONDS`, `L/utils/envs_utils.py:389-391`). Such a request is failed with `ServerBusyError` (`manager.py:855-866`).

  This is a queue-time cap expressed in seconds, but it is a deployment constant, not a per-request SLO, and it exists only in PD mode.

**What happens when the offered load exceeds what can meet the SLA?**
- Nothing in the paper refuses or sheds requests. Algorithm 1 leaves the rest of the queue waiting ("Return S").
- §5.2 describes the behaviour as goodput levelling off: "as the number of concurrent clients increases, the goodput eventually stabilizes, reaching the maximum that can be handled by the hardware under the given SLA constraints."
- Requests that miss the SLA are simply not counted in goodput (§5.1). There is no admission control at the request level, and no statement about the TTFT of the requests that wait.
- **[inference]** The load is generated by a number of concurrent clients ("simulating concurrent requests from different numbers of clients", §5.4; x-axis of Fig. 7, "different numbers of clients"). If each client waits for its response before sending the next request (closed loop, which the paper does not state), the queue cannot exceed the number of clients. Queueing delay would then be bounded by the client count, not unbounded as under an open-loop arrival rate.
- In the code, the branch never rejects. Main rejects only in PD mode via the 20 s wait timeout above, and the PD master's own admission hook does nothing (`L/server/httpserver_for_pd_master/manager.py:193-195`).

**How the SLA thresholds were chosen, and is goodput measured over a load sweep?**
- Thresholds, §5.1: "we define the SLA guarantee based on the hardware capabilities and model sizes: (TTFT<10 seconds, MTPOT<1.5 seconds) for 7B/13B models, and (TTFT<15 seconds, MTPOT<5 seconds) for 70B model across all hardware." No further justification is given (no user study, no reference).
- Fig. 9 caption: "SLA constraints marked as P99 TTFT 10s, P99 MTPOT 1.5s refers to the 99% of the requests' first token latency must be < 10s, and the requests' maximum per-token latency for 99% requests must be < 1.5s."
- **Ambiguity [inference].** Goodput is defined in §5.1 per request ("only measure the throughput of requests that meet the SLA"), while the Fig. 9 caption phrases the SLA as a P99 over requests. The text does not say how the two are combined, for example whether a load point counts only if P99 holds.
- **Load sweep: yes, by number of clients.** Fig. 7: "Detailed goodput under different numbers of clients for different schedulers." Fig. 9: "Throughput (dashed) and SLA-guarantee goodput (solid) of different frameworks across various hardware." §5.4: "We evaluate the maximum throughput and the goodput under the SLA guarantee of each framework [...] by simulating concurrent requests from different numbers of clients."
- The text gives no numeric goodput values; they appear only in the figures. The abstract's figure is "up to 2-3 × higher goodput than other schedulers under heavy loads".

### 9.2 Q2: conservative versus aggressive, and how Past-Future is argued to avoid both

**Definitions.**
- §1: "the existing request schedulers can be classified into two categories: 1) the conservative scheduler that overestimates memory consumption, and 2) the aggressive scheduler that underestimates memory consumption."
- §2.4: "A conservative scheduler estimates memory usage based on the sum of request input lengths and the max_new_tokens, which can significantly limit the number of requests processed simultaneously, thus reducing throughput. On the other hand, an aggressive scheduler, which disregards memory occupancy from request outputs and batches requests solely based on input lengths, may lead to excessive request evictions due to insufficient memory during inference."
- §1 adds that conservative schedulers "overlook that the requests in the running batch will dynamically finish at different future time points". So the conservative scheduler in the paper's sense reserves prompt + `max_new_tokens` for **every** request and gives no credit for future completions. Fig. 6 (§3.3): it "only adds new requests when it is ensured that the system memory resources exceed the total resources required by all requests".
- The aggressive one "immediately adds a request if it finds sufficient system memory to handle the input" (§3.3), and in §5.3 "processes as many requests as possible simultaneously until achieving a given memory watermark".

**Which systems are put in which category.**
- §1: conservative = "(HuggingFace, 2023; Microsoft, 2023)", i.e. Text Generation Inference and DeepSpeed-FastGen. Aggressive = "(Kwon et al., 2023)", i.e. vLLM.
- §5.4: "Text-Generation-Inference (TGI) (HuggingFace, 2023) with conservative scheduler, vLLM (Kwon et al., 2023) with aggressive scheduler, and DeepSpeed-MII (FastGen) (Microsoft, 2023) with conservative scheduler and the splitfuse strategy of the recent version [...] We also implemented a conservative scheduler for the TensorRT-LLM (NVIDIA, 2023) backend."
- **Why these systems behave this way.** The paper gives no explanation beyond the two definitions. It does not describe TGI's or vLLM's actual admission code; for example it never mentions vLLM's block watermark by name.
- **LightLLM's own earlier scheduler** is not mentioned in the paper.
  - In code, the pre-Past-Future `ReqQueue` (`PF:req_queue.py:13-137`) already uses the sorted-peak formula. With the default `--router_token_ratio 0.0` it is always "busy" (`:93-94`) and so estimates every request at `max_new_tokens` (`PF:io_struct.py:108-111`).
  - That is conservative on lengths **but already credits future completions** through Eqs. 2-4. **[inference]** It is therefore stronger than the paper's definition of conservative (sum of input + `max_new_tokens`).
  - The paper does not say which implementation the "Conservative" rows of Table 1 and the curves of Fig. 7 used. If they were LightLLM's own `ReqQueue` with ratio 0.0, the comparison isolates the length estimator alone. This is [unverified].

**How each baseline is shown to fail.**
- **Fig. 1** (no numbers in the text). Caption: "Comparison of current consumed memory (solid), future required memory (dashed), and request eviction rate (>100% means one request is evicted multiple times on average) for different schedulers under various input-output length distributions. Lower memory utilization indicates lower efficiency, while future required memory exceeds the memory capacity will lead to request evictions afterward."
- **Fig. 7 / §5.2** (goodput versus clients; Llama-2 7B, 13B, 70B; A100-80G):
  - "when there are few concurrent clients [...] the same goodput performance across different schedulers";
  - conservative schedulers then queue and break TTFT;
  - "aggressive schedulers suffer from repeated evictions, causing requests to violate the MTPOT SLA constraint";
  - on decode-heavy data (ShareGPT-o1, Distribution-1) the aggressive scheduler's goodput rises "first [...] and then decline[s]";
  - on prefill-heavy Distribution-3 "both the aggressive scheduler and our Past-Future scheduler achieve strong performance, surpassing the conservative scheduler".
- **Fig. 9 / §5.4** (frameworks, December 2023 versions per footnote 1):
  - "TGI and DeepSpeed-MII, employing a conservative scheduling approach, fail to achieve high maximum throughput";
  - "vLLM, which adopts an aggressive scheduler, achieves better maximum throughput performance with 7B and 13B models. However [...] there is a noticeable decline in goodput under the SLA guarantee."
- **Table 1** (§5.3; Llama-2 7B Chat, A100 80G). The column definitions, quoted from §5.3:
  - "Decoding Steps represent the number of decodes required [...] a higher value means that these requests are being performed with a smaller batch size per decode";
  - "Current Consumed Memory is the average memory utilization during runtime";
  - "Future Required Memory is the actual memory requirement in the future to finish all current added requests when scheduling, more than 100% means that the new requests added at this time will lead to a lack of memory in the future, the table shows the average value";
  - "Evicted Reqs is the ratio of the number of request evictions to the total number of requests."

  The table is transcribed here in full:

| Dataset | Method | Decoding steps | Current consumed memory | Future required memory | Evicted reqs |
|---|---|---|---|---|---|
| Distribution-1 (decode-heavy) | Theoretical optimum | 294250 | 94.87% | 98.89% | 0% |
| | Past-Future (reserved=3%) | 296710 | 93.61% | 97.47% | 6.86% |
| | Past-Future (reserved=5%) | 301680 | 91.87% | 95.73% | 3.37% |
| | Past-Future (reserved=10%) | 320720 | 87.09% | 91.51% | 1.58% |
| | Aggressive (watermark=99%) | 284160 | 98.41% | 103.12% | 93.74% |
| | Aggressive (watermark=95%) | 290980 | 96.10% | 101.21% | 24.08% |
| | Aggressive (watermark=90%) | 302900 | 92.46% | 97.87% | 10.76% |
| | Conservative (no overcommit) | 485650 | 57.75% | 60.79% | 0% |
| | Conservative (overcommit=150%) | 320530 | 87.34% | 90.79% | 17.23% |
| Distribution-2 (balanced) | Theoretical optimum | 653120 | 92.57% | 98.29% | 0% |
| | Past-Future (reserved=3%) | 654500 | 92.16% | 97.21% | 7.42% |
| | Past-Future (reserved=5%) | 669770 | 90.07% | 95.82% | 4.39% |
| | Past-Future (reserved=10%) | 705920 | 85.26% | 90.99% | 1.54% |
| | Aggressive (watermark=99%) | 616230 | 97.83% | 103.68% | 97.72% |
| | Aggressive (watermark=95%) | 628410 | 95.86% | 101.81% | 26.19% |
| | Aggressive (watermark=90%) | 654190 | 92.37% | 99.12% | 13.88% |
| | Conservative (no overcommit) | 842470 | 71.71% | 75.45% | 0% |
| | Conservative (overcommit=125%) | 665970 | 90.64% | 94.68% | 84.34% |
| Distribution-3 (prefill-heavy) | Theoretical optimum | 230690 | 96.60% | 98.60% | 0% |
| | Past-Future (reserved=3%) | 239260 | 94.50% | 96.51% | 2.59% |
| | Past-Future (reserved=5%) | 241650 | 92.64% | 94.62% | 0.87% |
| | Past-Future (reserved=10%) | 263670 | 87.80% | 89.87% | 0.00% |
| | Aggressive (watermark=99%) | 227250 | 98.13% | 100.20% | 34.30% |
| | Aggressive (watermark=95%) | 234540 | 95.07% | 97.16% | 3.23% |
| | Aggressive (watermark=90%) | 247130 | 90.29% | 92.33% | 0.17% |
| | Conservative (no overcommit) | 374250 | 59.73% | 61.59% | 0% |
| | Conservative (overcommit=150%) | 246870 | 90.45% | 92.54% | 19.09% |

  - §5.3 explains the overcommit setting: "overcommit=150% means that the scheduler assumes 1.5 times the actual memory capacity, we reduce the overcommit ratio for the Conservative scheduler in Distribution-2 due to too many evictions."
  - §5.3, "Effect on Request Eviction": "(93.74% on decode-heavy Distribution-1 for aggressive scheduler with watermark=99%)".
- **The datasets are synthetic uniform distributions** (§5.1): "input/output length uniform distributions of 32-4k/2k-4k, 3k-5k/3k-5k, and 2k-4k/32-4k".

**How the paper argues Past-Future avoids both failures.** The claim is "reserve for the predicted future peak, so memory can be filled to near capacity without the peak exceeding it". It is not "fill tightly" by itself.
- §1: "This scheduler takes into account both the historical output length distribution and the future required memory demand of the running batch, allowing it to schedule queued requests at optimal time points." Also: "our method maintains high hardware memory utilization, with future required memory always approaching hardware capacity, while preventing evictions."
- §3.2, on the length prediction: "the predicted values are always approaching the real output length distribution and the predicted length is larger than the actual output length as much as possible. Therefore, it can not only accommodate as many requests as possible, but also ensures sufficient memory to guarantee the completion of requests, thereby avoiding request eviction."
- §3.3 / Fig. 6, a worked example with "a total capacity of 21 tokens":
  - the aggressive scheduler admits at t and finds "M_{t+2}=22>21", which forces an eviction;
  - the conservative one waits until t+2;
  - Past-Future "schedules requests at the most appropriate time (at t+1), allowing requests to wait for a few decoding steps to avoid eviction."
- §5.2: "our Past-Future scheduler accurately estimates the maximum memory demand of each running batch, ensuring that all scheduled requests are completed successfully."
- §5.3, "Effect on Memory Utilization": the scheduler "can achieve high GPU memory utilization close to the theoretical optimum on all datasets. The theoretical optimum represents the optimal case where the memory is optimally utilized when the request output length is known, which is impossible in real-world service."

**Utilization and eviction actually reported.** The only numbers are in Table 1 above.
- Past-Future's average consumed memory is 85.26 %-94.50 % across the three reserve settings and three datasets, against the oracle's 92.57 %-96.60 %.
- Its eviction rate is non-zero in eight of the nine Past-Future rows: from 0.87 % to 7.42 %, with 0.00 % only at reserved=10 % on Distribution-3.
- **[inference]** So the §1 phrase "while preventing evictions" and the §5.2 phrase "ensuring that all scheduled requests are completed successfully" are stronger than the paper's own Table 1, where the 3 % reserve evicts 6.86 % / 7.42 % / 2.59 % of requests.

**Is the claim "never conservative or aggressive", or "in between with a tunable reserve"?**
- The text makes both kinds of statement. The absolute phrasing is quoted above.
- §5.3 makes the trade-off explicit and admits the reserve: "Although it incorporates a percentage of reserved memory in its scheduling decisions to handle minor fluctuations in request distribution, it consistently outperforms other schedulers across all reserved ratio configurations, and the eviction rate exhibits smoother variation within an appropriate range."
- On the baselines' knobs: "Tuning the watermark or overcommit ratio helps to reduce evicted requests, but decoding steps also increase. At the same time, this tuning is more difficult to adapt to the workload with variable distribution [...] as shown in Figure 8, both aggressive and conservative have difficulty in balancing the evicted requests and decoding steps, and cannot achieve the effect of Past-Future scheduler by parameter tuning. Since aggressive and conservative schedulers are not able to sense the actual load, their evicted requests increase rapidly when approaching the memory capacity threshold."
- Fig. 8: "Comparison of different scheduler parameters on a varying load consisting of ShareGPT-o1 and Distribution-1 to 3", built "by concatenating the ShareGPT-01 dataset followed by the Distribution-1, Distribution-2, and Distribution-3 in sequence".
- So the tested claim is a **better eviction-versus-decoding-steps trade-off for every setting of its own reserve**, compared with every tested watermark or overcommit setting, including under a workload whose length distribution changes. It is not a claim of zero evictions. The reserve values themselves (3/5/10 %) come from Table 1; §4 names no default, and the branch hard-codes 5 % (`PF:req_queue.py:144`).

**Limitations the paper itself admits or implies** (there is no dedicated limitations section):
- **Distribution stability is assumed, with stated evidence and an explicit belief.** §3.2: "the distribution of output lengths for other hybrid task or API services may vary over a long time period (hours or days), but still tends to be stable within a short time period (minutes)." Also: "We believe that the services in the above datasets cover the vast majority of current scenarios of LLM service, and thus this distribution similarity of adjacent time windows is universal." And: "to the best of our knowledge, there are no more publicly available trace datasets for LLM API services or hybrid tasks yet."
- **Window size depends on the workload type.** §3.2: "Variations in the historical window size exhibit distinct trends for different request types, but a size of 1,000 balances both types effectively."
- **Small batches.** §4: "When the size of the running batch is low, the sampling prediction is repeated several times to improve accuracy."
- **Cold start.** §4: "at the initial stage of service startup, we initialize the output length distribution using the preset maximum output length, which can be updated quickly in a few minutes."
- **A single distribution for all requests.** §3.2: "we first simplify the task to predict the output length distribution for all current requests, instead of seeking to accurately predict individual requests."
- **Long outputs** are presented as the case where the aggressive scheduler fails (§1, "decode-heavy LLM services that require longer outputs, such as the popular ChatGPT o1-preview"), not as a limitation of Past-Future.
- **Old framework versions.** Footnote 1: "The performance data for each framework, including LightLLM, in Figure 9 is based on the version from December 2023."
- **Not discussed:**
  - bursty arrivals (the burstiness of the arrival process, as opposed to BurstGPT used as a length trace);
  - request-level SLO heterogeneity;
  - the latency cost of the waiting that Fig. 6 introduces ("allowing requests to wait for a few decoding steps");
  - stalls caused by prefill interference or a growing batch rather than by eviction.

**Relevance to FluidServe [inference].**
1. The paper's mechanism-to-SLA links (over-reservation → TTFT, eviction → MTPOT) are the same two failure modes that FluidServe's 메모리 예측 판정 and 지금 쥔 양 판정 target. FluidServe additionally models the third cause the paper leaves out: the step-time and prefill-interference effect on the per-token deadline, through 토큰 간격 판정.
2. Their Table 1 is direct evidence for ticket C6. Even an estimate built from sampled realisations, with a 3 % reserve, leaves 2.59 %-7.42 % of requests evicted, and the eviction rate falls only as the reserve grows (5 %: 0.87 %-4.39 %; 10 %: 0.00 %-1.58 %). A peak-of-expectation test with no reserve should therefore be expected to under-reserve at least as much.
3. Their load is a client-count sweep with no rejection. A reviewer comparing goodput curves should be told that FluidServe's open-loop trace plus rejection counts rejected requests as SLO misses. The two goodput definitions are not interchangeable.
