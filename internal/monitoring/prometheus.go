package monitoring

import (
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type PrometheusMetrics struct {
	registry        *prometheus.Registry
	httpRequests    *prometheus.CounterVec
	requestDuration *prometheus.HistogramVec
	startedAt       time.Time
}

func NewPrometheusMetrics(db *sql.DB) *PrometheusMetrics {
	registry := prometheus.NewRegistry()

	metrics := &PrometheusMetrics{
		registry:  registry,
		startedAt: time.Now(),

		httpRequests: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "http_requests_total",
				Help: "Total number of HTTP requests.",
			},
			[]string{"method", "route", "status_code"},
		),

		requestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "http_request_duration_seconds",
				Help:    "HTTP request duration in seconds.",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"method", "route"},
		),
	}

	// HTTP metrics
	registry.MustRegister(metrics.httpRequests)
	registry.MustRegister(metrics.requestDuration)

	// Go runtime metrics: goroutines, memory, GC and more.
	registry.MustRegister(prometheus.NewGoCollector())

	// Database connection-pool metrics.
	registry.MustRegister(
		prometheus.NewGaugeFunc(
			prometheus.GaugeOpts{
				Name: "db_connections_open",
				Help: "Number of open database connections.",
			},
			func() float64 {
				return float64(db.Stats().OpenConnections)
			},
		),
		prometheus.NewGaugeFunc(
			prometheus.GaugeOpts{
				Name: "db_connections_in_use",
				Help: "Number of database connections currently in use.",
			},
			func() float64 {
				return float64(db.Stats().InUse)
			},
		),
		prometheus.NewGaugeFunc(
			prometheus.GaugeOpts{
				Name: "db_connections_idle",
				Help: "Number of idle database connections.",
			},
			func() float64 {
				return float64(db.Stats().Idle)
			},
		),
		prometheus.NewGaugeFunc(
			prometheus.GaugeOpts{
				Name: "db_connections_max_open",
				Help: "Maximum number of open database connections.",
			},
			func() float64 {
				return float64(db.Stats().MaxOpenConnections)
			},
		),
		prometheus.NewGaugeFunc(
			prometheus.GaugeOpts{
				Name: "db_connection_wait_count",
				Help: "Cumulative number of waits for a database connection.",
			},
			func() float64 {
				return float64(db.Stats().WaitCount)
			},
		),
		prometheus.NewGaugeFunc(
			prometheus.GaugeOpts{
				Name: "db_connection_wait_duration_seconds",
				Help: "Cumulative time spent waiting for database connections.",
			},
			func() float64 {
				return db.Stats().WaitDuration.Seconds()
			},
		),
	)

	// Application uptime.
	registry.MustRegister(
		prometheus.NewGaugeFunc(
			prometheus.GaugeOpts{
				Name: "app_uptime_seconds",
				Help: "Application uptime in seconds.",
			},
			func() float64 {
				return time.Since(metrics.startedAt).Seconds()
			},
		),
	)

	return metrics
}

// Handler exposes the Prometheus metrics endpoint.
func (m *PrometheusMetrics) Handler() http.Handler {
	return promhttp.HandlerFor(
		m.registry,
		promhttp.HandlerOpts{},
	)
}

// Middleware records HTTP request counts and response durations.
func (m *PrometheusMetrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Do not count Prometheus scraping requests.
		if r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}

		start := time.Now()

		recorder := &statusRecorder{
			ResponseWriter: w,
		}

		next.ServeHTTP(recorder, r)

		status := recorder.statusCode
		if status == 0 {
			status = http.StatusOK
		}

		route := r.Pattern
		if route == "" {
			route = "unmatched"
		}

		m.httpRequests.WithLabelValues(
			r.Method,
			route,
			strconv.Itoa(status),
		).Inc()

		m.requestDuration.WithLabelValues(
			r.Method,
			route,
		).Observe(time.Since(start).Seconds())
	})
}

type statusRecorder struct {
	http.ResponseWriter
	statusCode int
}

func (r *statusRecorder) WriteHeader(statusCode int) {
	if r.statusCode != 0 {
		return
	}

	r.statusCode = statusCode
	r.ResponseWriter.WriteHeader(statusCode)
}

func (r *statusRecorder) Write(data []byte) (int, error) {
	if r.statusCode == 0 {
		r.WriteHeader(http.StatusOK)
	}

	return r.ResponseWriter.Write(data)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}
