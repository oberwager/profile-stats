package main

import (
	"testing"
)

func TestValidateConfig_Valid(t *testing.T) {
	cfg := Config{
		Port:            "8080",
		AllowedOrigin:   "https://example.com",
		PrometheusURL:   "http://prometheus:9090",
		AlertmanagerURL: "http://alertmanager:9093",
		UptimeKumaURL:   "http://kuma:3001",
	}
	if err := validateConfig(cfg); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestValidateConfig_AllowedOrigin(t *testing.T) {
	base := Config{
		PrometheusURL:   "http://prometheus:9090",
		AlertmanagerURL: "http://alertmanager:9093",
		UptimeKumaURL:   "http://kuma:3001",
	}

	cases := []struct {
		origin  string
		wantErr bool
	}{
		{"https://lucas.tools", false},
		{"http://localhost:3000", false},
		{"https://example.com/", false}, // trailing slash is an empty path in Go's url.Parse
		{"https://example.com/path", true},
		{"ftp://example.com", true},
		{"not-a-url", true},
		{"", true},
	}

	for _, tc := range cases {
		cfg := base
		cfg.AllowedOrigin = tc.origin
		err := validateConfig(cfg)
		if tc.wantErr && err == nil {
			t.Errorf("origin %q: expected error, got nil", tc.origin)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("origin %q: unexpected error: %v", tc.origin, err)
		}
	}
}

func TestValidateConfig_ServiceURLs(t *testing.T) {
	valid := Config{
		AllowedOrigin:   "https://example.com",
		PrometheusURL:   "http://prometheus:9090",
		AlertmanagerURL: "http://alertmanager:9093",
		UptimeKumaURL:   "http://kuma:3001",
	}

	cases := []struct {
		name    string
		mutate  func(*Config)
		wantErr bool
	}{
		{"valid", func(*Config) {}, false},
		{"bad prometheus", func(c *Config) { c.PrometheusURL = "not-a-url" }, true},
		{"bad alertmanager", func(c *Config) { c.AlertmanagerURL = "ftp://bad" }, true},
		{"bad uptime kuma", func(c *Config) { c.UptimeKumaURL = "" }, true},
		{"https service url", func(c *Config) { c.PrometheusURL = "https://prom.example.com" }, false},
	}

	for _, tc := range cases {
		cfg := valid
		tc.mutate(&cfg)
		err := validateConfig(cfg)
		if tc.wantErr && err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("%s: unexpected error: %v", tc.name, err)
		}
	}
}
