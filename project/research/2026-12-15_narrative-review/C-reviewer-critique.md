# Review of the planned FluidServe narrative (PPT and ATC '27 revision), as of v0.7-alpha-6

## What I read

- Surveys: `project/research/2026-12-14_baseline-hyperparameters/reports/` (FluidServe, LightLLM §6–§9, Llumnix/PolyServe/LMetric, llm-d, Dynamo, vLLM router).
- Design and state: `project/versions/fluidserve-v0.7-alpha.md`; tickets D1, D2, D3, C6, C13, C17, C20, C21, C22, C23, Q1, Q2, Q4, Q5 in `project/issues/`; the "지금 상태" section of `project/revision.md`; `project/guide/fluidserve-version-changes.html`; `project/evidence.md` §4.12–4.13, §10, §11, §13 and §18; the records `EXP-181`, `EXP-182`, `SIM-09` and `SIM-16`.

I changed nothing. The numbers below are copied from those files. Every run count is stated, because several key comparisons rest on one run per arm.

## Three facts that should shape the story

1. **v0.7-alpha-6 has not yet beaten v0.62 anywhere.**
   - **70B mixed hour trace, one run per arm** (EXP-181 run 1 vs EXP-182 run 1):

     | Metric | v0.62 | v0.7-alpha-6 |
     |---|---|---|
     | All arrivals | 84.80 | 86.29 |
     | Admitted | 99.98 | 99.47 |
     | Chat admitted | 99.99 | 99.27 |
     | Deepresearch all arrivals | 52.25 | 61.14 |

     Only deepresearch all-arrivals passes the threshold. The chat-admitted drop is just under the 1-point floor.
   - **8B standard budget, one run:** v0.7-alpha-6 scores 78.80 on all arrivals.
     - v0.61 measured 88.83 / 89.53.
     - PolyServe measured 77.95 (two runs).
     - v0.62 with usage-threshold judgment 5 turned off scored 74.92 in the simulator (SIM-09).
     - So on 8B, v0.7-alpha-6 sits at PolyServe's level. It is also near "v0.62 without the judgment that rejects requests by resource cost" (Q4).
   - **Decision cost is unresolved on 8B** (EXP-182 run 2): mean scheduling time is 304.7 ms against the pre-registered 50 ms limit. Under heavy rejection the gateway re-asks 4–5 times per arrival.

2. **In slack-now, the per-token condition is still bound by the tightest resident's budget.**
   - Required pace for a resident: p_x = TBT_x + min(s_x − D_x(q), 0)/R_x. Whenever the resident's slack covers the prefill delay, p_x = TBT_x. Condition 2 is f_now ≤ p_x (`reports/fluidserve-v0.7-alpha-6.md` §2.2).
   - So a chat resident on an instance caps every step there at 50 ms. This is the same structural rule as llm-d's `podMinTPOTSLO` and the Llumnix SLO incumbent gate. The differences are that FluidServe uses factor 1.0, excludes residents that can no longer be helped, and spends slack only on prefill interference.
   - Consequence: admission does not neutralize SLO heterogeneity. Only routing can, by keeping tight requests off loose instances. The current routing does not separate classes (C20).

3. **Past-Future (ASPLOS '25) has already published the memory idea.** Its idea: admit only if the future KV peak, predicted from a progress-conditioned output-length distribution, fits (`lightllm.md` §6 rows 1–3, §7 point 1). FluidServe's memory novelty is at most three things: per-class distributions, physical KV with prefix sharing and chunk timing, and use as one feasibility test inside cluster routing.

## A. Claim by claim

### Claim 1: existing systems over-reject or over-admit

**Strongest defensible version.** Each existing admission test leaves out at least one quantity that decides whether admitted requests keep their deadlines:
- prefill interference: decode-only step profiles in PolyServe and Llumnix SLO predict 0.46–0.77 of the measured step time (EXP-169 ①);
- KV growth after admission: Llumnix SLO does not check KV, and PolyServe's logical-token projection stops at 30–60 % physical KV (EXP-169 ②);
- the tightest co-located budget (EXP-169 ③).

So the sign of the error depends on the workload, and **the same policy over-admits on one trace and over-rejects on another.** PolyServe is the clean example:
- On the mixed trace it over-admits. Chat admitted is about 55 %, and admitted chat requests fail the mean token-interval budget (EXP-168).
- On swe-only and deepresearch-only traces it over-rejects. It refuses at 44–71 % engine KV, with 89–100 % of refusals from the memory test (EXP-165).

llm-d does both at once on deepresearch-only: it has the highest rejection rate (82.6 %) and also 3,700–4,200 preemptions. Past-Future's own Table 1 shows the same trade-off along its reserve setting.

**What a reviewer attacks.**
- "Over-reject" needs a reference point: how do you know a rejected request could have been served? Existing support: the EXP-158 shadow evidence (most rejected requests had an admissible moment) and the offline Little's-law bounds in §13.4 (8B standard 90–94). These need to be in the paper.
- Baseline fidelity:
  - PolyServe is this project's port; no public code was found.
  - All Llumnix SLO rejections are the gateway's 5 s timeout.
  - PolyServe's KV projection is a structural choice the user kept for fidelity.
  A reviewer can call these port artefacts.

**Evidence still needed.**
- A per-policy table that names which quantity is missing and which sign of error follows, on at least two traces.
- A counterfactual reference for over-rejection: oracle-length run, shadow judgment, or the offline bound.

**Does v0.7-alpha-6 deliver?** Partly.
- On 70B it fixes the over-admit side: admitted 99.47, preemption 76.
- On 8B it over-admits on memory. C6: the memory judgment compares the peak of the expected KV, which is at most the expected peak, with no reserve. SIM-14 saw 96–100 % KV and more preemption than v0.62.
- **Verdict: the wording is fine; new results are needed** (the reference point, and 8B).

### Claim 2: the root cause is workload heterogeneity

See section B. In short: as stated, it is too broad. A reviewer will point to EXP-165:
- Baselines also fail on single-class traces. Llumnix SLO admitted 4.8 on swe-only and 0.95 on deepresearch-only; PolyServe admitted 29.1 on chat ×2.5.
- Those failures come from incomplete predictors, not from class mixing.

Reword it as "variance in per-request demand (prompt and output length) and in deadline tightness, within and across classes." Then show which failures appear only when classes mix.

**Verdict: needs rewording and two measurements.**

### Claim 3: existing systems need tuning, with no single best setting

**Strongest version.** Existing admission tests turn prediction error into a fixed margin or threshold. The error depends on class and mix, so the best margin moves with the mix. The surveys document the knobs:
- Llumnix: dispatch threshold 0.85 compiled vs 0.9 in the example; upstream docs say these "require manual tuning".
- llm-d: scorer weights 2/2/3; KV 0.8 and queue-5 saturation filter on by default; `sloBufferFactor`; p90 vs p50 predictor.
- Dynamo: `overlap_score_credit`, the "primary knob".
- vLLM production stack: `loadaware-beta`.
- PolyServe: per-tier length table; τ tuned to 20 ms by the LMetric authors.

**The strongest evidence is measured here, on our own systems:**
- **llm-d p90 vs p50.**
  - Mixed trace: p50 gains +6.3 all arrivals but loses −4.6 admitted (EXP-167).
  - swe-only: admitted falls from 93.6 to 67.6 with p50.
  - No setting wins on every metric and trace.
- **FluidServe's own gate 0.9 vs 1.0.**
  - swe-only: admitted 99.98 → 97.68 at 1.0 (EXP-164).
  - Mixed: 1.0 gains on all arrivals (EXP-161).
- **Horizon h** (EXP-148): h25/50 gave +5.7 to +6.6 on all arrivals; h200 dropped deepresearch admitted to 73.
- **Usage thresholds** (§13.4): the resource that needs a threshold differs by condition.
  - 8B standard: the KV-side threshold matters (variant A ≫ variant T).
  - 8B half budget: the GPU-time side matters (T ≈ D3).
  - 70B: KV is not binding (mean KV use 0.40).

**What a reviewer attacks.**
- "FluidServe is not tuning-free either." Section 2 of the FluidServe survey is an inventory of constants:
  - trajectory grid 256/16 (C23, unapproved, untested on full runs);
  - `trajMaxSteps` 65,536 and hidden-chunk bound 2;
  - z = 1.65 and the 300 ms fallback reused in the first-token judgment;
  - corr α = 0.002 with bounds [0.5, 3], **calibrated against v0.62's h = 100 prediction, so h still enters every step time**;
  - per-workload offline survival profiles with no online update;
  - the whole hold/reject path on v0.62 estimates (C17: h, harm cap 10, memory safety 0.95).
- Fixing C6 will add a quantile or reserve, which is one more parameter.
- Past-Future's §5.3 already argues "cannot achieve the effect of Past-Future by parameter tuning" against watermark and overcommit knobs.

**Does v0.7-alpha-6 deliver?** No, not yet.
- Defensible today: "no workload-specific weights or thresholds in the admission and routing judgments; the remaining constants are estimator and numerical settings."
- That still needs sensitivity sweeps (grid, z, corr α, status interval, profile drift) and C17 closed.
- The "over-provision because overload is costly" sub-claim is supported: PolyServe runs at KV 0.42–0.50 with zero preemptions.
- The "some see only KV, some only batch" sub-claim is supported by the survey and §13.4.

**Verdict: needs new results** (sensitivity and C17), **and a rewording** from "no tuning" to "no per-workload knobs, constants checked for sensitivity".

### Claim 4: how to treat SLO-unaware balancers (LMetric, vLLM router)

- They do not claim admission, so scoring them on SLO attainment under overload looks like a strawman. With no admission, queueing breaks TTFT by construction.
- Their real admission comes from load thresholds:
  - llm-d's default utilization filter;
  - Dynamo's busy thresholds, all off by default;
  - vLLM router's max-concurrent limit.
- Put them under claim 3 ("threshold admission"), not claim 1.

**Recommended treatment.**
- (a) Use them as **routing-only baselines behind a common admission layer**, for example FluidServe's admission plus LMetric's P-token × BS, or plus least-load. This is the experiment claim 5 needs.
- (b) Cite LMetric's argument that multiplication removes the λ weight (λ≈0.7 vs 0.55 on Bailian) as **shared ground**. FluidServe extends "no weights" to heterogeneous deadlines.
- Be careful: LMetric's P-token includes queued prefill, which is congestion. FluidServe's loss has no congestion term (C21). On that axis LMetric is currently ahead.
- Also note: LMetric's public code multiplies by BS + 1 and has no hotspot detector.

**Verdict: wording and baseline design only; no new mechanism is needed.**

### Claim 5: where a request goes determines how much capacity stays usable

**Strongest version.** An instance's admissible step time is set by its tightest judged resident (true for llm-d, Llumnix SLO, PolyServe promotion and FluidServe slack-now). So placing a tight request on an instance lowers that instance's capacity for every looser request for as long as the tight request lives. The capacity at budget B scales with (1 − c0/B) under the fitted decode law: on 70B, c0 = 16.4 ms gives 0.67 at 50 ms vs 0.84 at 100 ms.

The mechanism is measured:
- v0.4 per-instance TBT medians were 44 ms on two instances and 70–75 ms on two.
- The no-affinity run had all four instances at 44.8 ms (evidence §4.13, one run each).

**What a reviewer attacks.**
- (i) The submitted paper's own no-affinity run had **higher** goodput and lower rejection, n = 1 (§4.12). 86 % of class separation came from the admission condition, not the preference (archive, EXP-132).
- (ii) v0.7-alpha-6 does not separate classes (C20); deepresearch spreads over all instances. Yet it matches v0.62 on 70B, which suggests separation does not matter there.
- (iii) SIM-16 swapped in the v0.62 sort order and changed nothing.
- (iv) The loss is almost entirely the request's own KV and prefill. The gate term is nonzero only when the instance has no resident as tight as q, which stops happening once chat has spread (C20). There is no congestion term (C21).

**Does v0.7-alpha-6 deliver?** **No.**

**Evidence needed.** A routing-only experiment with admission held fixed:
- arms: loss; class-first (v0.62); LMetric P×BS; least-load; an oracle static partition;
- conditions: 70B mixed and 8B standard;
- metrics: per-instance binding budget over time (instance-seconds at 50 / 75 / 100 ms) and the resulting goodput.

**Verdict: needs a mechanism fix (C20/C21) and new results.** Present it as a hypothesis until then.

### Claim 7: v0.7-alpha-6 solves these in about three pillars

**What holds.** The trajectory judgment removes these from admission:
- h;
- the 0.9 / 1.0 gate ratio;
- the λ·μ usage threshold;
- the per-resource capacity caps.

On 70B it matches v0.62 with fewer mechanisms. That simplification is a defensible contribution.

**What does not hold.**
- 8B is about 10 points below v0.61 measured.
- C6: no memory margin, so more preemption.
- C17: hold/reject still on v0.62 estimates.
- C22: 69 % of slack-now rejections blame the new request for the existing prefill queue; whether that is intended conservatism is undecided.
- C13: decision cost.
- C23: an unapproved grid.
- Past-Future prior art on the memory judgment.

**Verdict: the pillars must be framed honestly (section C), and the 8B result decides whether v0.7 or v0.62 is the evaluated system.**

## B. Is "workload heterogeneity" the root cause?

It is a cause of **both** symptoms, through different links. It is **not** the only cause: single-class failures (EXP-165) come from incomplete predictors. A causal chain a reviewer would accept, with what each link still needs:

1. **Output-length variance → KV grows after admission by an amount that varies by request and class.**
   - Profile means and p90: chat 428 / 766, swe 494 / 645, deepresearch 985 / 1,246 tokens.
   - A test that ignores growth over-admits (Llumnix SLO: KV 1.00, 9k–20k preemptions). A test that reserves by mean × batch over-rejects (PolyServe).
   - Measured: EXP-165 and EXP-169 ②.
   - Needs: predicted vs actual KV peak per class at admission time, for each baseline.

2. **Deadline-tightness variance → the binding per-token budget is the tightest resident's → co-located looser classes lose capacity.**
   - This is what makes the error mix-dependent. The same instance is TBT-bound at 50 ms with chat and has slack at 100 ms without it.
   - Code-level for all four systems; per-instance TBT medians measured (§4.13).
   - Needs: capacity per instance-second as a function of resident mix, from the decode law and from measured runs.

3. **Prompt-length variance (swe prompts of 8k+ tokens) → prefill interference, which differs by class and is invisible to decode-only profiles.**
   - Measured in aggregate (EXP-169 ①: 0.46–0.77).
   - Needs: step-time inflation vs prefill tokens per step, broken down by the class of the prompt.

4. **Mix changing over time → the binding resource switches between KV and step time.**
   - Measured only **across conditions** (§13.4: 8B standard is KV-bound, 8B half budget is TBT-bound, 70B is not KV-bound). **Not measured within a trace.**
   - Needs: per-minute counts of which judgment alone refused (failN / failC / failD / failStock), from existing decision logs. No GPU needed.

5. **Links 1–4 → the need for tuning.**
   - A margin compensates predictor error. Its size differs by class and mix, so one margin is too large for one class and too small for another.
   - Measured: the gate 0.9 absorbed swe's +4–5 ms under-estimate but cost the mixed trace (EXP-161/164); llm-d p90/p50 (EXP-166/167).

A precise sentence for the paper:

> Heterogeneity does not create prediction error, but it makes the error's sign and size depend on the request mix, so any fixed margin or weight is correct for at most one mix.

## C. Two honest three-pillar framings

### Framing 1: "Commitments, not current load"

**P1. Judge the future of the admitted set.**
- Problem: current-load and fixed-horizon tests over- or under-admit depending on the mix.
- Mechanism: survival-weighted trajectory of every admitted request to completion, no future arrivals; admit q only if every judged resident still meets its ladder.
- Removes: h, the gate ratio, λ·μ.
- Experiment:
  - an h sweep (h was shown to move results by 6 points; EXP-148) against trajectory, on 70B and 8B;
  - an oracle-length variant (`--fluidserve-oracle-length` exists).
- Cite Past-Future as the memory-only predecessor.

**P2. One step-time and KV model, so the binding resource is found, not configured.**
- Problem: systems watch only KV or only batch size or step time.
- Mechanism: decode law c0 + c_kv·KV + c_n·n plus a prefill table and physical KV, all evaluated on the same trajectory.
- Removes: per-resource thresholds (KV 0.8 / 0.95, queue depth, separate usage thresholds).
- Experiment: one configuration across KV-bound (8B standard), TBT-bound (8B half) and mixed (70B), with which-judgment-binds counts.
- **Currently weak on 8B.** It needs C6 resolved with one risk level that replaces the per-resource margins.

**P3. Place by consumed capacity.**
- Only claim this after C20/C21 are fixed and the routing-only experiment exists.

### Framing 2: "The deadline ladder as the unit of decision"

**Q1. Per-request deadline ladder (arrival + TTFT + i·TBT) used for both admission and scoring.**
- Slack is spent only on prefill interference; the first token is judged on the same trajectory.
- Problem: baselines judge mean TPOT against a scaled budget and ignore prefill (EXP-169 ①).
- Removes: the 0.9 / 0.85 safety factors.
- Experiment:
  - an ablation without the prefill-delay condition;
  - P99 max-gap and P99 TTFT reported next to ladder95 or ladder100, as Past-Future's metrics invite (and Q5 must be settled).

**Q2. Progress- and class-conditioned memory admission with physical KV.**
- Credit Past-Future explicitly.
- Problem: conservative vs aggressive memory reservation.
- Removes: the 0.95 memory safety factor.
- Experiment: memory judgment variants of max_new_tokens, prompt-only, expectation, and expectation plus a variance-derived quantile, measuring preemption against admitted.

**Q3. Separation-preserving routing.**
- Problem: tight requests lower the capacity of the instances they land on (claim 5).
- Mechanism: needs a symmetric cost so that loose requests also gather. One option is to charge the expected lifetime for which q holds the instance's gate below its own class's budget, using measured arrival mix (D2's P2).
- Experiment: the routing-only matrix from claim 5.

**Recommendation.** Framing 2 matches the code best for Q1 and is most honest about Q2. Its weakness is that both Q3 and Framing 1's P3 are unimplemented.

## D. Terminology (claim 8)

How the related work names itself:
- **Llumnix** (OSDI '24): "Dynamic Scheduling for LLM Serving"; its code exposes `--scheduling-policy load-balance | slo`.
- **PolyServe**: "Efficient Multi-SLO Serving at Scale"; as I recall it calls itself a multi-SLO scheduling policy.
- **LMetric**: "...for LLM Request Scheduling", a scoring metric.
- **Past-Future**: "Past-Future **Scheduler** for LLM Serving under SLA Guarantees", inside LightLLM.
- **llm-d**: "inference scheduler", "Endpoint Picker", repo `llm-d-router`.
- **Dynamo**: "KV Router" and "Planner" inside a serving framework.

I did not re-fetch the abstracts, so verify the PolyServe and LMetric wording before quoting it.

Recommendation:
- Call FluidServe **a cluster scheduler**. In the abstract and system sections, "a system for admission control and routing".
- Call its decision rules **policies**. That matches Llumnix's own flag and lets "Llumnix" and "Llumnix SLO" be two policies of one system.
- Call the compared set **"request schedulers"** or "admission and routing policies of existing schedulers".
- Avoid "algorithm" as the main noun. It invites a request for optimality or complexity bounds, which an expectation-based heuristic cannot give. FluidServe's contribution also includes system parts (gateway progress reports, hold at the gateway, serialized decisions). And several baselines are systems, not algorithms.

## E. Top five revision risks and what to do first

1. **No measured win for v0.7 over v0.62, with single runs.**
   - On 70B only deepresearch differs; on 8B v0.7 is at PolyServe's level, about 10 points below v0.61.
   - First: decide which version the paper evaluates.
   - Then split the 8B gap in the simulator. Routing order alone has already been ruled out (SIM-16), so the remaining candidates are the C6 margin and the judgment-5 share that D1 forbids (Q4).
   - If Q4 dominates, state the D1 trade-off as an explicit objective choice.

2. **Novelty narrows to a specific combination.**
   - Past-Future has the future-KV-peak memory test.
   - llm-d and Llumnix SLO have the tightest-incumbent gate.
   - What remains: slack-based prefill-interference protection, per-class distributions, and SLO-aware cluster routing.
   - Add Past-Future as related work, or as an engine-level baseline.

3. **The "no tuning" claim is not yet true.**
   - C23, z and 300 ms, corr α (anchored to h = 100), C17, offline profiles, and C6's coming parameter.
   - Simulator sensitivity sweeps are cheap and deterministic; run them before writing the claim.

4. **The routing claim (5) is unsupported, and partly contradicted by the paper's own n = 1 no-affinity run.**
   - Fix C20/C21 or downgrade the claim.
   - Run the routing-only matrix with SLO-unaware routers behind a common admission layer.

5. **Scalability and measurement validity.**
   - 8B decision time is 305 ms, decisions are serialized under one lock, and any decision over 2 s is placed by round-robin without admission.
   - A reviewer will extrapolate from 4–8 instances.
   - Add: retry reuse, concurrent decisions, and a decision-time vs fleet-size curve (the simulator supports this).
   - Settle the scoring rule (Q5); v0.7 admitted is about 1 point lower under ladder100.

**Cheapest first steps (no GPU):**
- the per-minute "which judgment binds" analysis from the EXP-182 logs (link 4);
- the C23 grid check;
- the 8B gap attribution (C6 vs Q4) in the simulator.

These settle claims 2, 3 and 7 before any new GPU run.

On the user's side: the research is in good shape. The v0.62 → v0.7 history is itself the best evidence for claim 3, because the project's own predecessor knobs (0.9, h, λ·μ) each had a workload-dependent best value.
