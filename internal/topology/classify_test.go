package topology

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestClassifyWorkload(t *testing.T) {
	cases := []struct {
		name string
		lbl  map[string]string
		want string
	}{
		{"vllm-llm-d-1", nil, RoleModelServer},
		{"llm-d-router-epp", nil, RoleRouterEPP},
		{"prometheus-llmd-kube-prometheus-stack-prometheus", nil, RolePrometheus},
		{"llmd-kube-prometheus-stack-operator", nil, RoleOperator},
		{"alertmanager-llmd-kube-prometheus-stack-alertmanager", nil, RoleAlertmanager},
		{"llmd-grafana", nil, RoleGrafana},
		{"llmd-kube-state-metrics", nil, RoleMonitoring},
		{"nvidia-device-plugin-daemonset", nil, RoleDevicePlugin},
		{"role-from-label", map[string]string{"llm-d.ai/role": "prefill"}, RolePrefill},
	}
	for _, tc := range cases {
		got := classifyWorkload(tc.name, tc.lbl, nil)
		if got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestClassifyWorkloadFromContainerImage(t *testing.T) {
	got := classifyWorkload("worker", nil, []corev1.Container{{
		Name:  "engine",
		Image: "vllm/vllm-openai:latest",
	}})
	if got != RoleModelServer {
		t.Fatalf("got %q", got)
	}
}

func TestAddScrapeEdges(t *testing.T) {
	index := map[string]*GraphNode{
		"prom": {ID: "prom", Kind: KindWorkload, Role: RolePrometheus, Name: "prometheus"},
		"graf": {ID: "graf", Kind: KindWorkload, Role: RoleGrafana, Name: "grafana"},
		"am":   {ID: "am", Kind: KindWorkload, Role: RoleAlertmanager, Name: "alertmanager"},
		"op":   {ID: "op", Kind: KindWorkload, Role: RoleOperator, Name: "operator"},
		"ksm":  {ID: "ksm", Kind: KindWorkload, Role: RoleMonitoring, Name: "kube-state-metrics"},
		"pod":  {ID: "pod", Kind: KindPod, Role: RoleModelServer, Name: "vllm-1"},
	}
	var edges []GraphEdge
	addEdge := func(src, tgt, typ string) {
		edges = append(edges, GraphEdge{Source: src, Target: tgt, Type: typ})
	}
	addScrapeEdges(index, addEdge)

	has := func(src, tgt, typ string) bool {
		for _, e := range edges {
			if e.Source == src && e.Target == tgt && e.Type == typ {
				return true
			}
		}
		return false
	}
	want := [][3]string{
		{"prom", "pod", "scrapes"},
		{"prom", "ksm", "scrapes"},
		{"prom", "am", "scrapes"},
		{"prom", "am", "notifies"},
		{"graf", "prom", "visualizes"},
		{"op", "prom", "manages"},
		{"op", "graf", "manages"},
		{"op", "am", "manages"},
	}
	for _, w := range want {
		if !has(w[0], w[1], w[2]) {
			t.Errorf("missing edge %s -> %s (%s); got %+v", w[0], w[1], w[2], edges)
		}
	}
}
