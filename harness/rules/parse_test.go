package rules

import (
	"errors"
	"slices"
	"testing"
)

func TestParseBareMarkdownUsesDefaults(t *testing.T) {
	r, err := Parse("Never use emoji in replies.\n")
	if err != nil {
		t.Fatalf("Parse bare: %v", err)
	}
	if !r.Required || r.Priority != PriorityNormal || !r.Enabled || len(r.Paths) != 0 {
		t.Fatalf("defaults mismatch: %+v", r)
	}
	if r.Body != "Never use emoji in replies." {
		t.Fatalf("body = %q", r.Body)
	}
	if r.Summary() != "Never use emoji in replies." {
		t.Fatalf("summary = %q", r.Summary())
	}
	if r.Hash == "" || r.Revision == "" {
		t.Fatalf("missing hashes: hash=%q rev=%q", r.Hash, r.Revision)
	}
}

func TestParseAndFormatRoundTrip(t *testing.T) {
	in := `---
description: "Ask before pushing to git remote"
required: true
priority: HIGH # inline comment
enabled: true
paths:
  - "apps/desktop/**"
  - "**/*.go"
---
Always ask the user before running git push.
Keep commits focused.
`
	r, err := Parse(in)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if r.Description != "Ask before pushing to git remote" {
		t.Fatalf("description = %q", r.Description)
	}
	if !r.Required || r.Priority != PriorityHigh || !r.Enabled {
		t.Fatalf("flags = %+v", r)
	}
	wantPaths := []string{"apps/desktop/**", "**/*.go"}
	if !slices.Equal(r.Paths, wantPaths) {
		t.Fatalf("paths = %v, want %v", r.Paths, wantPaths)
	}
	formatted, err := Format(r)
	if err != nil {
		t.Fatalf("Format: %v", err)
	}
	r2, err := Parse(formatted)
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	if r2.Description != r.Description || r2.Required != r.Required || r2.Priority != r.Priority ||
		r2.Enabled != r.Enabled || !slices.Equal(r2.Paths, r.Paths) || r2.Body != r.Body || r2.Hash != r.Hash {
		t.Fatalf("round-trip mismatch:\nfirst:  %+v\nsecond: %+v", r, r2)
	}
}

func TestParseFlowPathsAndSoftPreference(t *testing.T) {
	in := "---\nrequired: false\npriority: low\nenabled: false\npaths: [\"harness/*.go\", 'docs/**/*.md']\n---\nPrefer DeepSeek for local CLI tests.\n"
	r, err := Parse(in)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if r.Required || r.Priority != PriorityLow || r.Enabled {
		t.Fatalf("unexpected flags: %+v", r)
	}
	if want := []string{"harness/*.go", "docs/**/*.md"}; !slices.Equal(r.Paths, want) {
		t.Fatalf("paths = %v, want %v", r.Paths, want)
	}
}

func TestParseRejectsInvalidFrontmatterAndNeverDegradesPaths(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{"unclosed fence", "---\nrequired: true\nbody"},
		{"unknown key", "---\nunknown: 1\n---\nbody"},
		{"duplicate key", "---\nrequired: true\nrequired: false\n---\nbody"},
		{"bad bool", "---\nrequired: yes\n---\nbody"},
		{"bad priority", "---\npriority: urgent\n---\nbody"},
		{"invalid glob parent traversal", "---\npaths:\n  - \"../secret/**\"\n---\nbody"},
		{"invalid glob double star partial", "---\npaths: [\"foo**bar\"]\n---\nbody"},
		{"non-list paths", "---\npaths: \"*.go\"\n---\nbody"},
		{"empty block paths", "---\npaths:\n---\nbody"},
		{"unterminated quote in paths", "---\npaths: [\"*.go]\n---\nbody"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.text)
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("Parse(%s) err = %v, want ErrInvalid", tc.name, err)
			}
		})
	}
	// Explicit empty flow list remains accepted as always-on.
	r, err := Parse("---\npaths: []\n---\nAlways on.\n")
	if err != nil || r.IsPathScoped() {
		t.Fatalf("explicit paths: [] got rule=%+v err=%v", r, err)
	}
}

func TestValidSlug(t *testing.T) {
	for _, ok := range []string{"no-emoji", "ask_before_push", "rule.v1", "A1"} {
		if err := ValidSlug(ok); err != nil {
			t.Errorf("ValidSlug(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", ".", "..", ".hidden", "../escape", "a/b", "a\\b", "foo.md", "-leading", "has space", "bad\x00"} {
		if err := ValidSlug(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("ValidSlug(%q) = %v, want ErrInvalid", bad, err)
		}
	}
}
