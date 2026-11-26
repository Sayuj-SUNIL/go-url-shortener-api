package middleware

import (
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestMetricsRecord(t *testing.T) {
	metrics := NewMetrics()

	metrics.Record("GET", http.StatusOK, 10*time.Millisecond)
	metrics.Record("GET", http.StatusFound, 20*time.Millisecond)
	metrics.Record("POST", http.StatusBadRequest, 30*time.Millisecond)
	metrics.Record("GET", http.StatusInternalServerError, 40*time.Millisecond)

	snapshot := metrics.Snapshot()

	if snapshot.TotalRequests != 4 {
		t.Fatalf("expected 4 requests, got %d", snapshot.TotalRequests)
	}

	if snapshot.SuccessRequests != 1 {
		t.Fatalf("expected 1 successful request, got %d", snapshot.SuccessRequests)
	}

	if snapshot.RedirectRequests != 1 {
		t.Fatalf("expected 1 redirect, got %d", snapshot.RedirectRequests)
	}

	if snapshot.ClientErrors != 1 {
		t.Fatalf("expected 1 client error, got %d", snapshot.ClientErrors)
	}

	if snapshot.ServerErrors != 1 {
		t.Fatalf("expected 1 server error, got %d", snapshot.ServerErrors)
	}

	if snapshot.AverageResponseTime != "25ms" {
		t.Fatalf("expected average 25ms, got %s", snapshot.AverageResponseTime)
	}
}

func TestMetricsConcurrentRequests(t *testing.T) {
	metrics := NewMetrics()

	const requestCount = 1000

	var wg sync.WaitGroup

	for i := 0; i < requestCount; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()
			metrics.Record("GET", http.StatusOK, time.Millisecond)
		}()
	}

	wg.Wait()

	snapshot := metrics.Snapshot()

	if snapshot.TotalRequests != requestCount {
		t.Fatalf("expected %d requests, got %d",
			requestCount, snapshot.TotalRequests)
	}
}
