package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEnsureAuthorizedDisabled(t *testing.T) {
	a := New(nil, true, "X-Forwarded-User")
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	if err := a.EnsureAuthorized(req.Context(), req, "create", "", "v1", "pods", "llm-d", ""); err != nil {
		t.Fatal(err)
	}
}

func TestUsernameFromHeader(t *testing.T) {
	a := New(nil, true, "X-Forwarded-User")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-User", "alice")
	if got := a.Username(req); got != "alice" {
		t.Fatalf("got %q", got)
	}
}
