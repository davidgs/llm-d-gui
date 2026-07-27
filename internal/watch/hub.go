// Package watch publishes Server-Sent Events for Helm releases and Pod watches.
package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"

	"github.com/llm-d/llm-d-gui/internal/helm"
)

// EventType labels an SSE payload (Kubernetes watch types plus INITIAL).
type EventType string

const (
	// EventInitial is sent once with the current Helm release list.
	EventInitial  EventType = "INITIAL"
	// EventAdded mirrors watch.Added.
	EventAdded    EventType = "ADDED"
	// EventModified mirrors watch.Modified.
	EventModified EventType = "MODIFIED"
	// EventDeleted mirrors watch.Deleted.
	EventDeleted  EventType = "DELETED"
	// EventError mirrors watch.Error.
	EventError    EventType = "ERROR"
)

// SSEEvent is one JSON event on the SSE wire.
type SSEEvent struct {
	Type EventType   `json:"type"`
	Data interface{} `json:"data"`
}

// Hub fans out SSE events to subscribers keyed by namespace and resource.
type Hub struct {
	mu       sync.RWMutex
	clients  map[string]map[chan SSEEvent]struct{}
	helm     *helm.Client
	clientset kubernetes.Interface
}

// NewHub constructs an SSE hub with Helm and Kubernetes clients.
func NewHub(helmClient *helm.Client, clientset kubernetes.Interface) *Hub {
	return &Hub{
		clients:   map[string]map[chan SSEEvent]struct{}{},
		helm:      helmClient,
		clientset: clientset,
	}
}

func (h *Hub) key(namespace, resource string) string {
	return fmt.Sprintf("%s/%s", namespace, resource)
}

// Subscribe registers a buffered channel for events on namespace/resource; cancel unsubscribes.
func (h *Hub) Subscribe(namespace, resource string) (<-chan SSEEvent, func()) {
	ch := make(chan SSEEvent, 16)
	key := h.key(namespace, resource)
	h.mu.Lock()
	if h.clients[key] == nil {
		h.clients[key] = map[chan SSEEvent]struct{}{}
	}
	h.clients[key][ch] = struct{}{}
	h.mu.Unlock()

	cancel := func() {
		h.mu.Lock()
		delete(h.clients[key], ch)
		close(ch)
		h.mu.Unlock()
	}
	return ch, cancel
}

// Publish delivers an event to all subscribers for namespace/resource (drops if buffer full).
func (h *Hub) Publish(namespace, resource string, event SSEEvent) {
	key := h.key(namespace, resource)
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.clients[key] {
		select {
		case ch <- event:
		default:
		}
	}
}

// ServeModels handles GET /api/sse/namespaces/{namespace}/models.
func (h *Hub) ServeModels(w http.ResponseWriter, r *http.Request, namespace string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, cancel := h.Subscribe(namespace, "models")
	defer cancel()

	releases, err := h.helm.ListReleases(r.Context(), namespace)
	if err == nil {
		data, _ := json.Marshal(releases)
		fmt.Fprintf(w, "event: INITIAL\ndata: %s\n\n", data)
		flusher.Flush()
	}

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case event := <-ch:
			data, _ := json.Marshal(event)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, data)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprintf(w, ": heartbeat\n\n")
			flusher.Flush()
			releases, err := h.helm.ListReleases(r.Context(), namespace)
			if err == nil {
				h.Publish(namespace, "models", SSEEvent{Type: EventModified, Data: releases})
			}
		}
	}
}

// WatchPods forwards Kubernetes Pod watch events to subscribers for labelSelector.
func (h *Hub) WatchPods(ctx context.Context, namespace, labelSelector string) {
	watcher, err := h.clientset.CoreV1().Pods(namespace).Watch(ctx, metav1.ListOptions{
		LabelSelector: labelSelector,
	})
	if err != nil {
		return
	}
	defer watcher.Stop()
	for event := range watcher.ResultChan() {
		h.Publish(namespace, labelSelector, SSEEvent{
			Type: EventType(event.Type),
			Data: event.Object,
		})
	}
}

// ServePodWatch handles GET /api/sse/namespaces/{namespace}/models/{name} (pod watch for a release).
func (h *Hub) ServePodWatch(w http.ResponseWriter, r *http.Request, namespace, releaseName string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	selector := fmt.Sprintf("app.kubernetes.io/instance=%s", releaseName)
	ch, cancel := h.Subscribe(namespace, selector)
	defer cancel()

	go h.WatchPods(r.Context(), namespace, selector)

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case event := <-ch:
			data, _ := json.Marshal(event)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, data)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprintf(w, ": heartbeat\n\n")
			flusher.Flush()
		}
	}
}

// MapWatchType converts client-go watch.EventType to EventType.
func MapWatchType(t watch.EventType) EventType {
	switch t {
	case watch.Added:
		return EventAdded
	case watch.Modified:
		return EventModified
	case watch.Deleted:
		return EventDeleted
	case watch.Error:
		return EventError
	default:
		return EventModified
	}
}
