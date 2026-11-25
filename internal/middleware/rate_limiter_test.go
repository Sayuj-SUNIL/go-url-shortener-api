package middleware

import "testing"

func TestRateLimiter(t *testing.T) {
	limiter := NewRateLimiter(2, 1)

	// First request should be allowed.
	allowed, _ := limiter.Allow("192.168.1.1")
	if !allowed {
		t.Fatal("first request should be allowed")
	}

	// Second request should be allowed.
	allowed, _ = limiter.Allow("192.168.1.1")
	if !allowed {
		t.Fatal("second request should be allowed")
	}

	// Third request should be rejected.
	allowed, retryAfter := limiter.Allow("192.168.1.1")
	if allowed {
		t.Fatal("third request should be rejected")
	}

	if retryAfter < 1 {
		t.Fatal("expected a positive retry-after value")
	}

	// A different IP should have its own bucket.
	allowed, _ = limiter.Allow("192.168.1.2")
	if !allowed {
		t.Fatal("different IP should have an independent limit")
	}
}
