package window

import (
	"context"
	"image"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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
	// kept are the rules of every place, broken what is wrong in their files and
	// flawed in the one of the feature, and turned what the person switched.
	kept           []contract.AtomicRuleInfo
	broken, flawed []string
	turned         []string
	// gate, when a test sets it, holds each switch until it is closed.
	gate chan struct{}
	// told is what the window follows the notices with.
	told atomic.Pointer[func(contract.Notice)]
}

func (d *fakeDaemon) Experimental(context.Context) (contract.ExperimentalState, error) {
	d.rules.mu.Lock()
	defer d.rules.mu.Unlock()
	return contract.ExperimentalState{Flags: contract.ExperimentalFlags{Remember: !d.rules.off}, Problems: d.rules.flawed}, nil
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
			Required: true, Priority: "normal", Body: "Keep every reply under 40 words.", Reason: "You asked for longer explanations twice.", CreatedAt: at(3)},
		{ID: "change", SessionID: "s1", Status: contract.ProposalStatusPending, Action: contract.ProposalActionUpdate,
			Scope: contract.RuleScopeWorkspace, Workspace: "/work/beta", Paths: []string{"**/*.py"},
			Required: true, Priority: "normal", Was: "The owner is team-b.", Body: "The owner is platform-team.", Reason: "You said the owner is platform-team from now on.", CreatedAt: at(2)},
		{ID: "new", SessionID: "s1", Status: contract.ProposalStatusPending, Action: contract.ProposalActionCreate, Scope: contract.RuleScopeGlobal,
			Required: true, Priority: "normal", Body: "Never use emoji in replies.", Reason: "You said: no emoji in your replies, whatever the project.", CreatedAt: at(1)},
		{ID: "elsewhere", SessionID: "s2", Status: contract.ProposalStatusPending, Action: contract.ProposalActionCreate, Scope: contract.RuleScopeGlobal,
			Body: "Of another conversation.", CreatedAt: at(0)},
	}
}

// newSuggestRig opens the conversation "s1" with three suggestions and the given
// Workspaces, on a clock the test moves.
func newSuggestRig(t *testing.T, spaces ...contract.WorkspaceInfo) (r *rig, rest func()) {
	t.Helper()
	r = newRigSpaces(t, nil, spaces)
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

// aroundOnly is a change of a rule that leaves its text as it is.
func aroundOnly() contract.RuleProposal {
	return contract.RuleProposal{
		ID: "around", SessionID: "s1", Status: contract.ProposalStatusPending, Action: contract.ProposalActionUpdate,
		Scope: contract.RuleScopeWorkspace, Workspace: "/work/beta",
		Paths: []string{"**/*.py"}, Priority: "high", Was: "The owner is team-b.\n", Body: "The owner is team-b.", Description: "Who owns a file.",
		Reason: "You said the owner matters most in Python files.", CreatedAt: fixedNow,
	}
}

// longAround is such a change with more globs, description and text than the card
// has room for.
func longAround() contract.RuleProposal {
	p := aroundOnly()
	p.Paths = nil
	for _, part := range []string{"billing", "accounts", "reports", "exports", "imports", "receipts", "refunds", "payouts"} {
		p.Paths = append(p.Paths, "services/"+part+"/internal/**/*_handler.go", "services/"+part+"/migrations/*.sql")
	}
	p.Description = strings.TrimSpace(strings.Repeat("Who owns a file and who answers for it when it breaks. ", 4))
	p.Body = strings.TrimSpace(strings.Repeat("Name the owner of each file you change, and ask that team before you move it.\n", 8))
	p.Was = p.Body
	return p
}

// A suggestion says how much its rule counts when that is not as much as most
// do, and a change that leaves the text says all that is around it.
func TestWhatASuggestionSetsBesideTheText(t *testing.T) {
	a := sampleApp()
	for _, c := range []struct {
		required       bool
		priority, want string
	}{
		{true, "normal", ""}, {true, "", ""}, {true, "high", "High priority"}, {true, "low", "Low priority"},
		{false, "normal", "A preference, not a must"}, {false, "high", "A preference with high priority"}, {false, "low", "A preference with low priority"},
	} {
		p := contract.RuleProposal{Action: contract.ProposalActionCreate, Required: c.required, Priority: c.priority, Description: "Said nowhere."}
		if got := (suggestion{RuleProposal: p}).weight(); got != c.want {
			t.Errorf("a rule that is a must (%v) with priority %q says %q, want %q", c.required, c.priority, got, c.want)
		}
		p.Action = contract.ProposalActionDisable
		if got := (suggestion{RuleProposal: p}).weight(); got != "" {
			t.Errorf("a rule to turn off says %q", got)
		}
	}
	around := suggestion{RuleProposal: aroundOnly()}
	want := "The text stays the same. The rule will be a preference with high priority, for Python files in beta. " +
		"Its description will be “Who owns a file”."
	if !around.sameText() || a.suggested.aroundText(around) != want {
		t.Errorf("a change around the text says %q, want %q", a.suggested.aroundText(around), want)
	}
	around.Required, around.Priority, around.Description, around.Paths = true, "normal", "", nil
	if want := "The text stays the same. The rule will be a must with normal priority, for everything in beta."; a.suggested.aroundText(around) != want {
		t.Errorf("a change to what most rules have says %q, want %q", a.suggested.aroundText(around), want)
	}
	on, off := true, false
	around.Enabled, around.Description = &on, "Who owns a file."
	if got := a.suggested.aroundText(around); strings.Contains(got, "off") {
		t.Errorf("a change of a rule that is on says %q", got)
	}
	around.Enabled = &off
	want = "The text stays the same. The rule will be a must with normal priority, for everything in beta. It stays off. " +
		"Its description will be “Who owns a file”."
	if a.suggested.aroundText(around) != want {
		t.Errorf("a change of a rule that is off says %q, want %q", a.suggested.aroundText(around), want)
	}
}

// What a suggestion says of its place follows the name of the Workspace while the
// card shows.
func TestSuggestedChangeFollowsTheNameOfItsWorkspace(t *testing.T) {
	r, _ := newSuggestRig(t, taxesSpace())
	p := aroundOnly()
	p.Workspace = taxesDir
	r.suggest(p)
	r.until("the change shows", func() bool { return r.shows("for Python files in Taxes.") })
	renamed := taxesSpace()
	renamed.Name = "Taxes 2026"
	r.app.spaces.replace(renamed)
	settle(r.tt)
	if !r.shows("For Python files in Taxes 2026\n") || !r.shows("for Python files in Taxes 2026.") {
		t.Errorf("after the new name the card shows %q", r.tt.Texts())
	}
}

// However long a suggestion is, what it says scrolls and its answers stay in the
// window.
func TestSuggestedChangeWithLongWordsKeepsItsAnswersInSight(t *testing.T) {
	r, _ := newSuggestRig(t)
	short, _ := r.tt.Find("Approve")
	kind, _ := r.tt.Find("New rule")
	most := short.Y - kind.Y + suggestedMax
	r.suggest(longAround())
	r.until("the change shows", func() bool { return r.shows("The text stays the same.") })
	if long, ok := r.tt.Find("Approve"); !ok || long != short {
		t.Errorf("Approve moved from %v to %v", short, long)
	}
	kind, _ = r.tt.Find("Change a rule")
	if high := short.Y - kind.Y; high > most {
		t.Errorf("the card is %.0f high over its answers, want at most %.0f", high, most)
	}
}

// An approved rule is noted in the tasks under way that are given the rules of
// its place, and a dismissed or refused one in none.
func TestAnApprovedRuleIsNotedWhereItCounts(t *testing.T) {
	r, rest := newSuggestRig(t, contract.WorkspaceInfo{ID: "w", Dir: "/spaces/w", Folders: []contract.WorkspaceFolder{{Path: "/work/beta"}, {Path: "~/alpha"}}})
	at := map[string]*conversation{}
	for name, dir := range map[string]string{"beta": "/work/beta", "inner": "/work/beta/api", "space": "/spaces/w", "none": ""} {
		at[name] = runningIn(r.app, name, dir, "m")
	}
	wantNoted := func(when string, want ...string) {
		t.Helper()
		for name, cv := range at {
			if noted(cv) != slices.Contains(want, name) {
				t.Errorf("%s: the task in %s is told: %v", when, name, noted(cv))
			}
		}
	}
	list := suggestions()
	r.suggest(list[1], list[2])
	r.until("two are left", func() bool { return r.shows("1 of 2") })
	r.press("Next")
	r.until("the change shows", func() bool { return r.shows("The owner is platform-team.") })
	rest()
	r.press("Approve")
	r.until("the other one shows", func() bool { return r.shows("Never use emoji in replies.") })
	wantNoted("a rule of beta", "beta", "space")

	r.daemon.rules.mu.Lock()
	r.daemon.rules.refuse = "the disk is full"
	r.daemon.rules.mu.Unlock()
	rest()
	r.press("Approve")
	r.until("the reason shows", func() bool { return r.shows("The rule could not be saved: the disk is full") })
	wantNoted("a refused rule", "beta", "space")
	r.daemon.rules.mu.Lock()
	r.daemon.rules.refuse = ""
	r.daemon.rules.mu.Unlock()
	r.press("Approve")
	r.until("the card leaves", func() bool { return !r.shows("Approve") })
	wantNoted("a rule of every project", "beta", "inner", "space", "none")
	if !r.app.spaces.givenRulesOf(at["space"], "/Users/sam/alpha") || r.app.spaces.givenRulesOf(at["none"], "") {
		t.Error("a folder under the home folder is not found in its Workspace, or no folder has rules")
	}
}

// The card: a new rule as most are and one that is not, a change of the text and
// one around it, a rule to turn off, one of three, and an answer that failed.
func TestSnapshotSuggestedRuleCard(t *testing.T) {
	list := suggestions()
	off, change, added := list[0], list[1], list[2]
	soft := added
	soft.Required, soft.Priority = false, "low"
	size := image.Pt(snapWidth, snapHeight)
	draw := func(name string, size image.Point, problem string, shown ...contract.RuleProposal) {
		t.Helper()
		a, _ := sampleConversation(t, nil)
		a.suggested.list.hear(shown)
		snapEach(t, "suggested-rule-"+name, size, a.View, func(tt *ui.Tester) {
			tt.Frame()
			a.suggested.refused.Set(refusedAnswer{shown[0].ID, problem})
		})
	}
	draw("new", size, "", added)
	draw("soft", size, "", soft)
	draw("change", size, "", change)
	draw("around", size, "", aroundOnly())
	draw("around-narrow", image.Pt(640, 480), "", aroundOnly())
	stays := aroundOnly()
	stays.Enabled = new(bool)
	draw("around-off", size, "", stays)
	draw("around-long", size, "", longAround())
	draw("around-long-narrow", image.Pt(640, 480), "", longAround())
	draw("off", size, "", off)
	draw("pager", size, "", added, change, off)
	draw("problem", size, "The rule could not be saved: the rule changed since.", change)
}

// answersLate has the fake Daemon hold its answers to the suggestions, and
// gives what lets them go.
func (r *rig) answersLate() (let func()) {
	r.daemon.rules.mu.Lock()
	return r.daemon.rules.mu.Unlock
}

// A refusal that comes once the person turned to another suggestion is said
// with the one it is about.
func TestALateRefusalStaysWithItsSuggestion(t *testing.T) {
	r, rest := newSuggestRig(t)
	r.daemon.rules.mu.Lock()
	r.daemon.rules.refuse = "the rule changed since"
	r.daemon.rules.mu.Unlock()
	rest()
	let := r.answersLate()
	r.press("Approve")
	r.press("Next")
	let()
	r.until("the refusal is heard", func() bool { return !r.app.suggested.list.waits(suggestionAnswer) })
	if !r.shows("platform-team") || r.shows("could not be saved") {
		t.Errorf("the suggestion nobody answered shows %q", r.tt.Texts())
	}
	r.press("Previous")
	settle(r.tt)
	if !r.shows("The rule could not be saved: the rule changed since.") {
		t.Errorf("the refused suggestion shows %q", r.tt.Texts())
	}
}

// An answer that comes once the person turned to another suggestion leaves them
// on that one.
func TestALateAnswerLeavesTheCardWhereItIs(t *testing.T) {
	r, rest := newSuggestRig(t)
	rest()
	let := r.answersLate()
	r.press("Approve")
	r.press("Next")
	r.press("Next")
	let()
	r.until("the answer is taken", func() bool { return r.shows("2 of 2") || r.shows("1 of 2") })
	if !r.shows("Keep every reply under 40 words.") {
		t.Errorf("the card shows %q", r.tt.Texts())
	}
}
