package metrics

import (
	"fmt"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Registry provides lock-light Prometheus text-format metrics without external dependencies.
type Registry struct {
	mu          sync.RWMutex
	sends       map[string]*atomic.Int64
	verifies    map[string]*atomic.Int64
	rateHits    map[string]*atomic.Int64
	latencySum  map[string]*atomic.Int64 // microseconds
	latencyCnt  map[string]*atomic.Int64
}

func NewRegistry() *Registry {
	return &Registry{
		sends:      make(map[string]*atomic.Int64),
		verifies:   make(map[string]*atomic.Int64),
		rateHits:   make(map[string]*atomic.Int64),
		latencySum: make(map[string]*atomic.Int64),
		latencyCnt: make(map[string]*atomic.Int64),
	}
}

const maxMetricSeries = 500

func (r *Registry) incr(m map[string]*atomic.Int64, key string, delta int64) {
	r.mu.RLock()
	c, ok := m[key]
	r.mu.RUnlock()
	if ok {
		c.Add(delta)
		return
	}
	r.mu.Lock()
	if c, ok = m[key]; !ok {
		if len(m) >= maxMetricSeries {
			// Cardinality guard: fold unbounded label combinations into _overflow.
			const overflowKey = `namespace="_overflow"`
			if oc, exists := m[overflowKey]; exists {
				c = oc
			} else {
				c = &atomic.Int64{}
				m[overflowKey] = c
			}
		} else {
			c = &atomic.Int64{}
			m[key] = c
		}
	}
	r.mu.Unlock()
	c.Add(delta)
}

func (r *Registry) IncSend(namespace, channel, status string) {
	key := fmt.Sprintf(`namespace=%q,channel=%q,status=%q`, namespace, channel, status)
	r.incr(r.sends, key, 1)
}

func (r *Registry) IncVerify(namespace, channel, result string) {
	key := fmt.Sprintf(`namespace=%q,channel=%q,result=%q`, namespace, channel, result)
	r.incr(r.verifies, key, 1)
}

func (r *Registry) IncRateLimit(namespace, channel string) {
	key := fmt.Sprintf(`namespace=%q,channel=%q`, namespace, channel)
	r.incr(r.rateHits, key, 1)
}

func (r *Registry) ObserveDelivery(namespace, channel, provider string, d time.Duration) {
	key := fmt.Sprintf(`namespace=%q,channel=%q,provider=%q`, namespace, channel, provider)
	r.incr(r.latencySum, key, d.Microseconds())
	r.incr(r.latencyCnt, key, 1)
}

// Handler serves Prometheus text exposition format at GET /metrics.
func (r *Registry) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		r.mu.RLock()
		defer r.mu.RUnlock()

		writeCounter(w, "otp_sends_total", "Total number of OTP send requests.", r.sends)
		writeCounter(w, "otp_verifications_total", "Total number of OTP verify requests.", r.verifies)
		writeCounter(w, "otp_rate_limit_hits_total", "Total number of rate-limited OTP requests.", r.rateHits)

		if len(r.latencyCnt) > 0 {
			fmt.Fprintln(w, "# HELP otp_delivery_duration_seconds Total OTP delivery duration in seconds.")
			fmt.Fprintln(w, "# TYPE otp_delivery_duration_seconds summary")
			keys := sortedKeys(r.latencyCnt)
			for _, k := range keys {
				sumSec := float64(r.latencySum[k].Load()) / 1e6
				cnt := r.latencyCnt[k].Load()
				fmt.Fprintf(w, "otp_delivery_duration_seconds_sum{%s} %.6f\n", k, sumSec)
				fmt.Fprintf(w, "otp_delivery_duration_seconds_count{%s} %d\n", k, cnt)
			}
		}
	}
}

func writeCounter(w http.ResponseWriter, name, help string, m map[string]*atomic.Int64) {
	if len(m) == 0 {
		return
	}
	fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s counter\n", name, help, name)
	for _, k := range sortedKeys(m) {
		fmt.Fprintf(w, "%s{%s} %d\n", name, k, m[k].Load())
	}
}

func sortedKeys(m map[string]*atomic.Int64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
