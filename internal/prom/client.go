// Package prom queries Prometheus for vLLM KPIs and generic PromQL APIs used by the GUI.
package prom

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Client is an HTTP client for the Prometheus query API with a mutable base URL.
type Client struct {
	mu      sync.RWMutex
	baseURL string
	http    *http.Client
}

// New returns a Prometheus client for baseURL, or a disabled client when baseURL is empty.
func New(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 3 * time.Second},
	}
}

// Configure updates the Prometheus base URL at runtime (live apply).
func (c *Client) Configure(baseURL string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
}

// BaseURL returns the configured Prometheus server URL without a trailing slash.
func (c *Client) BaseURL() string {
	if c == nil {
		return ""
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.baseURL
}

// Enabled reports whether a non-empty Prometheus base URL is configured.
func (c *Client) Enabled() bool {
	return c != nil && c.BaseURL() != ""
}

// Query runs an instant PromQL query against /api/v1/query.
func (c *Client) Query(ctx context.Context, query string) (map[string]any, error) {
	base := c.BaseURL()
	if base == "" {
		return map[string]any{"status": "disabled"}, nil
	}
	u, err := url.Parse(base + "/api/v1/query")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("query", query)
	u.RawQuery = q.Encode()
	return c.getJSON(ctx, u.String())
}

// QueryRange runs a range PromQL query against /api/v1/query_range.
func (c *Client) QueryRange(ctx context.Context, query string, start, end time.Time, step time.Duration) (map[string]any, error) {
	base := c.BaseURL()
	if base == "" {
		return map[string]any{"status": "disabled"}, nil
	}
	if step <= 0 {
		step = 30 * time.Second
	}
	u, err := url.Parse(base + "/api/v1/query_range")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("query", query)
	q.Set("start", strconv.FormatFloat(float64(start.Unix()), 'f', 0, 64))
	q.Set("end", strconv.FormatFloat(float64(end.Unix()), 'f', 0, 64))
	q.Set("step", strconv.FormatFloat(step.Seconds(), 'f', 0, 64))
	u.RawQuery = q.Encode()
	return c.getJSON(ctx, u.String())
}

// Sample is a single time-series point (Unix seconds and value).
type Sample struct {
	T float64 `json:"t"`
	V float64 `json:"v"`
}

// PodKPI holds per-pod vLLM request and KV-cache metrics for the observability UI.
type PodKPI struct {
	Pod              string   `json:"pod"`
	RequestsRunning  *float64 `json:"requestsRunning,omitempty"`
	RequestsWaiting  *float64 `json:"requestsWaiting,omitempty"`
	KVCacheUsagePerc *float64 `json:"kvCacheUsagePerc,omitempty"`
}

// NamespaceMetrics aggregates vLLM KPIs, saturation, per-pod breakdown, and recent series for a namespace.
type NamespaceMetrics struct {
	Enabled          bool      `json:"enabled"`
	Status           string    `json:"status"` // ok | disabled | error
	Message          string    `json:"message,omitempty"`
	Namespace        string    `json:"namespace"`
	RequestsRunning  *float64  `json:"requestsRunning,omitempty"`
	RequestsWaiting  *float64  `json:"requestsWaiting,omitempty"`
	KVCacheUsagePerc *float64  `json:"kvCacheUsagePerc,omitempty"` // 0–100
	Saturation       string    `json:"saturation"`                 // ok | warning | critical | unknown
	ByPod            []PodKPI  `json:"byPod,omitempty"`
	Series           SeriesSet `json:"series,omitempty"`
	QueriedAt        time.Time `json:"queriedAt"`
}

// SeriesSet holds recent time-series samples for namespace-level charts.
type SeriesSet struct {
	RequestsRunning  []Sample `json:"requestsRunning,omitempty"`
	RequestsWaiting  []Sample `json:"requestsWaiting,omitempty"`
	KVCacheUsagePerc []Sample `json:"kvCacheUsagePerc,omitempty"`
}

// NamespaceMetrics gathers the curated vLLM KPIs for a namespace.
// Optional podFilter restricts byPod/series aggregation to those pods (exact names).
func (c *Client) NamespaceMetrics(ctx context.Context, namespace string, podFilter []string) (*NamespaceMetrics, error) {
	out := &NamespaceMetrics{
		Enabled:   c.Enabled(),
		Namespace: namespace,
		QueriedAt: time.Now().UTC(),
		Saturation: "unknown",
	}
	if !c.Enabled() {
		out.Status = "disabled"
		out.Message = "PROMETHEUS_URL is not configured"
		return out, nil
	}

	nsSel := fmt.Sprintf(`namespace="%s"`, namespace)
	podSel := ""
	if len(podFilter) > 0 {
		escaped := make([]string, 0, len(podFilter))
		for _, p := range podFilter {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			escaped = append(escaped, regexpEscape(p))
		}
		if len(escaped) > 0 {
			podSel = fmt.Sprintf(`,pod=~"^(%s)$"`, strings.Join(escaped, "|"))
		}
	}
	label := nsSel + podSel

	runningQ := fmt.Sprintf(`sum(vllm:num_requests_running{%s}) or vector(0)`, label)
	waitingQ := fmt.Sprintf(`sum(vllm:num_requests_waiting{%s}) or vector(0)`, label)
	kvQ := fmt.Sprintf(`avg(vllm:kv_cache_usage_perc{%s}) or vector(0)`, label)

	running, err := c.scalar(ctx, runningQ)
	if err != nil {
		out.Status = "error"
		out.Message = err.Error()
		return out, nil
	}
	waiting, err := c.scalar(ctx, waitingQ)
	if err != nil {
		out.Status = "error"
		out.Message = err.Error()
		return out, nil
	}
	kv, err := c.scalar(ctx, kvQ)
	if err != nil {
		out.Status = "error"
		out.Message = err.Error()
		return out, nil
	}

	out.RequestsRunning = running
	out.RequestsWaiting = waiting
	out.KVCacheUsagePerc = normalizeKVPercent(kv)
	out.Saturation = deriveSaturation(out.RequestsRunning, out.RequestsWaiting, out.KVCacheUsagePerc)

	// Per-pod breakdown (ignore filter — always return namespace pods for UI host matching).
	byPodRunning, _ := c.vectorByPod(ctx, fmt.Sprintf(`vllm:num_requests_running{%s}`, nsSel))
	byPodWaiting, _ := c.vectorByPod(ctx, fmt.Sprintf(`vllm:num_requests_waiting{%s}`, nsSel))
	byPodKV, _ := c.vectorByPod(ctx, fmt.Sprintf(`vllm:kv_cache_usage_perc{%s}`, nsSel))

	pods := map[string]*PodKPI{}
	ensure := func(name string) *PodKPI {
		if p, ok := pods[name]; ok {
			return p
		}
		p := &PodKPI{Pod: name}
		pods[name] = p
		return p
	}
	for name, v := range byPodRunning {
		ensure(name).RequestsRunning = floatPtr(v)
	}
	for name, v := range byPodWaiting {
		ensure(name).RequestsWaiting = floatPtr(v)
	}
	for name, v := range byPodKV {
		ensure(name).KVCacheUsagePerc = normalizeKVPercent(floatPtr(v))
	}
	for _, p := range pods {
		out.ByPod = append(out.ByPod, *p)
	}
	sort.Slice(out.ByPod, func(i, j int) bool { return out.ByPod[i].Pod < out.ByPod[j].Pod })

	end := time.Now()
	start := end.Add(-15 * time.Minute)
	step := 30 * time.Second
	if series, err := c.rangeSamples(ctx, runningQ, start, end, step); err == nil {
		out.Series.RequestsRunning = series
	}
	if series, err := c.rangeSamples(ctx, waitingQ, start, end, step); err == nil {
		out.Series.RequestsWaiting = series
	}
	if series, err := c.rangeSamples(ctx, kvQ, start, end, step); err == nil {
		for i := range series {
			series[i].V = toPercent(series[i].V)
		}
		out.Series.KVCacheUsagePerc = series
	}

	out.Status = "ok"
	if out.RequestsRunning == nil && out.RequestsWaiting == nil && out.KVCacheUsagePerc == nil {
		out.Message = "no vLLM metrics found — check scrape targets / PodMonitors"
	}
	return out, nil
}

// ModelMetrics returns namespace vLLM metrics as a generic JSON-friendly map (legacy API shape).
func (c *Client) ModelMetrics(ctx context.Context, namespace, _ string) (map[string]any, error) {
	m, err := c.NamespaceMetrics(ctx, namespace, nil)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) getJSON(ctx context.Context, rawURL string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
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
		return nil, fmt.Errorf("prometheus %s: %s", resp.Status, truncate(string(body), 200))
	}
	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	if status, _ := result["status"].(string); status == "error" {
		errType, _ := result["errorType"].(string)
		errMsg, _ := result["error"].(string)
		return nil, fmt.Errorf("prometheus %s: %s", errType, errMsg)
	}
	return result, nil
}

func (c *Client) scalar(ctx context.Context, query string) (*float64, error) {
	res, err := c.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	data, _ := res["data"].(map[string]any)
	if data == nil {
		return nil, nil
	}
	resultType, _ := data["resultType"].(string)
	result, _ := data["result"].([]any)
	if len(result) == 0 {
		return nil, nil
	}
	switch resultType {
	case "vector":
		first, _ := result[0].(map[string]any)
		val, _ := first["value"].([]any)
		if len(val) < 2 {
			return nil, nil
		}
		return parseFloat(val[1]), nil
	case "scalar":
		// result is [ts, "value"]
		if len(result) >= 2 {
			return parseFloat(result[1]), nil
		}
	}
	return nil, nil
}

func (c *Client) vectorByPod(ctx context.Context, query string) (map[string]float64, error) {
	res, err := c.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	data, _ := res["data"].(map[string]any)
	if data == nil {
		return out, nil
	}
	result, _ := data["result"].([]any)
	for _, item := range result {
		m, _ := item.(map[string]any)
		metric, _ := m["metric"].(map[string]any)
		pod, _ := metric["pod"].(string)
		if pod == "" {
			pod, _ = metric["pod_name"].(string)
		}
		if pod == "" {
			continue
		}
		val, _ := m["value"].([]any)
		if len(val) < 2 {
			continue
		}
		if f := parseFloat(val[1]); f != nil {
			out[pod] = *f
		}
	}
	return out, nil
}

func (c *Client) rangeSamples(ctx context.Context, query string, start, end time.Time, step time.Duration) ([]Sample, error) {
	res, err := c.QueryRange(ctx, query, start, end, step)
	if err != nil {
		return nil, err
	}
	data, _ := res["data"].(map[string]any)
	if data == nil {
		return nil, nil
	}
	result, _ := data["result"].([]any)
	if len(result) == 0 {
		return nil, nil
	}
	// Instant range queries already apply sum()/avg(); take the first series.
	m, _ := result[0].(map[string]any)
	values, _ := m["values"].([]any)
	samples := make([]Sample, 0, len(values))
	for _, raw := range values {
		pair, _ := raw.([]any)
		if len(pair) < 2 {
			continue
		}
		ts := parseFloat(pair[0])
		v := parseFloat(pair[1])
		if ts == nil || v == nil {
			continue
		}
		samples = append(samples, Sample{T: *ts, V: *v})
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].T < samples[j].T })
	return samples, nil
}

func deriveSaturation(running, waiting, kvPerc *float64) string {
	if running == nil && waiting == nil && kvPerc == nil {
		return "unknown"
	}
	critical := false
	warning := false
	if waiting != nil && *waiting >= 5 {
		critical = true
	} else if waiting != nil && *waiting >= 1 {
		warning = true
	}
	if kvPerc != nil && *kvPerc >= 95 {
		critical = true
	} else if kvPerc != nil && *kvPerc >= 85 {
		warning = true
	}
	if critical {
		return "critical"
	}
	if warning {
		return "warning"
	}
	return "ok"
}

func normalizeKVPercent(v *float64) *float64 {
	if v == nil {
		return nil
	}
	p := toPercent(*v)
	return &p
}

func toPercent(v float64) float64 {
	// vLLM may expose 0–1 fraction or already 0–100.
	if v >= 0 && v <= 1.5 {
		return math.Round(v*1000) / 10 // one decimal
	}
	return math.Round(v*10) / 10
}

func parseFloat(v any) *float64 {
	switch x := v.(type) {
	case string:
		if x == "NaN" || x == "+Inf" || x == "-Inf" {
			return nil
		}
		f, err := strconv.ParseFloat(x, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		return &f
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil
		}
		return &x
	case json.Number:
		f, err := x.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		return &f
	default:
		return nil
	}
}

func floatPtr(v float64) *float64 { return &v }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Minimal regex escape for literal pod names in PromQL =~.
func regexpEscape(s string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`.`, `\.`,
		`+`, `\+`,
		`*`, `\*`,
		`?`, `\?`,
		`(`, `\(`,
		`)`, `\)`,
		`[`, `\[`,
		`]`, `\]`,
		`{`, `\{`,
		`}`, `\}`,
		`|`, `\|`,
		`^`, `\^`,
		`$`, `\$`,
	)
	return replacer.Replace(s)
}
