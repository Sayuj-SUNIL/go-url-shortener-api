package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/joho/godotenv"

	"go-API-hosting-project/internal/database"
	"go-API-hosting-project/internal/middleware"
	"go-API-hosting-project/internal/monitoring"
	"go-API-hosting-project/internal/qr"
	"go-API-hosting-project/internal/urlshortener"
)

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

	// Initialise application layers
	repo := urlshortener.NewRepository(db)

	service := urlshortener.NewService(repo)

	handler := urlshortener.NewHandler(service)
	metrics := middleware.NewMetrics()
	promMetrics := monitoring.NewPrometheusMetrics(db)

	// Initialise monitoring layers
	monitoringRepo := monitoring.NewRepository(db)
	monitoringHandler := monitoring.NewHandler(
		monitoringRepo,
		db,
		metrics,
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

	// Initialise rate limiter
	limiter := middleware.NewRateLimiter(60, 1)

	// Apply middleware
	var app http.Handler = mux
	app = limiter.Middleware(app)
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

	log.Printf("HTTP server starting on port %s", port)

	if err := server.ListenAndServe(); err != nil &&
		err != http.ErrServerClosed {
		log.Fatalf("HTTP server failed: %v", err)
	}
}
