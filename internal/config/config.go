// Package config loads server settings from environment variables with sensible defaults.
package config

import (
	"os"
	"strings"
)

// Config holds runtime settings for the llm-d-gui HTTP server and its integrations.
type Config struct {
	// Port is the HTTP listen port (env PORT, default "8080").
	Port string
	// PresetsDir is the filesystem path to the preset catalog (env PRESETS_DIR).
	PresetsDir string
	// AllowedNamespaces restricts which namespaces the GUI may target (env ALLOWED_NAMESPACES, comma-separated).
	AllowedNamespaces []string
	// DisableAuth skips Kubernetes SAR checks when true (env APP_DISABLE_AUTH).
	DisableAuth bool
	// UserIDHeader is the HTTP header carrying the authenticated user for SAR (env USERID_HEADER).
	UserIDHeader string
	// GrafanaBaseURL is the external Grafana root URL for dashboard links (env GRAFANA_BASE_URL).
	GrafanaBaseURL string
	// GrafanaUser is the basic-auth username for Grafana API calls (env GRAFANA_USER).
	GrafanaUser string
	// GrafanaPassword is the basic-auth password for Grafana API calls (env GRAFANA_PASSWORD).
	GrafanaPassword string
	// GatewayEndpoint is an optional inference gateway base URL exposed to the UI (env GATEWAY_ENDPOINT).
	GatewayEndpoint string
	// PrometheusURL is the Prometheus server base URL for metrics (env PROMETHEUS_URL).
	PrometheusURL string
	// InfraReleaseName is the Helm release name for cluster infrastructure (env INFRA_RELEASE_NAME).
	InfraReleaseName string
	// InfraChartRepo is the OCI or HTTP repo for the infra chart (env INFRA_CHART_REPO).
	InfraChartRepo string
	// InfraChartName is the infra Helm chart name (env INFRA_CHART_NAME).
	InfraChartName string
	// ModelChartRepo is the OCI or HTTP repo for model service charts (env MODEL_CHART_REPO).
	ModelChartRepo string
	// ModelChartName is the model service Helm chart name (env MODEL_CHART_NAME).
	ModelChartName string
	// ClustersConfigDir is the directory of fleet cluster kubeconfig snippets (env CLUSTERS_CONFIG_DIR).
	ClustersConfigDir string
	// DocsDir is the documentation root served in the GUI (env DOCS_DIR, default "docs").
	DocsDir string
}

// Load reads configuration from the process environment.
func Load() Config {
	cfg := Config{
		Port:              envOr("PORT", "8080"),
		PresetsDir:        envOr("PRESETS_DIR", "presets/v1"),
		DisableAuth:       envOr("APP_DISABLE_AUTH", "true") == "true",
		UserIDHeader:      envOr("USERID_HEADER", "X-Forwarded-User"),
		GrafanaBaseURL:    envOr("GRAFANA_BASE_URL", ""),
		GrafanaUser:       envOr("GRAFANA_USER", "admin"),
		GrafanaPassword:   envOr("GRAFANA_PASSWORD", "admin"),
		GatewayEndpoint:   envOr("GATEWAY_ENDPOINT", ""),
		PrometheusURL:     envOr("PROMETHEUS_URL", ""),
		InfraChartRepo:    envOr("INFRA_CHART_REPO", "oci://ghcr.io/llm-d/charts"),
		InfraChartName:    envOr("INFRA_CHART_NAME", "llm-d-router-standalone"),
		InfraReleaseName:  envOr("INFRA_RELEASE_NAME", "llm-d-router"),
		ModelChartRepo:    envOr("MODEL_CHART_REPO", "oci://ghcr.io/llm-d/charts"),
		ModelChartName:    envOr("MODEL_CHART_NAME", "llm-d-modelservice"),
		ClustersConfigDir: envOr("CLUSTERS_CONFIG_DIR", "data/clusters"),
		DocsDir:           envOr("DOCS_DIR", "docs"),
	}
	if ns := os.Getenv("ALLOWED_NAMESPACES"); ns != "" {
		cfg.AllowedNamespaces = strings.Split(ns, ",")
	}
	return cfg
}

// envOr returns the environment value for key, or fallback when unset/empty.
func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
