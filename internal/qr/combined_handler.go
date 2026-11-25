package qr

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"go-API-hosting-project/internal/urlshortener"
)

type CombinedHandler struct {
	shortener     *urlshortener.Service
	qrService     *Service
	publicBaseURL string
}

func NewCombinedHandler(
	shortener *urlshortener.Service,
	qrService *Service,
	publicBaseURL string,
) *CombinedHandler {
	return &CombinedHandler{
		shortener:     shortener,
		qrService:     qrService,
		publicBaseURL: strings.TrimRight(publicBaseURL, "/"),
	}
}

type combinedResponse struct {
	ShortCode   string `json:"short_code"`
	ShortURL    string `json:"short_url"`
	OriginalURL string `json:"original_url"`
	QRCode      string `json:"qr_code"`
}

func (h *CombinedHandler) Generate(w http.ResponseWriter, r *http.Request) {
	// Limit request body size.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req qrRequest

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Reject multiple JSON objects in one request.
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "Request must contain only one JSON object", http.StatusBadRequest)
		return
	}

	// 1. Create and persist the shortened URL.
	shortURL, err := h.shortener.CreateShortURL(r.Context(), req.URL)
	if err != nil {
		if errors.Is(err, urlshortener.ErrInvalidURL) {
			http.Error(w, "Please provide a valid HTTP or HTTPS URL", http.StatusBadRequest)
			return
		}

		http.Error(w, "Could not create short URL", http.StatusInternalServerError)
		return
	}

	// 2. Construct the complete shortened URL.
	fullShortURL := h.publicBaseURL + "/" + shortURL.ShortCode

	// 3. Generate a QR code containing the shortened URL.
	pngBytes, err := h.qrService.GeneratePNG(fullShortURL)
	if err != nil {
		http.Error(w, "Could not generate QR code", http.StatusInternalServerError)
		return
	}

	// 4. Encode the PNG as Base64 for the JSON response.
	qrData := "data:image/png;base64," +
		base64.StdEncoding.EncodeToString(pngBytes)

	response := combinedResponse{
		ShortCode:   shortURL.ShortCode,
		ShortURL:    fullShortURL,
		OriginalURL: shortURL.OriginalURL,
		QRCode:      qrData,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)

	if err := json.NewEncoder(w).Encode(response); err != nil {
		// The response may already have been partially written.
		return
	}
}
