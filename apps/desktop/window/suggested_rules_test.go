package window

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// fakeRules is the changes of rules an Agent suggested to a fakeDaemon.
type fakeRules struct {
	mu   sync.Mutex
	off  bool
	list []contract.RuleProposal
	// answers are what the person answered, and refuse the reason the fake
	// refuses every answer with, when set.
	answers []string
	refuse  string
	// kept are the rules of every place, and turned what the person switched.
	kept   []contract.AtomicRuleInfo
	turned []string
	// told is what the window follows the notices with.
	told atomic.Pointer[func(contract.Notice)]
}

func (d *fakeDaemon) Experimental(context.Context) (contract.ExperimentalState, error) {
	d.rules.mu.Lock()
	defer d.rules.mu.Unlock()
	return contract.ExperimentalState{Flags: contract.ExperimentalFlags{Remember: !d.rules.off}}, nil
}

func (d *fakeDaemon) RuleProposals(_ context.Context, status string) (contract.RuleProposalList, error) {
	d.rules.mu.Lock()
	defer d.rules.mu.Unlock()
	return contract.RuleProposalList{Proposals: slices.DeleteFunc(slices.Clone(d.rules.list), func(p contract.RuleProposal) bool { return p.Status != status })}, nil
}

func (d *fakeDaemon) ApproveRuleProposal(_ context.Context, id string, _ contract.ApproveProposal) (contract.ApprovedProposal, error) {
	return contract.ApprovedProposal{}, d.rules.answer("approve "+id, id, contract.ProposalStatusApproved)
}

func (d *fakeDaemon) DismissRuleProposal(_ context.Context, id string) (contract.RuleProposal, error) {
	return contract.RuleProposal{}, d.rules.answer("dismiss "+id, id, contract.ProposalStatusDismissed)
}

func (f *fakeRules) answer(said, id, status string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, said)
	if f.refuse != "" {
		return &client.Error{Message: f.refuse}
	}
	for i := range f.list {
		if f.list[i].ID == id {
			f.list[i].Status = status
		}
	}
	return nil
}

// said is what the person answered so far.
func (f *fakeRules) said() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.answers, ", ")
}

// suggest puts the suggestions the Daemon holds in place of those it had, and
// tells the window.
func (r *rig) suggest(list ...contract.RuleProposal) {
	r.t.Helper()
	r.daemon.rules.mu.Lock()
	r.daemon.rules.list = list
	r.daemon.rules.mu.Unlock()
	r.until("the window follows the notices", func() bool { return r.daemon.rules.told.Load() != nil })
	(*r.daemon.rules.told.Load())(contract.Notice{Kind: contract.NoticeRuleProposals})
}

// suggestions are a new rule, a change of one and one to turn off, listed
// newest first as the Daemon does.
func suggestions() []contract.RuleProposal {
	at := func(minute int) time.Time { return fixedNow.Add(time.Duration(minute) * time.Minute) }
	return []contract.RuleProposal{
		{ID: "off", SessionID: "s1", Status: contract.ProposalStatusPending, Action: contract.ProposalActionDisable, Scope: contract.RuleScopeWorkspace, Workspace: "/work/alpha",
			Body: "Keep every reply under 40 words.", Reason: "You asked for longer explanations twice.", CreatedAt: at(3)},
		{ID: "change", SessionID: "s1", Status: contract.ProposalStatusPending, Action: contract.ProposalActionUpdate, Scope: contract.RuleScopeWorkspace, Workspace: "/work/beta", Paths: []string{"**/*.py"},
			Was: "The owner is team-b.", Body: "The owner is platform-team.", Reason: "You said the owner is platform-team from now on.", CreatedAt: at(2)},
		{ID: "new", SessionID: "s1", Status: contract.ProposalStatusPending, Action: contract.ProposalActionCreate, Scope: contract.RuleScopeGlobal,
			Body: "Never use emoji in replies.", Reason: "You said: no emoji in your replies, whatever the project.", CreatedAt: at(1)},
		{ID: "elsewhere", SessionID: "s2", Status: contract.ProposalStatusPending, Action: contract.ProposalActionCreate, Scope: contract.RuleScopeGlobal, Body: "Of another conversation.", CreatedAt: at(0)},
	}
}

// newSuggestRig opens the conversation "s1" with three suggestions, on a clock
// the test moves.
func newSuggestRig(t *testing.T) (r *rig, rest func()) {
	t.Helper()
	r = newRig(t)
	now := fixedNow
	r.app.cfg.Now = func() time.Time { return now }
	r.endRun(r.running())
	r.suggest(suggestions()...)
	r.until("the card shows", func() bool { return r.shows("Never use emoji in replies.") })
	return r, func() { now = now.Add(suggestionRest) }
}

// press clicks a button of the window by its label.
func (r *rig) press(label string) {
	r.t.Helper()
	if err := r.tt.Click(label); err != nil {
		r.t.Fatal(err)
	}
	r.tt.Frame()
}

func TestSuggestedRulesAreAnsweredOneAtATime(t *testing.T) {
	r, rest := newSuggestRig(t)
	if !r.shows("New rule\nFor every project") || !r.shows("1 of 3") || r.shows("platform-team") || r.shows("Of another conversation.") {
		t.Fatalf("the card shows %q", r.tt.Texts())
	}
	rest()
	r.press("Approve")
	r.until("the next one shows", func() bool { return r.shows("1 of 2") })
	if !r.shows("Change a rule\nFor Python files in beta") || !r.shows("The owner is team-b.\nThe owner is platform-team.") {
		t.Errorf("a change shows %q", r.tt.Texts())
	}
	rest()
	r.press("Dismiss")
	r.until("the last one shows", func() bool { return r.shows("Turn off a rule\nFor everything in alpha") })
	if r.shows("1 of 1") {
		t.Error("one suggestion alone has a way to others")
	}
	rest()
	r.press("Approve")
	r.until("the card leaves", func() bool { return !r.shows("Approve") })
	if got := r.daemon.rules.said(); got != "approve new, dismiss change, approve off" {
		t.Errorf("answered %q", got)
	}
	if !r.typing() {
		t.Error("the composer lost the keyboard to the card")
	}
}

func TestTheArrowsGoThroughTheSuggestions(t *testing.T) {
	r, rest := newSuggestRig(t)
	approve, _ := r.tt.Find("Approve")
	r.press("Previous")
	if !r.shows("1 of 3") {
		t.Error("the first suggestion has one before it")
	}
	r.press("Next")
	r.press("Next")
	settle(r.tt)
	if !r.shows("3 of 3") || !r.shows("Keep every reply under 40 words.") {
		t.Fatalf("two steps on the card shows %q", r.tt.Texts())
	}
	if now, _ := r.tt.Find("Approve"); now != approve {
		t.Errorf("Approve moved from %v to %v", approve, now)
	}
	rest()
	r.press("Dismiss")
	r.until("the one before it shows", func() bool { return r.shows("2 of 2") && r.shows("platform-team") })
	if got := r.daemon.rules.said(); got != "dismiss off" {
		t.Errorf("answered %q", got)
	}
}

func TestADoubleClickAnswersOneSuggestion(t *testing.T) {
	r, rest := newSuggestRig(t)
	rest()
	r.press("Approve")
	r.until("the next one shows", func() bool { return r.shows("1 of 2") })
	r.press("Approve")
	rest()
	r.press("Dismiss")
	r.until("the last one shows", func() bool { return r.shows("Turn off a rule") })
	if got := r.daemon.rules.said(); got != "approve new, dismiss change" {
		t.Errorf("answered %q", got)
	}
}

func TestTheCardKeepsTheSuggestionItShows(t *testing.T) {
	r, _ := newSuggestRig(t)
	r.press("Next")
	r.suggest(suggestions()[:2]...)
	r.until("the first one is gone", func() bool { return r.shows("1 of 2") })
	if !r.shows("The owner is platform-team.") {
		t.Errorf("the card shows %q", r.tt.Texts())
	}
}

func TestAnAnswerThatFailsSaysWhy(t *testing.T) {
	r, rest := newSuggestRig(t)
	r.daemon.rules.mu.Lock()
	r.daemon.rules.refuse = "proposals: conflict: the rule changed since"
	r.daemon.rules.mu.Unlock()
	rest()
	r.press("Approve")
	r.until("the reason shows", func() bool { return r.shows("The rule could not be saved: the rule changed since") })
	if !r.shows("Never use emoji in replies.") {
		t.Error("the suggestion left with no answer")
	}
	r.press("Next")
	if r.shows("could not be saved") {
		t.Error("the next suggestion shows the problem of the one before it")
	}
}

func TestNoSuggestionShowsWithTheFeatureOff(t *testing.T) {
	r, _ := newSuggestRig(t)
	r.daemon.rules.mu.Lock()
	r.daemon.rules.off = true
	r.daemon.rules.mu.Unlock()
	(*r.daemon.rules.told.Load())(contract.Notice{Kind: contract.NoticeExperimental})
	r.until("the card leaves", func() bool { return !r.shows("Approve") })
}
