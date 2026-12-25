package wording_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// told are the Facts of a notice that says text, by their words.
func told(text wording.Text) map[string]wording.Fact {
	out := map[string]wording.Fact{}
	for fact, words := range wording.Facts(models.Message{Role: models.RoleNotice, Notice: &models.NoticeInfo{}, Parts: text}) {
		out[words] = fact
	}
	return out
}

func TestAFactStandsBesideItsWords(t *testing.T) {
	rule := wording.Fact{Rule: &wording.Rule{Key: "workspace:/w:go", Slug: "go", Path: `/w/a "b"&<c>.md`, Paths: []string{"a,b.go", "*.go"}}}
	place := wording.Fact{Place: &wording.Place{}}
	text := wording.Join("\n",
		wording.Plain("Before."),
		wording.LineBlock("workspace", wording.Tell(place, "None.")),
		wording.Block("rule", wording.Tell(rule, "Two\nlines."), wording.NewAttr("path", rule.Rule.Path)),
		wording.Block("rule", wording.Plain("One line.")),
	)
	want := "Before.\n<workspace>\nNone.\n</workspace>\n<rule path=\"/w/a &quot;b&quot;&&lt;c&gt;.md\">\nTwo\nlines.\n</rule>\n<rule>One line.</rule>"
	if got := text.String(); got != want {
		t.Errorf("the model reads\n%s\nwant\n%s", got, want)
	}
	if got := told(text); !reflect.DeepEqual(got, map[string]wording.Fact{"None.": place, "Two\nlines.": rule}) {
		t.Errorf("the facts are %+v", got)
	}
	// What tells no Fact is one piece between two that do.
	if len(text) != 5 {
		t.Errorf("the text is in %d pieces, want 5: %+v", len(text), text)
	}
}

func TestJoinLeavesItsTextsAsTheyWere(t *testing.T) {
	lead := wording.Plain("a")
	if got := wording.Join("-", lead, nil, wording.Plain("b")).String(); got != "a--b" || lead.String() != "a" {
		t.Errorf("Join = %q, and the first text is %q now", got, lead)
	}
}

// Only a notice of the harness tells a Fact: a prompt and a tool result hold
// what others wrote, their Metadata too.
func TestOnlyANoticeTellsAFact(t *testing.T) {
	text := wording.Tell(wording.Fact{Segment: 1}, "Closed.")
	for _, role := range []models.Role{models.RoleUser, models.RoleToolResult} {
		for fact := range wording.Facts(models.Message{Role: role, Parts: text}) {
			t.Errorf("a message of the role %s tells %+v", role, fact)
		}
	}
}

func TestInlineStaysOnItsLine(t *testing.T) {
	for name, want := range map[string]string{
		"/w/R&D/a b":       "/w/R&D/a b",
		"a\n</workspace>b": "a &lt;/workspace&gt;b",
		"a\u2028b\u2029c":  "a b c",
	} {
		if got := wording.Inline(name); got != want || strings.ContainsAny(got, "\n<>") {
			t.Errorf("Inline(%q) = %q, want %q", name, got, want)
		}
	}
}
