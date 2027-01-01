package telemetry

import "github.com/prometheus/client_golang/prometheus"

const (
	dbPoolStateAcquired = "acquired"
	dbPoolStateIdle     = "idle"
	dbPoolStateTotal    = "total"
	dbPoolStateMax      = "max"
)

// poolStats is the subset of pgxpool.Stat needed for the database pool gauge.
type poolStats interface {
	AcquiredConns() int32
	IdleConns() int32
	TotalConns() int32
	MaxConns() int32
}

// dbPoolCollector reads pool statistics on every scrape so exported values
// reflect the current state rather than a snapshot taken at startup.
type dbPoolCollector struct {
	desc  *prometheus.Desc
	stats func() poolStats
}

func newDBPoolCollector(stats func() poolStats) *dbPoolCollector {
	return &dbPoolCollector{
		desc: prometheus.NewDesc(
			"db_pool_conns",
			"Current number of database pool connections by state.",
			[]string{"state"},
			nil,
		),
		stats: stats,
	}
}

func (c *dbPoolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.desc
}

func (c *dbPoolCollector) Collect(ch chan<- prometheus.Metric) {
	if c.stats == nil {
		return
	}

	stats := c.stats()
	if stats == nil {
		return
	}

	ch <- prometheus.MustNewConstMetric(
		c.desc,
		prometheus.GaugeValue,
		float64(stats.AcquiredConns()),
		dbPoolStateAcquired,
	)
	ch <- prometheus.MustNewConstMetric(
		c.desc,
		prometheus.GaugeValue,
		float64(stats.IdleConns()),
		dbPoolStateIdle,
	)
	ch <- prometheus.MustNewConstMetric(
		c.desc,
		prometheus.GaugeValue,
		float64(stats.TotalConns()),
		dbPoolStateTotal,
	)
	ch <- prometheus.MustNewConstMetric(
		c.desc,
		prometheus.GaugeValue,
		float64(stats.MaxConns()),
		dbPoolStateMax,
	)
}
