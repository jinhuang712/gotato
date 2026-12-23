package rules

import (
	"testing"
)

// saveOver saves r over a rule file that holds content, and returns the file.
func saveOver(t *testing.T, content string, change func(r *Rule)) string {
	t.Helper()
	root, path := ruleOnDisk(t, content, 0o644)
	s := NewStore()
	r, rev, err := s.Get(LayerGlobal, root, "own")
	if err != nil {
		t.Fatal(err)
	}
	change(&r)
	saved, err := s.Save(SaveRequest{Layer: LayerGlobal, RootDir: root, Slug: "own", Rule: r, ExpectedRevision: &rev})
	if err != nil {
		t.Fatal(err)
	}
	got := contentOf(t, path)
	if saved.Revision != RawRevision([]byte(got)) || saved.Body != r.Body {
		t.Errorf("Save answered %+v for the file\n%s", saved, got)
	}
	return got
}

// Saving a rule changes the fields and the body that differ, and keeps the rest
// of the file as the person wrote it.
func TestSaveKeepsWhatThePersonWrote(t *testing.T) {
	t.Parallel()
	const front = "---\n# keep this\nenabled: true # on since May\npaths:\n  - \"*.go\"\n  # the web too\n  - '*.ts'\npriority: high\n---\n"
	for name, c := range map[string]struct {
		content string
		change  func(r *Rule)
		want    string
	}{
		"a new body": {front + "\nold body\n", func(r *Rule) { r.Body = "new body" }, front + "\nnew body\n"},
		"a mark and CRLF": {"\uFEFF---\r\n# keep this\r\nenabled: true\r\n---\r\nold\r\nbody\r\n", func(r *Rule) { r.Body = "new\nbody" },
			"\uFEFF---\r\n# keep this\r\nenabled: true\r\n---\r\nnew\r\nbody\r\n"},
		"a field": {front + "body\n", func(r *Rule) { r.Priority = PriorityLow },
			"---\n# keep this\nenabled: true # on since May\npaths:\n  - \"*.go\"\n  # the web too\n  - '*.ts'\npriority: low\n---\nbody\n"},
		"a field that is not there": {front + "body\n", func(r *Rule) { r.Required, r.Description = false, "Go style" },
			"---\n# keep this\nenabled: true # on since May\npaths:\n  - \"*.go\"\n  # the web too\n  - '*.ts'\npriority: high\ndescription: \"Go style\"\nrequired: false\n---\nbody\n"},
		"other paths": {front + "body\n", func(r *Rule) { r.Paths = []string{"*.md"} },
			"---\n# keep this\nenabled: true # on since May\npaths:\n  - \"*.md\"\npriority: high\n---\nbody\n"},
		"one more path": {"---\npaths: # which\n  - a.go # one\n  # the web\n  - 'b.ts'\n---\nbody\n", func(r *Rule) { r.Paths = []string{"a.go", "b.ts", "c.go"} },
			"---\npaths: # which\n  - a.go # one\n  # the web\n  - 'b.ts'\n  - \"c.go\"\n---\nbody\n"},
		"paths in brackets": {"---\npaths: [a.go] # which\n---\nbody\n", func(r *Rule) { r.Paths = []string{"a.go", "c.go"} },
			"---\npaths: [\"a.go\", \"c.go\"] # which\n---\nbody\n"},
		"no paths": {front + "body\n", func(r *Rule) { r.Paths = nil },
			"---\n# keep this\nenabled: true # on since May\npriority: high\n---\nbody\n"},
		"nothing":       {front + "\n\nbody\n\n", func(*Rule) {}, front + "\n\nbody\n\n"},
		"bare Markdown": {"old body\n", func(r *Rule) { r.Body = "new body" }, "new body\n"},
		"a field of bare Markdown": {"body\n", func(r *Rule) { r.Priority = PriorityHigh },
			"---\npriority: high\n---\n\nbody\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := saveOver(t, c.content, c.change); got != c.want {
				t.Errorf("file:\n%q\nwant:\n%q", got, c.want)
			}
		})
	}
}

// A body that begins as frontmatter does is saved with fences of its own before
// it, so it reads back as asked.
func TestSaveNeverTakesABodyForFields(t *testing.T) {
	t.Parallel()
	const body = "---\npriority: low\n---\ntext"
	got := saveOver(t, "old\n", func(r *Rule) { r.Body = body })
	r, err := Parse(got)
	if err != nil || r.Body != body || r.Priority != PriorityNormal {
		t.Errorf("the file reads as %+v, %v:\n%s", r, err, got)
	}
}
