package k8s

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// DiscoverInferenceEndpoint finds an HTTP base URL for OpenAI-compatible
// inference (chat/completions). Prefers NodePort/LoadBalancer so the GUI can
// reach the endpoint when it runs outside the cluster network namespace.
//
// Explicit GATEWAY_ENDPOINT (passed by the caller) should take precedence.
func (c *Client) DiscoverInferenceEndpoint(ctx context.Context, namespace string) (string, error) {
	svcs, err := c.Clientset.CoreV1().Services(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", err
	}

	type candidate struct {
		svc   corev1.Service
		port  corev1.ServicePort
		score int
	}
	var cands []candidate
	for _, svc := range svcs.Items {
		score := scoreService(svc)
		if score <= 0 {
			continue
		}
		port, ok := pickHTTPPort(svc)
		if !ok {
			continue
		}
		cands = append(cands, candidate{svc: svc, port: port, score: score})
	}
	if len(cands) == 0 {
		return "", fmt.Errorf("no router/inference HTTP service found in namespace %s", namespace)
	}
	best := cands[0]
	for _, cnd := range cands[1:] {
		if cnd.score > best.score {
			best = cnd
		}
	}

	switch best.svc.Spec.Type {
	case corev1.ServiceTypeLoadBalancer:
		for _, ing := range best.svc.Status.LoadBalancer.Ingress {
			host := ing.IP
			if host == "" {
				host = ing.Hostname
			}
			if host != "" {
				return fmt.Sprintf("http://%s:%d", host, best.port.Port), nil
			}
		}
		fallthrough
	case corev1.ServiceTypeNodePort:
		if best.port.NodePort > 0 {
			ip, err := c.firstNodeInternalIP(ctx)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("http://%s:%d", ip, best.port.NodePort), nil
		}
	}

	// Prefer numeric ClusterIP over *.svc DNS so out-of-cluster GUIs (lab host)
	// can reach the Service without cluster DNS.
	if ip := best.svc.Spec.ClusterIP; ip != "" && ip != "None" {
		return fmt.Sprintf("http://%s:%d", ip, best.port.Port), nil
	}
	return fmt.Sprintf("http://%s.%s.svc:%d", best.svc.Name, namespace, best.port.Port), nil
}

func scoreService(svc corev1.Service) int {
	name := strings.ToLower(svc.Name)
	labels := svc.Labels
	score := 0
	if strings.Contains(name, "router") || strings.Contains(name, "epp") {
		score += 50
	}
	if strings.Contains(name, "gateway") || strings.Contains(name, "inference") {
		score += 40
	}
	if labels != nil {
		if strings.Contains(labels["app.kubernetes.io/name"], "router") ||
			strings.Contains(labels["app.kubernetes.io/name"], "epp") {
			score += 30
		}
		if labels["llm-d.ai/role"] == "router" || labels["llm-d.ai/igw-mode"] != "" {
			score += 25
		}
	}
	if score == 0 {
		return 0
	}
	if svc.Spec.Type == corev1.ServiceTypeNodePort || svc.Spec.Type == corev1.ServiceTypeLoadBalancer {
		score += 10
	}
	return score
}

func pickHTTPPort(svc corev1.Service) (corev1.ServicePort, bool) {
	var fallback *corev1.ServicePort
	for i := range svc.Spec.Ports {
		p := &svc.Spec.Ports[i]
		n := strings.ToLower(p.Name)
		if n == "http" || n == "openai" || n == "api" || n == "proxy" {
			return *p, true
		}
		// Skip metrics / gRPC ext-proc ports.
		if strings.Contains(n, "metric") || strings.Contains(n, "grpc") || strings.Contains(n, "ext-proc") {
			continue
		}
		if p.Port == 8080 || p.Port == 8081 || p.Port == 8000 || p.Port == 80 {
			cp := *p
			fallback = &cp
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return corev1.ServicePort{}, false
}

func (c *Client) firstNodeInternalIP(ctx context.Context) (string, error) {
	nodes, err := c.Clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", err
	}
	// Prefer control-plane / router-labeled node (where EPP usually lands).
	for _, n := range nodes.Items {
		if _, ok := n.Labels["node-role.kubernetes.io/control-plane"]; ok {
			if ip := nodeInternalIP(n); ip != "" {
				return ip, nil
			}
		}
	}
	for _, n := range nodes.Items {
		if ip := nodeInternalIP(n); ip != "" {
			return ip, nil
		}
	}
	return "", fmt.Errorf("no node InternalIP available for NodePort access")
}

func nodeInternalIP(n corev1.Node) string {
	for _, a := range n.Status.Addresses {
		if a.Type == corev1.NodeInternalIP && a.Address != "" {
			return a.Address
		}
	}
	return ""
}

// DiscoverObservabilityURLs finds Prometheus and Grafana HTTP base URLs in the
// monitoring namespace. Helm truncates Service names (e.g. …-stac-prometheus), so
// we match by labels / name patterns instead of a fixed DNS name.
func (c *Client) DiscoverObservabilityURLs(ctx context.Context, namespace string) (promURL, grafanaURL string, err error) {
	svcs, err := c.Clientset.CoreV1().Services(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", "", err
	}

	var promSvc, grafSvc *corev1.Service
	for i := range svcs.Items {
		svc := &svcs.Items[i]
		name := strings.ToLower(svc.Name)
		labels := svc.Labels
		if labels == nil {
			labels = map[string]string{}
		}
		ip := svc.Spec.ClusterIP
		if ip == "" || ip == "None" {
			continue
		}
		if promSvc == nil {
			if labels["app.kubernetes.io/name"] == "prometheus" ||
				(strings.Contains(name, "prometheus") &&
					!strings.Contains(name, "operated") &&
					!strings.Contains(name, "operator") &&
					!strings.Contains(name, "node-exporter") &&
					!strings.Contains(name, "alertmanager")) {
				if serviceHasPort(svc, 9090) || portNamed(svc, "http-web") {
					promSvc = svc
				}
			}
		}
		if grafSvc == nil {
			if labels["app.kubernetes.io/name"] == "grafana" || strings.HasSuffix(name, "-grafana") || name == "grafana" {
				grafSvc = svc
			}
		}
	}
	if promSvc == nil {
		return "", "", fmt.Errorf("no Prometheus Service found in %s", namespace)
	}
	promPort := pickServicePort(promSvc, 9090, "http-web")
	// Numeric ClusterIP works for both in-cluster pods and lab host GUIs.
	promURL = fmt.Sprintf("http://%s:%d", promSvc.Spec.ClusterIP, promPort)

	if grafSvc != nil {
		grafPort := pickServicePort(grafSvc, 80, "http-web")
		grafanaURL = fmt.Sprintf("http://%s:%d", grafSvc.Spec.ClusterIP, grafPort)
	} else {
		grafanaURL = ""
	}
	return promURL, grafanaURL, nil
}

func serviceHasPort(svc *corev1.Service, port int32) bool {
	for _, p := range svc.Spec.Ports {
		if p.Port == port {
			return true
		}
	}
	return false
}

func portNamed(svc *corev1.Service, name string) bool {
	for _, p := range svc.Spec.Ports {
		if p.Name == name {
			return true
		}
	}
	return false
}

func pickServicePort(svc *corev1.Service, prefer int32, preferName string) int32 {
	for _, p := range svc.Spec.Ports {
		if p.Name == preferName {
			return p.Port
		}
	}
	for _, p := range svc.Spec.Ports {
		if p.Port == prefer {
			return p.Port
		}
	}
	if len(svc.Spec.Ports) > 0 {
		return svc.Spec.Ports[0].Port
	}
	return prefer
}
