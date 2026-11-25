package urlshortener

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

type shortenRequest struct {
	URL string `json:"url"`
}

type shortenResponse struct {
	ShortCode   string `json:"short_code"`
	ShortURL    string `json:"short_url"`
	OriginalURL string `json:"original_url"`
	CreatedAt   string `json:"created_at"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

// POST /api/v1/shorten
func (h *Handler) Shorten(w http.ResponseWriter, r *http.Request) {

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req shortenRequest

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid request body",
		})
		return
	}

	// Ensure the request contains only one JSON object.
	if err := decoder.Decode(&struct{}{}); err != nil && !errors.Is(err, http.ErrBodyReadAfterClose) {
		if err.Error() != "EOF" {
			writeJSON(w, http.StatusBadRequest, errorResponse{
				Error: "request must contain only one JSON object",
			})
			return
		}
	}

	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "request must contain only one JSON object",
		})
		return
	}

	createdURL, err := h.service.CreateShortURL(r.Context(), req.URL)
	if err != nil {
		if errors.Is(err, ErrInvalidURL) {
			writeJSON(w, http.StatusBadRequest, errorResponse{
				Error: "please provide a valid HTTP or HTTPS URL",
			})
			return
		}

		writeJSON(w, http.StatusInternalServerError, errorResponse{
			Error: "could not create short URL",
		})
		return
	}

	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}

	response := shortenResponse{
		ShortCode:   createdURL.ShortCode,
		ShortURL:    scheme + "://" + r.Host + "/" + createdURL.ShortCode,
		OriginalURL: createdURL.OriginalURL,
		CreatedAt:   createdURL.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}

	writeJSON(w, http.StatusCreated, response)
}

// GET /{code}

func (h *Handler) Redirect(w http.ResponseWriter, r *http.Request) {
	shortCode := r.PathValue("code")

	var (
		originalURL string
		err         error
	)

	// Count GET requests, but don't count HEAD requests.
	if r.Method == http.MethodHead {
		originalURL, err = h.service.GetOriginalURL(r.Context(), shortCode)
	} else {
		originalURL, err = h.service.GetOriginalURLAndTrackClick(
			r.Context(),
			shortCode,
		)
	}

	if err != nil {
		if errors.Is(err, ErrURLNotFound) {
			http.Error(w, "Short URL not found or expired", http.StatusNotFound)
			return
		}

		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, originalURL, http.StatusFound)
}
