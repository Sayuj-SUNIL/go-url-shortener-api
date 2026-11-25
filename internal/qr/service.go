package qr

import (
	"errors"
	"net/url"

	qrcode "github.com/skip2/go-qrcode"
)

var ErrInvalidURL = errors.New("invalid URL")

const qrSize = 256

type Service struct{}

func NewService() *Service {
	return &Service{}
}

func (s *Service) GeneratePNG(rawURL string) ([]byte, error) {

	// Validate URL.
	parsedURL, err := url.ParseRequestURI(rawURL)
	if err != nil ||
		parsedURL.Host == "" ||
		(parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
		return nil, ErrInvalidURL
	}

	// Generate QR code as PNG bytes.
	png, err := qrcode.Encode(
		rawURL,
		qrcode.Medium,
		qrSize,
	)

	if err != nil {
		return nil, err
	}

	return png, nil
}
