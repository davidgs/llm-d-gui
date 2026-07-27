package k8s

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/restmapper"
)

// ApplyYAMLURL downloads a multi-document YAML manifest and creates/updates each object.
func (c *Client) ApplyYAMLURL(ctx context.Context, rawURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	httpClient := &http.Client{Timeout: 120 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("fetch %s: %s %s", rawURL, resp.Status, string(body))
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return c.ApplyYAML(ctx, data)
}

// ApplyYAML applies one or more Kubernetes objects from YAML bytes.
func (c *Client) ApplyYAML(ctx context.Context, data []byte) error {
	gr, err := restmapper.GetAPIGroupResources(c.Clientset.Discovery())
	if err != nil {
		return fmt.Errorf("api group resources: %w", err)
	}
	mapper := restmapper.NewDiscoveryRESTMapper(gr)
	dec := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(data), 4096)

	for {
		var obj unstructured.Unstructured
		if err := dec.Decode(&obj); err != nil {
			if err == io.EOF {
				break
			}
			return fmt.Errorf("decode yaml: %w", err)
		}
		if len(obj.Object) == 0 || obj.GetKind() == "" {
			continue
		}
		gvk := obj.GroupVersionKind()
		mapping, err := mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
		if err != nil {
			return fmt.Errorf("rest mapping %s: %w", gvk.String(), err)
		}
		var ri dynamic.ResourceInterface
		if mapping.Scope.Name() == "namespace" {
			ns := obj.GetNamespace()
			if ns == "" {
				ns = "default"
				obj.SetNamespace(ns)
			}
			ri = c.Dynamic.Resource(mapping.Resource).Namespace(ns)
		} else {
			ri = c.Dynamic.Resource(mapping.Resource)
		}
		name := obj.GetName()
		existing, err := ri.Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			if _, err := ri.Create(ctx, &obj, metav1.CreateOptions{}); err != nil {
				return fmt.Errorf("create %s/%s: %w", gvk.Kind, name, err)
			}
			continue
		}
		if err != nil {
			return err
		}
		obj.SetResourceVersion(existing.GetResourceVersion())
		if _, err := ri.Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
			return fmt.Errorf("update %s/%s: %w", gvk.Kind, name, err)
		}
	}
	return nil
}
