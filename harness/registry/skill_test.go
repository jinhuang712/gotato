package registry

import (
	"path/filepath"
	"strings"
	"testing"
)

// skillOf is the one skill of a Global directory whose SKILL.md is content.
func skillOf(t *testing.T, content string) (*Snapshot, Skill) {
	t.Helper()
	l := newLayout(t)
	writeFile(t, filepath.Join(l.global, "skills", "dir", "SKILL.md"), content)
	snap := current(t, l.registry(), l.workspace)
	if len(snap.Skills) == 0 {
		return snap, Skill{}
	}
	return snap, snap.Skills[0]
}

func TestASkillIsReadAsItsAuthorWroteIt(t *testing.T) {
	for name, c := range map[string]struct{ content, name, description string }{
		"folded":            {"---\nname: a\ndescription: >-\n  Folded\n  text.\n---\nbody\n", "a", "Folded text."},
		"literal":           {"---\nname: a\ndescription: |\n  Two\n  lines.\n---\nbody\n", "a", "Two lines."},
		"nested name":       {"---\nname: a\ndescription: d\nmetadata:\n  name: other\n---\nbody\n", "a", "d"},
		"comment":           {"---\nname: a # c\ndescription: d\n---\nbody\n", "a", "d"},
		"byte order mark":   {"\uFEFF---\nname: a\ndescription: d\n---\nbody\n", "a", "d"},
		"blank first line":  {"\n---\ndescription: d\n---\n\nbody\n", "dir", "d"},
		"a colon in a text": {"---\ndescription: Use when: it is so\n---\nbody\n", "dir", "Use when: it is so"},
	} {
		snap, got := skillOf(t, c.content)
		body, err := bodyOf(snap, c.name)
		if got.Name != c.name || got.Description != c.description || err != nil || body != "body\n" || len(snap.Problems) != 0 {
			t.Errorf("%s: skill %+v with the body %q, %v and the problems %q", name, got, body, err, snap.Problems)
		}
	}
}

// A skill that is left out is named, with the reason.
func TestASkillThatIsLeftOutIsAProblem(t *testing.T) {
	for content, why := range map[string]string{
		"no frontmatter":                               "no description",
		"---\nname: a\n---\nbody":                      "no description",
		"---\nname: a\ndescription: d\nbody":           "unclosed frontmatter",
		"---\nname: a\ndescription: \"open\n---\nbody": "description: ",
	} {
		snap, got := skillOf(t, content)
		if got.Name != "" || len(snap.Problems) != 1 || !strings.Contains(snap.Problems[0].Why, why) || filepath.Base(snap.Problems[0].Path) != "SKILL.md" {
			t.Errorf("%q: skill %+v and the problems %q, want one with %q", content, got, snap.Problems, why)
		}
	}
}
