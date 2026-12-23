package rules

import (
	"errors"
	"slices"
	"testing"
)

func TestRuleIdentitySummaryAndClone(t *testing.T) {
	if !LayerGlobal.Valid() || !LayerWorkspace.Valid() || !LayerFolder.Valid() || Layer("other").Valid() {
		t.Fatal("Layer.Valid mismatch")
	}
	if !PriorityHigh.Valid() || !PriorityNormal.Valid() || !PriorityLow.Valid() || Priority("urgent").Valid() {
		t.Fatal("Priority.Valid mismatch")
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
	if err := ValidateSlug("../bad"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ValidateSlug err = %v, want ErrInvalid", err)
	}
}

func TestAPriorityIsReadInLettersOfAnyCase(t *testing.T) {
	for text, want := range map[string]Priority{"": PriorityNormal, "High": PriorityHigh, "LOW": PriorityLow, "normal": PriorityNormal} {
		if got, err := ParsePriority(" " + text + " "); err != nil || got != want {
			t.Errorf("ParsePriority(%q) = %q, %v, want %q", text, got, err, want)
		}
	}
	if _, err := ParsePriority("urgent"); !errors.Is(err, ErrInvalid) {
		t.Errorf("ParsePriority of another word = %v, want ErrInvalid", err)
	}
}
