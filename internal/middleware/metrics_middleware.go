package middleware

import (
	"net/http"
	"time"
)

func (m *Metrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		wrapped := &responseWriter{
			ResponseWriter: w,
		}

		next.ServeHTTP(wrapped, r)

		duration := time.Since(start)

		status := wrapped.statusCode
		if status == 0 {
			status = http.StatusOK
		}

		m.Record(r.Method, status, duration)
	})
}
