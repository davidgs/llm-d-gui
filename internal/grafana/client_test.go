package grafana

import (
	"context"
	"strings"
	"testing"
)

func TestDashboardLinksDisabled(t *testing.T) {
	c := New("", "admin", "admin")
	if links := c.DashboardLinks(context.Background(), "llm-d"); len(links) != 0 {
		t.Fatalf("expected empty, got %v", links)
	}
}

func TestDashboardLinksFallbacks(t *testing.T) {
	c := New("http://grafana.example:3000", "admin", "admin")
	links := c.DashboardLinks(context.Background(), "llm-d")
	if len(links) == 0 {
		t.Fatal("expected fallback links")
	}
	vllm, ok := links["vllmOverview"]
	if !ok || !strings.HasPrefix(vllm, "http://grafana.example:3000/d/") {
		t.Fatalf("vllmOverview: %q", vllm)
	}
	if !strings.Contains(vllm, "var-namespace=llm-d") {
		t.Fatalf("missing namespace var: %q", vllm)
	}
}

func TestConfigureLive(t *testing.T) {
	c := New("", "admin", "admin")
	if c.Enabled() {
		t.Fatal("expected disabled")
	}
	c.Configure("http://grafana.local", "viewer", "secret")
	if !c.Enabled() || c.BaseURL() != "http://grafana.local" || c.User() != "viewer" {
		t.Fatalf("configure: url=%q user=%q", c.BaseURL(), c.User())
	}
	c.Configure("http://grafana.local", "", "")
	if c.User() != "viewer" {
		t.Fatalf("empty user should keep previous, got %q", c.User())
	}
}
