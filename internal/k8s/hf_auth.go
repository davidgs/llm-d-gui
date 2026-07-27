package k8s

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	defaultHFTokenSecret = "hf-token"
	legacyHFTokenSecret  = "llm-d-hf-token"
	hfTokenKey           = "HF_TOKEN"
)

// EnsureHFTokenEnv attaches HF_TOKEN / HUGGING_FACE_HUB_TOKEN from the
// namespace secret onto every model container (required, not optional).
func (c *Client) EnsureHFTokenEnv(ctx context.Context, namespace string, containers []corev1.Container) (string, error) {
	secretName, key, err := c.ResolveHFTokenSecret(ctx, namespace)
	if err != nil {
		return "", err
	}
	for i := range containers {
		ctr := &containers[i]
		if !isModelContainer(ctr.Name, ctr.Image, ctr.Command) {
			continue
		}
		ctr.Env = upsertSecretEnv(ctr.Env, "HF_TOKEN", secretName, key, false)
		ctr.Env = upsertSecretEnv(ctr.Env, "HUGGING_FACE_HUB_TOKEN", secretName, key, false)
		ctr.Env = upsertSecretEnv(ctr.Env, "HUGGINGFACE_HUB_TOKEN", secretName, key, false)
	}
	return secretName, nil
}

// ResolveHFTokenSecret finds hf-token or llm-d-hf-token and the key that holds the token.
func (c *Client) ResolveHFTokenSecret(ctx context.Context, namespace string) (secretName, key string, err error) {
	for _, name := range []string{defaultHFTokenSecret, legacyHFTokenSecret} {
		sec, gerr := c.Clientset.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(gerr) {
			continue
		}
		if gerr != nil {
			return "", "", gerr
		}
		for _, k := range []string{hfTokenKey, "token", "huggingface_token", "HF_API_TOKEN"} {
			if raw, ok := sec.Data[k]; ok && len(raw) > 0 {
				return name, k, nil
			}
		}
		return "", "", fmt.Errorf("secret %s exists but has no HF token key", name)
	}
	return "", "", fmt.Errorf("no Hugging Face token secret found (tried %s, %s)", defaultHFTokenSecret, legacyHFTokenSecret)
}

// CheckHFModelAccess uses the namespace HF token to probe whether a HF model
// repo is downloadable (handles gated models).
func (c *Client) CheckHFModelAccess(ctx context.Context, namespace, modelURI string) (*HFAccessResult, error) {
	repo := normalizeHFRepo(modelURI)
	if repo == "" {
		return &HFAccessResult{Skipped: true, Message: "not a Hugging Face model URI"}, nil
	}
	secretName, key, err := c.ResolveHFTokenSecret(ctx, namespace)
	if err != nil {
		return &HFAccessResult{
			Repo:    repo,
			Allowed: false,
			Message: err.Error(),
		}, nil
	}
	sec, err := c.Clientset.CoreV1().Secrets(namespace).Get(ctx, secretName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(string(sec.Data[key]))
	if token == "" {
		return &HFAccessResult{
			Repo:       repo,
			SecretName: secretName,
			Allowed:    false,
			Message:    "HF token secret is empty",
		}, nil
	}

	client := &http.Client{Timeout: 20 * time.Second}
	url := fmt.Sprintf("https://huggingface.co/%s/resolve/main/config.json", repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return &HFAccessResult{
			Repo:       repo,
			SecretName: secretName,
			Allowed:    false,
			Message:    "failed to contact Hugging Face: " + err.Error(),
		}, nil
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))

	out := &HFAccessResult{
		Repo:       repo,
		SecretName: secretName,
		HTTPStatus: resp.StatusCode,
	}
	switch resp.StatusCode {
	case http.StatusOK:
		out.Allowed = true
		out.Message = "HF token can download this model"
	case http.StatusUnauthorized:
		out.Allowed = false
		out.Message = "HF token is invalid or expired"
	case http.StatusForbidden:
		out.Allowed = false
		out.Gated = true
		out.Message = fmt.Sprintf(
			"HF token is valid but this account cannot access gated model %s — accept the license at https://huggingface.co/%s (and ensure the token has read access)",
			repo, repo,
		)
	case http.StatusNotFound:
		// Some repos use different default files; try model_index / tokenizer as soft pass.
		out.Allowed = false
		out.Message = fmt.Sprintf("model %s not found on Hugging Face (HTTP 404)", repo)
	default:
		out.Allowed = false
		out.Message = fmt.Sprintf("Hugging Face returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return out, nil
}

// HFAccessResult summarizes a Hugging Face gated-model access probe.
type HFAccessResult struct {
	Repo       string `json:"repo,omitempty"`
	SecretName string `json:"secretName,omitempty"`
	Allowed    bool   `json:"allowed"`
	Gated      bool   `json:"gated,omitempty"`
	Skipped    bool   `json:"skipped,omitempty"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	Message    string `json:"message"`
}

func normalizeHFRepo(modelURI string) string {
	u := strings.TrimSpace(modelURI)
	u = strings.TrimPrefix(u, "hf://")
	u = strings.TrimPrefix(u, "https://huggingface.co/")
	u = strings.TrimPrefix(u, "http://huggingface.co/")
	u = strings.Trim(u, "/")
	if u == "" {
		return ""
	}
	// Local paths / absolute files are not HF repos.
	if strings.HasPrefix(u, "/") || strings.HasPrefix(u, ".") {
		return ""
	}
	parts := strings.Split(u, "/")
	if len(parts) < 2 {
		return ""
	}
	// org/model — drop revision suffixes like @main
	repo := parts[0] + "/" + strings.Split(parts[1], "@")[0]
	if strings.Contains(repo, ":") {
		return ""
	}
	return repo
}

func upsertSecretEnv(env []corev1.EnvVar, name, secret, key string, optional bool) []corev1.EnvVar {
	ref := &corev1.EnvVarSource{
		SecretKeyRef: &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: secret},
			Key:                  key,
			Optional:             boolPtr(optional),
		},
	}
	for i := range env {
		if env[i].Name == name {
			env[i].Value = ""
			env[i].ValueFrom = ref
			return env
		}
	}
	return append(env, corev1.EnvVar{Name: name, ValueFrom: ref})
}

func boolPtr(v bool) *bool { return &v }