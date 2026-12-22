package desktop_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/internal/testkit"

	"github.com/jinhuang712/gotato/harness/contract"
)

// answerRest is how long the window shows a suggested rule before it takes an
// answer, with some room.
const answerRest = 700 * time.Millisecond

// A person asks the Agent to remember something, approves the rule it suggests
// over the composer, and the next reply says that it was given that rule. The
// conversation shows what the person typed, and no notice of a rule.
func TestARuleFromRememberToTheNextReply(t *testing.T) {
	d := newDesk(t)
	c, stop := startDaemon(t, d, testkit.NewFakeModel(
		testkit.ToolCalls(toolCall(t, "c1", contract.ToolRemember, contract.RememberArgs{
			Action: contract.ProposalActionCreate, ID: "no-emoji", Scope: contract.RuleScopeGlobal, Body: "Never use emoji in replies.", Reason: "You asked for plain text.",
		})),
		testkit.Text("I suggested it as a rule."),
		testkit.Text("Plain it is."),
	))
	defer stop()
	on := true
	if _, err := c.SetExperimental(context.Background(), contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatal(err)
	}
	v := openWindow(t, c, d)
	defer v.app.Close()
	v.until("Haiku 5.5")
	v.tt.Type("/remember no emoji, anywhere")
	v.tt.Key(0, ui.KeyEnter)
	v.until("I suggested it as a rule.", "New rule\nFor every project", "Never use emoji in replies.", "You asked for plain text.", "/remember no emoji, anywhere")
	if v.shows("remember_instructions") || v.shows("Every project") {
		t.Errorf("the window shows %q", v.tt.Texts())
	}

	time.Sleep(answerRest)
	if err := v.tt.Click("Approve"); err != nil {
		t.Fatal(err)
	}
	v.untilGone("Approve")
	file := filepath.Join(d.data, "config", "rules", "no-emoji.md")
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the rule was approved and has no file: %v", err)
	}

	v.tt.Type("Thanks")
	v.tt.Key(0, ui.KeyEnter)
	v.until("Plain it is.", "1 new rule")
	if err := v.tt.Click("1 new rule"); err != nil {
		t.Fatal(err)
	}
	v.until("Never use emoji in replies.\nEvery project\nNew")
}
