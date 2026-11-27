"""Step-level profiling scheduler for calibrating the BLIS simulator (EXP-180).

StepProfileScheduler is the stock AsyncScheduler (FCFS) with measurement only: every scheduling
decision is super()'s, and the class reads state before and after it. Nothing it computes feeds
back into scheduling. It is a separate file so that llumnix_sched.py, used by earlier
experiments, stays byte-identical.

Why a new class rather than llumnix_sched.InstrumentedScheduler: under --async-scheduling two
batches are in flight, so the gap between schedule() calls is either ~0.5 ms or the forward time
(EXP-129). This class also stamps update_from_output(), so the GPU time of batch k can be taken as
u_k - max(u_{k-1}, s_k) (output of k arrives at u_k; k was ready at s_k; the GPU was busy with
k-1 until u_{k-1}), and the host time outside the scheduler (where Llumnix's per-step instance
status update runs) as the gap between update_from_output() returning and the next schedule().

One JSON line per step goes to <SCHED_STEP_LOG>/steps_<port>_<pid>.jsonl. The engine's API port
is found from the parent process's command line. Decode requests are written as aggregates
(count, context sum, min, max) and prefill requests one by one, to keep the per-step Python work
small; the class's own time inside each hook is written too, so its cost can be checked.

Fields: k step index; s0/s1 schedule() enter/exit (ns, CLOCK_MONOTONIC); u0/u1 update_from_output()
enter/exit for this step's batch (written on the line of the step it belongs to, one step late);
nr/nw running/waiting before the step; nd decode requests; dsum/dmin/dmax decode context (tokens
already in KV); pf list of [scheduled, computed_before, prompt_len] per prefill request; tot total
scheduled tokens; pre preempted this step; fb free KV blocks after scheduling; ov_ns this class's
own time in schedule().
"""
import collections
import json
import os
import threading
import time

from vllm.v1.core.sched.async_scheduler import AsyncScheduler


def _api_port():
    pid = os.getpid()
    for _ in range(6):
        try:
            with open(f"/proc/{pid}/cmdline", "rb") as f:
                argv = f.read().split(b"\0")
            if b"--port" in argv:
                return argv[argv.index(b"--port") + 1].decode()
            with open(f"/proc/{pid}/stat") as f:
                pid = int(f.read().rsplit(")", 1)[1].split()[1])
        except Exception:
            break
    return "unknown"


class _Writer:
    def __init__(self, path):
        self.path = path
        self.buf = collections.deque()
        threading.Thread(target=self._run, daemon=True).start()

    def emit(self, row):
        self.buf.append(row)

    def _run(self):
        f = open(self.path, "a", buffering=1 << 20)
        while True:
            time.sleep(1.0)
            n = len(self.buf)
            if n:
                f.write("".join(json.dumps(self.buf.popleft(), separators=(",", ":")) + "\n" for _ in range(n)))
                f.flush()


class StepProfileScheduler(AsyncScheduler):
    _w = None
    _k = 0
    _pending = None     # id(scheduler_output) -> step row awaiting its update stamps

    def _writer(self):
        if StepProfileScheduler._w is None:
            d = os.environ.get("SCHED_STEP_LOG")
            if not d:
                return None
            os.makedirs(d, exist_ok=True)
            StepProfileScheduler._w = _Writer(f"{d}/steps_{_api_port()}_{os.getpid()}.jsonl")
            StepProfileScheduler._pending = {}
        return StepProfileScheduler._w

    def schedule(self):
        w = self._writer()
        if w is None:
            return super().schedule()
        a0 = time.perf_counter_ns()
        try:
            before = {r.request_id: r.num_computed_tokens for r in self.running}
            nr, nw = len(self.running), len(self.waiting)
        except Exception:
            before, nr, nw = {}, -1, -1
        s0 = time.monotonic_ns()
        out = super().schedule()
        s1 = time.monotonic_ns()
        try:
            nd = dsum = 0
            dmin, dmax = 1 << 40, 0
            pf = []
            new = {d.req_id: d for d in out.scheduled_new_reqs}
            for rid, n in out.num_scheduled_tokens.items():
                if rid in new:
                    d = new[rid]
                    pf.append([n, d.num_computed_tokens, len(d.prompt_token_ids or ())])
                    continue
                c = before.get(rid)
                req = self.requests.get(rid)
                plen = req.num_prompt_tokens if req is not None else 0
                if c is None:
                    c = (req.num_computed_tokens - n) if req is not None else 0
                if c < plen:
                    pf.append([n, c, plen])
                else:
                    nd += 1
                    dsum += c
                    dmin, dmax = min(dmin, c), max(dmax, c)
            row = {"k": StepProfileScheduler._k, "s0": s0, "s1": s1, "nr": nr, "nw": nw, "nd": nd,
                   "dsum": dsum, "dmin": dmin if nd else 0, "dmax": dmax, "pf": pf,
                   "tot": out.total_num_scheduled_tokens,
                   "pre": len(out.preempted_req_ids or ()),
                   "fb": self.kv_cache_manager.block_pool.get_num_free_blocks()}
        except Exception as e:     # never break scheduling
            row = {"k": StepProfileScheduler._k, "s0": s0, "s1": s1, "err": repr(e)[:200]}
        StepProfileScheduler._k += 1
        row["ov_ns"] = (time.perf_counter_ns() - a0) - (s1 - s0)
        if out.total_num_scheduled_tokens > 0:
            StepProfileScheduler._pending[id(out)] = row
        else:
            w.emit(row)
        return out

    def update_from_output(self, scheduler_output, model_runner_output):
        u0 = time.monotonic_ns()
        res = super().update_from_output(scheduler_output, model_runner_output)
        u1 = time.monotonic_ns()
        p = StepProfileScheduler._pending
        if p is not None:
            row = p.pop(id(scheduler_output), None)
            if row is not None:
                row["u0"], row["u1"] = u0, u1
                StepProfileScheduler._w.emit(row)
        return res
