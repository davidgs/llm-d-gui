package validator

import "testing"

func TestValidatePortAlignment(t *testing.T) {
	errs := ValidatePortAlignment(PortAlignmentInput{ServicePort: 8000, TargetPort: 8200, VLLMPort: 8000})
	if len(errs) == 0 {
		t.Fatal("expected port mismatch error")
	}
	errs = ValidatePortAlignment(PortAlignmentInput{ServicePort: 8000, TargetPort: 8000, VLLMPort: 8000})
	if len(errs) != 0 {
		t.Fatalf("expected no errors, got %v", errs)
	}
}

func TestValidateRewriteRules(t *testing.T) {
	errs := ValidateRewriteRules([]RewriteRule{{
		Model: "gpt", Targets: []RewriteTarget{{Weight: 50}, {Weight: 30}},
	}})
	if len(errs) == 0 {
		t.Fatal("expected weight sum error")
	}
}
