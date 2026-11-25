package urlshortener

import (
	"strings"
	"testing"
)

func TestGenerateShortCode(t *testing.T) {

	code, err := GenerateShortCode(8)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(code) != 8 {
		t.Fatalf("expected length 8, got %d", len(code))
	}

	for _, char := range code {
		if !strings.ContainsRune(charset, char) {
			t.Fatalf("invalid character: %c", char)
		}
	}
}

func TestGenerateShortCodeInvalidLength(t *testing.T) {

	_, err := GenerateShortCode(0)

	if err == nil {
		t.Fatal("expected error for invalid length")
	}
}
