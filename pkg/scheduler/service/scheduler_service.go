package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
	"k8s.io/klog/v2"

	"llumnix/cmd/scheduler/app/options"
	"llumnix/pkg/consts"
	"llumnix/pkg/keepalive"
	"llumnix/pkg/lrs"
	"llumnix/pkg/metrics"
	"llumnix/pkg/resolver"
	"llumnix/pkg/scheduler/policy"
	"llumnix/pkg/types"
)

type SchedulerService struct {
	config *options.SchedulerConfig

	schedulingPolicy   policy.SchedulingPolicy
	reschedulingPolicy policy.ReschedulingInterface

	resolver  resolver.LLMResolver
	addChan   <-chan types.LLMInstanceSlice
	delChan   <-chan types.LLMInstanceSlice
	lrsClient *lrs.LocalRealtimeStateClient

	// Prometheus metrics handler for /metrics endpoint
	prometheusHandler *metrics.PrometheusHandler

	// selfEndpoint is this pod's IP:port, returned on every /schedule response
	// so the gateway can send that request's completion notice here (EXP-145).
	selfEndpoint string
}

func NewSchedulerService(c *options.SchedulerConfig) *SchedulerService {
	lrsClient := lrs.NewLocalRealtimeStateClient(c)

	ss := &SchedulerService{
		config:            c,
		lrsClient:         lrsClient,
		schedulingPolicy:  policy.NewSchedulingPolicy(c.SchedulingPolicy, c, lrsClient),
		prometheusHandler: metrics.NewPrometheusHandler(),
		selfEndpoint:      selfEndpoint(c.Port),
	}
	klog.Infof("scheduler self endpoint for completion notices: %q", ss.selfEndpoint)

	if c.ColocatedReschedulingMode {
		ss.reschedulingPolicy = policy.NewReschedulingPolicy(c)
	}

	if ss.config.EnableRequestStateTracking() {
		r := resolver.CreateBackendServiceResolver(&c.DiscoveryConfig, consts.InferTypeAll)
		addChan, delChan, err := r.Watch(context.Background())
		if err != nil {
			klog.Errorf("failed to watch LLM instances: %v", err)
			return nil
		}
		ss.addChan = addChan
		ss.delChan = delChan
		go func() {
			for {
				select {
				case instances := <-ss.addChan:
					for _, w := range instances {
						// create realtime stats for this instance
						klog.Infof("add backend service endpoint: %s/%s", w.InferType, w.String())
						ss.lrsClient.AddInstance(&w)
					}
				case instances := <-ss.delChan:
					for _, w := range instances {
						klog.Infof("remove backend service endpoint: %s/%s", w.InferType, w.String())
						ss.lrsClient.RemoveInstance(w.InferType, w.Id())
					}
				}
			}
		}()
	}

	return ss
}

// handleKeepalive do keepalive with gateway.
// URL: /keepalive
func (ss *SchedulerService) handleKeepalive(w http.ResponseWriter, r *http.Request) {
	// upgrade WebSocket connection.
	defaultUpgrader := websocket.Upgrader{}
	conn, err := defaultUpgrader.Upgrade(w, r, http.Header{})
	if err != nil {
		klog.Warningf("handle keepalive: couldn't upgrade %s", err)
		return
	}
	defer conn.Close()

	kac := keepalive.NewKeepAliveServer(conn)
	remoteEndpoint, err := kac.HandShake()
	if err != nil {
		klog.Warningf("handshake failed: %v", err)
		return
	}

	if ss.config.EnableRequestStateTracking() {
		// add gateway for local realtime state
		ss.lrsClient.AddGateway(remoteEndpoint.String())
	}

	// block and do keepalive with gateway
	kac.StartKeepAlive(func() {
		if ss.config.EnableRequestStateTracking() {
			// If the goroutine terminates, it indicates that an anomaly occurred with the connection, which could be due to a ping pong
			// failure or an abnormal TCP disconnection. Ultimately, we need to reclaim the request states that are in use.
			ss.lrsClient.RemoveGateway(remoteEndpoint.String())
		}
	})
}

// handleSchedule returns the instance of the backend service with the minimum load.
// URL: /schedule
// SchedulerEndpointHeader carries the scheduling pod's own address on /schedule
// responses (see types.SchedulingContext.SchedulerEndpoint).
const SchedulerEndpointHeader = "X-Llumnix-Scheduler-Endpoint"

// selfEndpoint returns the first non-loopback IPv4 address of this pod with the
// service port, or "" if none is found (the gateway then keeps using the
// Service address, as before).
func selfEndpoint(port int) string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && ipn.IP.To4() != nil {
			return fmt.Sprintf("%s:%d", ipn.IP.String(), port)
		}
	}
	return ""
}

func (ss *SchedulerService) handleSchedule(w http.ResponseWriter, r *http.Request) {
	tStart := time.Now()
	if ss.selfEndpoint != "" {
		w.Header().Set(SchedulerEndpointHeader, ss.selfEndpoint)
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		klog.Errorf("io read err: %v", err)
		return
	}

	var schReq types.SchedulingRequest
	if err := json.Unmarshal(body, &schReq); err != nil {
		klog.Warningf("invalid scheduling req: %s", body)
		http.Error(w, "invalid scheduling req", http.StatusBadRequest)
		return
	}

	var statusCode int
	err = ss.schedulingPolicy.Schedule(&schReq)
	if errors.Is(err, consts.ErrorEndpointNotFound) {
		klog.Errorf("%vms| gateway(%s) request failed: no endpoint exits", time.Since(tStart).Milliseconds(), schReq.GatewayId)
		statusCode = http.StatusNotFound
	} else if errors.Is(err, consts.ErrorAdmissionRejected) {
		// Same status as "too many requests", distinguished by the body: the
		// gateway reads it to decide between retrying and returning.
		statusCode = http.StatusTooManyRequests
		klog.V(3).Infof("%s %vms| gateway(%s) request rejected by admission control",
			schReq.Id, time.Since(tStart).Milliseconds(), schReq.GatewayId)
	} else if err != nil {
		if errors.Is(err, consts.ErrorNoAvailableEndpoint) {
			statusCode = http.StatusTooManyRequests
			klog.Errorf("%s %vms| gateway(%s) request failed: no available endpoint", schReq.Id, time.Since(tStart).Milliseconds(), schReq.GatewayId)
		} else {
			statusCode = http.StatusBadRequest
			klog.Errorf("%s %vms| gateway(%s) request failed: %v", schReq.Id, time.Since(tStart).Milliseconds(), schReq.GatewayId, err)
		}
	} else if len(schReq.SchedulingResult) == 0 {
		err = consts.ErrorNoAvailableEndpoint
		statusCode = http.StatusTooManyRequests
		klog.Errorf("%s %vms| gateway(%s) request failed: get endpoints empty", schReq.Id, time.Since(tStart).Milliseconds(), schReq.GatewayId)
	}

	if err != nil {
		metrics.Counter("scheduler_scheduling_failed_total", metrics.Labels{{Name: "error_type", Value: classifySchedulingError(err)}}).Inc()
		w.WriteHeader(statusCode)
		w.Write([]byte(err.Error()))
		if ss.config.EnableLogInput {
			klog.Infof("[%s] status_code:%d,response_time:%vms,error:%s", schReq.Id, statusCode, time.Since(tStart).Milliseconds(), err.Error())
		}
		return
	}

	// Record successful scheduling
	metrics.Counter("scheduler_scheduling_total", metrics.Labels{}).Inc()

	// record realtime state for the scheduled instance
	if ss.config.EnableRequestStateTracking() {
		for _, instance := range schReq.SchedulingResult {
			reqState := lrs.NewRequestState(schReq.Id, int64(schReq.PromptNumTokens), instance.Id(), schReq.GatewayId)
			err := ss.lrsClient.AllocateRequestState(instance.InferType, reqState)
			if err != nil {
				klog.Errorf("Allocate %s request state failed: %v", instance.InferType, err)
			}
		}
	}

	retBytes, _ := json.Marshal(schReq)
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(retBytes)
	if ss.config.EnableLogInput {
		klog.Infof("[%s] status_code:%d,response_time:%vms,scheduling results:%s", schReq.Id, http.StatusOK, time.Since(tStart).Milliseconds(), schReq.String())
	}
}

// handleRelease accepts the request released by the gateway
// URL: /release
func (ss *SchedulerService) handleRelease(w http.ResponseWriter, r *http.Request) {
	tStart := time.Now()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		klog.Errorf("io read err: %v", err)
		return
	}

	var schReq types.SchedulingRequest
	if err := json.Unmarshal(body, &schReq); err != nil {
		klog.Warningf("invalid release request: %s", body)
		http.Error(w, "invalid release request", http.StatusBadRequest)
		return
	}

	if len(schReq.SchedulingResult) == 0 {
		klog.Warningf("ignore, release 0 request.")
		http.Error(w, "ignore, release 0 request.", http.StatusBadRequest)
		return
	}

	if ss.config.EnableRequestStateTracking() {
		for _, instance := range schReq.SchedulingResult {
			reqState := lrs.NewRequestState(schReq.Id, 0, instance.Id(), schReq.GatewayId)
			ss.lrsClient.ReleaseRequestState(instance.InferType, reqState)
		}
	}

	// Clean up CMS local accounts for the released request to avoid stale accounts
	// lingering until timeout when request forwarding fails.
	if ss.config.EnableFullModeScheduling {
		ss.schedulingPolicy.ReleaseRequestLocalAccount(schReq.Id)
	}

	klog.V(3).Infof("%vms| do release request by %s: %v", time.Since(tStart).Milliseconds(), schReq.GatewayId, string(body))
	w.WriteHeader(http.StatusOK)
}

// handleComplete accepts the gateway's notice that a request's response has
// ended (successfully or not), sent when the gateway runs with
// --notify-completion. It only updates the residency tracker, which FluidServe
// (--exact-residency) and the slo policy (--slo-incumbent-tpot-gate) read; it
// deliberately does not touch the CMS local accounts or LRS state that /release
// manages, so turning it on changes nothing for any other policy.
// URL: /complete
func (ss *SchedulerService) handleComplete(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		klog.Errorf("io read err: %v", err)
		return
	}
	var schReq types.SchedulingRequest
	if err := json.Unmarshal(body, &schReq); err != nil || schReq.Id == "" {
		klog.Warningf("invalid complete notice: %s", body)
		http.Error(w, "invalid complete notice", http.StatusBadRequest)
		return
	}
	// CompleteRequest = the residency tracker's Complete plus dropping the
	// request's /progress record (pkg/scheduler/policy/progress.go), which no
	// policy reads unless it was told to read progress reports.
	policy.CompleteRequest(schReq.Id)
	klog.V(4).Infof("complete notice for request %s", schReq.Id)
	w.WriteHeader(http.StatusOK)
}

// handleProgress accepts the gateway's batched streaming-progress reports,
// sent when the gateway runs with --notify-progress (research ticket C4,
// 2026-12-08): for each request, when its first output token passed through
// the gateway and how many output tokens it has relayed. Like /complete it
// only updates a process-wide record (pkg/scheduler/policy/progress.go) that
// is read by FluidServe's v0.7-alpha trajectory under
// --fluidserve-progress-source=report and by the estimate-error metrics; it
// touches no CMS local account and no LRS state, so turning it on changes no
// decision of any other configuration.
// URL: /progress
func (ss *SchedulerService) handleProgress(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		klog.Errorf("io read err: %v", err)
		return
	}
	var notice types.ProgressNotice
	if err := json.Unmarshal(body, &notice); err != nil {
		klog.Warningf("invalid progress notice: %s", body)
		http.Error(w, "invalid progress notice", http.StatusBadRequest)
		return
	}
	policy.ApplyProgress(&notice)
	klog.V(5).Infof("progress notice from %s: %d reports", notice.GatewayId, len(notice.Reports))
	w.WriteHeader(http.StatusOK)
}

// handleReport accepts the request reported by the gateway
// URL: /report
func (ss *SchedulerService) handleReport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		klog.Errorf("io read err: %v", err)
		return
	}

	var reqDatas lrs.RequestReportDataArray
	if err := json.Unmarshal(body, &reqDatas); err != nil {
		klog.Warningf("invalid report request: %s", body)
		http.Error(w, "invalid report request", http.StatusBadRequest)
		return
	}

	for _, reqData := range reqDatas {
		reqState := lrs.NewRequestState(reqData.Id, int64(reqData.NumTokens), reqData.InstanceId, reqData.GatewayId)
		var err error
		switch reqData.Kind {
		case lrs.KindPrefillDone:
			err = ss.lrsClient.MarkPrefillComplete(reqData.InferType, reqState)
			if err != nil {
				klog.Errorf("mark prefill complete failed: %v", err)
			}
		default:
			// KindStateUpdate or default case
			err = ss.lrsClient.UpdateRequestState(reqData.InferType, reqState)
			if err != nil {
				klog.Errorf("update request state failed: %v", err)
			}
		}
	}
}

func (ss *SchedulerService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/schedule":
		ss.handleSchedule(w, r)
	case "/release":
		ss.handleRelease(w, r)
	case "/complete":
		ss.handleComplete(w, r)
	case "/progress":
		ss.handleProgress(w, r)
	case "/keepalive":
		ss.handleKeepalive(w, r)
	case "/report":
		ss.handleReport(w, r)
	case "/debug/fluidserve-registry":
		snap := policy.FluidserveRegistrySnapshot()
		if snap == nil {
			http.Error(w, "no FluidServe policy", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(snap)
	case "/healthz":
		w.WriteHeader(http.StatusOK)
	case "/metrics":
		ss.prometheusHandler.ServeHTTP(w, r)
	default:
		http.Error(w, "Not found", http.StatusNotFound)
	}
}

func (ss *SchedulerService) Start() error {
	go func() {
		address := fmt.Sprintf("%s:%d", ss.config.Host, ss.config.Port)
		klog.Infof("http service start listen on %s", address)
		klog.Fatal(http.ListenAndServe(address, ss))
	}()

	if ss.reschedulingPolicy != nil {
		go ss.reschedulingPolicy.ReschedulingLoop()
	}

	return nil
}

// classifySchedulingError maps scheduling errors to stable label values
// to avoid high-cardinality from dynamic error messages.
func classifySchedulingError(err error) string {
	switch {
	case errors.Is(err, consts.ErrorEndpointNotFound):
		return "endpoint_not_found"
	case errors.Is(err, consts.ErrorNoAvailableEndpoint):
		return "no_available_endpoint"
	case errors.Is(err, consts.ErrorAllEndpointBusy):
		return "all_endpoints_busy"
	case errors.Is(err, consts.ErrorNoMatchInferType):
		return "no_match_infer_type"
	case errors.Is(err, consts.ErrorCmsNotAvailable):
		return "cms_not_available"
	case errors.Is(err, consts.ErrorSchedulerNotReady):
		return "scheduler_not_ready"
	default:
		return "unknown"
	}
}
