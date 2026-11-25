package qr

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{
		service: service,
	}
}

type qrRequest struct {
	URL string `json:"url"`
}

func (h *Handler) Generate(w http.ResponseWriter, r *http.Request) {

	// Limit request body to 1 MB.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req qrRequest

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&req); err != nil {
		http.Error(
			w,
			"Invalid request body",
			http.StatusBadRequest,
		)
		return
	}

	// Ensure there is only one JSON object.
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(
			w,
			"Request must contain only one JSON object",
			http.StatusBadRequest,
		)
		return
	}

	// Generate QR code.
	png, err := h.service.GeneratePNG(req.URL)

	if err != nil {
		if errors.Is(err, ErrInvalidURL) {
			http.Error(
				w,
				"Please provide a valid HTTP or HTTPS URL",
				http.StatusBadRequest,
			)
			return
		}

		http.Error(
			w,
			"Could not generate QR code",
			http.StatusInternalServerError,
		)
		return
	}

	// Return PNG image.
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Disposition", "inline; filename=qrcode.png")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
}
