package policy

import (
	"math/rand"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"llumnix/cmd/scheduler/app/options"
	"llumnix/pkg/clock"
	"llumnix/pkg/cms"
)

// Hooks that let a discrete-event simulator (cmd/simhost) run the real
// scheduling policies under simulated time. None of them is called in
// production, and with none of them called every policy behaves exactly as it
// did before they existed:
//
//	SetClock                 every time read that feeds a decision (staleness
//	                         filter, FluidServe's registry and arrival table,
//	                         residency, PolyServe's repartition and wait log,
//	                         the slo policy's TTFT elapsed-time correction, the
//	                         CMS local-account staleness) reads pkg/clock, which
//	                         is time.Now until this replaces it.
//	DisableBackgroundLoops   FluidServe's reportLoop publishes Prometheus gauges
//	                         on a real 5 s ticker. It feeds no decision, but in a
//	                         simulation it would run on wall time against state
//	                         the host is mutating, so the host turns it off.
//	SetDeterministicOrder    Llumnix's own selectors (load-balance, slo) break
//	                         ties between instances with equal metrics by Go map
//	                         iteration order, which the runtime randomises on
//	                         every iteration, and pick from the top K with the
//	                         global math/rand. Both are random tie-breaks in
//	                         production. With a seed set, the iteration order is
//	                         a permutation drawn from a seeded generator instead,
//	                         so ties are still broken at random but two runs with
//	                         the same seed break them the same way.
//	ResetForSimulation       clears the process-wide residency tracker, the one
//	                         piece of decision state that outlives a policy
//	                         object, so a second simulated run in the same process
//	                         starts from the same state as the first.

// SetClock replaces the clock read by every decision-relevant time read in this
// package and in pkg/cms. nil restores time.Now.
func SetClock(f func() time.Time) { clock.Set(f) }

var backgroundLoopsDisabled atomic.Bool

// DisableBackgroundLoops stops policies constructed after this call from
// starting goroutines that run on real tickers (FluidServe's reportLoop). The
// rescheduling loop is not affected because the simulator host never constructs
// a rescheduling policy.
func DisableBackgroundLoops() { backgroundLoopsDisabled.Store(true) }

var (
	deterministicOrder atomic.Bool
	orderMu            sync.Mutex
	orderRand          *rand.Rand // nil: production behaviour (map order, global math/rand)
)

// SetDeterministicOrder makes instance iteration in the selectors that depend
// on it, and the top-K random pick, follow a generator seeded with seed.
func SetDeterministicOrder(seed int64) {
	orderMu.Lock()
	defer orderMu.Unlock()
	orderRand = rand.New(rand.NewSource(seed))
	deterministicOrder.Store(true)
}

// keysInOrder returns the keys of m in the order a loop over m visits them: Go
// map order in production (what `for k := range m` gives), sorted in
// simulation. It is used where a loop over a map has an order-dependent effect
// -- an exponentially weighted average fed one sample per entry, or a
// floating-point sum whose last bits then decide a threshold -- so that a
// simulated run can be repeated exactly.
func keysInOrder[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	if deterministicOrder.Load() {
		sort.Strings(keys)
	}
	return keys
}

// viewsInOrder returns the views of m in the order a selector visits them.
//
// Without a seed this is Go's map iteration order -- the same order `for range
// m` would give, so a loop over the result behaves exactly as a loop over the
// map did. With a seed it is the ids sorted and then shuffled by the seeded
// generator: still a random order, as production's is, but reproducible.
func viewsInOrder(m map[string]*instanceViewScheduling) []*instanceViewScheduling {
	out := make([]*instanceViewScheduling, 0, len(m))
	orderMu.Lock()
	r := orderRand
	if r == nil {
		orderMu.Unlock()
		for _, v := range m {
			out = append(out, v)
		}
		return out
	}
	defer orderMu.Unlock()
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	r.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	for _, id := range ids {
		out = append(out, m[id])
	}
	return out
}

// randIntn is rand.Intn from the global generator in production and from the
// seeded one in simulation.
func randIntn(n int) int {
	orderMu.Lock()
	r := orderRand
	if r == nil {
		orderMu.Unlock()
		return rand.Intn(n)
	}
	defer orderMu.Unlock()
	return r.Intn(n)
}

// ResetForSimulation clears process-wide decision state. Simulation only.
func ResetForSimulation() {
	globalResidency.reset()
	globalProgress.reset()
}

// NewSchedulingPolicyWithCMS builds the same policy NewSchedulingPolicy builds,
// but reads the cluster from cmsClient instead of creating (or reusing) the
// process-wide Redis-backed CMS client. The simulator host passes a client
// constructed with cms.NewCMSReadClientManual over an in-memory store, which
// runs the real CMS refresh code on the host's schedule instead of on its own
// goroutines.
//
// Full-mode scheduling only: lite mode reads the gateway-reported LRS state,
// which the simulator does not model. Cache-aware scheduling (an external KV
// store lookup) is not supported either; the paper's runs leave it off.
func NewSchedulingPolicyWithCMS(
	policy string, config *options.SchedulerConfig, cmsClient *cms.CMSReadClient) SchedulingPolicy {
	if len(policy) == 0 {
		panic("create scheduling policy exception, policy is empty.")
	}
	if !config.EnableFullModeScheduling {
		panic("NewSchedulingPolicyWithCMS requires --enable-full-mode-scheduling=true")
	}
	if config.EnableCacheAwareScheduling {
		panic("NewSchedulingPolicyWithCMS does not support --enable-cache-aware-scheduling")
	}
	verifyConfig(config)
	cmsClient.SetinstanceSchedulingMetricsRecorder(recordCMSInstanceSchedulingMetrics)
	return &DispatchPolicy{
		c:                 config,
		schedulingPolicy:  policy,
		cmsClient:         cmsClient,
		clusterViewClient: cmsClient,
		policyInternal:    newDispatchPolicyInternal(config),
		clusterView:       clusterView{groupedInstanceViews: nil},
	}
}

// SelectedInstanceIDs returns the CMS instance ids of a scheduling result, in
// the order the policy placed them. The result carries endpoints, not ids; the
// simulator host needs the ids, and this maps them back through the same CMS
// views the decision was made from.
func (p *DispatchPolicy) SelectedInstanceIDs(endpoints []string) []string {
	if p.cmsClient == nil {
		return nil
	}
	p.cmsClient.RLock()
	defer p.cmsClient.RUnlock()
	byEndpoint := map[string]string{}
	for id, v := range p.cmsClient.GetInstanceViews() {
		if v != nil && v.Instance != nil {
			byEndpoint[v.Instance.Endpoint.String()] = id
		}
	}
	out := make([]string, 0, len(endpoints))
	for _, e := range endpoints {
		out = append(out, byEndpoint[e])
	}
	return out
}
