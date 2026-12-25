package timeline_test

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// What a notice tells, as the harness writes it. The package postoffice tests
// that its letters tell the same facts.
var (
	inAlpha     = worksIn("/w/alpha", "")
	toBeta      = update(worksIn("/w/beta", ""))
	ownerRule   = rule("owner", "Start with an owner line.", "**/*.py", "**/*.pyi")
	shortRule   = rule("short", "Keep it short.")
	shorterRule = rule("short", "Keep it shorter.")
	emojiRule   = wording.Tell(wording.Fact{Rule: &wording.Rule{Key: "global:/g:emoji", Slug: "emoji", Layer: "global", Path: "/g/rules/emoji.md"}}, "No emoji.\n\nNone at all.\n")
)

func worksIn(folder, name string) wording.Text {
	return wording.Tell(wording.Fact{Place: &wording.Place{Folder: folder, Name: name}}, "A place.")
}

// rule gives a rule of the folder /w/alpha.
func rule(slug, text string, paths ...string) wording.Text {
	return ruleOf("workspace", "/w/alpha", slug, text, paths...)
}

func ruleOf(layer, folder, slug, text string, paths ...string) wording.Text {
	return wording.Tell(wording.Fact{Rule: &wording.Rule{
		Key: contract.RuleKey(layer, folder, slug), Slug: slug, Layer: layer, Path: folder + "/.gotato/rules/" + slug + ".md", Paths: paths,
	}}, text)
}

// file gives a file of instructions.
func file(layer, path, text string) wording.Text {
	return wording.Tell(wording.Fact{Rule: &wording.Rule{Key: path, Layer: layer, Path: path}}, text)
}

func gone(key string) wording.Text {
	return wording.Tell(wording.Fact{Rule: &wording.Rule{Key: key, Gone: true}}, "It was removed.")
}

func update(parts ...wording.Text) wording.Text {
	return notice(append([]wording.Text{wording.Tell(wording.Fact{Update: true}, "An update.")}, parts...)...)
}

func notice(parts ...wording.Text) wording.Text { return wording.Join("\n", parts...) }

// scoped plays Runs whose notices give the model rules.
type scoped struct {
	q      *seq
	events []core.Event
	n      int
}

func (k *scoped) add(events ...core.Event) { k.events = append(k.events, events...) }

func (k *scoped) notice(kind string, text wording.Text) {
	k.n++
	k.add(core.NoticeCommitted{Header: k.q.stored(), Message: models.Message{
		ID: models.MessageID(fmt.Sprintf("n%d", k.n)), Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: kind},
		Parts: text,
	}})
}

// letter is a notice that comes with a message.
type letter struct {
	kind string
	text wording.Text
}

// asks starts a Run with a message, after which its notices come.
func (k *scoped) asks(text string, notices ...letter) {
	k.q.run = models.RunID("run-" + text)
	k.add(core.RunStarted{Header: k.q.stored()},
		core.MessageCommitted{Header: k.q.stored(), Message: userMsg(models.MessageID("u-"+text), text), Source: core.MessageSourcePrompt})
	for _, n := range notices {
		k.notice(n.kind, n.text)
	}
}

func (k *scoped) says(text string) {
	k.add(core.ReplyEnded{Header: k.q.stored(), Message: replyMsg(models.MessageID("a-"+text), text, "")})
}

func (k *scoped) ends(status core.RunStatus) {
	k.add(core.RunEnded{Header: k.q.stored(), Status: status})
}

// given is what the reply that says text was given: each rule with its state.
func given(t *testing.T, s *timeline.State, text string) []string {
	t.Helper()
	i := slices.IndexFunc(s.Items(), func(it *timeline.Item) bool { return it.Kind == timeline.ItemReply && it.Text == text })
	if i < 0 {
		t.Fatalf("no reply says %q", text)
	}
	out := []string{}
	for _, r := range s.Items()[i].Rules {
		name := r.Slug
		if name == "" {
			name = r.Path
		}
		if r.State != timeline.RuleHeld {
			name += " " + string(r.State)
		}
		out = append(out, name)
	}
	return out
}

func wantGiven(t *testing.T, s *timeline.State, text string, want ...string) {
	t.Helper()
	if got := given(t, s, text); !slices.Equal(got, want) {
		t.Errorf("the reply %q was given %q, want %q", text, got, want)
	}
}

const (
	inContext    = contract.LetterWorkspaceContext
	rulesChanged = contract.LetterRulesChanged
	activates    = contract.LetterRulesActivated
	ownerKey     = "workspace:/w/alpha:owner"
	shortKey     = "workspace:/w/alpha:short"
)

// Every reply has the rules it was given, and says of each what became of it
// since the reply before. What the first reply was given is not new, and a
// notice of rules is no item of the conversation.
func TestAReplyHasTheRulesItWasGiven(t *testing.T) {
	k := &scoped{q: newSeq()}
	k.asks("1", letter{inContext, notice(inAlpha, emojiRule)})
	k.says("one")
	k.notice(activates, ownerRule)
	k.says("two")
	k.ends(core.RunStatusCompleted)
	k.asks("2", letter{rulesChanged, shortRule})
	k.says("three")
	k.ends(core.RunStatusCompleted)
	k.asks("3", letter{rulesChanged, shorterRule})
	k.says("four")
	k.ends(core.RunStatusCompleted)
	k.asks("4", letter{rulesChanged, gone(shortKey)})
	k.says("five")
	k.ends(core.RunStatusCompleted)
	k.asks("5")
	k.says("six")
	s := fold(k.events)

	wantGiven(t, s, "one", "emoji")
	wantGiven(t, s, "two", "emoji", "owner")
	wantGiven(t, s, "three", "emoji", "owner", "short new")
	wantGiven(t, s, "four", "emoji", "owner", "short changed")
	wantGiven(t, s, "five", "emoji", "owner", "short dropped")
	wantGiven(t, s, "six", "emoji", "owner")
	for _, it := range s.Items() {
		if it.Kind == timeline.ItemNotice {
			t.Errorf("a notice of rules stands in the conversation: %q", it.Text)
		}
	}
	rules := s.Items()[2].Rules
	want := timeline.Rule{Slug: "owner", Layer: "workspace", Path: "/w/alpha/.gotato/rules/owner.md", Text: "Start with an owner line."}
	if got := rules[1]; got.Slug != want.Slug || got.Layer != want.Layer || got.Path != want.Path || got.Text != want.Text || !slices.Equal(got.Paths, []string{"**/*.py", "**/*.pyi"}) {
		t.Errorf("the rule reads as %+v", got)
	}
	if got := rules[0].Text; got != "No emoji.\n\nNone at all." {
		t.Errorf("a rule of several lines reads as %q", got)
	}
}

// A file of instructions is one rule, whose text may hold anything.
func TestAFileOfInstructionsIsOneRule(t *testing.T) {
	const kind, ours = "/g/AGENTS.md", "/w/alpha/AGENTS.md"
	k := &scoped{q: newSeq()}
	k.asks("1", letter{inContext, notice(inAlpha, file("global", kind, "Be kind."), file("workspace", ours, "# How to work\n\n- Slowly."))})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	k.asks("2", letter{rulesChanged, gone(ours)})
	k.says("two")
	k.ends(core.RunStatusCompleted)
	k.asks("3", letter{rulesChanged, notice(gone(kind), file("workspace", ours, "Be quick."))})
	k.says("three")
	s := fold(k.events)

	wantGiven(t, s, "one", kind, ours)
	wantGiven(t, s, "two", kind, ours+" dropped")
	wantGiven(t, s, "three", kind+" dropped", ours+" new")
	if got := s.Items()[1].Rules[1].Text; got != "# How to work\n\n- Slowly." {
		t.Errorf("the file reads as %q", got)
	}
	last := s.Items()[len(s.Items())-1].Rules[1]
	if last.Layer != "workspace" || last.Text != "Be quick." {
		t.Errorf("the file added later reads as %+v", last)
	}
}

// A Session that works in another folder says so on the person's next
// message, and the rules of the folder before are left behind there.
func TestAChangeOfFolderIsToldOnTheMessage(t *testing.T) {
	k := &scoped{q: newSeq()}
	k.asks("1", letter{inContext, notice(inAlpha, emojiRule, shortRule)})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	k.asks("2", letter{inContext, toBeta}, letter{rulesChanged, gone(shortKey)})
	k.says("two")
	k.ends(core.RunStatusCompleted)
	k.asks("3", letter{inContext, update(wording.Plain("No folder below has instructions."))})
	k.says("three")
	k.ends(core.RunStatusCompleted)
	k.asks("4", letter{inContext, update(worksIn("/g/ws/t1", "Taxes <2026>"))})
	k.says("four")
	k.ends(core.RunStatusCompleted)
	k.asks("5", letter{inContext, update(worksIn("/g/ws/t1", "Taxes"))})
	k.says("five")
	k.ends(core.RunStatusCompleted)
	k.asks("6", letter{inContext, update(worksIn("", ""))})
	k.says("six")
	s := fold(k.events)

	wantGiven(t, s, "two", "emoji", "short left")
	wantGiven(t, s, "three", "emoji")
	want := map[string]*timeline.Place{"1": nil, "2": {Folder: "/w/beta"}, "3": nil, "4": {Folder: "/g/ws/t1", Name: "Taxes <2026>"}, "5": nil, "6": {}}
	for _, it := range s.Items() {
		if it.Kind != timeline.ItemUser {
			continue
		}
		if got, want := it.Moved, want[it.Text]; (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("the message %s moved the Session to %+v, want %+v", it.Text, got, want)
		}
	}
}

// A compaction takes a rule for some files out of the Context. The reply it
// was given to keeps it, the ones after it are not given it, and it comes back
// without being called new.
func TestACompactionTakesOutARuleForSomeFiles(t *testing.T) {
	k := &scoped{q: newSeq()}
	k.asks("1", letter{inContext, notice(inAlpha, shortRule)}, letter{activates, ownerRule})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	k.asks("2")
	k.says("two")
	end := k.q.number
	k.add(core.CompactionStarted{Header: k.q.stored()},
		core.SegmentClosed{Header: k.q.stored(), Segment: core.Segment{Number: 1, Source: core.SegmentSource{FromNumber: 1, ToNumber: end}}},
		core.CompactionEnded{Header: k.q.stored(), Compaction: &core.Compaction{Segment: 1}})
	k.notice(inContext, notice(inAlpha, shortRule))
	k.says("three")
	k.ends(core.RunStatusCompleted)
	k.asks("3")
	k.says("four")
	k.notice(activates, ownerRule)
	k.says("five")
	s := fold(k.events)

	wantGiven(t, s, "two", "short", "owner")
	wantGiven(t, s, "three", "short", "owner")
	wantGiven(t, s, "four", "short")
	wantGiven(t, s, "five", "short", "owner")
}

// A rule for some files that a compaction took out stays out when the Session
// goes back to a point after the compaction.
func TestGoingBackLeavesOutWhatACompactionTookOut(t *testing.T) {
	k := &scoped{q: newSeq()}
	k.asks("1", letter{inContext, notice(inAlpha, shortRule)}, letter{activates, ownerRule})
	k.says("one")
	k.add(core.SegmentClosed{Header: k.q.stored(), Segment: core.Segment{Number: 1, Source: core.SegmentSource{FromNumber: 1, ToNumber: k.q.number}}})
	k.ends(core.RunStatusCompleted)
	k.asks("2")
	k.says("two")
	k.ends(core.RunStatusCompleted)
	kept := k.q.number
	k.asks("3")
	k.says("three")
	k.ends(core.RunStatusCompleted)
	k.add(core.SessionRewound{Header: k.q.stored(), Before: "u-3", Kept: kept})
	k.asks("4")
	k.says("four")
	s := fold(k.events)

	wantGiven(t, s, "two", "short")
	wantGiven(t, s, "four", "short")
}

// Of two rules with one name in two folders, the one that was removed goes.
func TestARemovedRuleIsTheOneOfItsFolder(t *testing.T) {
	k := &scoped{q: newSeq()}
	k.asks("1", letter{inContext, notice(inAlpha, ruleOf("folder", "/a/app", "style", "Inner."), ruleOf("folder", "/a", "style", "Outer."))})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	k.asks("2", letter{rulesChanged, notice(gone("folder:/a:style"), gone("folder:/b:style"))})
	k.says("two")
	items := fold(k.events).Items()

	states := map[string]timeline.RuleState{}
	for _, r := range items[len(items)-1].Rules {
		states[r.Text] = r.State
	}
	if want := (map[string]timeline.RuleState{"Inner.": timeline.RuleHeld, "Outer.": timeline.RuleDropped}); !maps.Equal(states, want) {
		t.Errorf("the rules stand as %q, want %q", states, want)
	}
}

// A rule whose file is reached another way, such as through a Workspace that
// binds its folder, has another key and is the same rule.
func TestARuleKeepsItsPlaceUnderAnotherKey(t *testing.T) {
	k := &scoped{q: newSeq()}
	k.asks("1", letter{inContext, notice(inAlpha, shortRule)})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	k.asks("2", letter{inContext, update(worksIn("/g/ws/t1", "Taxes"))},
		letter{rulesChanged, notice(ruleOf("folder", "/w/alpha", "short", "Keep it short."), gone(shortKey))})
	k.says("two")
	wantGiven(t, fold(k.events), "two", "short")
}

// A Run that failed before it said anything told nobody of its rules, so the
// next reply does.
func TestARunThatSaidNothingLeavesItsRulesToTheNext(t *testing.T) {
	k := &scoped{q: newSeq()}
	k.asks("1", letter{inContext, notice(inAlpha, emojiRule)})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	k.asks("2", letter{rulesChanged, shortRule})
	k.ends(core.RunStatusFailed)
	k.asks("3")
	k.says("three")
	wantGiven(t, fold(k.events), "three", "emoji", "short new")
}

// A Session that goes back is given the rules it had there.
func TestGoingBackTakesTheRulesBack(t *testing.T) {
	k := &scoped{q: newSeq()}
	k.asks("1", letter{inContext, notice(inAlpha, emojiRule, shortRule)})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	kept := k.q.number
	k.asks("2", letter{inContext, toBeta}, letter{rulesChanged, gone(shortKey)})
	k.says("two")
	k.ends(core.RunStatusCompleted)
	k.add(core.SessionRewound{Header: k.q.stored(), Before: "u-2", Kept: kept})
	k.asks("3")
	k.says("three")
	k.ends(core.RunStatusCompleted)
	k.asks("4", letter{inContext, toBeta}, letter{rulesChanged, gone(shortKey)})
	k.says("four")
	s := fold(k.events)

	wantGiven(t, s, "three", "emoji", "short")
	wantGiven(t, s, "four", "emoji", "short left")
	if last := s.Items()[len(s.Items())-2]; last.Moved == nil || last.Moved.Folder != "/w/beta" {
		t.Errorf("the message %q moved the Session to %+v", last.Text, last.Moved)
	}
}
