package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStatusPage_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"publicGroupList": [
				{
					"name": "External Routes",
					"monitorList": [
						{"id": 1, "name": "website"},
						{"id": 2, "name": "api"}
					]
				},
				{
					"name": "Internal",
					"monitorList": [
						{"id": 3, "name": "db"}
					]
				}
			]
		}`))
	}))
	defer srv.Close()

	client := NewUptimeKumaClient(srv.URL, "")
	monitors, err := client.StatusPage(context.Background(), "default")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(monitors) != 2 {
		t.Errorf("len(monitors) = %d, want 2", len(monitors))
	}
	if monitors[0].ID != 1 || monitors[0].Name != "website" {
		t.Errorf("monitors[0] = %+v, want {1 website}", monitors[0])
	}
}

func TestStatusPage_NoExternalRoutesGroup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"publicGroupList":[{"name":"Internal","monitorList":[{"id":1,"name":"db"}]}]}`))
	}))
	defer srv.Close()

	client := NewUptimeKumaClient(srv.URL, "")
	monitors, err := client.StatusPage(context.Background(), "default")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(monitors) != 0 {
		t.Errorf("len(monitors) = %d, want 0", len(monitors))
	}
}

func TestStatusPage_InvalidSlug(t *testing.T) {
	client := NewUptimeKumaClient("http://localhost:1", "")
	_, err := client.StatusPage(context.Background(), "invalid slug!")
	if err == nil {
		t.Error("expected error for invalid slug")
	}
}

func TestStatusPage_WithAPIKey(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"publicGroupList":[]}`))
	}))
	defer srv.Close()

	client := NewUptimeKumaClient(srv.URL, "mytoken")
	_, err := client.StatusPage(context.Background(), "default")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotAuth != "Bearer mytoken" {
		t.Errorf("Authorization = %q, want %q", gotAuth, "Bearer mytoken")
	}
}

func TestStatusPage_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`not json`))
	}))
	defer srv.Close()

	client := NewUptimeKumaClient(srv.URL, "")
	_, err := client.StatusPage(context.Background(), "default")
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestUptimeBadge_JSONResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"schemaVersion":1,"label":"uptime","message":"99.5%"}`))
	}))
	defer srv.Close()

	client := NewUptimeKumaClient(srv.URL, "")
	pct, err := client.UptimeBadge(context.Background(), 1, 24)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pct != 0.995 {
		t.Errorf("pct = %f, want 0.995", pct)
	}
}

func TestUptimeBadge_SVGResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg><text>98.7%</text></svg>`))
	}))
	defer srv.Close()

	client := NewUptimeKumaClient(srv.URL, "")
	pct, err := client.UptimeBadge(context.Background(), 1, 24)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pct != 0.987 {
		t.Errorf("pct = %f, want 0.987", pct)
	}
}

func TestUptimeBadge_SVGNoPercentage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<svg><text>no data</text></svg>`))
	}))
	defer srv.Close()

	client := NewUptimeKumaClient(srv.URL, "")
	_, err := client.UptimeBadge(context.Background(), 1, 24)
	if err == nil {
		t.Error("expected error when SVG has no percentage")
	}
}

func TestUptimeBadge_ServerUnreachable(t *testing.T) {
	client := NewUptimeKumaClient("http://localhost:1", "")
	_, err := client.UptimeBadge(context.Background(), 1, 24)
	if err == nil {
		t.Error("expected error for unreachable server")
	}
}

func TestHeartbeat_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"uptimeList": {"1_24": 0.98, "2_24": 1.0},
			"heartbeatList": {
				"1": [{"status": 1, "time": "2024-01-01T00:00:00Z", "ping": 42}],
				"2": [{"status": 0, "time": "2024-01-01T01:00:00Z", "ping": 0}]
			}
		}`))
	}))
	defer srv.Close()

	client := NewUptimeKumaClient(srv.URL, "")
	hb, err := client.Heartbeat(context.Background(), "default")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hb.UptimeList["1_24"] != 0.98 {
		t.Errorf("UptimeList[1_24] = %f, want 0.98", hb.UptimeList["1_24"])
	}
	if len(hb.HeartbeatList["1"]) != 1 {
		t.Errorf("HeartbeatList[1] len = %d, want 1", len(hb.HeartbeatList["1"]))
	}
	if hb.HeartbeatList["1"][0].Ping != 42 {
		t.Errorf("HeartbeatList[1][0].Ping = %d, want 42", hb.HeartbeatList["1"][0].Ping)
	}
	if hb.HeartbeatList["1"][0].Status != 1 {
		t.Errorf("HeartbeatList[1][0].Status = %d, want 1", hb.HeartbeatList["1"][0].Status)
	}
}

func TestHeartbeat_EmptyResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"uptimeList":null,"heartbeatList":{}}`))
	}))
	defer srv.Close()

	client := NewUptimeKumaClient(srv.URL, "")
	hb, err := client.Heartbeat(context.Background(), "default")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(hb.UptimeList) != 0 {
		t.Errorf("UptimeList should be empty, got %v", hb.UptimeList)
	}
}

func TestHeartbeat_InvalidSlug(t *testing.T) {
	client := NewUptimeKumaClient("http://localhost:1", "")
	_, err := client.Heartbeat(context.Background(), "bad slug!")
	if err == nil {
		t.Error("expected error for invalid slug")
	}
}

func TestHeartbeat_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`not json`))
	}))
	defer srv.Close()

	client := NewUptimeKumaClient(srv.URL, "")
	_, err := client.Heartbeat(context.Background(), "default")
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}
