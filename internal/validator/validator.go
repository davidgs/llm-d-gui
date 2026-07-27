// Package validator holds client-side checks for routing ports and rewrite rules.
package validator

import (
	"fmt"
)

// PortAlignmentInput is the JSON body for port alignment validation.
type PortAlignmentInput struct {
	ServicePort    int  // Service or InferencePool listener port
	TargetPort     int  // Pod targetPort behind the pool
	VLLMPort       int  // vLLM container listen port
	PrefillEnabled bool // Whether prefill disaggregation is enabled (reserved)
}

// ValidatePortAlignment returns human-readable errors when service and vLLM ports disagree.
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

// RewriteRule describes weighted targets for one source model.
type RewriteRule struct {
	Model   string          // Source model name
	Targets []RewriteTarget // Weighted rewrite destinations
}

// RewriteTarget is one weighted destination in a RewriteRule.
type RewriteTarget struct {
	ModelRewrite string // Destination model identifier
	Weight       int    // Percentage weight (rules should sum to 100)
}

// ValidateRewriteRules ensures rewrite target weights sum to 100 per rule.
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

// ValidateBootstrapPreflight returns errors for missing required bootstrap CRD flags.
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
