package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/oberwager/profile-stats/internal/cache"
	"github.com/oberwager/profile-stats/internal/sources"
)

// newTestServer builds a Server with no-op upstreams and an empty cache.
// Tests that need data pre-seeded should call srv.cache.Set before making requests.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	return &Server{
		cache:         cache.New(),
		prometheus:    sources.NewPrometheusClient("http://127.0.0.1:0"),
		alertmanager:  sources.NewAlertmanagerClient("http://127.0.0.1:0"),
		uptimeKuma:    sources.NewUptimeKumaClient("http://127.0.0.1:0", ""),
		github:        sources.NewGitHubClient("", "testowner"),
		managedRepos:  []string{"repo1"},
		owner:         "testowner",
		allowedOrigin: "https://example.com",
		version:       "test",
		startedAt:     time.Now(),
	}
}

func do(t *testing.T, handler http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, r)
	return rr
}

// --- /health ---

func TestHealthEndpoint(t *testing.T) {
	srv := newTestServer(t)
	rr := do(t, srv.Routes(), http.MethodGet, "/health")

	if rr.Code != http.StatusOK {
		t.Fatalf("got %d, want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type: got %q, want application/json", ct)
	}

	var body HealthResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if body.Status != "ok" {
		t.Fatalf("status: got %q, want ok", body.Status)
	}
	if body.Version != "test" {
		t.Fatalf("version: got %q, want test", body.Version)
	}
}

// --- cached data endpoints ---

var validStatsPayload = []byte(`{"cached_at":"2024-01-01T00:00:00Z","cluster":{},"pipeline":{"repos":[]},"services":{"services":[]},"last_worked_on":{}}`)

func TestStatsEndpoint_CacheHit(t *testing.T) {
	srv := newTestServer(t)
	srv.cache.Set("stats", validStatsPayload, time.Minute)

	rr := do(t, srv.Routes(), http.MethodGet, "/v1/stats")

	if rr.Code != http.StatusOK {
		t.Fatalf("got %d, want 200", rr.Code)
	}
	if rr.Body.String() != string(validStatsPayload) {
		t.Fatalf("body mismatch:\ngot  %s\nwant %s", rr.Body.String(), validStatsPayload)
	}
}

func TestClusterEndpoint_CacheHit(t *testing.T) {
	srv := newTestServer(t)
	payload := []byte(`{"cpu_usage_pct":42.5}`)
	srv.cache.Set("cluster", payload, time.Minute)

	rr := do(t, srv.Routes(), http.MethodGet, "/v1/cluster")

	if rr.Code != http.StatusOK {
		t.Fatalf("got %d, want 200", rr.Code)
	}
	if rr.Body.String() != string(payload) {
		t.Fatalf("unexpected body: %s", rr.Body.String())
	}
}

func TestPipelineEndpoint_CacheHit(t *testing.T) {
	srv := newTestServer(t)
	payload := []byte(`{"repos":[]}`)
	srv.cache.Set("pipeline", payload, time.Minute)

	rr := do(t, srv.Routes(), http.MethodGet, "/v1/pipeline")

	if rr.Code != http.StatusOK {
		t.Fatalf("got %d, want 200", rr.Code)
	}
}

func TestServicesEndpoint_CacheHit(t *testing.T) {
	srv := newTestServer(t)
	payload := []byte(`{"services":[]}`)
	srv.cache.Set("services", payload, time.Minute)

	rr := do(t, srv.Routes(), http.MethodGet, "/v1/services")

	if rr.Code != http.StatusOK {
		t.Fatalf("got %d, want 200", rr.Code)
	}
}

// --- routing ---

func TestUnknownRouteReturns404(t *testing.T) {
	srv := newTestServer(t)
	rr := do(t, srv.Routes(), http.MethodGet, "/does-not-exist")
	if rr.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404", rr.Code)
	}
}

func TestOnlyGETAllowed(t *testing.T) {
	srv := newTestServer(t)
	srv.cache.Set("stats", validStatsPayload, time.Minute)

	// Go's default mux returns 405 for POST on a GET-only pattern.
	rr := do(t, srv.Routes(), http.MethodPost, "/v1/stats")
	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /v1/stats: got %d, want 405", rr.Code)
	}
}

// --- middleware integration ---

func TestCORSHeadersPresentOnAllRoutes(t *testing.T) {
	srv := newTestServer(t)
	srv.cache.Set("stats", validStatsPayload, time.Minute)

	routes := []string{"/health", "/v1/stats"}
	for _, path := range routes {
		rr := do(t, srv.Routes(), http.MethodGet, path)
		if got := rr.Header().Get("Access-Control-Allow-Origin"); got != "https://example.com" {
			t.Errorf("%s: ACAO = %q, want https://example.com", path, got)
		}
		if got := rr.Header().Get("Timing-Allow-Origin"); got != "https://example.com" {
			t.Errorf("%s: Timing-Allow-Origin = %q, want https://example.com", path, got)
		}
	}
}

func TestOPTIONSPreflightReturns204(t *testing.T) {
	srv := newTestServer(t)
	rr := do(t, srv.Routes(), http.MethodOptions, "/v1/stats")
	if rr.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS: got %d, want 204", rr.Code)
	}
}

func TestServerTimingHeaderOnCacheHit(t *testing.T) {
	srv := newTestServer(t)
	srv.cache.Set("stats", validStatsPayload, time.Minute)

	rr := do(t, srv.Routes(), http.MethodGet, "/v1/stats")
	if st := rr.Header().Get("Server-Timing"); st == "" {
		t.Fatal("Server-Timing header missing on cache hit")
	}
}

func TestRateLimitingEnforcedEndToEnd(t *testing.T) {
	srv := newTestServer(t)
	srv.cache.Set("stats", validStatsPayload, time.Minute)

	handler := srv.Routes()
	var lastCode int
	for range rlBurst + 5 {
		r := httptest.NewRequest(http.MethodGet, "/v1/stats", nil)
		r.RemoteAddr = "3.3.3.3:1"
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, r)
		lastCode = rr.Code
	}
	if lastCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after burst, got %d", lastCode)
	}
}
