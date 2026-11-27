#!/usr/bin/env python3
"""Turn the step-profiling scheduler on or off on the live engine LeaderWorkerSet (EXP-180).

on : SCHED_EXTRA_ARGS="--scheduler-cls llumnix_sched_profile.StepProfileScheduler",
     SCHED_STEP_LOG=/sched-out/<dir>  (host path /opt/llumnix-sched-out/<dir>)
off: both empty -- the configuration every paper driver requires (they abort otherwise).

It edits only those two env values of the live object (the live LWS is the authority; the repo yaml
has drifted, see archive set_engine_sched.py) and relies on the mounts and the
`${SCHED_EXTRA_ARGS}` injection the live object already carries; it refuses if either is missing.
Changing the pod template makes the LWS recreate the engine pod.

usage: set_engine_profile.py on <dir> | off | show
"""
import json
import subprocess
import sys

NS, LWS = "llumnix", "neutral"
CLS = "--scheduler-cls llumnix_sched_profile.StepProfileScheduler"


def kubectl(*a, inp=None):
    r = subprocess.run(["kubectl", "-n", NS, *a], input=inp, capture_output=True, text=True)
    if r.returncode != 0:
        sys.exit(f"kubectl {' '.join(a)}: {r.stderr.strip()}")
    return r.stdout


def vllm_container(obj):
    for c in obj["spec"]["leaderWorkerTemplate"]["workerTemplate"]["spec"]["containers"]:
        if c["name"] == "vllm":
            return c
    sys.exit("no vllm container")


def env_of(c):
    return {e["name"]: e.get("value") for e in c.get("env", [])}


def main():
    mode = sys.argv[1] if len(sys.argv) > 1 else "show"
    obj = json.loads(kubectl("get", "lws", LWS, "-o", "json"))
    c = vllm_container(obj)
    env = env_of(c)
    if mode == "show":
        print(json.dumps({k: env.get(k) for k in ("SCHED_EXTRA_ARGS", "SCHED_STEP_LOG", "PYTHONPATH",
                                                   "LLUMNIX_ENABLE_MIGRATION")}))
        return
    if "SCHED_EXTRA_ARGS" not in (c.get("args") or [""])[0]:
        sys.exit("the launch script has no ${SCHED_EXTRA_ARGS}; inspect the live LWS first")
    mounts = {m["mountPath"] for m in c.get("volumeMounts", [])}
    if not {"/opt/llumnix-sched", "/sched-out"} <= mounts or env.get("PYTHONPATH") != "/opt/llumnix-sched":
        sys.exit(f"mounts or PYTHONPATH missing: {mounts}, {env.get('PYTHONPATH')}")
    if mode == "on":
        want = {"SCHED_EXTRA_ARGS": CLS, "SCHED_STEP_LOG": f"/sched-out/{sys.argv[2]}"}
    elif mode == "off":
        want = {"SCHED_EXTRA_ARGS": "", "SCHED_STEP_LOG": ""}
    else:
        sys.exit(__doc__)
    for e in c["env"]:
        if e["name"] in want:
            e["value"] = want.pop(e["name"])
    for k, v in want.items():
        c["env"].append({"name": k, "value": v})
    for k in ("resourceVersion", "uid", "creationTimestamp", "generation", "managedFields"):
        obj["metadata"].pop(k, None)
    obj.pop("status", None)
    print(kubectl("replace", "-f", "-", inp=json.dumps(obj)).strip())
    print(json.dumps({k: env_of(vllm_container(json.loads(kubectl("get", "lws", LWS, "-o", "json")))).get(k)
                      for k in ("SCHED_EXTRA_ARGS", "SCHED_STEP_LOG")}))


if __name__ == "__main__":
    main()
