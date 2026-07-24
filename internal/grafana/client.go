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

type Client struct {
	baseURL  string
	user     string
	password string
	http     *http.Client

	mu       sync.Mutex
	cache    map[string]string // key -> uid
	cacheAt  time.Time
	cacheTTL time.Duration
}

func New(baseURL, user, password string) *Client {
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		user:     user,
		password: password,
		http:     &http.Client{Timeout: 10 * time.Second},
		cacheTTL: 5 * time.Minute,
	}
}

func (c *Client) Enabled() bool {
	return c != nil && c.baseURL != ""
}

// DashboardLinks returns deep links keyed for the GUI. Resolves real Grafana UIDs when possible.
func (c *Client) DashboardLinks(ctx context.Context, namespace string) map[string]string {
	if !c.Enabled() {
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
		out[key] = fmt.Sprintf("%s/d/%s/%s%s", c.baseURL, uid, slug, qs)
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
	u := c.baseURL + "/api/search?type=dash-db&query=llm-d"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if c.user != "" {
		req.SetBasicAuth(c.user, c.password)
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
