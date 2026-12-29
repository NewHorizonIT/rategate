package observability

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func scrape(t *testing.T, m *Metrics) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil)
	m.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

func wantLines(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains("\n"+body, "\n"+w+"\n") {
			t.Errorf("missing line %q in:\n%s", w, body)
		}
	}
}

func TestHandlerBeforeAnyEvent(t *testing.T) {
	wantLines(t, scrape(t, NewMetrics()),
		`rategate_requests_total{decision="allowed"} 0`,
		`rategate_requests_total{decision="blocked"} 0`,
		`rategate_requests_total{decision="shadow_blocked"} 0`,
		`rategate_requests_total{decision="error"} 0`,
		`rategate_redis_duration_seconds_count 0`,
		`rategate_snapshot_rules 0`,
		`rategate_snapshot_reload_duration_seconds_count 0`,
		`rategate_snapshot_reload_failures_total 0`,
		`rategate_snapshot_age_seconds NaN`,
	)
}

func TestHandlerAfterEvents(t *testing.T) {
	m := NewMetrics()
	m.RequestDecided(DecisionAllowed)
	m.RequestDecided(DecisionAllowed)
	m.RequestDecided(DecisionBlocked)
	m.RedisCalled(2 * time.Millisecond)
	m.RedisCalled(180 * time.Millisecond) // possible when redis.timeout is raised
	m.SnapshotReloaded(42, 500*time.Millisecond)
	m.SnapshotReloaded(40, 500*time.Millisecond) // replaces the count, not adds to it
	m.SnapshotReloadFailed()

	wantLines(t, scrape(t, m),
		`rategate_requests_total{decision="allowed"} 2`,
		`rategate_requests_total{decision="blocked"} 1`,
		`rategate_redis_duration_seconds_bucket{le="0.001"} 0`,
		`rategate_redis_duration_seconds_bucket{le="0.0025"} 1`,
		`rategate_redis_duration_seconds_bucket{le="0.1"} 1`,
		`rategate_redis_duration_seconds_bucket{le="0.25"} 2`,
		`rategate_snapshot_rules 40`,
		`rategate_snapshot_reload_duration_seconds_sum 1`,
		`rategate_snapshot_reload_duration_seconds_count 2`,
		`rategate_snapshot_reload_failures_total 1`,
	)
}

func TestSnapshotAge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewMetrics()
		wantAge := func(step string, want float64) {
			t.Helper()
			if got := m.snapshotAge(); got != want {
				t.Errorf("%s: age %v, want %v", step, got, want)
			}
		}

		m.SnapshotReloadFailed()
		if got := m.snapshotAge(); !math.IsNaN(got) {
			t.Errorf("before the first load: age %v, want NaN", got)
		}
		m.SnapshotReloaded(1, time.Second)
		wantAge("just loaded", 0)
		time.Sleep(30 * time.Second)
		wantAge("30s later", 30)
		m.SnapshotReloadFailed()
		wantAge("a failure does not reset", 30)
		m.SnapshotConfirmed()
		wantAge("a confirmation resets", 0)
	})
}

func TestMetricsAreIndependent(t *testing.T) {
	a, b := NewMetrics(), NewMetrics() // would panic on a shared registry
	a.RequestDecided(DecisionAllowed)
	wantLines(t, scrape(t, b), `rategate_requests_total{decision="allowed"} 0`)
}

func TestMetricNamesFollowConventions(t *testing.T) {
	problems, err := testutil.GatherAndLint(NewMetrics().registry)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Errorf("%s: %s", p.Metric, p.Text)
	}
}
