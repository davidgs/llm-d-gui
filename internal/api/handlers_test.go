package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/llm-d/llm-d-gui/internal/auth"
	"github.com/llm-d/llm-d-gui/internal/config"
	"github.com/llm-d/llm-d-gui/internal/grafana"
	"github.com/llm-d/llm-d-gui/internal/prom"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	cfg := config.Config{
		DisableAuth:     true,
		GrafanaBaseURL:  "http://grafana.test",
		PrometheusURL:   "",
		UserIDHeader:    "X-Forwarded-User",
	}
	return New(
		cfg, nil, nil, nil,
		auth.New(nil, true, cfg.UserIDHeader),
		nil, nil, nil, nil, nil,
		prom.New(""),
		grafana.New(cfg.GrafanaBaseURL, "admin", "admin"),
		nil, nil,
	)
}

func TestMetricsEndpointDisabledPrometheus(t *testing.T) {
	s := testServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/namespaces/llm-d/metrics", nil)
	req.SetPathValue("namespace", "llm-d")
	rr := httptest.NewRecorder()
	s.handleNamespaceMetrics(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	metrics, ok := body["metrics"].(map[string]any)
	if !ok {
		t.Fatalf("metrics: %T", body["metrics"])
	}
	if metrics["status"] != "disabled" {
		t.Fatalf("expected disabled, got %v", metrics["status"])
	}
	dashboards, ok := body["grafanaDashboards"].(map[string]any)
	if !ok || len(dashboards) == 0 {
		t.Fatalf("expected grafana dashboards, got %v", body["grafanaDashboards"])
	}
}

func TestValidateEndpoint(t *testing.T) {
	s := testServer(t)
	payload, _ := json.Marshal(map[string]any{
		"servicePort": 8000, "targetPort": 8000, "vllmPort": 8000,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/namespaces/llm-d/validate", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("namespace", "llm-d")
	rr := httptest.NewRecorder()
	s.handleValidate(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["valid"] != true {
		t.Fatalf("expected valid: %v", body)
	}

	payload, _ = json.Marshal(map[string]any{
		"servicePort": 8000, "targetPort": 8200, "vllmPort": 8000,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/namespaces/llm-d/validate", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("namespace", "llm-d")
	rr = httptest.NewRecorder()
	s.handleValidate(rr, req)
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	if body["valid"] != false {
		t.Fatalf("expected invalid: %v", body)
	}
}

func TestHandlerAPIUnknownReturnsJSON404(t *testing.T) {
	s := testServer(t)
	h := s.Handler()
	req := httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	ct := rr.Header().Get("Content-Type")
	if !strings.Contains(ct, "application/json") {
		t.Fatalf("content-type %q", ct)
	}
	if strings.Contains(strings.ToLower(rr.Body.String()), "<html") {
		t.Fatal("API path must not return SPA HTML")
	}
}
