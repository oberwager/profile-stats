package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func vectorResponse(value string) string {
	return `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1234567890,"` + value + `"]}]}}`
}

func TestQuery_VectorResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(vectorResponse("42.5")))
	}))
	defer srv.Close()

	client := NewPrometheusClient(srv.URL)
	val, err := client.Query(context.Background(), "test_query")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != 42.5 {
		t.Errorf("val = %f, want 42.5", val)
	}
}

func TestQuery_ScalarResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"success","data":{"resultType":"scalar","result":[1234567890,"99.9"]}}`))
	}))
	defer srv.Close()

	client := NewPrometheusClient(srv.URL)
	val, err := client.Query(context.Background(), "scalar_query")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != 99.9 {
		t.Errorf("val = %f, want 99.9", val)
	}
}

func TestQuery_EmptyVector(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	}))
	defer srv.Close()

	client := NewPrometheusClient(srv.URL)
	val, err := client.Query(context.Background(), "empty")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != 0 {
		t.Errorf("val = %f, want 0", val)
	}
}

func TestQuery_NonSuccessStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"error","data":{"resultType":"vector","result":[]}}`))
	}))
	defer srv.Close()

	client := NewPrometheusClient(srv.URL)
	_, err := client.Query(context.Background(), "bad")
	if err == nil {
		t.Error("expected error for non-success status")
	}
}

func TestQuery_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`not json`))
	}))
	defer srv.Close()

	client := NewPrometheusClient(srv.URL)
	_, err := client.Query(context.Background(), "bad")
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestQuery_ServerUnreachable(t *testing.T) {
	client := NewPrometheusClient("http://localhost:1")
	_, err := client.Query(context.Background(), "test")
	if err == nil {
		t.Error("expected error for unreachable server")
	}
}

func TestQuery_IncludesQueryParam(t *testing.T) {
	var receivedQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedQuery = r.URL.Query().Get("query")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(vectorResponse("1.0")))
	}))
	defer srv.Close()

	client := NewPrometheusClient(srv.URL)
	_, err := client.Query(context.Background(), "my_metric")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if receivedQuery != "my_metric" {
		t.Errorf("query param = %q, want %q", receivedQuery, "my_metric")
	}
}

func TestCPUUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(vectorResponse("25.3")))
	}))
	defer srv.Close()

	client := NewPrometheusClient(srv.URL)
	val, err := client.CPUUsage(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != 25.3 {
		t.Errorf("val = %f, want 25.3", val)
	}
}

func TestMemUsed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(vectorResponse("1073741824")))
	}))
	defer srv.Close()
	client := NewPrometheusClient(srv.URL)
	val, err := client.MemUsed(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != 1073741824 {
		t.Errorf("val = %f, want 1073741824", val)
	}
}

func TestPodsRunning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(vectorResponse("12")))
	}))
	defer srv.Close()
	client := NewPrometheusClient(srv.URL)
	val, err := client.PodsRunning(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != 12 {
		t.Errorf("val = %f, want 12", val)
	}
}
