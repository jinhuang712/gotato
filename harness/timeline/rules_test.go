package timeline_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// The texts of the notices as the harness writes them. The package postoffice
// tests that a State reads its letters.
const (
	inAlpha     = "<workspace>\n/w/alpha\n</workspace>"
	toBeta      = "<workspace_delta>\n<workspace>\n/w/beta\n</workspace>\n</workspace_delta>"
	ownerRule   = `<rule id="owner" layer="workspace" required="true" priority="normal" path="/w/alpha/.gotato/rules/owner.md" paths="**/*.py,**/*.pyi">Start with an owner line.</rule>`
	shortRule   = `<rule id="short" layer="workspace" required="true" priority="normal" path="/w/alpha/.gotato/rules/short.md">Keep it short.</rule>`
	shorterRule = `<rule id="short" layer="workspace" required="true" priority="normal" path="/w/alpha/.gotato/rules/short.md">Keep it shorter.</rule>`
	emojiRule   = "<rule id=\"emoji\" layer=\"global\" required=\"true\" priority=\"high\" path=\"/g/rules/emoji.md\">\nNo emoji.\n\nNone at all.\n</rule>"
)

func activated(rules ...string) string {
	return contract.ActivatedRules(nil, "Path-scoped rules activated for /w/alpha/a.py:\n"+strings.Join(rules, "\n"))
}

func changed(rule string) string {
	return "The rule short (workspace, /w/alpha/.gotato/rules/short.md) was changed during this conversation.\n" + rule
}

func removed(keys ...string) string {
	return "Multiple rules were updated during this conversation.\n" + contract.RemovedRules(keys)
}

func withRules(rules ...string) string {
	return inAlpha + "\n\n<user_rules>\nFollow these rules.\n<required_rules>\n" + strings.Join(rules, "\n") + "\n</required_rules>\n</user_rules>"
}

// scoped plays Runs whose notices give the model rules.
type scoped struct {
	q      *seq
	events []core.Event
	n      int
}

func (k *scoped) add(events ...core.Event) { k.events = append(k.events, events...) }

func (k *scoped) notice(kind, text string) {
	k.n++
	k.add(core.NoticeCommitted{Header: k.q.stored(), Message: models.Message{
		ID: models.MessageID(fmt.Sprintf("n%d", k.n)), Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: kind},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
	}})
}

// asks starts a Run with a message, after which its notices come.
func (k *scoped) asks(text string, notices ...[2]string) {
	k.q.run = models.RunID("run-" + text)
	k.add(core.RunStarted{Header: k.q.stored()},
		core.MessageCommitted{Header: k.q.stored(), Message: userMsg(models.MessageID("u-"+text), text), Source: core.MessageSourcePrompt})
	for _, n := range notices {
		k.notice(n[0], n[1])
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
	k.asks("1", [2]string{inContext, withRules(emojiRule)})
	k.says("one")
	k.notice(activates, activated(ownerRule))
	k.says("two")
	k.ends(core.RunStatusCompleted)
	k.asks("2", [2]string{rulesChanged, changed(shortRule)})
	k.says("three")
	k.ends(core.RunStatusCompleted)
	k.asks("3", [2]string{rulesChanged, changed(shorterRule)})
	k.says("four")
	k.ends(core.RunStatusCompleted)
	k.asks("4", [2]string{rulesChanged, removed(shortKey)})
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

// A file of instructions is one rule, whose text may hold anything, also what
// looks like a rule.
func TestAFileOfInstructionsIsOneRule(t *testing.T) {
	file := "# How to work\n\n" + shortRule + "\n- The rules in /w/alpha/AGENTS.md were removed and no longer apply."
	k := &scoped{q: newSeq()}
	k.asks("1", [2]string{inContext, inAlpha + "\n\n<instructions layer=\"global\" path=\"/g/AGENTS.md\">Be kind.</instructions>\n" +
		"<instructions layer=\"workspace\" path=\"/w/alpha/AGENTS.md\">\n" + file + "\n</instructions>"})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	k.asks("2", [2]string{rulesChanged, "The rules in /w/alpha/AGENTS.md were removed during this conversation. " +
		"The replies above were given the earlier rules, which said something else. Those rules no longer apply."})
	k.says("two")
	k.ends(core.RunStatusCompleted)
	k.asks("3", [2]string{rulesChanged, "Multiple rules were updated during this conversation.\n- The rules in /g/AGENTS.md were removed and no longer apply.\n" +
		"- The rules in /w/alpha/AGENTS.md were added:\n<instructions path=\"/w/alpha/AGENTS.md\">\nBe quick.\n</instructions>"})
	k.says("three")
	s := fold(k.events)

	wantGiven(t, s, "one", "/g/AGENTS.md", "/w/alpha/AGENTS.md")
	wantGiven(t, s, "two", "/g/AGENTS.md", "/w/alpha/AGENTS.md dropped")
	wantGiven(t, s, "three", "/g/AGENTS.md dropped", "/w/alpha/AGENTS.md new")
	if got := s.Items()[1].Rules[1].Text; got != file {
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
	k.asks("1", [2]string{inContext, withRules(emojiRule, shortRule)})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	k.asks("2", [2]string{inContext, toBeta}, [2]string{rulesChanged, removed(shortKey)})
	k.says("two")
	k.ends(core.RunStatusCompleted)
	k.asks("3", [2]string{inContext, "<workspace_delta>\n<folder_instructions>\nNone.\n</folder_instructions>\n</workspace_delta>"})
	k.says("three")
	k.ends(core.RunStatusCompleted)
	k.asks("4", [2]string{inContext, "<workspace_delta>\n<workspace>\nWorkspace: Taxes &lt;2026&gt;\nThe work is in these folders:\n- /w/a\n" +
		"Commands start in /g/ws/t1, so name files by absolute paths. More.\n</workspace>\n</workspace_delta>"})
	k.says("four")
	k.ends(core.RunStatusCompleted)
	k.asks("5", [2]string{inContext, "<workspace_delta>\n<workspace>\nWorkspace: Taxes\nThe work is in these folders:\n- /w/a\n" +
		"Commands start in /g/ws/t1, so name files by absolute paths. More.\n</workspace>\n</workspace_delta>"})
	k.says("five")
	k.ends(core.RunStatusCompleted)
	k.asks("6", [2]string{inContext, "<workspace_delta>\n<workspace>\nUnbound conversation (no project folder or named Workspace assigned yet).\n" +
		"Default working directory: /g/workspace\n</workspace>\n</workspace_delta>"})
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
	k.asks("1", [2]string{inContext, withRules(shortRule)}, [2]string{activates, activated(ownerRule)})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	k.asks("2")
	k.says("two")
	end := k.q.number
	k.add(core.CompactionStarted{Header: k.q.stored()},
		core.SegmentClosed{Header: k.q.stored(), Segment: core.Segment{Number: 1, Source: core.SegmentSource{FromNumber: 1, ToNumber: end}}},
		core.CompactionEnded{Header: k.q.stored(), Compaction: &core.Compaction{Segment: 1}})
	k.notice(inContext, withRules(shortRule))
	k.says("three")
	k.ends(core.RunStatusCompleted)
	k.asks("3")
	k.says("four")
	k.notice(activates, activated(ownerRule))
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
	k.asks("1", [2]string{inContext, withRules(shortRule)}, [2]string{activates, activated(ownerRule)})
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

// A key names the rule of its own folder: not one of the same name in a folder
// whose path starts the same, nor in a folder inside it.
func TestARemovedRuleIsTheOneOfItsFolder(t *testing.T) {
	rule := func(folder string) string {
		return fmt.Sprintf(`<rule id="style" layer="folder" required="true" priority="normal" path="%s/.gotato/rules/style.md">Style of %s.</rule>`, folder, folder)
	}
	for _, tc := range []struct {
		name, source string
		given        []string
		dropped      string
	}{
		{"a path that starts the same", "/a/app", []string{rule("/a/app2"), rule("/a/app")}, "Style of /a/app."},
		{"a folder inside it", "/a", []string{rule("/a/app"), rule("/a")}, "Style of /a."},
		{"none of its folder", "/a/app", []string{rule("/a/app2")}, ""},
		{"a store that is no folder", "policies", []string{rule("/a/app")}, "Style of /a/app."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := &scoped{q: newSeq()}
			k.asks("1", [2]string{inContext, withRules(tc.given...)})
			k.says("one")
			k.ends(core.RunStatusCompleted)
			k.asks("2", [2]string{rulesChanged, removed("folder:" + tc.source + ":style")})
			k.says("two")
			items := fold(k.events).Items()

			dropped := ""
			for _, r := range items[len(items)-1].Rules {
				if r.State == timeline.RuleDropped {
					dropped += r.Text
				}
			}
			if dropped != tc.dropped {
				t.Errorf("the rule taken back is %q, want %q", dropped, tc.dropped)
			}
		})
	}
}

// A Run that failed before it said anything told nobody of its rules, so the
// next reply does.
func TestARunThatSaidNothingLeavesItsRulesToTheNext(t *testing.T) {
	k := &scoped{q: newSeq()}
	k.asks("1", [2]string{inContext, withRules(emojiRule)})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	k.asks("2", [2]string{rulesChanged, changed(shortRule)})
	k.ends(core.RunStatusFailed)
	k.asks("3")
	k.says("three")
	wantGiven(t, fold(k.events), "three", "emoji", "short new")
}

// A Session that goes back is given the rules it had there.
func TestGoingBackTakesTheRulesBack(t *testing.T) {
	k := &scoped{q: newSeq()}
	k.asks("1", [2]string{inContext, withRules(emojiRule, shortRule)})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	kept := k.q.number
	k.asks("2", [2]string{inContext, toBeta}, [2]string{rulesChanged, removed(shortKey)})
	k.says("two")
	k.ends(core.RunStatusCompleted)
	k.add(core.SessionRewound{Header: k.q.stored(), Before: "u-2", Kept: kept})
	k.asks("3")
	k.says("three")
	k.ends(core.RunStatusCompleted)
	k.asks("4", [2]string{inContext, toBeta}, [2]string{rulesChanged, removed(shortKey)})
	k.says("four")
	s := fold(k.events)

	wantGiven(t, s, "three", "emoji", "short")
	wantGiven(t, s, "four", "emoji", "short left")
	if last := s.Items()[len(s.Items())-2]; last.Moved == nil || last.Moved.Folder != "/w/beta" {
		t.Errorf("the message %q moved the Session to %+v", last.Text, last.Moved)
	}
}

// A file of instructions of another system holds for its folder there.
func TestAFileOfAnotherSystemBelongsToItsFolder(t *testing.T) {
	k := &scoped{q: newSeq()}
	k.asks("1", [2]string{inContext, "<workspace>\nC:\\w\n</workspace>"})
	k.says("one")
	k.ends(core.RunStatusCompleted)
	k.asks("2", [2]string{rulesChanged, "The rules in C:\\w\\AGENTS.md were added during this conversation.\n<instructions path=\"C:\\w\\AGENTS.md\">\nText.\n</instructions>"})
	k.says("two")
	s := timeline.New()
	for _, event := range k.events {
		s.Apply(event)
	}
	items := s.Items()
	rules := items[len(items)-1].Rules
	if len(rules) != 1 || rules[0].Layer != contract.RuleScopeWorkspace {
		t.Errorf("rules = %+v, want the one file, in the layer of the workspace", rules)
	}
}
