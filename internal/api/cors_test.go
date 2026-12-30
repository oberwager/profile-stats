package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const testOrigin = "https://example.com"

func TestCORSMiddleware_HeadersOnGET(t *testing.T) {
	handler := CORSMiddleware(testOrigin)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, r)

	want := map[string]string{
		"Access-Control-Allow-Origin":  testOrigin,
		"Access-Control-Allow-Methods": "GET, OPTIONS",
		"Timing-Allow-Origin":          testOrigin,
	}
	for header, wantVal := range want {
		if got := rr.Header().Get(header); got != wantVal {
			t.Errorf("%s: got %q, want %q", header, got, wantVal)
		}
	}
	if rr.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200", rr.Code)
	}
}

func TestCORSMiddleware_OPTIONSReturns204(t *testing.T) {
	handler := CORSMiddleware(testOrigin)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// should not be reached for OPTIONS
		w.WriteHeader(http.StatusTeapot)
	}))

	r := httptest.NewRequest(http.MethodOptions, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, r)

	if rr.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS: got %d, want 204", rr.Code)
	}
	if got := rr.Header().Get("Access-Control-Allow-Origin"); got != testOrigin {
		t.Fatalf("CORS header missing on OPTIONS: got %q", got)
	}
}

func TestCORSMiddleware_PassesThroughToNext(t *testing.T) {
	const sentinel = "from-next"
	handler := CORSMiddleware(testOrigin)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Sentinel", sentinel)
		w.WriteHeader(http.StatusAccepted)
	}))

	r := httptest.NewRequest(http.MethodGet, "/test", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, r)

	if rr.Code != http.StatusAccepted {
		t.Fatalf("got %d, want 202", rr.Code)
	}
	if got := rr.Header().Get("X-Sentinel"); got != sentinel {
		t.Fatalf("next handler not called: X-Sentinel = %q", got)
	}
}

func TestCORSMiddleware_DifferentOrigins(t *testing.T) {
	origins := []string{
		"https://lucas.tools",
		"http://localhost:3000",
		"https://staging.example.com",
	}
	for _, origin := range origins {
		handler := CORSMiddleware(origin)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, r)
		if got := rr.Header().Get("Access-Control-Allow-Origin"); got != origin {
			t.Errorf("origin %q: got ACAO %q", origin, got)
		}
	}
}
