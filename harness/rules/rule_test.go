package rules

import (
	"errors"
	"slices"
	"testing"
)

func TestRuleIdentitySummaryAndClone(t *testing.T) {
	if !ValidateLayer(LayerGlobal) || !ValidateLayer(LayerWorkspace) || !ValidateLayer(LayerFolder) || ValidateLayer("other") {
		t.Fatal("ValidateLayer mismatch")
	}
	if !ValidatePriority(PriorityHigh) || !ValidatePriority(PriorityNormal) || !ValidatePriority(PriorityLow) || ValidatePriority("urgent") {
		t.Fatal("ValidatePriority mismatch")
	}
	r := Rule{
		Layer:    LayerWorkspace,
		Source:   "/repo",
		Slug:     "bump-z",
		Required: true,
		Priority: PriorityHigh,
		Enabled:  true,
		Paths:    []string{"**/*.go"},
		Body:     "# Heading\nDetails",
	}
	r.Key = RuleKey(r.Layer, r.Source, r.Slug)
	if r.Key != "workspace:/repo:bump-z" {
		t.Fatalf("Key = %q", r.Key)
	}
	if !r.Active() || !r.IsPathScoped() {
		t.Fatalf("expected active path-scoped rule: %+v", r)
	}
	if got := r.Summary(); got != "Heading" {
		t.Fatalf("Summary = %q, want Heading", got)
	}
	cp := r.Clone()
	cp.Paths[0] = "changed"
	if slices.Equal(cp.Paths, r.Paths) {
		t.Fatal("Clone aliased Paths slice")
	}
	if r.ContentHash() == "" || RawRevision([]byte("x")) == "" {
		t.Fatal("expected non-empty hashes")
	}
	if err := ValidSlug("../bad"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ValidSlug err = %v, want ErrInvalid", err)
	}
}
