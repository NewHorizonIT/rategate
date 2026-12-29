package observability

import (
	"math"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Decision is the outcome of a request, used as a metric label.
//
// Each request has exactly one decision, however many rules it matched, so that
// the sum over all decisions is the number of requests. When several apply, the
// first one in the order error, blocked, shadow_blocked, allowed wins.
type Decision string

// Every value of the decision label.
const (
	// DecisionAllowed means every matching rule had tokens left.
	DecisionAllowed Decision = "allowed"
	// DecisionBlocked means a rule rejected the request with a 429.
	DecisionBlocked Decision = "blocked"
	// DecisionShadowBlocked means the request was forwarded, but at least one rule
	// in shadow mode would have rejected it.
	DecisionShadowBlocked Decision = "shadow_blocked"
	// DecisionError means the limits could not be checked, for example because Redis
	// was down. It covers both requests forwarded by fail-open rules and requests
	// rejected with a 503.
	DecisionError Decision = "error"
)

// redisBuckets are in seconds. They are dense below the default Redis timeout of
// 30ms, where the default Prometheus buckets would have only three. The buckets
// above 50ms are for deployments that raise the timeout.
var redisBuckets = []float64{.00025, .0005, .001, .0025, .005, .01, .02, .03, .05, .1, .25, .5, 1}

// Metrics holds the metrics shared by the gateway, in a registry of its own.
// It is safe for concurrent use.
type Metrics struct {
	registry *prometheus.Registry

	requests       *prometheus.CounterVec
	redisDuration  prometheus.Histogram
	snapshotRules  prometheus.Gauge
	reloadDuration prometheus.Histogram
	reloadFailures prometheus.Counter

	// snapshotConfirmedAt is nil until the first snapshot is loaded.
	snapshotConfirmedAt atomic.Pointer[time.Time]
}

// NewMetrics creates the metrics and registers them in a new registry.
func NewMetrics() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "rategate_requests_total",
			Help: "Requests handled by the proxy, by rate limit decision.",
		}, []string{"decision"}),
		redisDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "rategate_redis_duration_seconds",
			Help:    "Duration of rate limit calls to Redis.",
			Buckets: redisBuckets,
		}),
		snapshotRules: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "rategate_snapshot_rules",
			Help: "Rules in the current snapshot.",
		}),
		reloadDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "rategate_snapshot_reload_duration_seconds",
			Help: "Duration of successful snapshot reloads.",
		}),
		reloadFailures: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "rategate_snapshot_reload_failures_total",
			Help: "Snapshot reloads that failed.",
		}),
	}
	snapshotAge := prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "rategate_snapshot_age_seconds",
		Help: "Time since the snapshot was last confirmed to match the database. NaN before the first load.",
	}, m.snapshotAge)

	m.registry.MustRegister(m.requests, m.redisDuration, m.snapshotRules,
		m.reloadDuration, m.reloadFailures, snapshotAge)

	// Export every decision as 0 from the start: a series that first appears at 1
	// is invisible to rate().
	for _, d := range []Decision{DecisionAllowed, DecisionBlocked, DecisionShadowBlocked, DecisionError} {
		m.requests.WithLabelValues(string(d))
	}
	return m
}

// Handler serves the metrics in the Prometheus exposition format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// RequestDecided counts one request with the given decision. Call it once per
// request, not once per rule.
func (m *Metrics) RequestDecided(d Decision) {
	m.requests.WithLabelValues(string(d)).Inc()
}

// RedisCalled records the duration of one rate limit call to Redis.
func (m *Metrics) RedisCalled(took time.Duration) {
	m.redisDuration.Observe(took.Seconds())
}

// SnapshotReloaded records a successful reload that produced the given number of
// rules. It also confirms the snapshot, see SnapshotConfirmed.
func (m *Metrics) SnapshotReloaded(rules int, took time.Duration) {
	m.snapshotRules.Set(float64(rules))
	m.reloadDuration.Observe(took.Seconds())
	m.SnapshotConfirmed()
}

// SnapshotReloadFailed counts a failed reload. The old snapshot stays in use, so
// its age keeps growing.
func (m *Metrics) SnapshotReloadFailed() {
	m.reloadFailures.Inc()
}

// SnapshotConfirmed resets the snapshot age. Call it when a version check finds
// that the loaded snapshot still matches the database.
func (m *Metrics) SnapshotConfirmed() {
	now := time.Now()
	m.snapshotConfirmedAt.Store(&now)
}

func (m *Metrics) snapshotAge() float64 {
	at := m.snapshotConfirmedAt.Load()
	if at == nil {
		return math.NaN()
	}
	return time.Since(*at).Seconds()
}
