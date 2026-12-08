package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"llumnix/cmd/scheduler/app/options"
	"llumnix/pkg/cms"
	"llumnix/pkg/consts"
	"llumnix/pkg/metrics"
	"llumnix/pkg/scheduler/policy"
	"llumnix/pkg/types"
)

// host runs one real scheduling policy object under simulated time. It is
// single-threaded: one message in, one reply out, in the order the simulator
// sends them, and simulated time never moves backwards.
type host struct {
	cfg   *options.SchedulerConfig
	store *memStore
	cms   *cms.CMSReadClient
	pol   *policy.DispatchPolicy

	// epochMs is added to every simulated time before the policy sees it. The
	// decision code uses 0 as "not set yet" in several places (an arrival time,
	// the start of a request's decode, the last garbage collection), so a
	// simulation that starts at t=0 must not hand it 0 as a real time.
	epochMs int64
	// nowMs is the current simulated time in policy terms (epoch included).
	nowMs atomic.Int64
	// started is false until the first message fixes the pull schedule.
	started bool

	// The CMS status pull. In the deployment a goroutine reads every
	// instance's status from Redis every --cms-pull-status-interval-ms; here
	// the pull runs at the simulated instants phase + k * interval, and a pull
	// at instant p is executed before any message stamped p or later is
	// applied, so it sees every status stamped strictly before p.
	pullEveryMs int64
	pullPhaseMs int64
	nextPullMs  int64 // simulated ms, without epoch

	// update_id per instance, for statuses that do not carry one. The CMS
	// client replaces its stored status only when update_id increases; a
	// status with the same update_id updates only timestamp and schedulable.
	updateIDs map[string]int32
	instances map[string]bool

	// progressOps counts the progress ops received, so that main can warn
	// when an arm deciding on reports (--fluidserve-progress-source=report)
	// received none: the simulator was run without BLIS_POLICY_PROGRESS=1,
	// and every decision then fell back to the estimate.
	progressOps int
}

func newHost(cfg *options.SchedulerConfig, epochMs, pullPhaseMs, seed int64) (*host, error) {
	if !cfg.EnableFullModeScheduling {
		return nil, fmt.Errorf("simhost needs --enable-full-mode-scheduling=true " +
			"(lite mode reads gateway-reported state the simulator does not model)")
	}
	if cfg.CmsPullStatusIntervalMs <= 0 {
		return nil, fmt.Errorf("--cms-pull-status-interval-ms must be positive")
	}
	h := &host{
		cfg:         cfg,
		store:       newMemStore(),
		epochMs:     epochMs,
		pullEveryMs: int64(cfg.CmsPullStatusIntervalMs),
		pullPhaseMs: pullPhaseMs,
		updateIDs:   map[string]int32{},
		instances:   map[string]bool{},
	}
	h.nowMs.Store(epochMs)

	// Order matters: the clock and the loop switch must be in place before the
	// policy is constructed, because FluidServe's constructor starts its report
	// goroutine and every constructor may read the time.
	policy.SetClock(func() time.Time { return time.UnixMilli(h.nowMs.Load()) })
	policy.DisableBackgroundLoops()
	policy.SetDeterministicOrder(seed)
	policy.ResetForSimulation()

	client, err := cms.NewCMSReadClientManual(
		h.store,
		cfg.AllowConcurrentScheduling,
		cfg.EnableInstanceStatusLocalAccount,
		cfg.EnableCacheAwareScheduling,
		cfg.RequestLocalAccountStalenessSeconds,
		cfg.EnablePredictorEnhancedScheduling,
		cfg.NumPredictorWarmupSamples,
		cfg.EnableAdaptivePD)
	if err != nil {
		return nil, err
	}
	h.cms = client
	h.pol = policy.NewSchedulingPolicyWithCMS(cfg.SchedulingPolicy, cfg, client).(*policy.DispatchPolicy)
	return h, nil
}

// advance moves simulated time to tMs, running every CMS status pull that
// falls at or before it on the way.
func (h *host) advance(tMs int64) error {
	if !h.started {
		h.started = true
		// The first pull instant at or after the first message.
		h.nextPullMs = h.pullPhaseMs
		if tMs > h.nextPullMs {
			h.nextPullMs += (tMs - h.nextPullMs + h.pullEveryMs - 1) / h.pullEveryMs * h.pullEveryMs
		}
	} else if tMs+h.epochMs < h.nowMs.Load() {
		return fmt.Errorf("time went backwards: t_ms %d is before %d",
			tMs, h.nowMs.Load()-h.epochMs)
	}
	for h.nextPullMs <= tMs {
		h.nowMs.Store(h.nextPullMs + h.epochMs)
		h.cms.RefreshStatusOnce()
		h.nextPullMs += h.pullEveryMs
	}
	h.nowMs.Store(tMs + h.epochMs)
	return nil
}

type inMessage struct {
	Op        string            `json:"op"`
	TMs       *int64            `json:"t_ms"`
	ID        string            `json:"id"`
	Instances []instanceMessage `json:"instances"`
	Status    json.RawMessage   `json:"status"`
	Request   json.RawMessage   `json:"request"`
	// Reports: the progress op's reports (types.ProgressReport, first_token_ms
	// in simulated ms).
	Reports []types.ProgressReport `json:"reports"`
}

type instanceMessage struct {
	ID       string          `json:"id"`
	Metadata json.RawMessage `json:"metadata"`
}

type reply struct {
	OK       *bool  `json:"ok,omitempty"`
	Error    string `json:"error,omitempty"`
	Decision string `json:"decision,omitempty"`
	Instance string `json:"instance"`
	Reason   string `json:"reason,omitempty"`
	// Metrics answers the metrics op: the scheduler's scheduler_fluidserve_* values, keyed
	// "<name>|<label>=<value>,..." as the dashboard recorder keys them.
	Metrics map[string]float64 `json:"metrics,omitempty"`
	// DecideNs answers the schedule op: wall time of the policy's Schedule call alone (no JSON),
	// so the simulator can report the decision time a real scheduler would spend (SIM-06).
	DecideNs int64 `json:"decide_ns,omitempty"`
}

func okReply() reply {
	t := true
	return reply{OK: &t}
}

func errReply(err error) reply {
	f := false
	return reply{OK: &f, Error: err.Error()}
}

// handle applies one message and returns its reply. The reply for every op
// except schedule is {"ok":true} or {"ok":false,"error":...}.
func (h *host) handle(line []byte) reply {
	var m inMessage
	if err := json.Unmarshal(line, &m); err != nil {
		return errReply(fmt.Errorf("bad message: %w", err))
	}
	if m.TMs == nil {
		return errReply(fmt.Errorf("op %q: t_ms is required", m.Op))
	}
	if err := h.advance(*m.TMs); err != nil {
		return errReply(err)
	}
	switch m.Op {
	case "tick":
		return okReply()
	case "instances":
		if err := h.setInstances(m.Instances); err != nil {
			return errReply(err)
		}
		return okReply()
	case "status":
		if err := h.putStatus(m.ID, *m.TMs, m.Status); err != nil {
			return errReply(err)
		}
		return okReply()
	case "schedule":
		return h.schedule(m.Request)
	case "complete":
		if m.ID == "" {
			return errReply(fmt.Errorf("complete: id is required"))
		}
		// What the scheduler's /complete handler does, and nothing else.
		policy.CompleteRequest(m.ID)
		return okReply()
	case "progress":
		// What the scheduler's /progress handler does with one notice
		// (policy.ApplyProgress). The gateway reports first_token_ms in Unix
		// ms on its own clock, which the policy compares with its clock; the
		// simulator reports simulated ms, so the epoch is added here, the
		// same shift every other simulated time gets.
		reports := make([]types.ProgressReport, len(m.Reports))
		for i, r := range m.Reports {
			if r.Id == "" {
				return errReply(fmt.Errorf("progress: report %d has no id", i))
			}
			if r.Tokens < 0 || r.FirstTokenMs < 0 {
				return errReply(fmt.Errorf("progress: report %d (%s) has a negative field", i, r.Id))
			}
			if r.FirstTokenMs > 0 {
				r.FirstTokenMs += h.epochMs
			}
			reports[i] = r
		}
		h.progressOps++
		policy.ApplyProgress(&types.ProgressNotice{GatewayId: "simhost", Reports: reports})
		return okReply()
	case "metrics":
		// What the dashboard recorder scrapes from the scheduler's /metrics every 2 s during a
		// measured run (dashboard/sources/recorder.py), so a simulation can be compared with it
		// value by value. Reads the registry only; it changes no policy state.
		m, err := fluidserveMetrics()
		if err != nil {
			return errReply(err)
		}
		return reply{Metrics: m}
	case "release":
		if m.ID == "" {
			return errReply(fmt.Errorf("release: id is required"))
		}
		// What the scheduler's /release handler does in full mode.
		h.pol.ReleaseRequestLocalAccount(m.ID)
		return okReply()
	default:
		return errReply(fmt.Errorf("unknown op %q", m.Op))
	}
}

// setInstances replaces the instance set. Metadata is written to the store and
// the CMS metadata refresh is run at once, rather than at the deployment's
// 10 s metadata cadence: the simulator announces instances when they exist,
// and a 10 s blind window after start-up is an artefact of the deployment, not
// of the policy.
func (h *host) setInstances(list []instanceMessage) error {
	keep := map[string]bool{}
	for i, inst := range list {
		if inst.ID == "" {
			return fmt.Errorf("instances[%d]: id is required", i)
		}
		md := &cms.InstanceMetadata{}
		if len(inst.Metadata) > 0 {
			if err := protojson.Unmarshal(inst.Metadata, md); err != nil {
				return fmt.Errorf("instances[%d] metadata: %w", i, err)
			}
		}
		present, err := keysOf(inst.Metadata)
		if err != nil {
			return fmt.Errorf("instances[%d] metadata: %w", i, err)
		}
		if md.InstanceId == "" {
			md.InstanceId = inst.ID
		}
		if md.InstanceId != inst.ID {
			return fmt.Errorf("instances[%d]: metadata.instance_id %q differs from id %q",
				i, md.InstanceId, inst.ID)
		}
		if md.InstanceType == "" {
			md.InstanceType = string(consts.InferTypeNeutral)
		}
		// The decision comes back as an endpoint; the host maps it to an id
		// through the CMS views, so every instance needs its own endpoint. An
		// ip equal to the id guarantees that unless the simulator chose one.
		if md.Ip == "" {
			md.Ip = inst.ID
		}
		if !present["api_server_port"] && !present["apiServerPort"] {
			md.ApiServerPort = 8000
		}
		if md.DataParallelSize == 0 {
			md.DataParallelSize = 1
		}
		if md.UnitId == "" {
			md.UnitId = inst.ID
		}
		b, err := proto.Marshal(md)
		if err != nil {
			return err
		}
		h.store.put(cms.LlumnixInstanceMetadataPrefix+inst.ID, b)
		keep[inst.ID] = true
	}
	for id := range h.instances {
		if !keep[id] {
			_ = h.store.Del(context.Background(), cms.LlumnixInstanceMetadataPrefix+id, cms.LlumnixInstanceStatusPrefix+id)
		}
	}
	h.instances = keep
	h.cms.RefreshMetadataOnce()
	if !h.cms.IsAlive() {
		return fmt.Errorf("CMS metadata refresh failed")
	}
	return nil
}

// putStatus writes one instance status, as the engine's status writer would.
// It becomes visible to the policy at the next CMS pull.
//
// Defaults for fields the simulator leaves out: instance_id = id; schedulable =
// true; timestamp_ms = the message's t_ms; update_id = one more than the last
// one written for this instance. Times are in simulated ms, like t_ms; the host
// adds the epoch.
func (h *host) putStatus(id string, tMs int64, raw json.RawMessage) error {
	if id == "" {
		return fmt.Errorf("status: id is required")
	}
	if !h.instances[id] {
		return fmt.Errorf("status: unknown instance %q (send an instances message first)", id)
	}
	st := &cms.InstanceStatus{}
	if len(raw) > 0 {
		if err := protojson.Unmarshal(raw, st); err != nil {
			return fmt.Errorf("status: %w", err)
		}
	}
	present, err := keysOf(raw)
	if err != nil {
		return fmt.Errorf("status: %w", err)
	}
	if st.InstanceId == "" {
		st.InstanceId = id
	}
	if !present["schedulable"] {
		st.Schedulable = true
	}
	if !present["timestamp_ms"] && !present["timestampMs"] {
		st.TimestampMs = tMs
	}
	st.TimestampMs += h.epochMs
	if !present["update_id"] && !present["updateId"] {
		h.updateIDs[id]++
		st.UpdateId = h.updateIDs[id]
	} else {
		h.updateIDs[id] = st.UpdateId
	}
	b, err := proto.Marshal(st)
	if err != nil {
		return err
	}
	h.store.put(cms.LlumnixInstanceStatusPrefix+id, b)
	return nil
}

// schedule runs one /schedule call the way the scheduler service does and
// classifies the outcome the way the gateway does.
func (h *host) schedule(raw json.RawMessage) reply {
	var req types.SchedulingRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return errReply(fmt.Errorf("schedule: bad request: %w", err))
	}
	if req.Id == "" {
		return errReply(fmt.Errorf("schedule: request.id is required"))
	}
	// What the gateway fills for co-located (non-PD) full-mode scheduling.
	if req.SchedulingMode == "" {
		req.SchedulingMode = types.SchedulingModeNeutral
	}
	if req.SchedulingStage == "" {
		req.SchedulingStage = consts.SchedulingStagePrefill
	}
	if req.PromptNumTokens == 0 {
		req.PromptNumTokens = len(req.PromptTokenIds)
	}
	if req.GatewayId == "" {
		req.GatewayId = "simhost"
	}
	req.SchedulingResult = nil

	decideStart := time.Now()
	err := h.pol.Schedule(&req)
	decideNs := time.Since(decideStart).Nanoseconds()
	rep := h.decision(&req, err)
	rep.DecideNs = decideNs
	return rep
}

// decision turns the policy's result into the reply the simulator reads.
func (h *host) decision(req *types.SchedulingRequest, err error) reply {
	switch {
	case err == nil && len(req.SchedulingResult) > 0:
		eps := make([]string, 0, len(req.SchedulingResult))
		for _, inst := range req.SchedulingResult {
			eps = append(eps, inst.Endpoint.String())
		}
		ids := h.pol.SelectedInstanceIDs(eps)
		if len(ids) == 0 || ids[0] == "" {
			return reply{Decision: "error",
				Reason: "placed on an endpoint no CMS view has: " + strings.Join(eps, ",")}
		}
		return reply{Decision: "route", Instance: ids[0]}
	case err == nil:
		// The service answers 429 "no available endpoint" for an empty result.
		return reply{Decision: "wait", Reason: consts.ErrorNoAvailableEndpoint.Error()}
	case errors.Is(err, consts.ErrorAdmissionRejected):
		return reply{Decision: "reject", Reason: err.Error()}
	case errors.Is(err, consts.ErrorNoAvailableEndpoint):
		return reply{Decision: "wait", Reason: err.Error()}
	default:
		// Anything else is a non-429 status at the gateway (for example the CMS
		// not yet alive before the first pull), which the gateway answers by
		// falling back to its local round-robin without any admission decision.
		return reply{Decision: "error", Reason: err.Error()}
	}
}

// keysOf lists the top-level keys of a JSON object, so that a field the
// simulator left out can be told apart from one it set to the zero value.
func keysOf(raw json.RawMessage) (map[string]bool, error) {
	out := map[string]bool{}
	if len(raw) == 0 {
		return out, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	for k := range m {
		out[k] = true
	}
	return out, nil
}

// fluidserveMetrics renders the scheduler's Prometheus handler and keeps the lines the dashboard
// recorder keeps: scheduler_fluidserve_* without histogram buckets, labels without quotes.
func fluidserveMetrics() (map[string]float64, error) {
	rec := httptest.NewRecorder()
	metrics.NewPrometheusHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	out := map[string]float64{}
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if !strings.HasPrefix(line, "scheduler_fluidserve_") || strings.Contains(line, "_bucket") {
			continue
		}
		i := strings.LastIndexByte(line, ' ')
		if i < 0 {
			continue
		}
		v, err := strconv.ParseFloat(line[i+1:], 64)
		if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
			// JSON has no encoding for +-Inf or NaN, and one such gauge made the reply
			// unencodable and the host exit (SIM-06, 128 instances, a -Inf at t = 394 s).
			// The gauge is left out of that sample.
			continue
		}
		key := line[:i]
		if j := strings.IndexByte(key, '{'); j >= 0 && strings.HasSuffix(key, "}") {
			key = key[:j] + "|" + strings.ReplaceAll(key[j+1:len(key)-1], `"`, "")
		}
		out[key] = v
	}
	return out, nil
}
