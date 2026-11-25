package qr

import (
	"bytes"
	"image/png"
	"testing"
)

func TestGeneratePNG(t *testing.T) {

	service := NewService()

	pngBytes, err := service.GeneratePNG("https://google.com")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify that the returned bytes are a valid PNG.
	config, err := png.DecodeConfig(bytes.NewReader(pngBytes))

	if err != nil {
		t.Fatalf("invalid PNG image: %v", err)
	}

	if config.Width != qrSize || config.Height != qrSize {
		t.Fatalf(
			"expected %dx%d, got %dx%d",
			qrSize,
			qrSize,
			config.Width,
			config.Height,
		)
	}
}

func TestGeneratePNGInvalidURL(t *testing.T) {

	service := NewService()

	_, err := service.GeneratePNG("not-a-valid-url")

	if err == nil {
		t.Fatal("expected invalid URL error")
	}
}
