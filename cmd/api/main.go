package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"go-API-hosting-project/internal/database"
	"go-API-hosting-project/internal/middleware"
	"go-API-hosting-project/internal/monitoring"
	"go-API-hosting-project/internal/qr"
	"go-API-hosting-project/internal/urlshortener"
)

// shutdownTimeout is how long in-flight requests get to finish after a
// shutdown signal before the server closes remaining connections.
const shutdownTimeout = 15 * time.Second

// clickFlushInterval is how often buffered clicks are written from Redis to
// Postgres. It is also the most clicks-worth of time lost if Redis crashes.
const clickFlushInterval = 5 * time.Second

func main() {

	// Configure logger
	log.SetFlags(log.Ldate | log.Ltime | log.Lshortfile)

	log.Println("Starting Go API application...")

	// Load environment variables
	if err := godotenv.Load(); err != nil {
		log.Printf("Warning: .env file not loaded: %v", err)
	}

	// Connect to PostgreSQL
	db, err := database.Connect()
	if err != nil {
		log.Fatalf("PostgreSQL connection failed: %v", err)
	}
	defer db.Close()

	log.Println("Successfully connected to PostgreSQL")

	// Connect to Redis (optional). Without it, the API runs on Postgres
	// alone; if it is configured but down, features fall back per request.
	rdb, err := database.ConnectRedis()
	switch {
	case rdb == nil:
		log.Println("REDIS_ADDR not set: running without Redis")
	case err != nil:
		log.Printf("Warning: Redis unavailable, falling back to Postgres until it recovers: %v", err)
	default:
		log.Println("Successfully connected to Redis")
	}
	if rdb != nil {
		defer rdb.Close()
	}

	// Initialise application layers
	repo := urlshortener.NewRepository(db)

	var (
		urlCache  *urlshortener.Cache
		redisPing func(context.Context) error
	)
	if rdb != nil {
		urlCache = urlshortener.NewCache(rdb)
		redisPing = func(ctx context.Context) error {
			return rdb.Ping(ctx).Err()
		}
	}

	service := urlshortener.NewService(repo, urlCache)

	handler := urlshortener.NewHandler(service)
	metrics := middleware.NewMetrics()
	promMetrics := monitoring.NewPrometheusMetrics(db)

	// Initialise monitoring layers
	monitoringRepo := monitoring.NewRepository(db)
	monitoringHandler := monitoring.NewHandler(
		monitoringRepo,
		db,
		metrics,
		redisPing,
	)

	// Initialise QR code handler
	qrService := qr.NewService()
	qrHandler := qr.NewHandler(qrService)

	publicBaseURL := os.Getenv("PUBLIC_BASE_URL")
	if publicBaseURL == "" {
		publicBaseURL = "http://localhost:8080"
	}
	combinedHandler := qr.NewCombinedHandler(
		service,
		qrService,
		publicBaseURL,
	)

	// Register HTTP routes
	mux := http.NewServeMux()

	mux.HandleFunc("POST /api/v1/shorten", handler.Shorten)
	mux.HandleFunc("GET /{code}", handler.Redirect)
	mux.HandleFunc("POST /api/v1/qr", qrHandler.Generate)
	mux.HandleFunc("POST /api/v1/shorten/qr", combinedHandler.Generate)
	mux.HandleFunc("GET /health", monitoringHandler.Health)
	mux.HandleFunc("GET /api/v1/stats", monitoringHandler.Stats)
	mux.HandleFunc("GET /api/v1/metrics", monitoringHandler.RequestMetrics)
	mux.HandleFunc("GET /api/v1/metrics/database", monitoringHandler.DatabaseStats)
	mux.HandleFunc("GET /api/v1/metrics/runtime", monitoringHandler.RuntimeStats)
	mux.Handle("GET /metrics", promMetrics.Handler())

	// Initialise rate limiter: shared across instances via Redis when
	// available, otherwise per-instance in memory.
	const (
		rateLimitCapacity = 60
		rateLimitRefill   = 1 // tokens per second
	)

	var rateLimit func(http.Handler) http.Handler
	if rdb != nil {
		rateLimit = middleware.NewRedisRateLimiter(
			rdb,
			rateLimitCapacity,
			rateLimitRefill,
		).Middleware
	} else {
		rateLimit = middleware.NewRateLimiter(
			rateLimitCapacity,
			rateLimitRefill,
		).Middleware
	}

	// Start the background job that moves buffered clicks from Redis
	// into Postgres.
	flusherCtx, stopFlusher := context.WithCancel(context.Background())
	flusherDone := make(chan struct{})

	if urlCache != nil {
		flusher := urlshortener.NewClickFlusher(urlCache, repo, clickFlushInterval)
		go func() {
			defer close(flusherDone)
			flusher.Run(flusherCtx)
		}()
	} else {
		close(flusherDone)
	}

	// Apply middleware
	var app http.Handler = mux
	app = rateLimit(app)
	app = middleware.Logger(app)
	app = middleware.Recovery(app)
	app = metrics.Middleware(app)
	app = promMetrics.Middleware(app)

	// Start HTTP server
	// Get application port
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	server := &http.Server{
		Addr:              ":" + port,
		Handler:           app,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Cancel ctx when the process receives SIGINT (Ctrl+C) or SIGTERM
	// (sent by Docker, Kubernetes, systemd, etc.).
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	serverErr := make(chan error, 1)

	go func() {
		log.Printf("HTTP server starting on port %s", port)

		if err := server.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	// Wait for a shutdown signal or a server startup/runtime failure.
	select {
	case err := <-serverErr:
		if err != nil {
			// Return instead of log.Fatalf so deferred db.Close() still runs.
			log.Printf("HTTP server failed: %v", err)
			return
		}
	case <-ctx.Done():
		log.Println("Shutdown signal received, draining connections...")
	}

	// Restore default signal handling: a second Ctrl+C kills immediately.
	stop()

	shutdownCtx, cancel := context.WithTimeout(
		context.Background(),
		shutdownTimeout,
	)
	defer cancel()

	// Stop accepting new connections and wait for in-flight requests.
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("Graceful shutdown timed out, forcing close: %v", err)
		server.Close()
	}

	log.Println("HTTP server stopped")

	// No more requests can buffer clicks now; do a final flush to Postgres
	// before the deferred Redis/Postgres closes run.
	stopFlusher()
	<-flusherDone
}
