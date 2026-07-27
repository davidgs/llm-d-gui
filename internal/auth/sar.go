// Package auth performs Kubernetes SubjectAccessReview checks for HTTP handlers.
package auth

import (
	"context"
	"fmt"
	"net/http"

	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// Authorizer validates API requests against the Kubernetes API using SubjectAccessReview.
type Authorizer struct {
	clientset   kubernetes.Interface
	disableAuth bool
	userHeader  string
}

// New builds an Authorizer. When disableAuth is true, all authorization checks succeed.
func New(clientset kubernetes.Interface, disableAuth bool, userHeader string) *Authorizer {
	return &Authorizer{
		clientset:   clientset,
		disableAuth: disableAuth,
		userHeader:  userHeader,
	}
}

// Username returns the caller identity from the configured HTTP header, or the GUI service account.
func (a *Authorizer) Username(r *http.Request) string {
	if u := r.Header.Get(a.userHeader); u != "" {
		return u
	}
	return "system:serviceaccount:llm-d-gui:llm-d-gui"
}

// EnsureAuthorized verifies the request user may perform verb on the named API resource.
func (a *Authorizer) EnsureAuthorized(ctx context.Context, r *http.Request, verb, group, version, resource, namespace, name string) error {
	if a.disableAuth {
		return nil
	}
	user := a.Username(r)
	review := &authorizationv1.SubjectAccessReview{
		Spec: authorizationv1.SubjectAccessReviewSpec{
			User: user,
			ResourceAttributes: &authorizationv1.ResourceAttributes{
				Verb:      verb,
				Group:     group,
				Version:   version,
				Resource:  resource,
				Namespace: namespace,
				Name:      name,
			},
		},
	}
	result, err := a.clientset.AuthorizationV1().SubjectAccessReviews().Create(ctx, review, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("authorization check failed: %w", err)
	}
	if !result.Status.Allowed {
		return fmt.Errorf("forbidden: user %s cannot %s %s/%s in namespace %s", user, verb, group, resource, namespace)
	}
	return nil
}

// Middleware wraps an http.Handler with a namespace-scoped SAR for the given API resource.
func (a *Authorizer) Middleware(verb, group, version, resource string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ns := r.PathValue("namespace")
			if err := a.EnsureAuthorized(r.Context(), r, verb, group, version, resource, ns, ""); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
