package monitoring

import (
	"context"
	"database/sql"
	"encoding/json"
	"go-API-hosting-project/internal/middleware"
	"net/http"
	"runtime"
	"time"
)

type Handler struct {
	repo     *Repository
	dbPinger interface {
		PingContext(context.Context) error
		Stats() sql.DBStats
	}
	startedAt time.Time
	metrics   *middleware.Metrics

	// redisPing is nil when Redis is not configured.
	redisPing func(context.Context) error
}

// NewHandler creates the monitoring handler. redisPing may be nil when
// Redis is not configured.
func NewHandler(repo *Repository, dbPinger interface {
	PingContext(context.Context) error
	Stats() sql.DBStats
}, metrics *middleware.Metrics, redisPing func(context.Context) error) *Handler {
	return &Handler{
		repo:      repo,
		dbPinger:  dbPinger,
		startedAt: time.Now(),
		metrics:   metrics,
		redisPing: redisPing,
	}
}

func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	// Redis is optional: the API falls back to Postgres without it, so a
	// Redis outage is reported as "degraded" but never fails the check.
	redisStatus := "disabled"
	if h.redisPing != nil {
		redisStatus = "connected"
		if err := h.redisPing(ctx); err != nil {
			redisStatus = "disconnected"
		}
	}

	if err := h.dbPinger.PingContext(ctx); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)

		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":          "unhealthy",
			"database_status": "disconnected",
			"redis_status":    redisStatus,
		})
		return
	}

	status := "healthy"
	if redisStatus == "disconnected" {
		status = "degraded"
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":          status,
		"database_status": "connected",
		"redis_status":    redisStatus,
	})
}

func (h *Handler) Stats(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	stats, err := h.repo.GetStats(ctx)
	if err != nil {
		http.Error(
			w,
			"Could not retrieve application statistics",
			http.StatusServiceUnavailable,
		)
		return
	}

	response := map[string]interface{}{
		"total_urls":    stats.TotalURLs,
		"active_urls":   stats.ActiveURLs,
		"expired_urls":  stats.ExpiredURLs,
		"inactive_urls": stats.InactiveURLs,
		"total_clicks":  stats.TotalClicks,
		"uptime":        time.Since(h.startedAt).Round(time.Second).String(),
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_ = json.NewEncoder(w).Encode(response)
}

func (h *Handler) RequestMetrics(w http.ResponseWriter, r *http.Request) {
	snapshot := h.metrics.Snapshot()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_ = json.NewEncoder(w).Encode(snapshot)
}

func (h *Handler) DatabaseStats(
	w http.ResponseWriter,
	r *http.Request,
) {
	stats := h.dbPinger.Stats()

	response := map[string]interface{}{
		"open_connections":     stats.OpenConnections,
		"in_use":               stats.InUse,
		"idle":                 stats.Idle,
		"wait_count":           stats.WaitCount,
		"wait_duration_ms":     float64(stats.WaitDuration.Milliseconds()),
		"max_open_connections": stats.MaxOpenConnections,
		"max_idle_closed":      stats.MaxIdleClosed,
		"max_lifetime_closed":  stats.MaxLifetimeClosed,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_ = json.NewEncoder(w).Encode(response)
}

func (h *Handler) RuntimeStats(
	w http.ResponseWriter,
	r *http.Request,
) {
	var memStats runtime.MemStats

	// Collect current Go runtime memory statistics.
	runtime.ReadMemStats(&memStats)

	// Calculate application uptime.
	uptime := time.Since(h.startedAt).Seconds()

	response := map[string]interface{}{
		// Application execution
		"goroutines": runtime.NumGoroutine(),

		// Memory statistics (bytes)
		"memory": map[string]uint64{
			"heap_alloc_bytes":    memStats.HeapAlloc,
			"heap_inuse_bytes":    memStats.HeapInuse,
			"heap_sys_bytes":      memStats.HeapSys,
			"stack_inuse_bytes":   memStats.StackInuse,
			"total_alloc_bytes":   memStats.TotalAlloc,
			"system_memory_bytes": memStats.Sys,
		},

		// Garbage collection statistics
		"garbage_collection": map[string]interface{}{
			"gc_cycles":         memStats.NumGC,
			"forced_gc_cycles":  memStats.NumForcedGC,
			"gc_pause_total_ms": float64(memStats.PauseTotalNs) / 1e6,
		},

		// Application uptime
		"uptime_seconds": uptime,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_ = json.NewEncoder(w).Encode(response)
}
