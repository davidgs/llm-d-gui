package validator

import (
	"fmt"
)

type PortAlignmentInput struct {
	ServicePort   int
	TargetPort    int
	VLLMPort      int
	PrefillEnabled bool
}

func ValidatePortAlignment(in PortAlignmentInput) []string {
	var errs []string
	if in.ServicePort > 0 && in.TargetPort > 0 && in.ServicePort != in.TargetPort {
		errs = append(errs, fmt.Sprintf("servicePort %d does not match InferencePool targetPort %d", in.ServicePort, in.TargetPort))
	}
	if in.VLLMPort > 0 && in.ServicePort > 0 && in.VLLMPort != in.ServicePort {
		errs = append(errs, fmt.Sprintf("vLLM port %d does not match servicePort %d", in.VLLMPort, in.ServicePort))
	}
	return errs
}

type RewriteRule struct {
	Model   string
	Targets []RewriteTarget
}

type RewriteTarget struct {
	ModelRewrite string
	Weight       int
}

func ValidateRewriteRules(rules []RewriteRule) []string {
	var errs []string
	totalWeight := map[string]int{}
	for _, rule := range rules {
		sum := 0
		for _, t := range rule.Targets {
			sum += t.Weight
		}
		if sum != 100 && sum != 0 {
			errs = append(errs, fmt.Sprintf("rule for model %q has weights summing to %d, expected 100", rule.Model, sum))
		}
		key := rule.Model
		totalWeight[key] += sum
	}
	return errs
}

func ValidateBootstrapPreflight(checks map[string]bool) []string {
	var errs []string
	required := []string{"gateways", "inferencepools"}
	for _, r := range required {
		if !checks[r] {
			errs = append(errs, fmt.Sprintf("required CRD/resource %q not found", r))
		}
	}
	return errs
}
