package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestActiveAlerts_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/alerts" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[
			{"labels": {"severity": "critical", "alertname": "NodeDown"}},
			{"labels": {"severity": "critical", "alertname": "DiskFull"}},
			{"labels": {"severity": "warning", "alertname": "HighMemory"}},
			{"labels": {"severity": "info", "alertname": "InfoAlert"}}
		]`))
	}))
	defer srv.Close()

	client := NewAlertmanagerClient(srv.URL)
	summary, err := client.ActiveAlerts(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if summary.Critical != 2 {
		t.Errorf("critical = %d, want 2", summary.Critical)
	}
	if summary.Warning != 1 {
		t.Errorf("warning = %d, want 1", summary.Warning)
	}
	if summary.Total != 4 {
		t.Errorf("total = %d, want 4", summary.Total)
	}
}

func TestActiveAlerts_Empty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	client := NewAlertmanagerClient(srv.URL)
	summary, err := client.ActiveAlerts(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if summary.Total != 0 {
		t.Errorf("total = %d, want 0", summary.Total)
	}
	if summary.Critical != 0 || summary.Warning != 0 {
		t.Errorf("expected zero counts, got critical=%d warning=%d", summary.Critical, summary.Warning)
	}
}

func TestActiveAlerts_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`not json`))
	}))
	defer srv.Close()

	client := NewAlertmanagerClient(srv.URL)
	_, err := client.ActiveAlerts(context.Background())
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestActiveAlerts_ServerUnreachable(t *testing.T) {
	client := NewAlertmanagerClient("http://localhost:1")
	_, err := client.ActiveAlerts(context.Background())
	if err == nil {
		t.Error("expected error for unreachable server")
	}
}

func TestActiveAlerts_QueryParams(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("silenced") != "false" || r.URL.Query().Get("inhibited") != "false" {
			t.Errorf("unexpected query params: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	client := NewAlertmanagerClient(srv.URL)
	_, err := client.ActiveAlerts(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
