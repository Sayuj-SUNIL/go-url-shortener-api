package middleware

import (
	"log"
	"net/http"
	"time"
)

// responseWriter captures the HTTP status code.
type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *responseWriter) WriteHeader(statusCode int) {
	if rw.statusCode != 0 {
		return
	}
	rw.statusCode = statusCode
	rw.ResponseWriter.WriteHeader(statusCode)
}

func (rw *responseWriter) Write(data []byte) (int, error) {
	if rw.statusCode == 0 {
		rw.WriteHeader(http.StatusOK)
	}

	return rw.ResponseWriter.Write(data)
}

func Logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		start := time.Now()

		wrappedWriter := &responseWriter{
			ResponseWriter: w,
		}

		next.ServeHTTP(wrappedWriter, r)

		duration := time.Since(start)

		status := wrappedWriter.statusCode
		if status == 0 {
			status = http.StatusOK
		}

		log.Printf(
			"Method=%s Path=%s Status=%d Duration=%s",
			r.Method,
			r.URL.Path,
			status,
			duration,
		)
	})
}
