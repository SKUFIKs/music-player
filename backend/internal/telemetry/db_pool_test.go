package telemetry

import (
	"fmt"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

type fakePoolStats struct {
	acquired int32
	idle     int32
	total    int32
	max      int32
}

func (s fakePoolStats) AcquiredConns() int32 { return s.acquired }
func (s fakePoolStats) IdleConns() int32     { return s.idle }
func (s fakePoolStats) TotalConns() int32    { return s.total }
func (s fakePoolStats) MaxConns() int32      { return s.max }

func assertDBPoolMetrics(t *testing.T, metrics *Metrics, stats fakePoolStats) {
	t.Helper()

	expected := fmt.Sprintf(`# HELP db_pool_conns Current number of database pool connections by state.
# TYPE db_pool_conns gauge
db_pool_conns{state="acquired"} %d
db_pool_conns{state="idle"} %d
db_pool_conns{state="total"} %d
db_pool_conns{state="max"} %d
`, stats.acquired, stats.idle, stats.total, stats.max)

	if err := testutil.GatherAndCompare(
		metrics.Registry,
		strings.NewReader(expected),
		"db_pool_conns",
	); err != nil {
		t.Fatalf("db_pool_conns mismatch: %v", err)
	}
}

func TestDBPoolCollectorReadsStatsOnEveryScrape(t *testing.T) {
	current := fakePoolStats{acquired: 4, idle: 6, total: 10, max: 20}
	calls := 0
	metrics := newMetrics(func() poolStats {
		calls++
		return current
	})

	assertDBPoolMetrics(t, metrics, current)
	if calls != 1 {
		t.Fatalf("stats provider calls after first scrape = %d, want 1", calls)
	}

	count, err := testutil.GatherAndCount(metrics.Registry, "db_pool_conns")
	if err != nil {
		t.Fatalf("GatherAndCount() error = %v", err)
	}
	if count != 4 {
		t.Fatalf("db_pool_conns sample count = %d, want 4", count)
	}

	callsBeforeSecondScrape := calls
	current = fakePoolStats{acquired: 1, idle: 2, total: 3, max: 20}
	assertDBPoolMetrics(t, metrics, current)
	if calls-callsBeforeSecondScrape != 1 {
		t.Fatalf(
			"stats provider calls during second scrape = %d, want 1",
			calls-callsBeforeSecondScrape,
		)
	}
}

func TestDBPoolCollectorOmitsSamplesWithoutPoolOrStats(t *testing.T) {
	tests := []struct {
		name    string
		metrics *Metrics
	}{
		{
			name:    "nil pool",
			metrics: New(nil),
		},
		{
			name: "nil stats",
			metrics: newMetrics(func() poolStats {
				return nil
			}),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			count, err := testutil.GatherAndCount(tc.metrics.Registry, "db_pool_conns")
			if err != nil {
				t.Fatalf("GatherAndCount() error = %v", err)
			}
			if count != 0 {
				t.Fatalf("db_pool_conns sample count = %d, want 0", count)
			}

			body := scrapeMetrics(t, tc.metrics).Body.String()
			if strings.Contains(body, "db_pool_conns") {
				t.Fatalf("metrics exposition unexpectedly contains db_pool_conns:\n%s", body)
			}
		})
	}
}
