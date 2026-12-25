package timeline_test

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// talk builds the Events of a Session that goes back.
type talk struct {
	t      *testing.T
	q      *seq
	events []core.Event
	// before is the number of the last Event before the Run of each prompt.
	before map[string]uint64
}

// run adds a Run that answers a prompt after the Agent reported one step,
// named as the prompt is.
func (k *talk) run(prompt string) {
	k.before[prompt] = k.q.number
	k.q.run = models.RunID("run-" + prompt)
	id := models.ToolCallID("report-" + prompt)
	report := call(k.t, id, contract.ToolUpdateSession, contract.SessionUpdate{Status: prompt, Steps: []contract.Step{{Label: prompt, State: contract.StepDone}}})
	k.events = append(k.events,
		core.RunStarted{Header: k.q.stored()},
		core.MessageCommitted{Header: k.q.stored(), Message: userMsg(models.MessageID("u-"+prompt), prompt), Source: "prompt"},
		core.ReplyEnded{Header: k.q.stored(), Message: replyMsg(models.MessageID("c-"+prompt), "", "", report)},
		core.ToolResultCommitted{Header: k.q.stored(), CallID: id, Status: models.ToolResultStatusOK, Message: resultMsg(models.MessageID("r-"+prompt), id, models.ToolResultStatusOK, "ok", nil)},
		core.TurnStarted{Header: k.q.stored()},
		core.ReplyStarted{Header: k.q.stored(), MessageID: models.MessageID("a-" + prompt)},
		core.TextDelta{Header: k.q.delta(), MessageID: models.MessageID("a-" + prompt), Text: "re: "},
		core.ReplyEnded{Header: k.q.stored(), Message: replyMsg(models.MessageID("a-"+prompt), "re: "+prompt, "thought")},
		core.TurnEnded{Header: k.q.stored(), Usage: models.Usage{TotalTokens: 1}},
		core.RunEnded{Header: k.q.stored(), Status: core.RunStatusCompleted},
	)
}

// back goes back to before a prompt.
func (k *talk) back(prompt string) {
	k.events = append(k.events, core.SessionRewound{Header: k.q.stored(), Before: models.MessageID("u-" + prompt), Kept: k.before[prompt]})
}

// on goes back to the end of the Run of a prompt.
func (k *talk) on(prompt string, end uint64) {
	k.events = append(k.events, core.SessionRewound{Header: k.q.stored(), After: models.MessageID("u-" + prompt), Kept: end})
}

// prompts are the texts of the person's messages a State shows.
func prompts(s *timeline.State) []string { return asked(s.Items()) }

// asked are the texts of the person's messages among items.
func asked(items []*timeline.Item) []string {
	var out []string
	for _, item := range items {
		if item.Kind == timeline.ItemUser {
			out = append(out, item.Text)
		}
	}
	return out
}

// A Session that went back shows the messages, the replies and the steps that
// lead to where it stands, also when it went back into a part it had left
// behind, and a replay without the deltas shows the same. What it used still
// counts.
func TestAStateGoesBackWithItsSession(t *testing.T) {
	for _, tc := range []struct {
		name string
		play func(*talk)
		want []string
		runs uint64
	}{
		{"to the first message", func(k *talk) { k.run("a"); k.run("b"); k.back("a") }, nil, 2},
		{"once", func(k *talk) { k.run("a"); k.run("b"); k.back("b"); k.run("c") }, []string{"a", "c"}, 3},
		{"not yet sent", func(k *talk) { k.run("a"); k.run("b"); k.back("b") }, []string{"a"}, 2},
		{"twice", func(k *talk) {
			k.run("a")
			k.run("b")
			k.back("b")
			k.run("c")
			k.back("a")
			k.run("d")
		}, []string{"d"}, 4},
		{"into a part left behind", func(k *talk) {
			k.run("a")
			k.run("b")
			k.run("c")
			k.back("b")
			k.run("d")
			k.back("c")
			k.run("e")
		}, []string{"a", "b", "e"}, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := &talk{t: t, q: newSeq(), before: map[string]uint64{}}
			tc.play(k)
			stored := slices.DeleteFunc(slices.Clone(k.events), func(e core.Event) bool { return e.Class() == core.EventClassDelta })
			for name, s := range map[string]*timeline.State{"live": fold(k.events), "replay": fold(stored)} {
				if got := prompts(s); !slices.Equal(got, tc.want) {
					t.Errorf("%s: the State shows %q, want %q", name, got, tc.want)
				}
				if got := len(s.Items()); got != 3*len(tc.want) {
					t.Errorf("%s: the State shows %d items, want a message, a thought and a reply of each of %d Runs", name, got, len(tc.want))
				}
				last := ""
				if len(tc.want) > 0 {
					last = tc.want[len(tc.want)-1]
				}
				if got := s.Semantic().Status; got != last {
					t.Errorf("%s: the status is %q, want %q", name, got, last)
				}
				if got := timeline.Sum(s.Requests()).TotalTokens; got != tc.runs {
					t.Errorf("%s: the usage counts %d Runs, want all %d", name, got, tc.runs)
				}
			}
		})
	}
}

// The first message of a Run says it started the Run, and one the Run took
// while it went does not.
func TestAMessageSaysWhetherItStartedItsRun(t *testing.T) {
	q := newSeq()
	say := func(id models.MessageID, source core.MessageSource) core.Event {
		return core.MessageCommitted{Header: q.stored(), Message: userMsg(id, string(id)), Source: source}
	}
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()}, say("a", "prompt"), say("b", "steer"),
		core.RunEnded{Header: q.stored(), Status: core.RunStatusCompleted},
		core.RunStarted{Header: q.stored()}, say("c", "steer"), say("d", "steer"),
	})
	want := map[models.MessageID]bool{"a": true, "b": false, "c": true, "d": false}
	for _, item := range s.Items() {
		if item.Kind != timeline.ItemUser {
			continue
		}
		if starts, ok := want[item.Message]; !ok || item.StartsRun != starts {
			t.Errorf("message %q started its Run: %v, want %v", item.Message, item.StartsRun, starts)
		}
		delete(want, item.Message)
	}
	if len(want) > 0 {
		t.Errorf("the State does not show %v", want)
	}
}

// A State knows the messages sent in one another's place, and shows the
// conversation as it last stood with one of them, with the Agent's steps of
// then. A part that was left can be gone on with.
func TestAStateShowsThePartsThatWereLeft(t *testing.T) {
	k := &talk{t: t, q: newSeq(), before: map[string]uint64{}}
	k.run("a")
	k.run("b")
	k.run("c")
	left := k.q.number
	k.back("b")
	k.run("d")
	check := func(when string, s *timeline.State, id string, want []string, last models.MessageID) {
		t.Helper()
		branch, other := s.BranchOf(models.MessageID("u-" + id))
		if got := asked(branch.Items); other != (want != nil) || !slices.Equal(got, want) || branch.Last != last {
			t.Errorf("%s: the branch of %s shows %q and ends with %q, want %q and %q", when, id, got, branch.Last, want, last)
		}
		if other && len(branch.Items) != 3*len(want) {
			t.Errorf("%s: the branch of %s has %d items", when, id, len(branch.Items))
		}
		if other && "u-"+branch.Semantic.Status != string(last) {
			t.Errorf("%s: the branch of %s has the status %q", when, id, branch.Semantic.Status)
		}
	}
	s := fold(k.events)
	check("once", s, "b", []string{"a", "b", "c"}, "u-c")
	check("once", s, "d", nil, "")
	check("once", s, "a", nil, "")
	check("once", s, "none", nil, "")
	if got := asked(s.Versions(s.Items()[3])); !slices.Equal(got, []string{"b", "d"}) {
		t.Errorf("the versions of d are %q", got)
	}
	if got := asked(s.Versions(s.Items()[0])); !slices.Equal(got, []string{"a"}) {
		t.Errorf("the versions of a are %q", got)
	}

	k.on("c", left)
	k.run("e")
	s = fold(k.events)
	if got := prompts(s); !slices.Equal(got, []string{"a", "b", "c", "e"}) {
		t.Errorf("on from c the State shows %q", got)
	}
	check("on from c", s, "d", []string{"a", "d"}, "u-d")
	check("on from c", s, "b", nil, "")
}
