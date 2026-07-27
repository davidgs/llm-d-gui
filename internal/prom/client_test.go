package prom

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func f64(v float64) *float64 { return &v }

func TestDeriveSaturation(t *testing.T) {
	cases := []struct {
		name            string
		running, waiting, kv *float64
		want            string
	}{
		{"all nil", nil, nil, nil, "unknown"},
		{"ok", f64(1), f64(0), f64(10), "ok"},
		{"waiting warn", f64(1), f64(1), f64(10), "warning"},
		{"waiting critical", f64(1), f64(5), f64(10), "critical"},
		{"kv warn", f64(1), f64(0), f64(85), "warning"},
		{"kv critical", f64(1), f64(0), f64(95), "critical"},
	}
	for _, tc := range cases {
		got := deriveSaturation(tc.running, tc.waiting, tc.kv)
		if got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestNormalizeKVPercent(t *testing.T) {
	got := normalizeKVPercent(f64(0.42))
	if got == nil || *got != 42.0 {
		t.Fatalf("fraction: got %v", got)
	}
	got = normalizeKVPercent(f64(87.3))
	if got == nil || *got != 87.3 {
		t.Fatalf("percent: got %v", got)
	}
}

func TestNamespaceMetricsDisabled(t *testing.T) {
	c := New("")
	out, err := c.NamespaceMetrics(context.Background(), "llm-d", nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "disabled" || out.Enabled {
		t.Fatalf("got %+v", out)
	}
}

func TestNamespaceMetricsOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "success",
			"data": map[string]any{
				"resultType": "vector",
				"result": []any{
					map[string]any{
						"metric": map[string]string{},
						"value":  []any{1.0, "2"},
					},
				},
			},
		})
	}))
	t.Cleanup(srv.Close)

	c := New(srv.URL)
	out, err := c.NamespaceMetrics(context.Background(), "llm-d", nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "ok" {
		t.Fatalf("status=%q msg=%q", out.Status, out.Message)
	}
	if out.Saturation != "ok" && out.Saturation != "warning" && out.Saturation != "critical" {
		t.Fatalf("unexpected saturation %q", out.Saturation)
	}
	if out.RequestsRunning == nil || *out.RequestsRunning != 2 {
		t.Fatalf("running=%v", out.RequestsRunning)
	}
}

func TestConfigureLive(t *testing.T) {
	c := New("")
	if c.Enabled() {
		t.Fatal("expected disabled")
	}
	c.Configure("http://prom.example:9090")
	if !c.Enabled() || c.BaseURL() != "http://prom.example:9090" {
		t.Fatalf("got enabled=%v url=%q", c.Enabled(), c.BaseURL())
	}
	c.Configure("")
	if c.Enabled() {
		t.Fatal("expected disabled after empty configure")
	}
}
