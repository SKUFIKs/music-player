package recommendation

import (
	"sync"
	"time"
)

type servedMetricCall struct {
	bucket   string
	provider string
	count    int
}

type outcomeMetricCall struct {
	bucket   string
	provider string
	outcome  string
}

type relatedMetricCall struct {
	provider string
	count    int
}

type externalMetricCall struct {
	provider string
	status   string
}

type cacheMetricCall struct {
	cache  string
	result string
}

type recordingMetrics struct {
	mu                  sync.Mutex
	waveRequests        []bool
	generationDurations []time.Duration
	itemsServed         []servedMetricCall
	outcomes            []outcomeMetricCall
	relatedIngested     []relatedMetricCall
	externalRequests    []externalMetricCall
	cacheEvents         []cacheMetricCall
}

type metricsSnapshot struct {
	waveRequests        []bool
	generationDurations []time.Duration
	itemsServed         []servedMetricCall
	outcomes            []outcomeMetricCall
	relatedIngested     []relatedMetricCall
	externalRequests    []externalMetricCall
	cacheEvents         []cacheMetricCall
}

func (m *recordingMetrics) RecordWaveRequest(coldStart bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.waveRequests = append(m.waveRequests, coldStart)
}

func (m *recordingMetrics) ObserveWaveGeneration(duration time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.generationDurations = append(m.generationDurations, duration)
}

func (m *recordingMetrics) AddRecoItemsServed(bucket, provider string, count int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.itemsServed = append(m.itemsServed, servedMetricCall{bucket: bucket, provider: provider, count: count})
}

func (m *recordingMetrics) RecordRecoOutcome(bucket, provider, outcome string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.outcomes = append(m.outcomes, outcomeMetricCall{bucket: bucket, provider: provider, outcome: outcome})
}

func (m *recordingMetrics) AddRecoRelatedIngested(provider string, count int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.relatedIngested = append(m.relatedIngested, relatedMetricCall{provider: provider, count: count})
}

func (m *recordingMetrics) RecordExternalAPIRequest(provider, status string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.externalRequests = append(m.externalRequests, externalMetricCall{provider: provider, status: status})
}

func (m *recordingMetrics) RecordCacheEvent(cache, result string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cacheEvents = append(m.cacheEvents, cacheMetricCall{cache: cache, result: result})
}

func (m *recordingMetrics) snapshot() metricsSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return metricsSnapshot{
		waveRequests:        append([]bool(nil), m.waveRequests...),
		generationDurations: append([]time.Duration(nil), m.generationDurations...),
		itemsServed:         append([]servedMetricCall(nil), m.itemsServed...),
		outcomes:            append([]outcomeMetricCall(nil), m.outcomes...),
		relatedIngested:     append([]relatedMetricCall(nil), m.relatedIngested...),
		externalRequests:    append([]externalMetricCall(nil), m.externalRequests...),
		cacheEvents:         append([]cacheMetricCall(nil), m.cacheEvents...),
	}
}

func (m *recordingMetrics) countExternal(provider, status string) int {
	snapshot := m.snapshot()
	count := 0
	for _, call := range snapshot.externalRequests {
		if call.provider == provider && call.status == status {
			count++
		}
	}
	return count
}

func (m *recordingMetrics) countCache(cache, result string) int {
	snapshot := m.snapshot()
	count := 0
	for _, call := range snapshot.cacheEvents {
		if call.cache == cache && call.result == result {
			count++
		}
	}
	return count
}
