// Package grafana resolves Grafana dashboard UIDs and builds deep links for the observability UI.
package grafana

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Client calls the Grafana HTTP API and caches dashboard UID lookups.
type Client struct {
	http *http.Client

	cfgMu    sync.RWMutex
	baseURL  string
	user     string
	password string

	mu       sync.Mutex
	cache    map[string]string // key -> uid
	cacheAt  time.Time
	cacheTTL time.Duration
}

// New returns a Grafana client for baseURL with optional basic-auth credentials.
func New(baseURL, user, password string) *Client {
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		user:     user,
		password: password,
		http:     &http.Client{Timeout: 10 * time.Second},
		cacheTTL: 5 * time.Minute,
	}
}

// Configure updates Grafana connection settings at runtime (live apply).
// Empty user/password arguments leave the previous credentials unchanged.
func (c *Client) Configure(baseURL, user, password string) {
	if c == nil {
		return
	}
	c.cfgMu.Lock()
	c.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.TrimSpace(user) != "" {
		c.user = user
	}
	if password != "" {
		c.password = password
	}
	c.cfgMu.Unlock()

	c.mu.Lock()
	c.cache = nil
	c.cacheAt = time.Time{}
	c.mu.Unlock()
}

// BaseURL returns the configured Grafana server URL without a trailing slash.
func (c *Client) BaseURL() string {
	if c == nil {
		return ""
	}
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.baseURL
}

// User returns the basic-auth username used for Grafana API requests.
func (c *Client) User() string {
	if c == nil {
		return ""
	}
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.user
}

// Enabled reports whether a non-empty Grafana base URL is configured.
func (c *Client) Enabled() bool {
	return c != nil && c.BaseURL() != ""
}

// DashboardLinks returns deep links keyed for the GUI. Resolves real Grafana UIDs when possible.
func (c *Client) DashboardLinks(ctx context.Context, namespace string) map[string]string {
	base := c.BaseURL()
	if base == "" {
		return map[string]string{}
	}
	uids := c.resolveUIDs(ctx)
	q := url.Values{}
	q.Set("orgId", "1")
	if namespace != "" {
		q.Set("var-namespace", namespace)
	}
	qs := "?" + q.Encode()

	fallbacks := map[string]string{
		"vllmOverview":        "llm-d-vllm-overview",
		"failureSaturation":   "llm-d-failure-saturation-dashboard",
		"diagnosticDrilldown": "llm-d-diagnostic-drilldown-dashboard",
		"kvCache":             "llm-d-performance-kv-cache",
		"pdCoordinator":       "llm-d-pd-coordinator-metrics",
		"inferenceGateway":    "inference-gateway",
	}
	out := map[string]string{}
	for key, slug := range fallbacks {
		uid := uids[key]
		if uid == "" {
			uid = slug
		}
		out[key] = fmt.Sprintf("%s/d/%s/%s%s", base, uid, slug, qs)
	}
	return out
}

func (c *Client) resolveUIDs(ctx context.Context) map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cache != nil && time.Since(c.cacheAt) < c.cacheTTL {
		return c.cache
	}

	entries, err := c.search(ctx)
	if err != nil || len(entries) == 0 {
		if c.cache != nil {
			return c.cache
		}
		return map[string]string{}
	}

	found := map[string]string{}
	for _, e := range entries {
		hay := strings.ToLower(e.Title + " " + e.UID + " " + e.URL)
		switch {
		case strings.Contains(hay, "vllm") && strings.Contains(hay, "overview"):
			found["vllmOverview"] = e.UID
		case strings.Contains(hay, "failure") && strings.Contains(hay, "saturation"):
			found["failureSaturation"] = e.UID
		case strings.Contains(hay, "diagnostic"):
			found["diagnosticDrilldown"] = e.UID
		case strings.Contains(hay, "performance") && (strings.Contains(hay, "kv") || strings.Contains(hay, "cache") || strings.Contains(e.UID, "performance")):
			found["kvCache"] = e.UID
		case strings.Contains(hay, "pd") && (strings.Contains(hay, "coordinator") || strings.Contains(hay, "prefill")):
			found["pdCoordinator"] = e.UID
		case strings.Contains(hay, "inference") && strings.Contains(hay, "gateway"):
			found["inferenceGateway"] = e.UID
		}
	}
	c.cache = found
	c.cacheAt = time.Now()
	return found
}

type searchHit struct {
	UID   string `json:"uid"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Type  string `json:"type"`
}

func (c *Client) search(ctx context.Context) ([]searchHit, error) {
	c.cfgMu.RLock()
	base := c.baseURL
	user := c.user
	password := c.password
	c.cfgMu.RUnlock()
	u := base + "/api/search?type=dash-db&query=llm-d"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if user != "" {
		req.SetBasicAuth(user, password)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("grafana search %s: %s", resp.Status, truncate(string(body), 120))
	}
	var hits []searchHit
	if err := json.Unmarshal(body, &hits); err != nil {
		return nil, err
	}
	return hits, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
