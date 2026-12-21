package postoffice_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/rules"
)

func TestRuleChangeLettersBatchesSeventeenChangesIntoOneNotice(t *testing.T) {
	var atomic []postoffice.AtomicRuleChange
	for i := 17; i >= 1; i-- {
		slug := fmt.Sprintf("rule-%02d", i)
		atomic = append(atomic, postoffice.AtomicRuleChange{
			Key:    rules.RuleKey(rules.LayerWorkspace, "/ws", slug),
			Change: postoffice.Added,
			Rule: rules.Rule{
				Slug:     slug,
				Layer:    rules.LayerWorkspace,
				Source:   "/ws",
				Path:     "/ws/.gotato/rules/" + slug + ".md",
				Required: i%2 == 0,
				Priority: rules.PriorityNormal,
				Enabled:  true,
				Body:     "Body " + slug,
			},
		})
	}
	letters := postoffice.RuleChangeLetters("s1", nil, atomic)
	if len(letters) != 1 {
		t.Fatalf("got %d letters for 17 changes, want 1 batched letter", len(letters))
	}
	if letters[0].Kind != postoffice.NoticeRulesChanged {
		t.Fatalf("kind = %q, want %q", letters[0].Kind, postoffice.NoticeRulesChanged)
	}
	for i := 1; i <= 17; i++ {
		want := fmt.Sprintf("Body rule-%02d", i)
		if !strings.Contains(letters[0].Text, want) {
			t.Fatalf("batched letter missing %q", want)
		}
	}
	// Required rules appear before preferred rules deterministically.
	if strings.Index(letters[0].Text, "Body rule-02") > strings.Index(letters[0].Text, "Body rule-01") {
		t.Fatalf("required rule did not precede preferred rule:\n%s", letters[0].Text)
	}
}

func TestRuleChangeLettersSingleFilePreservesLegacyWording(t *testing.T) {
	letters := postoffice.RuleChangeLetters("s1", []postoffice.FileRuleChange{
		{Path: "/ws/AGENTS.md", Change: postoffice.Changed, Content: "Updated."},
	}, nil)
	if len(letters) != 1 {
		t.Fatalf("got %d letters, want 1", len(letters))
	}
	want := postoffice.RulesChanged("s1", "/ws/AGENTS.md", postoffice.Changed, "Updated.")
	if letters[0] != want {
		t.Fatalf("got %+v, want %+v", letters[0], want)
	}
}
