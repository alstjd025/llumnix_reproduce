# llm-d router (inference scheduler / EPP): routing and admission hyperparameters, and SLO support

**Sources.** I read the code at `/home/nxclab/scratch/survey-20261214/src/llm-d_llm-d-inference-scheduler` (HEAD c0cc808, 2026-12-13; Go module `github.com/llm-d/llm-d-router`) and `/home/nxclab/scratch/survey-20261214/src/kubernetes-sigs_gateway-api-inference-extension` (GIE, HEAD f627468). In this report, `LD/` means the llm-d repo root and `P/` means `LD/pkg/epp/framework/plugins/`.

**Where the EPP code lives now.** The GIE README says the Endpoint Picker, InferenceObjective and the related APIs "have moved to ... llm-d/llm-d-router" and that "No new code will be accepted to these packages in this repository" (`GIE/README.md:16-22`). GIE now keeps only the lightweight EPP (LWEPP), which does round-robin routing (`GIE/pkg/lwepp/README.md:7-10`, `GIE/pkg/lwepp/handlers/server.go:85-90`). LWEPP has no routing hyperparameters beyond ports. **Everything below is therefore the llm-d repo.**

I did not read `/home/nxclab/blis`, and I did no web fetches. Links to llm-d.ai or llm-d/llm-d guides are marked [doc-only, not fetched]. A plugin README inside the repo is cited as "README" and treated as weaker than code; where I also checked the code, I cite the `.go` file.

---

## 1. Overview: what takes part in a routing decision

### 1.1 Per-request pipeline
The order is given in `LD/docs/architecture.md:67-80`:

1. **Request parsing and request-header plugins.**
   - The `qos-contract` plugin can change a request's priority before flow control, but it starts in report-only mode (`P/requesthandling/requestheader/qoscontract/README.md`).
   - The priority comes from the `InferenceObjective` named in the header `x-llm-d-inference-objective`. If no objective is found, priority is 0 (`LD/pkg/epp/director.go:213-225`, `LD/pkg/epp/metadata/consts.go:50`).
2. **Admission (two paths).**
   - **Legacy path, used by default.** Flow control is off by default (`LD/pkg/epp/flowcontrol/README.md` "Enabling, disabling, and tuning"; `LD/docs/architecture.md:411-413`). `LegacyAdmissionController.Admit` rejects a request only if it is sheddable (priority < 0, `LD/pkg/epp/util/request/sheddable.go:20-21`) **and** the saturation detector reports ≥ 1.0 (`LD/pkg/epp/requestcontrol/admission.go:77-98, 177-205`). The rejection is HTTP 429 with `rejected-saturated`. Requests with priority ≥ 0 are never rejected on this path.
   - **Flow control (feature gate `flowControl`).** Requests are queued in the EPP in priority bands, with fairness between flows, an ordering policy inside each flow, and a usage-limit policy. They are dispatched while pool saturation is below the band's usage limit. A request that waits longer than its TTL is shed.
3. **Data producers.** These compute per-endpoint attributes before scheduling:
   - `approx-prefix-cache-producer` or `precise-prefix-cache-producer` (prefix match information)
   - `inflight-load-producer` (requests and tokens in flight, and the completion rate)
   - `predicted-latency-producer` (TTFT/TPOT predictions and SLO headroom)
   - `token-producer`, which is created automatically with the `estimate` backend at about 4 bytes per token (`P/requesthandling/dataproducer/tokenizer/README.md:44,177`).
4. **Admitter plugins.** These run after flow control and before the scheduler: `latency-slo-admitter`, `probabilistic-admitter`, `prefix-cache-aware-admitter`. All three can only shed requests with priority < 0. `prefix-cache-aware-admitter` can raise that cut-off with `sheddablePriorityBelow`.
5. **Scheduler.**
   - The profile handler picks which profiles run: `single-profile-handler`, or `disagg-profile-handler` for prefill/decode (P/D) disaggregation with PD deciders.
   - Each profile runs its filters in order, then its scorers. Scores are combined as Σ clamp(score, 0, 1) × weight (`LD/pkg/epp/scheduling/scheduler_profile.go:293, 502-510`). The weights are **not** normalized by their sum.
   - A picker then chooses the endpoint.
6. **Data layer.** `metrics-data-source` and `core-metrics-extractor` scrape the model-server Prometheus metrics (waiting queue, running requests, KV-cache usage, and others). The scrape runs every `--refresh-metrics-interval`, default 50 ms (`LD/pkg/epp/server/options.go:58, 213, 292`).

### 1.2 What the out-of-the-box profile does

**Go default, used when no config file is given** (`LD/pkg/epp/config/loader/defaults.go:51-108`):
- Scorers: `queue-scorer` weight **2**, `kv-cache-utilization-scorer` weight **2**, `prefix-cache-scorer` weight **3**.
- Data layer: `metrics-data-source` with `core-metrics-extractor`.
- The loader adds a picker if none is listed: `max-score-picker` (`defaults.go:229-276`).
- With one profile and no handler, it adds `single-profile-handler` (`defaults.go:195-212`).
- It adds flow-control policies: `fcfs-ordering-policy`, `global-strict-fairness-policy`, `static-usage-limit-policy` (threshold 1.0) and `strict-band-selection-policy` (`defaults.go:279-301`, `LD/pkg/epp/flowcontrol/registry/config.go:34-43`).
- **It adds `utilization-detector` as the saturation detector and also as a filter appended to every profile** (`defaults.go:336-395`). A test pins the resulting default profile to [queue 2, kv 2, prefix 3, max-score-picker, utilization-detector] (`LD/pkg/epp/config/loader/configloader_test.go:1274-1289`).
- `LD/docs/architecture.md:416-421` states the effect: with default parameters the filter removes endpoints whose metrics are missing or older than 200 ms, whose waiting queue (minus requests waiting on a KV transfer) is 5 or more, or whose KV-cache usage is 0.8 or more. When that would remove every endpoint, it keeps them all. This filter is applied **whether or not flow control is enabled.**
- No predicted-latency or SLO plugins are enabled.

**Helm chart (`routerlib`) default config, `default-plugins.yaml`** (`LD/config/charts/routerlib/templates/_config.yaml:50-123`):
- With `latencyPredictor.enabled: false` (the default, `LD/config/charts/routerlib/values.yaml:355-356`), the profile is the same three scorers with weights 2/2/3. The utilization filter is still injected by the loader.
- With `latencyPredictor.enabled: true`, the plugins are:
  - `predicted-latency-producer` with default parameters, which means `streamingMode: false`
  - `strict-affinity-filter` (`prefix-cache-affinity-filter`, `affinityThreshold: 0.99`, `ttftSource: latencyPredictor`, `maxTTFTPenaltyMs: 5000`)
  - `loose-affinity-filter` (same, with threshold 0.80)
  - `latency-scorer`, `weighted-random-picker`, `slo-headroom-tier-filter`, `latency-slo-admitter`

  The profile order is strict-affinity → slo-headroom-tier → loose-affinity → latency-scorer → weighted-random-picker (`_config.yaml:82-113`), with `utilization-detector` appended by the loader.
- An alternative file, `payload-agnostic.yaml`, uses `active-request-scorer` weight 1 and `session-affinity-scorer` weight 1 (`_config.yaml:137-164`).

### 1.3 Components (code locations)

| Role | Plugins |
|---|---|
| Filters | `P/scheduling/filter/`: `prefixcacheaffinity`, `sloheadroomtier`, `utilization`, `endpointhealth`, `sessionaffinity`, `bylabel`, `endpointattribute`, `rendezvous`, `topologyaffinity`; the saturation detectors also act as filters |
| Scorers | `P/scheduling/scorer/`: `queuedepth`, `kvcacheutilization`, `prefix`, `latency`, `latencyobservation`, `loadaware`, `activerequest`, `tokenload`, `runningrequests`, `nohitlru`, `contextlengthaware`, `sessionaffinity`, `loraaffinity`, `loraresidency`, `mmcacheaffinity`, `topologyaffinity`, `headerlabelaffinity`, `attributeweight`, `endpointattribute` |
| Pickers | `max-score-picker` (deterministic round-robin among equal top scores, `P/scheduling/picker/maxscore/picker.go:105-117`), `random-picker`, `weighted-random-picker` |
| Saturation detectors | `utilization-detector` (default), `concurrency-detector`, `max-saturation-detector` (composite) |
| Flow control | ordering: `fcfs`, `edf`, `slo-deadline`; fairness: `global-strict`, `round-robin`, `weighted-fair-share`, `program-aware`; usage limits: `static`, `priority-holdback`, `soft-reflective-ceiling`, `peer-demand-holdback`; band selection: `strict`; eviction plugins |
| P/D disaggregation | `disagg-profile-handler` with `prefix-based-pd-decider`, `always-disagg-*` and `nixl-health-pd-decider` (`P/scheduling/profilehandler/disagg/`) |

---

## 2. Tunable parameters that affect routing or admission

Category codes: a = prediction constants/models, b = SLO targets and how they are compared, c = score weights and how scores are combined, d = load/imbalance/saturation thresholds, e = prefix-cache parameters, f = timing (intervals, windows, TTLs), g = randomness/exploration, h = admission/queue/flow-control limits, i = capacity/scaling, j = other.

### 2.1 Default profile scorers and score combination

| Parameter | Default | Defined at | What it does | Cat |
|---|---|---|---|---|
| `queue-scorer` weight | 2 | `config/loader/defaults.go:52,84` | Score = (maxQ − q)/(maxQ − minQ), min-max normalized over endpoints with scraped metrics; all equal → 1 (`scorer/queuedepth/queue.go:87-143`) | c |
| `kv-cache-utilization-scorer` weight | 2 | `defaults.go:53,88` | Score = 1 − KV-cache usage (`scorer/kvcacheutilization/kvcache_utilization.go:84-93`) | c |
| `prefix-cache-scorer` weight | 3 | `defaults.go:54,92` | Prefix-cache score, see 2.4 | c |
| Weight of a scorer with no `weight` | 1.0 | `defaults.go:47,220-222` | Default weight | c |
| How scores are combined | Σ clamp(s, 0, 1) × w | `scheduling/scheduler_profile.go:293, 502-510` | Weighted sum, not divided by the sum of weights | c |
| `maxNumOfEndpoints` (all pickers) | 1 | `picker/common.go:36-43` | Number of endpoints returned | j |
| max-score tie handling | round-robin within equal-score groups, ≤1024 counters | `picker/maxscore/picker.go:47,105-117` | Breaks ties deterministically | g |
| `weighted-random-picker.temperature` | 1.0 | `picker/weightedrandom/picker.go:45-46,76` | Selection probability ∝ score^(1/T) | g |
| `weighted-random-picker.explorationBudget` | 0 | `weightedrandom/picker.go:59`; README | Probability of placing one zero-score endpoint first | g |

### 2.2 Saturation detectors (they act both as flow-control gates and as profile filters)

**`utilization-detector` (the default detector).** All rows are in `P/flowcontrol/saturationdetector/utilization/`.

| Parameter | Default | Defined at | What it does | Cat |
|---|---|---|---|---|
| `queueDepthThreshold` | 5 | `config.go:31` | Per-endpoint score = max(q/5, KV/0.8); pool saturation = unweighted mean over endpoints; the filter drops endpoints with q ≥ 5×(1+headroom) | d |
| `kvCacheUtilThreshold` | 0.8 | `config.go:33` | Same formula; the filter drops endpoints with KV ≥ min(1, 0.8×(1+headroom)) (`detector.go:288-326`) | d |
| `headroom` | 0.0 | `config.go:38` | Lets the filter allow bursts above the ideal thresholds | d |
| `metricsStalenessThreshold` | 200 ms | `config.go:36` | Older metrics count as stale: dropped by the filter, and scored as 1.0 (saturated) under `stalenessPolicy` | f |
| `stalenessPolicy` | `saturated` | `config.go:101`; README | `saturated` or `ignore` | d |
| `inFlightLoadProducerName` | "" | `config.go:126` | Corrects the queue term for scrape lag using EPP in-flight counts | j |

**`concurrency-detector`** (`P/flowcontrol/saturationdetector/concurrency/`).

| Parameter | Default | Defined at | What it does | Cat |
|---|---|---|---|---|
| `concurrencyMode` | `requests` | `config.go:74`; README | `requests`, `tokens` or `hybrid` | d |
| `maxConcurrency` | 100 | `config.go:127` | Per-endpoint request capacity; saturation = in-flight sum / capacity sum | i |
| `maxTokenConcurrency` | 1,000,000 | `config.go:133` | Per-endpoint token capacity | i |
| `headroom` | 0.0 | `config.go:129` | Filter limit = capacity × (1 + headroom) | d |
| `failOpen` | true | `config.go:94`; README | If false, the filter returns no endpoints, so the request is rejected (429) | h |
| `endpointOverrides` | none | `config.go:100-110` | Capacity per label selector, for pools that mix hardware | i |

**`max-saturation-detector`**: `detectors` and `stages`, default none (`composite/detector.go:54-58`). It reports the largest child saturation. Category d.

**Saturation used for admission.** When the pool has prefill and decode stages, admission computes saturation per stage and uses the larger value (`requestcontrol/admission.go:106-145`).

### 2.3 Flow control (all parameters inactive unless `featureGates: ["flowControl"]`)

| Parameter | Default | Defined at | What it does | Cat |
|---|---|---|---|---|
| `flowControl` feature gate | off | `flowcontrol/README.md`; `docs/architecture.md:411` | Turns on queueing in the EPP | h |
| `defaultRequestTTL` | 60 s | `flowcontrol/controller/config.go:35` | Longest queue wait before shedding | f/h |
| `noEndpointRequestTTL` | 60 s | `controller/config.go:40` | Queue wait while the pool has no endpoints | f |
| `x-llm-d-inference-ttl` header | none | `metadata/consts.go:46`; README | A client can shorten its own TTL | h |
| Band `maxRequests` | 5000 | `flowcontrol/registry/config.go:53` | Queue cap per band | h |
| Band `maxBytes` | 1 GB | `registry/config.go:48` | Byte cap per band | h |
| Global `maxBytes` | 0 (no limit) | `registry/config.go:75-79,344` | Byte cap over all bands | h |
| `maxRequestsPerFlow` / `maxBytesPerFlow` | 0 (disabled) | `registry/config.go:160-161`; README | Cap per flow (per tenant) | h |
| Flow GC timeout / band GC timeout | 5 min / 10 min | `registry/config.go:56-59` | Removes inactive flows and bands | f |
| Ordering policy | `fcfs-ordering-policy` | `registry/config.go:36` | Order inside a flow. Alternatives: `edf-ordering-policy` (deadline = enqueue time + TTL) and `slo-deadline-ordering-policy` (deadline = receive time + `x-llm-d-slo-ttft-ms`; requests without the header go last; `ordering/slodeadline/README.md`) | h |
| Fairness policy | `global-strict-fairness-policy` | `registry/config.go:38` | Alternatives: `round-robin`; `weighted-fair-share` (`flowWeights`, `defaultFlowWeight`, `costPerRequest`, `costPerInputToken`, `costPerOutputToken`, `idleTtlSeconds`, `sweepSeconds`, `fairness/weightedfairshare/weightedfairshare.go:50-64`); `program-aware` | h |
| Usage-limit policy | `static-usage-limit-policy`, `threshold` 1.0 | `usagelimits/usagelimitpolicy.go:32-61` | Dispatch while saturation < threshold | h |
| `priority-holdback-policy` | `domain` rank, `shape` linear, `maxCeiling` 1.0, `minCeiling` required | `usagelimits/priorityholdback/README.md` | A lower dispatch ceiling for lower priorities | h |
| Expiry cleanup interval | 1 s | `controller/config.go:42` | How often expired queued requests are swept | f |
| Enqueue channel buffer | 100 | `controller/config.go:44` | Buffer size | j |
| Eviction: max revocations per decision / confirmation grace / confirmation timeout | 2 / 500 ms / 10 s | `controller/config.go:47-54` | Displacing lower-priority queued requests | h/f |
| Burst drain: steps per 1 ms tick / step-time budget | 8 / 0.5 ms | `flowcontrol/README.md` "Burst drain" [README; not checked in code] | Dispatch rate | f |

### 2.4 Prefix cache

| Parameter | Default | Defined at | What it does | Cat |
|---|---|---|---|---|
| `prefix-cache-scorer.matchLengthWeight` | 0.0 | `scorer/prefix/plugin.go:66` | score = w × min(1, matched/scale)² + (1 − w) × matchedBlocks/totalBlocks | e |
| `prefix-cache-scorer.matchLengthScaleTokens` | 8192 | `scorer/prefix/plugin.go:68` | Normalizes the match length. README: "set it to the P95 prompt length" | e |
| `approx-prefix-cache-producer.autoTune` | true | `dataproducer/approximateprefix/README.md`; `types.go:260` | Infers block size and LRU size from engine metrics | e |
| `blockSizeTokens` | 64 (smaller values raised to 64) | `approximateprefix/types.go:169` | Hash block size | e |
| `maxPrefixBlocksToMatch` | 2048 | `types.go:178` | Cap on blocks matched | e |
| `maxPrefixTokensToMatch` | 131072 | `types.go:184` | Cap in tokens; takes precedence over the block cap | e |
| `lruCapacityPerServer` | 31250 | `types.go:198` | Index size per endpoint when not auto-tuned | e |
| `capacityTiers` | `[hbm, cpu]` | README | Which KV tiers the auto-tuned size covers | e |
| `maxSyncedTokens` | 2,000,000 | `types.go:204` | Cross-replica window | e |
| `excludeDecodeWhenDisaggregated`, `indexCompletions`, `syncCrossReplicaState` | false, false, true | README | Indexing behaviour | e |
| `precise-prefix-cache-producer.speculativeIndexing` / `speculativeTTL` | false / 2 s | `preciseprefixcache/README.md` | Counts a block as held before the engine's KV events arrive | e/f |
| `prefix-cache-affinity-filter.affinityThreshold` | 0.80 (Helm: 0.99 strict, 0.80 loose) | `filter/prefixcacheaffinity/plugin.go:92,148-150`; `_config.yaml:91,97` | Keeps only endpoints with prefix score ≥ threshold. **This is the affinity gate "tau".** | e |
| `…explorationProbability` | 0 | `plugin.go:96,150` | Probability of skipping the gate | g |
| `…maxTTFTPenaltyMs` | 18000 (Helm: 5000) | `plugin.go:102,151`; `_config.yaml:93,99` | Gives up stickiness if the best sticky endpoint's estimated TTFT exceeds the best non-sticky one by more than this | d |
| `…ttftSource` | `prefillThroughput` (Helm: `latencyPredictor`) | `plugin.go:108,152` | Where the TTFT estimate comes from | a |
| `…peakPrefillThroughput` | 15928 tokens/s | `plugin.go:114,155` | TTFT estimate = tokens/throughput. "Calibrated for Qwen 32B on 2x H100 (TP=2), vLLM 0.19 ... retune it" (README) | a |
| `…ttftEstimate` | `full` | `plugin.go:119,156` | `full` adds the request's uncached tokens and the queue wait; `backlog` does not | a |
| `…maxNumSeqs` | 0 | `plugin.go:124`; README | Must match vLLM `--max-num-seqs`, for the slot-wait term | a |
| `…queueWaitKVCacheThreshold` | 0.95 | `plugin.go:129,157` | KV usage at or above which waiting requests are assumed to wait for KV | d |
| `…maxColdKVCacheUsage` | 0.85 | `plugin.go:135,158` | Non-sticky endpoints at or above this KV usage are not used when stickiness is given up | d |
| Completion-rate floor | 1/30 per s | `plugin.go:87` | Lower bound in the queue-wait estimate | a |
| In-flight completion windows | 30 s; 120 s fallback when fewer than 5 completions | `dataproducer/inflightload/completion_rate.go:26-33` | Rate used for the queue wait | f |
| `nohitlru.lruSize` | 1024 | `scorer/nohitlru/no_hit_lru.go:43` | Spreads cold prompts | e |
| `prefix-cache-aware-admitter` (`shedThreshold`, `minHitRatio` required; `minUncachedTokens` 0; `sheddablePriorityBelow` 0; `shedStatusCode` 429) | as listed | `admitter/prefixcacheaware/README.md` | When saturation ≥ T, admits a sheddable request only if it has a prefix hit ≥ H somewhere | h |

### 2.5 Predicted-latency stack (XGBoost latency predictor)

**`predicted-latency-producer` plugin** (`P/requesthandling/dataproducer/predictedlatency/plugin.go`):

| Parameter | Default | Defined at | What it does | Cat |
|---|---|---|---|---|
| `sloBufferFactor` | 1.0 | `plugin.go:240,271` | Multiplies the TPOT SLO in the TPOT comparison (only in streaming mode, `prediction.go:184-195`) | b |
| `streamingMode` | false | `plugin.go:244,273` | false: no TPOT model; "TTFT" is learned at end of stream, so it is end-to-end latency (README "Default Behavior"). true: separate TTFT and TPOT models | a |
| `contextTTL` | 5 min | `plugin.go:243,272` | Lifetime of per-request state | f |
| `predictInProduce` | true | `plugin.go:250,274` | Predict per endpoint during scheduling | a |
| `endpointRoleLabel` | "" | `plugin.go:245` | P/D roles; TPOT is ignored for prefill endpoints (`prediction.go:113-124`) | j |
| `useEncoderCacheFeatures` | false | `plugin.go:261` | Adds multimodal features | a |
| `samplingMean`, `maxDecodeTokenSamplesForPrediction` | 1000, 0 | `plugin.go:237-239,269-270` | Deprecated and ignored | — |
| Predictor features | KV %, input length, waiting queue, running count, generated tokens, prefix score, encoder sizes, pod type | `training.go:35-61` | Model inputs | a |

**Predictor client (EPP side)**, environment variables read by `latencypredictorclient/types.go:74-160`:

| Parameter | Go default | Helm default | What it does | Cat |
|---|---|---|---|---|
| `LATENCY_MAX_SAMPLE_SIZE` | 1000 | 10000 (`values.yaml:472`) | Training-sample buffer is downsampled to this size | a |
| `LATENCY_FLUSH_INTERVAL_SEC` | 1 s | — | How often training samples are sent | f |
| `LATENCY_METRICS_INTERVAL_SEC` | 60 s | — | How often the model snapshot is pulled | f |
| `LATENCY_HTTP_TIMEOUT_SEC` | 10 s | — | HTTP timeout | f |
| `LATENCY_MAX_BULK_SIZE` | 100 | — | Batch size | j |
| `LATENCY_COALESCE_WINDOW_MS` | 1 ms | 1 | Merges concurrent prediction calls | f |
| `LATENCY_MAX_COALESCED_ROWS` | 0 | — | Row cap per merged call | j |
| `LATENCY_MAX_CONCURRENT_DISPATCHES` | 36 | 36 | Concurrent prediction calls | j |
| `LATENCY_USE_NATIVE_XGBOOST` | true | — | Use native XGBoost trees | a |

Quantile: if the server does not report one, the client falls back to **0.9** (`latencypredictor_async.go:203-216`). Helm sets `LATENCY_OBJECTIVE_TYPE: "mean"` for both servers (`values.yaml:414,468`), so the chart default appears to predict the mean rather than a quantile. The server-side meaning is in the separate Python repo `llm-d-latency-predictor` [unverified].

**Training and prediction servers** (Helm ConfigMaps, Python code not in these clones) [config values verified; semantics unverified], `routerlib/values.yaml:405-468`:

| Parameter | Value | Cat |
|---|---|---|
| `LATENCY_RETRAINING_INTERVAL_SEC` | 10 | f |
| `LATENCY_MIN_SAMPLES_FOR_RETRAIN` | 100 | a |
| `LATENCY_MODEL_TYPE` | xgboost | a |
| `LATENCY_MAX_TRAINING_DATA_SIZE_PER_BUCKET` | 500 | a |
| `LATENCY_OBJECTIVE_TYPE` | mean | a |
| `MODEL_SYNC_INTERVAL_SEC` | 30 | f |
| `predictionServers.count` | 1 | j |

**`latency-scorer`** (`P/scheduling/scorer/latency/plugin.go`):

| Parameter | Default | Defined at | What it does | Cat |
|---|---|---|---|---|
| `ttftWeight` | 0.8 | `plugin.go:66,88` | Blends the normalized \|headroom\| of TTFT and TPOT; the pair is re-normalized, and if one dimension has the same value on every endpoint the other gets all the weight (`plugin.go:286-317`) | c |
| `tpotWeight` | 0.2 | `plugin.go:71,89` | As above | c |
| `headroomSelectionStrategy` | `least` | `plugin.go:75,90` | `least`: prefer endpoints closest to the SLO (bin packing); `most`: prefer the most headroom. For negative headroom it is always `least` | b |
| `compositeKVWeight` / `compositeQueueWeight` / `compositePrefixWeight` | 1 / 1 / 1 | `plugin.go:79-81,91-93` | Fallback scoring when no predictions exist | c |
| Score quantization | wMax 100, minWeight 0, eps 1e-9 | `plugin.go:40-42` | Score = int((1 − combined) × 100 + 1)/101 | j |

Logic built into the scorer (`plugin.go:209-276`), not configurable:
- If any endpoint has positive headroom, only positive-headroom endpoints are scored.
- Otherwise, if any endpoint has no dispatched requests, only those idle endpoints are scored.
- Otherwise endpoints are grouped by which SLO they violate, in the order TPOT-only, then TTFT-only, then both, and only the best non-empty group is scored.

**Filters, admitter and picker used with the predictor**:

| Parameter | Default | Defined at | What it does | Cat |
|---|---|---|---|---|
| `slo-headroom-tier-filter.epsilonExploreNeg` | 0.01 | `filter/sloheadroomtier/plugin.go:48,53-55,132` | When both tiers exist, keep the negative-headroom tier with probability 0.01, else the positive tier | g |
| `latency-slo-admitter` cold-endpoint threshold | KV < 0.02 | `admitter/latencyslo/plugin.go:140` (hard-coded) | An endpoint this empty counts as a reason to admit, because predictions are unreliable there | d |
| `weighted-random-picker` (Helm predictor profile) | T = 1.0, budget 0 | see 2.1 | — | g |

### 2.6 Other load scorers and admitters (not in the default profile)

| Parameter | Default | Defined at | Cat |
|---|---|---|---|
| `token-load-scorer.queueThresholdTokens` | 4,194,304 | `scorer/tokenload/token_load.go:35` | d |
| `load-aware-scorer.threshold` | 128 (score in [0, 0.5]) | `scorer/loadaware/load_aware.go:36` | d |
| `active-request-scorer.idleThreshold` / `maxBusyScore` | 0 / 1.0 | `scorer/activerequest/active_request.go:47,56` | d |
| `latency-observation-scorer.explorationRate` / `minInflightGap` / `roundTTFTStep` | 0.1 / 2.0 / 0 | `scorer/latencyobservation/plugin.go:46-48` | g/d |
| `inflight-load-producer.addEstimatedOutputTokens` | false; LONG 4096, SHORT 100, UNKNOWN 1000 (running average over about 100 requests) | `inflightload/token_estimator.go:46-57`; README | a |
| `probabilistic-admitter` | `queueDepthThreshold` 5, `kvCacheUtilThreshold` 0.8, `power` 5, `k` 300; p = min(sat^power × k, 1) | `admitter/probabilisticadmitter/plugin.go:40-43`; README | h |
| `prefix-based-pd-decider.nonCachedTokens` / `promptTokens` | 0 (disabled) / — | `profilehandler/disagg/prefix_based_pd_decider.go:46-51`; README:128 | d |
| `nixl-health-pd-decider` | 5 failed transfers / 1 min window / 30 s decline (max 5 min) | `nixl_health_pd_decider.go:44-47` | f |

### 2.7 Timing and flags

| Flag | Default | Defined at | What it does | Cat |
|---|---|---|---|---|
| `--refresh-metrics-interval` | 50 ms (also the minimum) | `server/options.go:58,213,292` | Base scrape tick; a source's `interval` is rounded to a multiple of it (`datalayer/source/metrics/README.md:38`) | f |
| `--metrics-staleness-threshold` | 2 s | `options.go:215,295` | Used by the metrics logger (`runserver.go:251`) and in a runner check (`cmd/epp/runner/runner.go:1414-1416`). It is not the detector's 200 ms | f |
| `--refresh-prometheus-metrics-interval` | 5 s | `options.go:214` | Prometheus flush | f |
| Helm `crossReplica.syncInterval` / `stateTTL` | 200 ms / 2 s | `routerlib/values.yaml:17-25` | Multi-replica EPP synchronization | f |

---

## 3. SLO support

**Summary.** llm-d supports **per-request, heterogeneous SLOs** carried in **HTTP headers**, but only when the predicted-latency plugins are enabled, which is opt-in. The default profile does not look at SLOs at all.

- **How the SLO is carried.**
  - `x-llm-d-slo-ttft-ms` and `x-llm-d-slo-tpot-ms` (old aliases `x-slo-ttft-ms` and `x-slo-tpot-ms`), parsed as float milliseconds (`LD/pkg/epp/metadata/consts.go:58-64`; `predictedlatency/plugin.go:499-513`).
  - There is no end-to-end SLO header. With the default `streamingMode: false`, the TTFT header is compared against a model trained on end-to-end latency (predictedlatency README, "Default Behavior").
- **Objectives CRD.** `InferenceObjective` (v1alpha2 and v1) carries **only an integer `priority`** plus pool references. It has no latency target (`LD/apix/v1alpha2/inferenceobjective_types.go:67-108`). Clients choose it with `x-llm-d-inference-objective`; with no objective the priority is 0 (`director.go:213-225`). "Sheddable" means priority < 0. `InferenceModel` with criticality no longer exists in this tree; only `InferenceObjective` and `InferenceModelRewrite` CRDs remain (`LD/config/crd/bases/`).
- **SLO metrics.**
  - TTFT: headroom = SLO − time already spent in the EPP − predicted TTFT (`prediction.go:178-179`).
  - TPOT (streaming mode only):
    ```go
    bufferedTPOT := avgTPOTSLO * SLOBufferFactor
    if podMinTPOTSLO > 0 { bufferedTPOT = min(bufferedTPOT, podMinTPOTSLO*SLOBufferFactor) }
    tpotOk = pred.TPOT < bufferedTPOT; headroom = bufferedTPOT - pred.TPOT
    ```
    (`prediction.go:184-195`). `podMinTPOTSLO` is the **tightest TPOT SLO among requests the EPP has dispatched to that endpoint and not yet completed**. It comes from a per-endpoint priority queue in which requests without an SLO (0) sort last (`running_request_tpot_slo_queue.go:92-99`; `plugin.go:516-524`; `requestcontrol_hooks.go:78`).
  - So a new request is accepted on an endpoint only if its predicted TPOT beats min(its own budget, the tightest budget of the requests already running there) × buffer. This is the same idea as the incumbent-budget gate in "Llumnix SLO" (`slot75inc`), except that the factor is `sloBufferFactor` (default 1.0) instead of 0.9. There is no corresponding term for incumbents' TTFT.
- **Routing differentiated by SLO.**
  - The routing produces SLO-specific scores, but it **does not split instances by SLO class.**
  - The `slo-headroom-tier-filter` keeps the endpoints where headroom ≥ 0 for both TTFT and TPOT (99%), or keeps the negative-headroom tier (1%).
  - The `latency-scorer` with `least` packs a request onto the endpoint whose headroom is **smallest but still positive**: "bin-packing to preserve capacity" / "preserve fully idle nodes" (`latency/plugin.go:345-347`).
  - There is no partition of instances by class; separation by SLO happens only indirectly, through each endpoint's `podMinTPOTSLO`.
- **When a request has no SLO.** Headroom = 0 − predicted, which is always negative. The tier filter has no effect, and the scorer reduces to "lowest predicted latency, idle endpoints first" (latency scorer README "No SLO behavior"; `plugin.go:62`).
- **Admission by SLO.** `latency-slo-admitter` applies only to sheddable requests (priority < 0) that carry an SLO header:
  ```go
  if request.Objectives.Priority >= 0 { return nil }
  ... hasSLO := ttftSLO > 0 || tpotSLO > 0; if !hasSLO { return nil }
  ... if !hasValid && !hasIdle && !hasCold { return ResourceExhausted (429, rejected-saturated) }
  ```
  (`admitter/latencyslo/plugin.go:111-170`). **Requests with priority ≥ 0 are never rejected because of an SLO.**
- **Admission by priority.**
  - Legacy path: reject sheddable requests when saturation ≥ 1.0.
  - Flow control: strict priority bands. `priority-holdback` gives lower priorities a lower dispatch ceiling, and requests are shed by TTL or queue caps.
  - `slo-deadline-ordering-policy` orders requests by receive time + TTFT SLO inside a flow.
- **Default profile.** It does not look at SLOs (queue, KV and prefix scorers plus the utilization filter).

## 4. Parameters a user would most likely have to tune per workload

1. **Scorer weights** (queue 2, kv 2, prefix 3). The defaults are fixed numbers in code, and I found no tuning guidance for them in the repo.
2. **Utilization-detector thresholds** (`queueDepthThreshold` 5, `kvCacheUtilThreshold` 0.8, `headroom` 0, staleness 200 ms). These are active by default even without flow control, as a filter. The probabilistic-admitter README calls the defaults suited to "typical vLLM deployments; adjust if your model has unusually deep prefill queues or low KV headroom." The flow-control README says to keep the scrape interval comfortably inside the staleness threshold.
3. **`prefix-cache-affinity-filter`**: `affinityThreshold`, `maxTTFTPenaltyMs` and especially `peakPrefillThroughput`, which the README says is calibrated for one setup: "retune it for a different deployment, or set `ttftSource` to `latencyPredictor`." Also `maxNumSeqs`, which must match vLLM.
4. **`prefix-cache-scorer.matchLengthScaleTokens`**: "set it to the P95 prompt length" (README).
5. **Predicted latency**:
   - `streamingMode`: it must be true for separate TTFT and TPOT models.
   - `sloBufferFactor`.
   - `ttftWeight`/`tpotWeight` ("Set [tpotWeight] to 0 for non-streaming").
   - `headroomSelectionStrategy`.
   - `epsilonExploreNeg`.
   - Retraining and sample-size environment variables.
6. **Flow control**:
   - `defaultRequestTTL`: "size it to the time-to-first-token budget you are willing to spend waiting".
   - Band and per-flow `maxRequests`/`maxBytes`, which the README calls "the shedding knobs".
   - `priority-holdback` `minCeiling`: required; "there is no universally correct default".
   - `concurrency-detector` `maxConcurrency`/`maxTokenConcurrency`: these have to be divided by the replica count to get a fixed share per replica.
7. **`probabilistic-admitter`** `power`/`k`: 100% shed at saturation = (1/k)^(1/power); the README gives a tuning table.

## Caveats
- I have **not** read the Python latency predictor (`llm-d-latency-predictor`). Its retraining, bucketing and quantile semantics come only from Helm values and the Go client.
- Parameters marked "README" in the tables come from in-repo plugin documentation. I spot-checked most defaults against code, and the code agreed in every case I checked.
- Burst-drain constants and the guide and blog links (optimized-baseline, "Sticky Until Saturated") are [doc-only, not fetched].
