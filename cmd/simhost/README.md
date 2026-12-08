# simhost: the real scheduling policies under simulated time

`simhost` runs one of this repository's scheduling policies -- FluidServe,
PolyServe, Llumnix (`--scheduling-policy load-balance`) or Llumnix SLO
(`--scheduling-policy slo`), or any other full-mode policy the scheduler binary
accepts -- as the same Go object the deployed scheduler builds, and lets a
discrete-event simulator (the BLIS fork in `/home/nxclab/blis`) drive it. The
simulator owns the engines, the clock and the workload; `simhost` owns the
routing and admission decision. They talk over stdin/stdout, one JSON object per
line in each direction, one reply per message, in order.

The scheduling code is not copied or re-implemented. What changed in the
scheduler packages so that it can run here is listed under "What was changed in
the scheduler", and none of it changes production behaviour.

## Build and run

```bash
export PATH=/home/nxclab/tools/go/bin:$PATH GOPROXY="https://proxy.golang.org,direct" GOFLAGS=-mod=mod
export TMPDIR=/home/nxclab/tools/gotmp GOTMPDIR=/home/nxclab/tools/gotmp
go build -buildvcs=false -o /home/nxclab/tools/staging/simhost ./cmd/simhost   # never into bin/

# FluidServe v0.61 on the 70B profile tables:
/home/nxclab/tools/staging/simhost @cmd/simhost/testdata/fluidserve_v061.args \
    --sim-profiling-dir deploy/profiling/llama31-70b-b200-tp2 < events.jsonl > replies.jsonl
```

The build needs the generated `pkg/cms/cms.pb.go` (gitignored; `make` or a copy
from the main checkout). It does not need the gateway's sglang bindings.

Flags:

| flag | meaning |
|---|---|
| every scheduler flag | Parsed by the same `SchedulerConfig.AddFlags` and `--extra-args` handling as `cmd/scheduler`, so the deployed command line means the same thing here. `--enable-full-mode-scheduling=true` is required (lite mode reads per-request state reported by the gateway, which is not modelled). `--enable-cache-aware-scheduling` is refused (it queries an external KV metadata service; the paper's arms leave it off). |
| `@file` | Replaced by the flags written in `file` (whitespace-separated, `#` lines ignored). `testdata/*.args` hold the arms: `fluidserve_v061`, `polyserve`, `slo`, `load_balance`, and the v0.7-alpha arms `fluidserve_v07a` (trajectory judgments deciding, `--fluidserve-trajectory=true`) and `fluidserve_v07a_shadow` (v0.62 deciding, trajectory recorded, `--fluidserve-traj-shadow=true`), and the same two with `--fluidserve-progress-source report` (`fluidserve_v07a_report`, `fluidserve_v07a_shadow_report`; research ticket C4). |
| `--sim-profiling-dir DIR` | Profile paths that start with `/profiling/` (the deployed mount) are read from `DIR` instead. The tables are in `deploy/profiling/<model>/`, e.g. `llama31-70b-b200-tp2` and `llama31-8b-b200-tp1`. |
| `--sim-seed N` (1) | Seed for the order in which Llumnix's selectors visit instances and for their top-K pick. See "Determinism". |
| `--sim-epoch-ms` (1.7e12) | Added to every simulated time before the policy sees it. Several places in the decision code use 0 as "not set yet" (a request's arrival time, the start of its decode, the last garbage collection), so a simulation starting at t=0 must not be handed 0 as a real time. The simulator never sees the epoch: all times in the protocol are simulated milliseconds. |
| `--sim-pull-phase-ms` (0) | CMS status pulls happen at `phase + k * --cms-pull-status-interval-ms`. |
| `--sim-log` (false) | Keep the scheduler's klog output on stderr. Off by default because some policies write an info line on every decision. |

Which flags each arm ran with is set by `ms_dev/scripts/set_scheduler_profiling.py`
(the arm definitions); `testdata/fluidserve_v061.args` is the flag set of the
v0.61 (EXP-177 candidate D3) 70B runs of 2026-11-24. The PolyServe arm's
`PS_*` switches (admission binds, lazy promotion, partition, KV admission) are
**not** in `testdata/polyserve.args`; pass the ones the run being simulated had.

## Protocol

Every message carries `t_ms`, the simulated time in milliseconds. Time must not
go backwards between messages (the reply is an error if it does). Before the
message is applied, the host runs every CMS status pull that falls at or before
`t_ms` (see "CMS refresh"). Replies to everything except `schedule` are
`{"ok":true}` or `{"ok":false,"error":"..."}`.

### `instances`

```json
{"op":"instances","t_ms":0,"instances":[
  {"id":"i0","metadata":{"max_num_batched_tokens":8192,"block_size":16,"tensor_parallel_size":2}},
  {"id":"i1","metadata":{"max_num_batched_tokens":8192,"block_size":16,"tensor_parallel_size":2}}]}
```

Replaces the whole instance set. `metadata` is `cms.proto` `InstanceMetadata`
in protobuf JSON (snake_case or lowerCamel names). Defaults: `instance_id` = `id`,
`instance_type` = `neutral`, `ip` = `id`, `api_server_port` = 8000,
`data_parallel_size` = 1, `unit_id` = `id`. Every instance must end up with its
own `ip:api_server_port`, because the policy's answer is an endpoint and the
host maps it back to an id. The only metadata field the decision path reads is
`max_num_batched_tokens` (FluidServe's prefill chunk, PolyServe's and the slo
policy's TTFT predictor); the deployed engines report 8192.

The CMS metadata refresh runs immediately on this message rather than at the
deployed 10 s cadence (`--cms-pull-metadata-interval-ms`, default 10000). A new
instance is still invisible to the policy until the first status pull after its
first status.

### `status`

```json
{"op":"status","t_ms":1050,"id":"i0","status":{
  "step_id":2140,"num_total_gpu_tokens":391680,"num_used_gpu_tokens":120448,
  "num_running_requests":12,"num_waiting_requests":1,
  "scheduler_running_to_decode_requests_num":11,"scheduler_running_to_decode_tokens_num":118000,
  "num_uncomputed_tokens_all_waiting_prefills":3000,"num_uncomputed_tokens_scheduler_running_prefills":2048,
  "waiting_requests":["r17"],"recent_waiting_requests":["r16","r17"],"step_duration":31.5}}
```

What the engine's status writer (llumlet) would write to the CMS store at
`t_ms`. It overwrites the previous status of that instance and becomes visible
to the policy at the next pull. `status` is `cms.proto` `InstanceStatus` in
protobuf JSON; unknown field names are an error. Defaults for fields left out:
`instance_id` = `id`; `schedulable` = true; `timestamp_ms` = `t_ms`; `update_id` =
one more than the last one written for this instance. `timestamp_ms` is in
simulated ms like `t_ms`.

How the CMS client merges a pulled status (pkg/cms/cms_read_client.go:600-620):
a status whose `timestamp_ms` is not newer than the stored one is ignored; if
`timestamp_ms` is newer but `update_id` is not, only `timestamp_ms` and
`schedulable` are copied; otherwise the stored status is replaced and the local
account (below) is updated. So `timestamp_ms` must increase on every write, and
`update_id` must increase whenever the content changes (the default does this).

Fields the decision path reads, by policy (all others may be left at zero):

| field | read by |
|---|---|
| `timestamp_ms` | staleness filter, all policies (instance dropped when `(now - timestamp_ms)/1000 > --instance-staleness-seconds`, default 60, integer division; pkg/scheduler/policy/filters.go:237-251); slo / PolyServe predicted TTFT (time since the status; metrics.go:485); FluidServe |
| `schedulable` | schedulability filter, all policies |
| `update_id` | CMS merge rule above |
| `step_id` | FluidServe: the engine's monotonic step counter, used as per-request progress (tokens produced = steps since the request entered decode) and to detect a new status; a decrease is read as an engine restart that clears the instance's records |
| `waiting_requests` | FluidServe with `--exact-progress` (which requests are still queued in the engine, so their steps are not counted as progress); CMS local account (below) |
| `recent_waiting_requests` | CMS local account: a placed request is taken off the in-flight account when its id first appears here |
| `num_total_gpu_tokens`, `num_used_gpu_tokens` | FluidServe (KV capacity and occupancy), PolyServe (`num_total_gpu_tokens`), Llumnix KV usage metrics |
| `scheduler_running_to_decode_requests_num`, `scheduler_waiting_to_decode_requests_num`, `hybrid_scheduler_waiting_to_decode_requests_num`, `num_loading_requests` | decode batch size: FluidServe, PolyServe and slo TTFT/TPOT predictors, Llumnix |
| `scheduler_running_to_decode_tokens_num`, `scheduler_waiting_to_decode_tokens_num`, `hybrid_scheduler_waiting_to_decode_tokens_num`, `num_tokens_loading_requests` | decode KV tokens: same consumers |
| `num_uncomputed_tokens_all_waiting_prefills`, `num_uncomputed_tokens_scheduler_running_prefills` | queued prefill work: FluidServe, PolyServe/slo predicted TTFT, Llumnix `all_prefills_tokens_num` (the default `--dispatch-neutral-load-metric`) |
| `num_unallocated_tokens_scheduler_running_prefills`, `num_unallocated_tokens_hybrid_scheduler_waiting_decodes` | Llumnix projected KV usage |
| `num_waiting_requests`, `num_running_requests` | Llumnix request-count metrics |
| `profiling_id`, `step_duration`, `num_scheduled_prefill_tokens` | only `--enable-predictor-enhanced-scheduling` (off in every arm) |

Request ids in `waiting_requests` / `recent_waiting_requests` may carry the
engine's `cmpl-` / `chatcmpl-` prefix and `-<n>` / `+<suffix>` tails; both
readers strip them (pkg/cms/instance_status_local_account.go:307,
pkg/scheduler/policy/fluidserve_registry.go:395). Plain gateway ids are simplest.

The CMS **local account** (`--enable-instance-status-local-account`, default
true, so on in every arm): when the policy places a request, the CMS client adds
it to the instance's in-flight counters (`NumInflightDispatch*`), which Llumnix's
and the slo policy's metrics add to the reported status. The entry leaves the
counters when the id first appears in `recent_waiting_requests`, and is dropped
when it is no longer in `waiting_requests`; an entry never seen in a status is
dropped after `--request-local-account-staleness-seconds` (default 10). A
simulator that never reports `recent_waiting_requests` therefore makes every
placement count as in-flight for 10 s.

### `schedule`

```json
{"op":"schedule","t_ms":1200,"request":{"id":"r18","prompt_token_ids":[128000,882,...],
  "ttft_slo_ms":5000,"tpot_slo_ms":50}}
```
→ `{"decision":"route","instance":"i1"}` | `{"decision":"wait","instance":"","reason":"..."}` |
`{"decision":"reject","instance":"","reason":"..."}` | `{"decision":"error","instance":"","reason":"..."}`

`request` is `types.SchedulingRequest` in its JSON form (pkg/types/scheduling_request.go:41).
The host fills what the gateway fills for co-located scheduling and the
simulator does not have to: `scheduling_mode` = `neutral`, `scheduling_stage` =
`prefill`, `prompt_num_tokens` = `len(prompt_token_ids)`, `gateway_id` = `simhost`.
Optional: `predicted_output_tokens` (only read with `--fluidserve-oracle-length`).

The call is the scheduler service's `/schedule` handler
(pkg/scheduler/service/scheduler_service.go:148) with the outcome classified the
way the gateway classifies the HTTP reply:

| decision | scheduler side | gateway does |
|---|---|---|
| `route` | 200 with a result | forwards to that instance |
| `wait` | 429 `no available endpoint` (`ErrorNoAvailableEndpoint`, or an empty result) | holds the request and asks again (below) |
| `reject` | 429 whose body contains `admission rejected` (`ErrorAdmissionRejected`): the policy implements `admissionRejecter` and says it decided not to serve this request (pkg/scheduler/policy/scheduling_policy.go:300-306) | returns 503 to the client at once, no retry (pkg/gateway/load-balancer/scheduler_client.go:193-194, 234-236) |
| `error` | any other error, e.g. `ErrorCmsNotAvailable` before the CMS client is alive (scheduling_policy.go:238); the service answers 400 | falls back to its local round-robin without any admission decision (scheduler_client.go:259-262 → `ErrorSchedulerNotReady`, load-balancer/composite_balancer.go:125) |

Before the first status pull after the instances exist, the policy has no
instance views and every call is `wait`.

### `complete` and `release`

```json
{"op":"complete","t_ms":9000,"id":"r18"}
{"op":"release","t_ms":9000,"id":"r18"}
```

`complete` is the `/complete` handler: `policy.CompleteRequest(id)`, which is
`policy.Residency().Complete(id)` plus dropping the request's progress record
(see `progress`). It feeds the residency record that FluidServe
(`--exact-residency`) and the slo policy (`--slo-incumbent-tpot-gate`) read; for
every other policy it changes nothing, so it is safe to send for every arm.
`release` is the `/release` handler in full mode: it removes the request from
the CMS local account (scheduler_service.go:259).

### `progress`

```json
{"op":"progress","t_ms":1250,"reports":[{"id":"r18","first_token_ms":1243,"tokens":1},
                                        {"id":"r12","first_token_ms":610,"tokens":37}]}
```

The scheduler's `/progress` handler (research ticket C4, 2026-12-08):
`policy.ApplyProgress` with the reports as one `types.ProgressNotice`. Each
report is what the gateway (`--notify-progress`) observed on the response it
relays: `first_token_ms` is when the first output token passed through (0 = not
yet), `tokens` the cumulative output tokens relayed so far. `first_token_ms` is
in simulated ms like `t_ms`; the host adds `--sim-epoch-ms` (the gateway sends
Unix ms, which the policy compares with its own clock). A report with no `id` or
a negative field is an error. The policy keeps, per request, the first non-zero
first-token time, the largest count and the time the count arrived; a report for
a request whose `complete` has already arrived is dropped, and `complete` drops
the record. Only FluidServe's v0.7-alpha trajectory reads the record for
decisions, and only with `--fluidserve-progress-source=report`; with `estimate`
(the default) the reports feed the estimate-versus-report metrics
(`scheduler_fluidserve_traj_progress_*`, `scheduler_fluidserve_progress_first_token_*`)
and change no decision. Every other policy ignores them.

The gateway sends a request's report at once when its first token passes, then
batches every `--progress-report-interval` (100 ms) the requests whose count
changed, and nothing after the response ends. A simulator reproducing it sends
the first-token report when the client receives the first token (BLIS: the end
of the step that sampled it plus the output-token processing time, the instant
BLIS stamps as the first-token time), and the batches at its own report
interval, counting only the tokens the client has received by the batch instant
(BLIS: `BLIS_POLICY_PROGRESS=1`, `BLIS_POLICY_PROGRESS_MS`).

Under `--fluidserve-progress-source=report` a report newer than the instance's
engine status overrides the status's view of that request: a request the status
lists as waiting, in the running list without output, or not yet (in flight) is
put in the decode batch once its first token is reported after the status time,
and its stale prompt is taken out of the status's queued-prefill figures. The
trajectory is rebuilt whenever a report changes the tracker. Both are in
`fluidserve_trajectory.go` (`trajReportedPlacement`, `trajBaseOf`).

### `tick`

`{"op":"tick","t_ms":T}` only advances time (running the CMS pulls on the way).
No policy has periodic work of its own in simulation: PolyServe's repartition and
FluidServe's estimators run inside the scheduling call, and FluidServe's 5 s
telemetry loop is off. A simulator that has no other message to send for a long
stretch does not need to tick; the pulls between two messages are run when the
next message arrives.

## CMS refresh

Deployed, the scheduler's CMS client reads every instance status from Redis on
a goroutine every `--cms-pull-status-interval-ms` (500 in every arm; upstream
default 50; the sleep is the interval minus the time the refresh took,
cms_read_client.go:324-345) and the metadata every
`--cms-pull-metadata-interval-ms` (default 10000). The engines write their
status independently. The policy therefore decides on the last status each
engine wrote before the last pull, which is up to one pull interval plus the
engine's own write interval old.

`simhost` keeps that. Statuses are written to an in-memory store as they arrive,
and the real refresh code (`refreshInstanceStatus`) runs at the simulated
instants `phase + k*interval`. A pull at instant `p` is run before any message
stamped `p` or later is applied, so it sees exactly the statuses stamped
strictly before `p`.

## Gateway behaviour the simulator has to reproduce

All of this is in the gateway, not in `simhost`; the simulator implements it
around the `schedule` call. File references are to this repository.

**What the gateway sends** (`createSchedulingRequest`, pkg/gateway/load-balancer/scheduler_client.go:75-126):

- `id` = the client's `x-request-id` header, or a generated UUID written back
  into the header (pkg/types/request.go:379-385). The **same id is sent on every
  retry** of a held request; FluidServe relies on this (the first call is the
  arrival, later calls measure how long the request has waited,
  fluidserve_registry.go:504).
- `prompt_num_tokens` = the number of prompt token ids from the gateway's own
  tokenizer (chat template applied for chat requests); `prompt_token_ids` is
  sent because `--forward-tokens` defaults to true (cmd/gateway/app/options/config.go:82).
  FluidServe's prefix index (`--fluidserve-prefix-aware=true`) hashes these ids,
  so the simulator must send real (or consistently synthetic) token ids, with
  shared prefixes where the workload shares them.
- `ttft_slo_ms`, `tpot_slo_ms` = `DecodePackedSlo(priority)` of a
  `/v1/completions` request: the client packs `ttft_ms*1000 + tpot_ms` into the
  OpenAI `priority` field (pkg/types/scheduling_request.go:99). Chat requests
  carry no SLO (the chat-to-completion conversion does not copy `priority`).
  The tier key is `tpot_slo_ms`: 50 = chat, 100 = deep research, 25 = swe (whose
  real per-token budget, 75 ms, is given policy-side by
  `--fluidserve-class-budgets 25:decode:75`).
- `predicted_output_tokens` only from a `user="len:<n>"` hint (EXP-64 arms).

**Hold and retry** (`Get`, scheduler_client.go:205-264): on `wait` the gateway
sleeps `--wait-scheduling-retry-interval` and asks again with the same id; a
fixed cadence, no backoff, no retry count. Before each sleep it checks
`time.Since(start) > --wait-scheduling-timeout`; when that is true it gives up
and returns 503 `no available inference worker` to the client. The check runs
only after a `wait`, so the total hold can exceed the timeout by up to one
interval plus one call. Values per arm (ms_dev/scripts/set_scheduler_profiling.py:500-542):

| arm | retry interval | timeout |
|---|---|---|
| FluidServe | 500 ms | 35000 ms |
| every other arm (upstream defaults) | 1000 ms | 5000 ms |

FluidServe's interval equals the CMS pull interval on purpose: re-deciding
faster than the state it reads changes cannot reach a different answer.

A held request occupies one of the gateway's queue workers; the driver sets
`--wait-queue-threads 4096 --max-queue-size 16384` for every arm, so the pool
does not limit the hold in the measured runs and the simulator need not model it.

**Forwarding and release.** In full mode the gateway calls `/release` only when
forwarding the request to the engine fails (gateway_service.go:942-946), and
re-schedules after a failed forward only with `--retry-max-count` > 0 (default
0, cmd/config/config.go:128). A simulator without forwarding failures never
needs `release`.

**Completion.** With `--notify-completion` (set for FluidServe runs, which use
`--exact-residency`; harmless for the others) the gateway sends `/complete`
with `{id, gateway_id}` when the response ends -- normal end of stream, a
forwarding error or a client disconnect (OnPostRequest, gateway_service.go:950-955).
It is sent from a goroutine, so it reaches the scheduler a few milliseconds after
the last token. It is **not** sent for a request that was rejected or timed out
at scheduling. The simulator should send `complete` at the request's last token.

## Determinism

With the same input and the same `--sim-seed`, the replies are identical
(`TestScenarioProducesDeterministicDecisions` runs every arm twice; 25
repetitions of all four arms agreed). Three things had to be fixed for that:

1. **Time.** Every time read that can change a decision goes through
   `pkg/clock`, which `simhost` sets to the simulated time.
2. **Go map iteration order**, which the runtime randomises on every loop.
   PolyServe and FluidServe's final ranking already break ties by instance id.
   Llumnix's selectors (`load-balance`, `slo`) pick the first instance with the
   best metric in map order, i.e. ties go to a random instance, and the top-K
   pick uses the global `math/rand`. With a seed set, those loops visit
   instances in a seeded random permutation instead -- ties are still broken at
   random, but reproducibly. FluidServe has three loops whose result depends on
   the visiting order: the per-instance capacity correction is updated
   instance by instance (fluidserve.go:686), the placement-delay average takes
   one sample per request record (fluidserve_registry.go:628), and the KV and
   GPU-time shortage sums of `--fluidserve-kv-price dual` are floating-point
   sums over a map (fluidserve_price.go:354, 368); these visit in sorted order in
   simulation. Before this, one FluidServe run in three diverged within 8 s of
   simulated time (a request answered `wait` in one run and `reject` in the
   other).
3. **Process-wide state.** The residency record is a package-level singleton;
   `newHost` clears it. The profile tables are loaded once per process
   (`sync.Once`), so one `simhost` process runs one model's tables.

What is **not** made deterministic, and why it is believed not to matter:
other floating-point sums over maps inside FluidServe's per-instance projection
(sums over an instance's resident requests, in the order the registry returns
them, which is now fixed; and fleet-level sums over instances, whose order is
not). These can differ in the last bits between two processes; a decision would
change only if a quantity sat exactly on a threshold. The determinism test did
not observe it. `fixedPreferenceSelector` (the `flood` policy, not an arm) still
uses map order.

## What was changed in the scheduler

All of it is inert unless `simhost` (or a test) calls the hooks; `go test
./pkg/scheduler/...` gives the same 308 passing policy tests before and after.

- `pkg/clock`: `Now()` / `NowMillis()` / `Set(f)`; `time.Now` unless set.
  Routed through it: the staleness filter (filters.go:240-248), FluidServe's
  `nowMillis` (fluidserve_registry.go:1084: arrival table, dispatch records,
  decode start, placement delay, shed table), residency `Place`/`Complete`
  (residency.go:83,107), PolyServe's repartition/idle-pool/wait-log time
  (scheduling_policy_registry.go:525), the slo policy's predicted-TTFT elapsed
  time (metrics.go:485), the predictor-enhanced prefill estimate
  (predict_utils.go:23), the vllm-cache baseline (vllmcache.go:137,151,265,406),
  the FluidServe debug snapshot time (fluidserve_debug.go:36), and the CMS local
  account's schedule time and staleness (pkg/cms/instance_status_local_account.go:84,211).
  Left on `time.Now`: latency histograms and log timings in `Schedule`
  (scheduling_policy.go:228-292) and in the cache-aware prefix lookup
  (prefix_cache_utils.go), the CMS refresh loops (not started in simulation),
  the rescheduling ticker (no rescheduler is built), and the lite-mode LRS
  client (not used in full mode).
- `policy.SetClock`, `policy.DisableBackgroundLoops` (FluidServe's 5 s
  `reportLoop`, telemetry only), `policy.SetDeterministicOrder`,
  `policy.ResetForSimulation`, `policy.NewSchedulingPolicyWithCMS` (the same
  `DispatchPolicy` with an injected CMS client instead of the process-wide Redis
  one), `DispatchPolicy.SelectedInstanceIDs` -- pkg/scheduler/policy/simulation.go.
- `cms.NewCMSReadClientManual` builds the same CMS client without its two
  refresh goroutines; `RefreshMetadataOnce` / `RefreshStatusOnce` run one
  iteration of each. The store is an in-memory `redis.RedisClient`
  (cmd/simhost/memstore.go) holding the same protobuf bytes the engines write.
