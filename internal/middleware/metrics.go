package middleware

import (
	"sync"
	"sync/atomic"
	"time"
)

type Metrics struct {
	totalRequests    atomic.Int64
	successRequests  atomic.Int64
	redirectRequests atomic.Int64
	clientErrors     atomic.Int64
	serverErrors     atomic.Int64

	mu sync.RWMutex

	requestsByMethod map[string]int64
	requestsByStatus map[int]int64

	totalResponseTime time.Duration
	maxResponseTime   time.Duration

	startedAt time.Time
}

type MetricsSnapshot struct {
	TotalRequests       int64            `json:"total_requests"`
	SuccessRequests     int64            `json:"success_requests"`
	ClientErrors        int64            `json:"client_errors"`
	ServerErrors        int64            `json:"server_errors"`
	RequestsPerSecond   float64          `json:"requests_per_second"`
	AverageResponseTime string           `json:"average_response_time"`
	MaxResponseTime     string           `json:"max_response_time"`
	RequestsByMethod    map[string]int64 `json:"requests_by_method"`
	RequestsByStatus    map[int]int64    `json:"requests_by_status"`
	RedirectRequests    int64            `json:"redirect_requests"`
}

func NewMetrics() *Metrics {
	return &Metrics{
		requestsByMethod: make(map[string]int64),
		requestsByStatus: make(map[int]int64),
		startedAt:        time.Now(),
	}
}

func (m *Metrics) Record(
	method string,
	status int,
	duration time.Duration,
) {
	m.totalRequests.Add(1)

	switch {
	case status >= 200 && status < 300:
		m.successRequests.Add(1)
	case status >= 300 && status < 400:
		m.redirectRequests.Add(1)
	case status >= 400 && status < 500:
		m.clientErrors.Add(1)

	case status >= 500 && status < 600:
		m.serverErrors.Add(1)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.requestsByMethod[method]++
	m.requestsByStatus[status]++

	m.totalResponseTime += duration

	if duration > m.maxResponseTime {
		m.maxResponseTime = duration
	}
}

func (m *Metrics) Snapshot() MetricsSnapshot {
	total := m.totalRequests.Load()

	elapsed := time.Since(m.startedAt).Seconds()

	var requestsPerSecond float64
	var averageResponseTime time.Duration

	if elapsed > 0 {
		requestsPerSecond = float64(total) / elapsed
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if total > 0 {
		averageResponseTime = m.totalResponseTime / time.Duration(total)
	}

	methods := make(map[string]int64, len(m.requestsByMethod))
	for method, count := range m.requestsByMethod {
		methods[method] = count
	}

	statuses := make(map[int]int64, len(m.requestsByStatus))
	for status, count := range m.requestsByStatus {
		statuses[status] = count
	}

	return MetricsSnapshot{
		TotalRequests:       total,
		SuccessRequests:     m.successRequests.Load(),
		ClientErrors:        m.clientErrors.Load(),
		ServerErrors:        m.serverErrors.Load(),
		RequestsPerSecond:   requestsPerSecond,
		AverageResponseTime: averageResponseTime.String(),
		MaxResponseTime:     m.maxResponseTime.String(),
		RequestsByMethod:    methods,
		RequestsByStatus:    statuses,
		RedirectRequests:    m.redirectRequests.Load(),
	}
}
