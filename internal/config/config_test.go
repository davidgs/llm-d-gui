package config

import (
	"os"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("APP_DISABLE_AUTH", "")
	t.Setenv("PROMETHEUS_URL", "")
	t.Setenv("GRAFANA_BASE_URL", "")
	t.Setenv("GRAFANA_USER", "")
	t.Setenv("GRAFANA_PASSWORD", "")
	t.Setenv("ALLOWED_NAMESPACES", "")
	// Clear may not unset if empty string still set — use os.Unsetenv
	for _, k := range []string{
		"PORT", "APP_DISABLE_AUTH", "PROMETHEUS_URL", "GRAFANA_BASE_URL",
		"GRAFANA_USER", "GRAFANA_PASSWORD", "ALLOWED_NAMESPACES", "GATEWAY_ENDPOINT",
	} {
		_ = os.Unsetenv(k)
	}

	cfg := Load()
	if cfg.Port != "8080" {
		t.Fatalf("port: got %q", cfg.Port)
	}
	if !cfg.DisableAuth {
		t.Fatal("expected auth disabled by default")
	}
	if cfg.GrafanaUser != "" || cfg.GrafanaPassword != "" {
		t.Fatalf("expected empty grafana creds by default, got %q/%q", cfg.GrafanaUser, cfg.GrafanaPassword)
	}
	if len(cfg.AllowedNamespaces) != 0 {
		t.Fatalf("expected empty allowlist, got %v", cfg.AllowedNamespaces)
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("APP_DISABLE_AUTH", "false")
	t.Setenv("PROMETHEUS_URL", "http://prom:9090")
	t.Setenv("GRAFANA_BASE_URL", "http://graf:3000")
	t.Setenv("GRAFANA_USER", "viewer")
	t.Setenv("GRAFANA_PASSWORD", "secret")
	t.Setenv("ALLOWED_NAMESPACES", "llm-d,llm-d-monitoring")
	t.Setenv("GATEWAY_ENDPOINT", "http://gw:80")

	cfg := Load()
	if cfg.Port != "9090" {
		t.Fatalf("port: %q", cfg.Port)
	}
	if cfg.DisableAuth {
		t.Fatal("expected auth enabled")
	}
	if cfg.PrometheusURL != "http://prom:9090" {
		t.Fatalf("prom: %q", cfg.PrometheusURL)
	}
	if cfg.GrafanaBaseURL != "http://graf:3000" || cfg.GrafanaUser != "viewer" || cfg.GrafanaPassword != "secret" {
		t.Fatalf("grafana: %+v", cfg)
	}
	if len(cfg.AllowedNamespaces) != 2 || cfg.AllowedNamespaces[0] != "llm-d" {
		t.Fatalf("namespaces: %v", cfg.AllowedNamespaces)
	}
	if cfg.GatewayEndpoint != "http://gw:80" {
		t.Fatalf("gateway: %q", cfg.GatewayEndpoint)
	}
}
