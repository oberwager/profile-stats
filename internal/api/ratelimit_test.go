package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// clientIP tests

func TestClientIP_XForwardedFor(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := clientIP(r); got != "1.2.3.4" {
		t.Fatalf("got %q, want 1.2.3.4", got)
	}
}

func TestClientIP_XForwardedForMultiple(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-Forwarded-For", "1.2.3.4, 10.0.0.1, 172.16.0.1")
	if got := clientIP(r); got != "1.2.3.4" {
		t.Fatalf("got %q, want 1.2.3.4 (first entry)", got)
	}
}

func TestClientIP_RemoteAddr(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "5.6.7.8:12345"
	if got := clientIP(r); got != "5.6.7.8" {
		t.Fatalf("got %q, want 5.6.7.8", got)
	}
}

func TestClientIP_XFFTakesPriorityOverRemoteAddr(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "5.6.7.8:12345"
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := clientIP(r); got != "1.2.3.4" {
		t.Fatalf("got %q, want 1.2.3.4", got)
	}
}

// rateLimiter.allow tests

func newLimiter() *rateLimiter {
	return &rateLimiter{visitors: make(map[string]*rlVisitor)}
}

func TestAllow_FirstRequestAllowed(t *testing.T) {
	rl := newLimiter()
	if !rl.allow("1.1.1.1") {
		t.Fatal("first request should be allowed")
	}
}

func TestAllow_BurstAllowed(t *testing.T) {
	rl := newLimiter()
	for i := range rlBurst {
		if !rl.allow("1.1.1.1") {
			t.Fatalf("request %d within burst should be allowed", i+1)
		}
	}
}

func TestAllow_BurstExceeded(t *testing.T) {
	rl := newLimiter()
	for range rlBurst {
		rl.allow("1.1.1.1")
	}
	if rl.allow("1.1.1.1") {
		t.Fatal("request beyond burst should be denied")
	}
}

func TestAllow_DifferentIPsIndependent(t *testing.T) {
	rl := newLimiter()
	for range rlBurst {
		rl.allow("1.1.1.1")
	}
	// exhausted for 1.1.1.1, but 2.2.2.2 is fresh
	if !rl.allow("2.2.2.2") {
		t.Fatal("unrelated IP should not be rate limited")
	}
}

func TestAllow_TokenRefill(t *testing.T) {
	rl := newLimiter()
	for range rlBurst {
		rl.allow("1.1.1.1")
	}
	// manually backdate lastSeen to simulate time passing
	rl.mu.Lock()
	rl.visitors["1.1.1.1"].lastSeen = time.Now().Add(-2 * time.Second)
	rl.mu.Unlock()

	if !rl.allow("1.1.1.1") {
		t.Fatal("token should have refilled after 2 seconds at rate 1/s")
	}
}

// RateLimitMiddleware tests

func TestRateLimitMiddleware_OPTIONSExempt(t *testing.T) {
	handler := RateLimitMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Exhaust the limiter for this IP first.
	for i := range rlBurst+5 {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "9.9.9.9:1"
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, r)
		_ = i
	}

	// OPTIONS should bypass the limiter even after exhaustion.
	r := httptest.NewRequest(http.MethodOptions, "/", nil)
	r.RemoteAddr = "9.9.9.9:1"
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, r)
	if rr.Code != http.StatusOK {
		t.Fatalf("OPTIONS should be exempt, got %d", rr.Code)
	}
}

func TestRateLimitMiddleware_ExceededReturns429(t *testing.T) {
	handler := RateLimitMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	var lastCode int
	for range rlBurst + 5 {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "8.8.8.8:1"
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, r)
		lastCode = rr.Code
	}
	if lastCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after burst exceeded, got %d", lastCode)
	}
}
