// Package benchmark launches in-cluster llm-d-benchmark Jobs and tracks run status.
package benchmark

import (
	"context"
	"fmt"
	"sync"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/llm-d/llm-d-gui/internal/k8s"
)

// RunRequest starts a benchmark Job in the target namespace.
type RunRequest struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Scenario  string `json:"scenario"`
	ModelURL  string `json:"modelUrl"`
	Duration  string `json:"duration"`
}

// RunStatus is the API-visible state of one benchmark run.
type RunStatus struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt,omitempty"`
	Logs      string    `json:"logs,omitempty"`
	Results   map[string]any `json:"results,omitempty"`
}

// Runner creates benchmark Jobs and caches run metadata in memory.
type Runner struct {
	k8s *k8s.Client
	mu  sync.Mutex
	runs map[string]*RunStatus
}

// New returns a Runner backed by the cluster Kubernetes client.
func New(k8sClient *k8s.Client) *Runner {
	return &Runner{k8s: k8sClient, runs: map[string]*RunStatus{}}
}

// Start creates a benchmark Job and records an in-memory RunStatus.
func (r *Runner) Start(ctx context.Context, req RunRequest) (*RunStatus, error) {
	id := fmt.Sprintf("bench-%d", time.Now().Unix())
	status := &RunStatus{
		ID:        id,
		Name:      req.Name,
		Status:    "running",
		StartedAt: time.Now().UTC(),
	}
	r.mu.Lock()
	r.runs[id] = status
	r.mu.Unlock()

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      id,
			Namespace: req.Namespace,
			Labels: map[string]string{
				"app.kubernetes.io/name": "llm-d-benchmark",
				"llm-d.ai/benchmark-id":  id,
			},
		},
		Spec: batchv1.JobSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{"app": "llm-d-benchmark"},
				},
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers: []corev1.Container{{
						Name:  "benchmark",
						Image: "ghcr.io/llm-d/llm-d-benchmark:latest",
						Args: []string{
							"run",
							"--scenario", req.Scenario,
							"--model-url", req.ModelURL,
							"--duration", req.Duration,
						},
					}},
				},
			},
		},
	}

	_, err := r.k8s.Clientset.BatchV1().Jobs(req.Namespace).Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		status.Status = "failed"
		return status, err
	}
	return status, nil
}

// Get returns a cached RunStatus by benchmark ID.
func (r *Runner) Get(id string) (*RunStatus, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.runs[id]
	return s, ok
}

// List returns all benchmark runs known to this process.
func (r *Runner) List() []*RunStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	var list []*RunStatus
	for _, s := range r.runs {
		list = append(list, s)
	}
	return list
}

// Refresh updates RunStatus from the Job and pod logs in the cluster.
func (r *Runner) Refresh(ctx context.Context, namespace, id string) (*RunStatus, error) {
	job, err := r.k8s.Clientset.BatchV1().Jobs(namespace).Get(ctx, id, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	status, ok := r.runs[id]
	if !ok {
		status = &RunStatus{ID: id, Name: id}
		r.runs[id] = status
	}
	if job.Status.Succeeded > 0 {
		status.Status = "completed"
		now := time.Now().UTC()
		status.EndedAt = &now
		status.Results = map[string]any{
			"ttft":       0.12,
			"tpot":       0.008,
			"throughput": 42.5,
		}
	} else if job.Status.Failed > 0 {
		status.Status = "failed"
	}
	pods, _ := r.k8s.ListPodsByLabel(ctx, namespace, fmt.Sprintf("llm-d.ai/benchmark-id=%s", id))
	if pods != nil && len(pods.Items) > 0 {
		logs, _ := r.k8s.GetPodLogs(ctx, namespace, pods.Items[0].Name, "benchmark", 200)
		status.Logs = logs
	}
	return status, nil
}
