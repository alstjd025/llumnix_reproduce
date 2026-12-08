package balancer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"

	"k8s.io/klog/v2"

	"llumnix/pkg/types"
)

// --notify-progress (research ticket C4, 2026-12-08): the scheduler is told
// each request's streaming progress -- when the first output token passed
// through this gateway and how many output tokens have been relayed -- so that
// FluidServe's v0.7-alpha trajectory (--fluidserve-progress-source=report) does
// not have to infer it from the engine's step counter. The engine is not
// modified.
//
// What is sent and when:
//   - at a request's first output token, one /progress call with that request
//     alone, at once (the first-token time sets a request's slack for its whole
//     life, so it is not held for the next batch);
//   - every --progress-report-interval (default 100 ms), one /progress call per
//     scheduler endpoint with every tracked request whose token count changed
//     since the last report sent for it;
//   - nothing after the response ends: OnPostRequest calls NotifyProgressEnd
//     before NotifyComplete.
//
// The plumbing is NotifyComplete's (scheduler_client.go): the same HTTP client
// with its kept-alive connections, the same service token, the same choice of
// the scheduler pod that made the placement with the Service address as the
// fallback, and the same fire-and-forget delivery. A lost report costs only
// freshness: the next batch carries the request's current count, and a request
// with no first-token report is judged on the scheduler's estimate.

// progressTracked is one request whose progress is being reported.
type progressTracked struct {
	req      *types.RequestContext
	endpoint string // the scheduler pod that placed it, "" when unknown
	sent     int64  // the token count in the last report sent
}

type progressReporter struct {
	mu      sync.Mutex
	tracked map[string]*progressTracked
	once    sync.Once
}

func (cb *SchedulerClient) progress() *progressReporter {
	cb.progressInit.Do(func() {
		cb.progressRep = &progressReporter{tracked: map[string]*progressTracked{}}
	})
	return cb.progressRep
}

// NotifyProgressStart is called at a request's first output token.
func (cb *SchedulerClient) NotifyProgressStart(req *types.RequestContext) {
	if req == nil || req.StreamProgress == nil {
		return
	}
	pr := cb.progress()
	pr.once.Do(func() { go cb.progressLoop(pr) })
	t := &progressTracked{req: req, endpoint: req.SchedulingCtx.SchedulerEndpoint}
	rep := types.ProgressReport{Id: req.Id, FirstTokenMs: req.StreamProgress.FirstTokenMs(),
		Tokens: req.StreamProgress.Tokens()}
	t.sent = rep.Tokens
	pr.mu.Lock()
	pr.tracked[req.Id] = t
	pr.mu.Unlock()
	cb.sendProgress(t.endpoint, []types.ProgressReport{rep})
}

// NotifyProgressEnd stops reporting a request; called when its response ends.
func (cb *SchedulerClient) NotifyProgressEnd(req *types.RequestContext) {
	if req == nil {
		return
	}
	pr := cb.progress()
	pr.mu.Lock()
	delete(pr.tracked, req.Id)
	pr.mu.Unlock()
}

// progressLoop sends the batched reports.
func (cb *SchedulerClient) progressLoop(pr *progressReporter) {
	every := cb.config.ProgressReportInterval
	if every <= 0 {
		every = 100 * time.Millisecond
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for range tick.C {
		for endpoint, reports := range pr.collect() {
			cb.sendProgress(endpoint, reports)
		}
	}
}

// collect returns, per scheduler endpoint, the reports of the tracked requests
// whose count changed since their last report, and marks them sent.
func (pr *progressReporter) collect() map[string][]types.ProgressReport {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	var out map[string][]types.ProgressReport
	for id, t := range pr.tracked {
		n := t.req.StreamProgress.Tokens()
		if n <= t.sent {
			continue
		}
		if out == nil {
			out = map[string][]types.ProgressReport{}
		}
		out[t.endpoint] = append(out[t.endpoint], types.ProgressReport{Id: id,
			FirstTokenMs: t.req.StreamProgress.FirstTokenMs(), Tokens: n})
		t.sent = n
	}
	for _, reports := range out {
		sort.Slice(reports, func(a, b int) bool { return reports[a].Id < reports[b].Id })
	}
	return out
}

// sendProgress posts one /progress notice, asynchronously, to the scheduler pod
// at endpoint (or the Service address when endpoint is "" or the first try
// fails), as NotifyComplete does.
func (cb *SchedulerClient) sendProgress(endpoint string, reports []types.ProgressReport) {
	if len(reports) == 0 {
		return
	}
	localEndpoint := cb.kac.GetLocalEndpoint().String()
	data, err := json.Marshal(&types.ProgressNotice{GatewayId: localEndpoint, Reports: reports})
	if err != nil {
		klog.Errorf("marshal progress notice error: %v", err)
		return
	}
	serviceURL := fmt.Sprintf("http://%s/progress", cb.kac.GetRemoteEndpoint().String())
	urls := []string{serviceURL, serviceURL}
	if endpoint != "" {
		urls[0] = fmt.Sprintf("http://%s/progress", endpoint)
	}
	token := cb.config.ServiceToken
	go func() {
		for try := 0; try < 2; try++ {
			httpReq, _ := http.NewRequest("POST", urls[try], bytes.NewBuffer(data))
			if len(token) > 0 {
				httpReq.Header.Add("Authorization", token)
			}
			resp, err := cb.schClient.Do(httpReq)
			if err == nil {
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					klog.V(3).Infof("progress notice (%d reports): status %d", len(reports), resp.StatusCode)
				}
				return
			}
		}
		klog.V(3).Infof("progress notice (%d reports) failed", len(reports))
	}()
}
