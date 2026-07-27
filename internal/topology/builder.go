// Package topology builds a namespace-scoped graph of llm-d workloads, routing,
// monitoring, and cluster nodes for the topology UI.
package topology

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/llm-d/llm-d-gui/internal/k8s"
)

// Node kinds in the topology graph (GraphNode.Kind).
const (
	// KindCluster is the synthetic cluster root node.
	KindCluster       = "Cluster"
	// KindNamespace is a Kubernetes namespace vertex.
	KindNamespace     = "Namespace"
	// KindNode is a cluster worker node.
	KindNode          = "Node"
	KindWorkload      = "Workload" // Deployment / LWS / StatefulSet root
	// KindPod is a Kubernetes Pod.
	KindPod           = "Pod"
	// KindService is a Kubernetes Service.
	KindService       = "Service"
	// KindInferencePool is a GAIE InferencePool CR.
	KindInferencePool = "InferencePool"
	// KindModel is a logical model identity (llm-d.ai/model).
	KindModel         = "Model"
	// KindGateway is a Gateway API Gateway CR.
	KindGateway       = "Gateway"
)

// Roles for llm-d-aware classification (GraphNode.Role).
const (
	// RoleRouterEPP is an endpoint picker or embedded router.
	RoleRouterEPP     = "router-epp"
	// RoleModelServer serves inference (vLLM/sglang).
	RoleModelServer   = "model-server"
	// RolePrefill is a disaggregated prefill worker.
	RolePrefill       = "prefill"
	// RoleDecode is a disaggregated decode worker.
	RoleDecode        = "decode"
	// RoleRedis is a Redis cache pod.
	RoleRedis         = "redis"
	// RoleBenchmark runs load tests.
	RoleBenchmark     = "benchmark"
	// RolePrometheus scrapes metrics.
	RolePrometheus    = "prometheus"
	// RoleGrafana visualizes metrics.
	RoleGrafana       = "grafana"
	// RoleAlertmanager routes alerts.
	RoleAlertmanager  = "alertmanager"
	// RoleMonitoring is a generic monitoring stack component.
	RoleMonitoring    = "monitoring"
	// RoleNodeExporter exports node metrics.
	RoleNodeExporter  = "node-exporter"
	// RoleDevicePlugin is a GPU device plugin DaemonSet.
	RoleDevicePlugin  = "device-plugin"
	// RoleOperator is a Prometheus/Grafana operator.
	RoleOperator      = "operator"
	// RoleUnknown is used when classification is inconclusive.
	RoleUnknown       = "unknown"
)

// GraphNode is one vertex in the topology graph JSON.
type GraphNode struct {
	ID        string            `json:"id"`
	Kind      string            `json:"kind"`
	Role      string            `json:"role,omitempty"`
	Name      string            `json:"name"`
	Namespace string            `json:"namespace,omitempty"`
	Status    string            `json:"status,omitempty"`
	Model     string            `json:"model,omitempty"`
	NodeName  string            `json:"nodeName,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
	Ready     string            `json:"ready,omitempty"` // e.g. "1/1"
	Metadata  map[string]any    `json:"metadata,omitempty"`
}

// GraphEdge connects two GraphNode IDs with a relationship type.
type GraphEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	Type   string `json:"type"` // runs_on | owned_by | selects | fronts | serves | routes | member_of
}

// Graph is the full topology response for a namespace (and related llm-d namespaces).
type Graph struct {
	Namespace  string      `json:"namespace"`            // primary / requested namespace
	Namespaces []string    `json:"namespaces,omitempty"` // all namespaces included in the graph
	Generated  time.Time   `json:"generatedAt"`
	Nodes      []GraphNode `json:"nodes"`
	Edges      []GraphEdge `json:"edges"`
	Summary    Summary     `json:"summary"`
}

// Summary counts nodes by kind and role for dashboard badges.
type Summary struct {
	Models       int `json:"models"`
	ModelServers int `json:"modelServers"`
	Routers      int `json:"routers"`
	Monitoring   int `json:"monitoring"`
	Pools        int `json:"pools"`
	Pods         int `json:"pods"`
	Nodes        int `json:"nodes"`
	Services     int `json:"services"`
}

// Builder collects Kubernetes objects into a Graph.
type Builder struct {
	k8s *k8s.Client
}

// NewBuilder returns a topology Builder backed by the given Kubernetes client.
func NewBuilder(client *k8s.Client) *Builder {
	return &Builder{k8s: client}
}

// Build constructs a Graph for namespace including related llm-d and monitoring namespaces.
func (b *Builder) Build(ctx context.Context, namespace string) (*Graph, error) {
	g := &Graph{
		Namespace: namespace,
		Generated: time.Now().UTC(),
		Nodes:     []GraphNode{},
		Edges:     []GraphEdge{},
	}
	index := map[string]*GraphNode{}
	addNode := func(n GraphNode) {
		if _, ok := index[n.ID]; ok {
			return
		}
		cp := n
		index[n.ID] = &cp
	}
	addEdge := func(src, tgt, typ string) {
		if src == "" || tgt == "" || src == tgt {
			return
		}
		id := fmt.Sprintf("%s->%s:%s", src, tgt, typ)
		g.Edges = append(g.Edges, GraphEdge{ID: id, Source: src, Target: tgt, Type: typ})
	}
	writer := graphWriter{index: index, addNode: addNode, addEdge: addEdge}

	addNode(GraphNode{ID: "cluster", Kind: KindCluster, Name: "cluster", Status: "ready"})

	namespaces, err := b.relatedNamespaces(ctx, namespace)
	if err != nil {
		return nil, err
	}
	g.Namespaces = namespaces

	for _, ns := range namespaces {
		addNode(GraphNode{
			ID: nsID(ns), Kind: KindNamespace, Name: ns, Namespace: ns, Status: "ready",
		})
		addEdge(nsID(ns), "cluster", "member_of")
	}

	// Nodes (cluster workers)
	nodes, err := b.k8s.Clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	for _, n := range nodes.Items {
		ready := "NotReady"
		for _, c := range n.Status.Conditions {
			if c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue {
				ready = "Ready"
			}
		}
		id := nodeID(n.Name)
		addNode(GraphNode{
			ID: id, Kind: KindNode, Name: n.Name, Status: ready,
			Labels: copyLabels(n.Labels),
			Metadata: map[string]any{
				"internalIP": nodeInternalIP(n),
				"roles":      nodeRoles(n),
			},
		})
		addEdge(id, "cluster", "member_of")
	}

	for _, ns := range namespaces {
		if err := b.ingestNamespace(ctx, ns, writer); err != nil {
			return nil, err
		}
	}

	// InferencePools + Gateways in the primary namespace (and any llm-d* ns)
	for _, ns := range namespaces {
		if err := b.ingestRouting(ctx, ns, writer); err != nil {
			return nil, err
		}
	}

	addScrapeEdges(index, addEdge)

	// Materialize nodes in stable order
	ids := make([]string, 0, len(index))
	for id := range index {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		g.Nodes = append(g.Nodes, *index[id])
	}

	g.Edges = dedupeEdges(g.Edges)
	g.Summary = summarize(g)
	return g, nil
}

func (b *Builder) ingestRouting(ctx context.Context, namespace string, w graphWriter) error {
	pools, err := b.k8s.ListCustomResources(ctx, k8s.InferencePoolGVK, namespace)
	if err != nil {
		pools, err = b.k8s.ListCustomResources(ctx, k8s.GVK{
			Group: "inference.networking.x-k8s.io", Version: "v1alpha2", Kind: "InferencePool", Plural: "inferencepools",
		}, namespace)
	}
	if err == nil && pools != nil {
		// Need pods for selector matching — re-list is fine (small clusters).
		pods, _ := b.k8s.Clientset.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
		rss, _ := b.k8s.Clientset.AppsV1().ReplicaSets(namespace).List(ctx, metav1.ListOptions{})
		rsToDeploy := map[string]string{}
		if rss != nil {
			for _, rs := range rss.Items {
				for _, o := range rs.OwnerReferences {
					if o.Controller != nil && *o.Controller && o.Kind == "Deployment" {
						rsToDeploy[string(rs.UID)] = o.Name
					}
				}
			}
		}
		for _, pool := range pools.Items {
			pid := poolID(namespace, pool.GetName())
			w.addNode(GraphNode{
				ID: pid, Kind: KindInferencePool, Name: pool.GetName(), Namespace: namespace,
				Status: "Ready", Labels: copyLabels(pool.GetLabels()),
			})
			w.addEdge(pid, nsID(namespace), "member_of")

			matchLabels := extractPoolSelector(&pool)
			eppRef := extractEPPRef(&pool)

			if len(matchLabels) > 0 && pods != nil {
				sel := labels.SelectorFromSet(matchLabels)
				for _, p := range pods.Items {
					if !sel.Matches(labels.Set(p.Labels)) {
						continue
					}
					w.addEdge(pid, podID(namespace, p.Name), "selects")
					if m := modelFromLabels(p.Labels); m != "" {
						w.addEdge(pid, modelID(namespace, m), "routes")
					}
					for _, o := range p.OwnerReferences {
						if o.Kind == "ReplicaSet" {
							if depName, ok := rsToDeploy[string(o.UID)]; ok {
								w.addEdge(pid, workloadID(namespace, depName), "selects")
							}
						}
					}
				}
			}
			if eppRef != "" {
				w.addEdge(serviceID(namespace, eppRef), pid, "routes")
				w.addEdge(workloadID(namespace, eppRef), pid, "routes")
			}
		}
	}

	gws, err := b.k8s.ListCustomResources(ctx, k8s.GatewayGVK, namespace)
	if err == nil && gws != nil {
		for _, gw := range gws.Items {
			gid := gatewayID(namespace, gw.GetName())
			w.addNode(GraphNode{
				ID: gid, Kind: KindGateway, Name: gw.GetName(), Namespace: namespace, Status: "Ready",
			})
			w.addEdge(gid, nsID(namespace), "member_of")
		}
	}
	return nil
}

func summarize(g *Graph) Summary {
	s := Summary{}
	seenNodes := map[string]bool{}
	for _, n := range g.Nodes {
		switch n.Kind {
		case KindModel:
			s.Models++
		case KindWorkload:
			switch n.Role {
			case RoleModelServer, RolePrefill, RoleDecode:
				s.ModelServers++
			case RoleRouterEPP:
				s.Routers++
			case RolePrometheus, RoleGrafana, RoleAlertmanager, RoleMonitoring, RoleOperator:
				s.Monitoring++
			}
		case KindPod:
			s.Pods++
		case KindNode:
			if !seenNodes[n.Name] {
				s.Nodes++
				seenNodes[n.Name] = true
			}
		case KindService:
			s.Services++
		case KindInferencePool:
			s.Pools++
		}
	}
	return s
}

func classifyWorkload(name string, lbl map[string]string, containers []corev1.Container) string {
	if r, ok := lbl["llm-d.ai/role"]; ok {
		return normalizeRole(r)
	}
	n := strings.ToLower(name)
	if strings.Contains(n, "node-exporter") || strings.Contains(n, "nodeexporter") {
		return RoleNodeExporter
	}
	if strings.Contains(n, "device-plugin") || strings.Contains(n, "nvidia-device-plugin") {
		return RoleDevicePlugin
	}
	if strings.Contains(n, "grafana") {
		return RoleGrafana
	}
	if strings.Contains(n, "alertmanager") {
		return RoleAlertmanager
	}
	// Operator before broader prometheus/kube-prometheus matches.
	if strings.Contains(n, "operator") && (strings.Contains(n, "prometheus") || strings.Contains(n, "llmd") || strings.Contains(n, "grafana")) {
		return RoleOperator
	}
	if strings.Contains(n, "prometheus") {
		return RolePrometheus
	}
	if strings.Contains(n, "kube-state-metrics") {
		return RoleMonitoring
	}
	if strings.Contains(n, "kube-prometheus") {
		return RoleMonitoring
	}
	if strings.Contains(n, "epp") || strings.Contains(n, "router") {
		return RoleRouterEPP
	}
	if strings.Contains(n, "prefill") {
		return RolePrefill
	}
	if strings.Contains(n, "decode") {
		return RoleDecode
	}
	if strings.Contains(n, "redis") {
		return RoleRedis
	}
	if strings.Contains(n, "benchmark") {
		return RoleBenchmark
	}
	for _, c := range containers {
		img := strings.ToLower(c.Image)
		cn := strings.ToLower(c.Name)
		if strings.Contains(img, "grafana") || cn == "grafana" {
			return RoleGrafana
		}
		if strings.Contains(img, "prometheus") && !strings.Contains(img, "operator") {
			return RolePrometheus
		}
		if strings.Contains(img, "alertmanager") {
			return RoleAlertmanager
		}
		if strings.Contains(img, "node-exporter") {
			return RoleNodeExporter
		}
		if strings.Contains(img, "k8s-device-plugin") || strings.Contains(img, "device-plugin") {
			return RoleDevicePlugin
		}
		if strings.Contains(img, "vllm") || strings.Contains(img, "sglang") ||
			strings.Contains(cn, "vllm") {
			return RoleModelServer
		}
		if strings.Contains(img, "endpoint-picker") || strings.Contains(img, "envoy") {
			return RoleRouterEPP
		}
	}
	if strings.Contains(n, "vllm") || strings.Contains(n, "model") {
		return RoleModelServer
	}
	return RoleUnknown
}

func classifyService(name string, selector map[string]string) string {
	n := strings.ToLower(name)
	if strings.Contains(n, "grafana") {
		return RoleGrafana
	}
	if strings.Contains(n, "prometheus") {
		return RolePrometheus
	}
	if strings.Contains(n, "alertmanager") {
		return RoleAlertmanager
	}
	if strings.Contains(n, "epp") || strings.Contains(n, "router") {
		return RoleRouterEPP
	}
	if strings.Contains(n, "benchmark") {
		return RoleBenchmark
	}
	if selector != nil {
		if r, ok := selector["llm-d.ai/role"]; ok {
			return normalizeRole(r)
		}
	}
	if strings.Contains(n, "vllm") {
		return RoleModelServer
	}
	return RoleUnknown
}

func normalizeRole(r string) string {
	switch strings.ToLower(r) {
	case "model-server", "modelserver":
		return RoleModelServer
	case "prefill":
		return RolePrefill
	case "decode":
		return RoleDecode
	case "router", "epp", "router-epp", "endpoint-picker":
		return RoleRouterEPP
	case "prometheus":
		return RolePrometheus
	case "grafana":
		return RoleGrafana
	case "alertmanager":
		return RoleAlertmanager
	case "monitoring":
		return RoleMonitoring
	case "node-exporter", "nodeexporter":
		return RoleNodeExporter
	case "device-plugin", "gpu-plugin":
		return RoleDevicePlugin
	default:
		return r
	}
}

func modelFromLabels(lbl map[string]string) string {
	if lbl == nil {
		return ""
	}
	if m, ok := lbl["llm-d.ai/model"]; ok {
		return m
	}
	if m, ok := lbl["model"]; ok {
		return m
	}
	return ""
}

func extractPoolSelector(pool *unstructured.Unstructured) map[string]string {
	// v1: spec.selector.matchLabels
	if sel, found, _ := unstructured.NestedStringMap(pool.Object, "spec", "selector", "matchLabels"); found {
		return sel
	}
	// older: spec.selector as flat map
	if sel, found, _ := unstructured.NestedStringMap(pool.Object, "spec", "selector"); found {
		return sel
	}
	return nil
}

func extractEPPRef(pool *unstructured.Unstructured) string {
	if name, found, _ := unstructured.NestedString(pool.Object, "spec", "endpointPickerRef", "name"); found {
		return name
	}
	return ""
}

func nodeInternalIP(n corev1.Node) string {
	for _, a := range n.Status.Addresses {
		if a.Type == corev1.NodeInternalIP {
			return a.Address
		}
	}
	return ""
}

func podHealth(p corev1.Pod) (status string, readyStr string, meta map[string]any) {
	readyN, totalN := 0, len(p.Status.ContainerStatuses)
	restarts := int32(0)
	reason := ""
	message := ""
	for _, cs := range p.Status.ContainerStatuses {
		restarts += cs.RestartCount
		if cs.Ready {
			readyN++
		}
		switch {
		case cs.State.Waiting != nil && cs.State.Waiting.Reason != "":
			reason = cs.State.Waiting.Reason
			message = cs.State.Waiting.Message
		case cs.State.Terminated != nil && cs.State.Terminated.ExitCode != 0:
			reason = cs.State.Terminated.Reason
			if reason == "" {
				reason = "Error"
			}
			message = cs.State.Terminated.Message
		case cs.LastTerminationState.Terminated != nil && cs.LastTerminationState.Terminated.ExitCode != 0 && !cs.Ready:
			if reason == "" {
				reason = cs.LastTerminationState.Terminated.Reason
				if reason == "" {
					reason = "Error"
				}
				message = cs.LastTerminationState.Terminated.Message
			}
		}
	}
	if totalN == 0 {
		totalN = len(p.Spec.Containers)
	}
	readyStr = fmt.Sprintf("%d/%d", readyN, totalN)

	switch {
	case reason == "CrashLoopBackOff" || reason == "ImagePullBackOff" || reason == "ErrImagePull" ||
		reason == "Error" || reason == "OOMKilled" || reason == "CreateContainerConfigError":
		status = reason
	case p.Status.Phase == corev1.PodFailed:
		status = "Failed"
	case p.Status.Phase == corev1.PodPending:
		status = "Pending"
	case p.Status.Phase == corev1.PodSucceeded:
		status = "Succeeded"
	case readyN == 0 && totalN > 0:
		if reason != "" {
			status = reason
		} else {
			status = "NotReady"
		}
	case readyN < totalN:
		status = "Degraded"
	default:
		status = "Ready"
	}

	meta = map[string]any{
		"podIP":    p.Status.PodIP,
		"phase":    string(p.Status.Phase),
		"restarts": restarts,
	}
	if reason != "" {
		meta["reason"] = reason
	}
	if message != "" {
		meta["message"] = message
	}
	return status, readyStr, meta
}

func isWorsePodStatus(a, b string) bool {
	rank := func(s string) int {
		switch s {
		case "CrashLoopBackOff", "Error", "Failed", "OOMKilled", "ErrImagePull", "ImagePullBackOff":
			return 5
		case "NotReady", "Unavailable", "CreateContainerConfigError":
			return 4
		case "Degraded":
			return 3
		case "Pending", "Starting":
			return 2
		case "Ready":
			return 0
		default:
			return 1
		}
	}
	return rank(a) > rank(b)
}

func nodeRoles(n corev1.Node) []string {
	var roles []string
	for k := range n.Labels {
		if strings.HasPrefix(k, "node-role.kubernetes.io/") {
			roles = append(roles, strings.TrimPrefix(k, "node-role.kubernetes.io/"))
		}
	}
	sort.Strings(roles)
	return roles
}

func copyLabels(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func dedupeEdges(edges []GraphEdge) []GraphEdge {
	seen := map[string]bool{}
	var out []GraphEdge
	for _, e := range edges {
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func nsID(ns string) string             { return "ns/" + ns }
func nodeID(name string) string         { return "node/" + name }
func workloadID(ns, name string) string { return fmt.Sprintf("workload/%s/%s", ns, name) }
func podID(ns, name string) string      { return fmt.Sprintf("pod/%s/%s", ns, name) }
func serviceID(ns, name string) string  { return fmt.Sprintf("svc/%s/%s", ns, name) }
func poolID(ns, name string) string     { return fmt.Sprintf("pool/%s/%s", ns, name) }
func modelID(ns, name string) string    { return fmt.Sprintf("model/%s/%s", ns, name) }
func gatewayID(ns, name string) string  { return fmt.Sprintf("gateway/%s/%s", ns, name) }
