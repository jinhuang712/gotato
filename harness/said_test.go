package harness

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/experimental"
	"github.com/jinhuang712/gotato/harness/proposals"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// firstSaid is the message that the first Run of the Session was started with.
func (r *rig) firstSaid(id string) wording.Said {
	r.t.Helper()
	var first *models.Message
	testkit.Eventually(r.t, "the first message", func() bool {
		for _, event := range r.storedOf(id) {
			if e, ok := event.(core.MessageCommitted); ok {
				first = &e.Message
				return true
			}
		}
		return false
	})
	return wording.Read(*first)
}

// A Session that another one or a schedule started is named after its task, and
// its first message says who gave the task: the rules of being spawned, which its
// model reads before the task, are neither.
func TestASpawnedSessionIsNamedAfterItsTask(t *testing.T) {
	t.Parallel()
	clk := &fakeClock{cur: time.Date(2026, 6, 15, 8, 50, 0, 0, time.UTC)}
	r, model := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		if strings.Contains(testkit.UserText(req), "setup") && len(testkit.ToolResults(req)) == 0 {
			return testkit.ToolCalls(spawnOf(t, "later", contract.SpawnArgs{Prompt: "ping the site", After: "10m", Mode: contract.SpawnModeDetach}),
				spawnOf(t, "now", contract.SpawnArgs{Prompt: "count the files", Mode: contract.SpawnModeDetach})), nil
		}
		return testkit.Text("ok"), nil
	}, nil)
	r.h.setClock(clk.now)
	parent := r.create(t.TempDir())
	r.completes(parent.ID, contract.Prompt{Text: "setup"}, 1)
	clk.set(clk.now().Add(11 * time.Minute))
	r.h.sched.poke()
	testkit.Eventually(t, "both Sessions", func() bool { return len(r.listAll().Sessions) == 3 })

	started, _ := r.findToolResult(parent.ID, "later")
	want := map[string]contract.Sender{
		"count the files": {Kind: contract.SenderCaller, ID: parent.ID},
		"ping the site":   {Kind: contract.SenderSchedule, ID: started.Metadata[contract.MetaScheduleID], Expr: "10m"},
	}
	for _, info := range r.listAll().Sessions {
		if info.ID == parent.ID {
			continue
		}
		said := r.firstSaid(info.ID)
		if from, ok := want[said.Words]; !ok || said.From == nil || *said.From != from {
			t.Errorf("a Session was started with %q from %+v, want one of %+v", said.Words, said.From, want)
		}
		if title := r.session(info.ID).Title; title != said.Words {
			t.Errorf("the Session of %q is titled %q", said.Words, title)
		}
		delete(want, said.Words)
	}
	for _, req := range model.Requests() {
		if text := testkit.UserText(req); strings.Contains(text, "ping the site") && !strings.Contains(text, "[scheduled_run schedule="+started.Metadata[contract.MetaScheduleID]) {
			t.Errorf("the model read %q, want the schedule named", text)
		}
	}
}

// Only the person invokes /remember. Another Session that writes it sends words.
func TestOnlyThePersonInvokesRemember(t *testing.T) {
	t.Parallel()
	model, rules := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two")), t.TempDir()
	r := newRig(t, model, func(cfg *testConfig) {
		cfg.Proposals, cfg.Experimental = proposals.New(t.TempDir(), rules), experimental.New(rules)
	})
	if code := r.do(http.MethodPost, contract.RouteExperimental, contract.SetExperimental{Remember: new(true)}, nil); code != http.StatusOK {
		t.Fatalf("turn remember on = %d", code)
	}
	id := r.create(t.TempDir()).ID
	const words, told = "/remember be brief", "<remember_instructions>"
	r.completes(id, contract.Prompt{Text: words}, 1)
	if text := lastUserText(model.Requests()[0]); r.lastSaid(id, model).Words != words || !strings.HasPrefix(text, words+"\n\n"+told+"\n") {
		t.Errorf("the model read %q, want what to do after the person's words", text)
	}
	from := contract.Sender{Kind: contract.SenderAgent, ID: "peer", Expect: contract.SendExpectNotifyOnly}
	if _, err := r.h.sayFromAgent(t.Context(), id, from, host.MessageKindSteer, words); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "its Run", func() bool { return r.runsEnded(id, core.RunStatusCompleted) == 2 })
	if said := r.lastSaid(id, model); said.Words != words || said.From == nil || strings.Contains(lastUserText(model.Requests()[1]), told) {
		t.Errorf("the model read %q of %+v, want the words alone", lastUserText(model.Requests()[1]), said.From)
	}
}

// A message of files alone says their marks, as a prompt and into a Run.
func TestAMessageOfFilesAloneSaysTheirMarks(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("one"), testkit.Text("two"))
	defer release()
	r := newRig(t, model, keepsFiles)
	id, at := r.create(t.TempDir()).ID, notes(t, "a.txt", "b.txt")
	if status, code := r.prompt(id, contract.Prompt{Attachments: asFile("File #1", at[0])}); status != http.StatusAccepted {
		t.Fatalf("the prompt = %d %s", status, code)
	}
	var sent contract.Sent
	m := contract.Message{Kind: contract.MessageFollowUp, Text: " \n", Attachments: asFile("File #1", at[1])}
	if status := r.do(http.MethodPost, path(contract.RouteMessages, id), m, &sent); status != http.StatusAccepted || !sent.Queued {
		t.Fatalf("the message = %d %+v", status, sent)
	}
	if first, second := r.firstSaid(id).Words, r.waited(id, sent.MessageID).Words; first != "[File #1]" || second != "[File #2]" {
		t.Errorf("the messages say %q and %q, want the mark of each file", first, second)
	}
	release()
	testkit.Eventually(t, "the Run to end", func() bool { return r.runsEnded(id, core.RunStatusCompleted) == 1 })
}

// A fork knows its history by Segments alone, each of which joined messages, and
// gives no label of theirs again.
func TestTheFilesOfASegmentKeepTheirLabels(t *testing.T) {
	t.Parallel()
	want := []contract.Attachment{{Label: "Image #1", Path: "/a", Note: "x"}, {Label: "Image #2", Path: "/b", Note: "x"}}
	var joined models.Message
	for _, said := range []wording.Said{{Words: "one", Files: want[:1]}, {Words: "two", Files: want[1:]}, {Words: "three"}} {
		text, metadata := said.Written("", "")
		joined.Parts = append(joined.Parts, models.ContentPart{Kind: models.ContentKindText, Text: text, Metadata: metadata})
	}
	closed := core.SegmentClosed{Segment: core.Segment{Messages: []models.Message{joined}}}
	if files := filesIn([]core.Event{closed}); !reflect.DeepEqual(files, want) {
		t.Errorf("the files are %+v, want %+v", files, want)
	}
}
