package rules

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// utf8BOM is the byte order mark that some editors write first in a file.
const utf8BOM = "\uFEFF"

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

func TestValidateSlug(t *testing.T) {
	for _, ok := range []string{"no-emoji", "ask_before_push", "rule.v1", "A1"} {
		if err := ValidateSlug(ok); err != nil {
			t.Errorf("ValidateSlug(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", ".", "..", ".hidden", "../escape", "a/b", "a\\b", "foo.md", "-leading", "has space", "bad\x00"} {
		if err := ValidateSlug(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("ValidateSlug(%q) = %v, want ErrInvalid", bad, err)
		}
	}
}

// A byte order mark or blank lines before the frontmatter hide none of it, so a
// rule that is off or for some files is never always on by them.
func TestParseReadsFrontmatterAfterAMarkOrBlankLines(t *testing.T) {
	const doc = "---\nenabled: false\npaths: [\"**/*.go\"]\n---\nUse gofmt.\n"
	for name, content := range map[string]string{
		"mark":                   utf8BOM + doc,
		"blank line":             "\n" + doc,
		"blank lines of spaces":  "  \n\t\n" + doc,
		"mark, then blank lines": utf8BOM + "\r\n\r\n" + strings.ReplaceAll(doc, "\n", "\r\n"),
	} {
		t.Run(name, func(t *testing.T) {
			r, err := Parse(content)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if r.Enabled || !slices.Equal(r.Paths, []string{"**/*.go"}) || r.Body != "Use gofmt." {
				t.Errorf("rule = %+v, want it off, for Go files, with its body alone", r)
			}
			if r.Bytes != int64(len(content)) || r.Revision != RawRevision([]byte(content)) {
				t.Errorf("bytes = %d and revision = %s, want those of the file as it is", r.Bytes, r.Revision)
			}
		})
	}
}

// An error names the line of the file, with the blank ones before the
// frontmatter counted.
func TestParseNamesTheLineOfTheFile(t *testing.T) {
	for name, tc := range map[string]struct{ content, want string }{
		"first line":              {"---\nrequired\n---\nbody", "frontmatter line 2"},
		"after blank lines":       {"\n\n---\nenabled: false\nrequired\n---\nbody", "frontmatter line 5"},
		"stray item":              {utf8BOM + "\n---\n- x\n---\nbody", "frontmatter line 3"},
		"item of a list of paths": {"\n---\npaths:\n  - \"*.go\"\n  -*.md\n---\nbody", "frontmatter line 5"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(tc.content); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want ErrInvalid at %s", err, tc.want)
			}
		})
	}
	for _, content := range []string{"\n---\nenabled: false\nbody", utf8BOM + "---\nbody", "\n---"} {
		if _, err := Parse(content); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "unclosed frontmatter") {
			t.Errorf("Parse(%q) err = %v, want ErrInvalid for unclosed frontmatter", content, err)
		}
	}
}

func TestParseBareMarkdownDropsTheMark(t *testing.T) {
	for content, want := range map[string]string{
		utf8BOM + "Never use emoji.\n":           "Never use emoji.",
		utf8BOM + "Title\n---\nenabled: false\n": "Title\n---\nenabled: false",
		utf8BOM:                                  "",
	} {
		r, err := Parse(content)
		if err != nil || r.Body != want || !r.Enabled || r.IsPathScoped() {
			t.Errorf("Parse(%q) = %+v, %v, want the body %q, always on", content, r, err, want)
		}
	}
}

// A quote inside a word is a letter, so a comment after it is a comment and a
// list with it is a list.
func TestParseTakesAQuoteInAWordForALetter(t *testing.T) {
	r, err := Parse("---\ndescription: don't push # a note\npaths: [it's.md, \"b c.md\"] # two\n---\nText.\n")
	if err != nil || r.Description != "don't push" || !slices.Equal(r.Paths, []string{"it's.md", "b c.md"}) {
		t.Errorf("rule = %+v, %v", r, err)
	}
	r, err = Parse("---\npaths:\n  - it's/*.go # a note\n---\nText.\n")
	if err != nil || !slices.Equal(r.Paths, []string{"it's/*.go"}) {
		t.Errorf("rule = %+v, %v", r, err)
	}
}
