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
				port := best.port.Port
				if best.port.NodePort > 0 && best.svc.Spec.Type == corev1.ServiceTypeNodePort {
					port = best.port.NodePort
				}
				return fmt.Sprintf("http://%s:%d", host, port), nil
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

	// In-cluster / ClusterIP DNS — works when the GUI runs as a pod.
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
