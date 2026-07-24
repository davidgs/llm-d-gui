package topology

import (
	"context"
	"fmt"
	"sort"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

// relatedNamespaces returns the primary namespace plus llm-d companion namespaces
// (monitoring, device plugins, other llm-d-* stacks).
func (b *Builder) relatedNamespaces(ctx context.Context, primary string) ([]string, error) {
	out := []string{primary}
	seen := map[string]bool{primary: true}

	add := func(name string) {
		if name == "" || seen[name] {
			return
		}
		// Skip the GUI's own namespace — not part of the inference fleet.
		if name == "llm-d-gui" {
			return
		}
		seen[name] = true
		out = append(out, name)
	}

	nss, err := b.k8s.Clientset.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return out, nil // best-effort: primary only
	}
	for _, ns := range nss.Items {
		name := ns.Name
		lbl := ns.Labels
		switch {
		case name == primary:
			continue
		case strings.HasPrefix(name, "llm-d"):
			add(name)
		case name == "nvidia-device-plugin" || strings.Contains(name, "gpu-operator") ||
			strings.Contains(name, "device-plugin"):
			add(name)
		case lbl != nil && (lbl["app.kubernetes.io/part-of"] == "llm-d" ||
			lbl["llm-d.ai/component"] != "" ||
			strings.Contains(lbl["app.kubernetes.io/name"], "llm-d")):
			add(name)
		}
	}
	sort.Strings(out[1:]) // keep primary first
	return out, nil
}

type graphWriter struct {
	index   map[string]*GraphNode
	addNode func(GraphNode)
	addEdge func(src, tgt, typ string)
}

func (b *Builder) ingestNamespace(ctx context.Context, namespace string, w graphWriter) error {
	deploys, err := b.k8s.Clientset.AppsV1().Deployments(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("list deployments in %s: %w", namespace, err)
	}
	deployByUID := map[string]appsv1.Deployment{}
	for _, d := range deploys.Items {
		deployByUID[string(d.UID)] = d
		addWorkloadNode(w, namespace, d.Name, "Deployment", d.Labels, d.Spec.Template.Spec.Containers,
			d.Status.ReadyReplicas, d.Status.Replicas)
	}

	sts, err := b.k8s.Clientset.AppsV1().StatefulSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("list statefulsets in %s: %w", namespace, err)
	}
	stsByUID := map[string]appsv1.StatefulSet{}
	for _, s := range sts.Items {
		stsByUID[string(s.UID)] = s
		addWorkloadNode(w, namespace, s.Name, "StatefulSet", s.Labels, s.Spec.Template.Spec.Containers,
			s.Status.ReadyReplicas, s.Status.Replicas)
	}

	dss, err := b.k8s.Clientset.AppsV1().DaemonSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("list daemonsets in %s: %w", namespace, err)
	}
	dsByUID := map[string]appsv1.DaemonSet{}
	for _, d := range dss.Items {
		dsByUID[string(d.UID)] = d
		desired := d.Status.DesiredNumberScheduled
		ready := d.Status.NumberReady
		addWorkloadNode(w, namespace, d.Name, "DaemonSet", d.Labels, d.Spec.Template.Spec.Containers,
			ready, desired)
	}

	rss, err := b.k8s.Clientset.AppsV1().ReplicaSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("list replicasets in %s: %w", namespace, err)
	}
	rsToDeploy := map[string]string{}
	for _, rs := range rss.Items {
		for _, o := range rs.OwnerReferences {
			if o.Controller != nil && *o.Controller && o.Kind == "Deployment" {
				rsToDeploy[string(rs.UID)] = o.Name
			}
		}
	}

	pods, err := b.k8s.Clientset.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("list pods in %s: %w", namespace, err)
	}
	for _, p := range pods.Items {
		role := classifyWorkload(p.Name, p.Labels, p.Spec.Containers)
		if r, ok := p.Labels["llm-d.ai/role"]; ok {
			role = normalizeRole(r)
		}
		model := modelFromLabels(p.Labels)
		status, readyStr, podMeta := podHealth(p)
		if podMeta == nil {
			podMeta = map[string]any{}
		}
		podMeta["namespace"] = namespace
		id := podID(namespace, p.Name)
		w.addNode(GraphNode{
			ID: id, Kind: KindPod, Role: role, Name: p.Name, Namespace: namespace,
			Status: status, Model: model, NodeName: p.Spec.NodeName,
			Ready: readyStr, Labels: copyLabels(p.Labels), Metadata: podMeta,
		})
		w.addEdge(id, nsID(namespace), "member_of")
		if p.Spec.NodeName != "" {
			w.addEdge(id, nodeID(p.Spec.NodeName), "runs_on")
		}
		for _, o := range p.OwnerReferences {
			switch o.Kind {
			case "ReplicaSet":
				if depName, ok := rsToDeploy[string(o.UID)]; ok {
					w.addEdge(id, workloadID(namespace, depName), "owned_by")
				} else {
					for _, d := range deploys.Items {
						if strings.HasPrefix(o.Name, d.Name+"-") {
							w.addEdge(id, workloadID(namespace, d.Name), "owned_by")
							break
						}
					}
				}
			case "StatefulSet":
				w.addEdge(id, workloadID(namespace, o.Name), "owned_by")
			case "DaemonSet":
				w.addEdge(id, workloadID(namespace, o.Name), "owned_by")
			}
		}
		if model != "" {
			mid := modelID(namespace, model)
			modelStatus := "Ready"
			if status != "Ready" {
				modelStatus = status
			}
			if existing, ok := w.index[mid]; ok {
				if modelStatus == "Ready" {
					existing.Status = "Ready"
				} else if existing.Status != "Ready" && isWorsePodStatus(modelStatus, existing.Status) {
					existing.Status = modelStatus
				}
			} else {
				w.addNode(GraphNode{
					ID: mid, Kind: KindModel, Name: model, Namespace: namespace, Model: model, Status: modelStatus,
				})
			}
			w.addEdge(id, mid, "serves")
		}
	}

	svcs, err := b.k8s.Clientset.CoreV1().Services(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("list services in %s: %w", namespace, err)
	}
	for _, s := range svcs.Items {
		if s.Spec.ClusterIP == corev1.ClusterIPNone && len(s.Spec.Ports) == 0 {
			continue
		}
		role := classifyService(s.Name, s.Spec.Selector)
		id := serviceID(namespace, s.Name)
		ports := []string{}
		for _, p := range s.Spec.Ports {
			ports = append(ports, fmt.Sprintf("%d", p.Port))
		}
		w.addNode(GraphNode{
			ID: id, Kind: KindService, Role: role, Name: s.Name, Namespace: namespace,
			Status: "Ready", Labels: copyLabels(s.Labels),
			Metadata: map[string]any{
				"clusterIP": s.Spec.ClusterIP,
				"type":      string(s.Spec.Type),
				"ports":     ports,
			},
		})
		w.addEdge(id, nsID(namespace), "member_of")

		if len(s.Spec.Selector) > 0 {
			sel := labels.SelectorFromSet(s.Spec.Selector)
			for _, p := range pods.Items {
				if !sel.Matches(labels.Set(p.Labels)) {
					continue
				}
				w.addEdge(id, podID(namespace, p.Name), "fronts")
				for _, o := range p.OwnerReferences {
					switch o.Kind {
					case "ReplicaSet":
						if depName, ok := rsToDeploy[string(o.UID)]; ok {
							w.addEdge(id, workloadID(namespace, depName), "fronts")
						}
					case "StatefulSet", "DaemonSet":
						w.addEdge(id, workloadID(namespace, o.Name), "fronts")
					}
				}
			}
		}
	}

	_ = deployByUID
	_ = stsByUID
	_ = dsByUID
	return nil
}

func addWorkloadNode(
	w graphWriter,
	namespace, name, kind string,
	lbl map[string]string,
	containers []corev1.Container,
	ready, replicas int32,
) {
	role := classifyWorkload(name, lbl, containers)
	model := modelFromLabels(lbl)
	readyStr := fmt.Sprintf("%d/%d", ready, replicas)
	status := "Ready"
	if replicas == 0 {
		status = "Idle"
	} else if ready == 0 {
		status = "Unavailable"
	} else if ready < replicas {
		status = "Degraded"
	}
	id := workloadID(namespace, name)
	w.addNode(GraphNode{
		ID: id, Kind: KindWorkload, Role: role, Name: name, Namespace: namespace,
		Status: status, Model: model, Ready: readyStr, Labels: copyLabels(lbl),
		Metadata: map[string]any{
			"replicas": replicas, "readyReplicas": ready, "controller": kind,
		},
	})
	w.addEdge(id, nsID(namespace), "member_of")
	if model != "" {
		mid := modelID(namespace, model)
		w.addNode(GraphNode{
			ID: mid, Kind: KindModel, Name: model, Namespace: namespace, Model: model, Status: status,
		})
		w.addEdge(id, mid, "serves")
		w.addEdge(mid, nsID(namespace), "member_of")
	}
}

// addScrapeEdges links Prometheus to scraped targets and wires the monitoring stack.
func addScrapeEdges(index map[string]*GraphNode, addEdge func(src, tgt, typ string)) {
	var scrapers []string
	var scrapeTargets []string
	var alertmanagers []string
	var grafanas []string
	var operators []string
	var stateMetrics []string

	for _, n := range index {
		switch {
		case n.Kind == KindWorkload && n.Role == RolePrometheus:
			scrapers = append(scrapers, n.ID)
		case n.Kind == KindPod && (n.Role == RoleModelServer || n.Role == RolePrefill || n.Role == RoleDecode || n.Role == RoleRouterEPP):
			scrapeTargets = append(scrapeTargets, n.ID)
		case n.Kind == KindWorkload && n.Role == RoleAlertmanager:
			alertmanagers = append(alertmanagers, n.ID)
		case n.Kind == KindWorkload && n.Role == RoleGrafana:
			grafanas = append(grafanas, n.ID)
		case n.Kind == KindWorkload && n.Role == RoleOperator:
			operators = append(operators, n.ID)
		case n.Kind == KindWorkload && (n.Role == RoleMonitoring || strings.Contains(strings.ToLower(n.Name), "kube-state-metrics")):
			stateMetrics = append(stateMetrics, n.ID)
		}
	}

	for _, s := range scrapers {
		for _, t := range scrapeTargets {
			addEdge(s, t, "scrapes")
		}
		for _, t := range stateMetrics {
			addEdge(s, t, "scrapes")
		}
		for _, t := range alertmanagers {
			addEdge(s, t, "scrapes")
			addEdge(s, t, "notifies")
		}
	}
	for _, g := range grafanas {
		for _, s := range scrapers {
			addEdge(g, s, "visualizes")
		}
	}
	for _, op := range operators {
		for _, s := range scrapers {
			addEdge(op, s, "manages")
		}
		for _, g := range grafanas {
			addEdge(op, g, "manages")
		}
		for _, a := range alertmanagers {
			addEdge(op, a, "manages")
		}
	}
}
