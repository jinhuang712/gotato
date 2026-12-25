package host_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// rewindRig is one Session of an Agent that calls a tool once for each prompt
// and then answers it.
type rewindRig struct {
	t      *testing.T
	runner *host.Runner
	st     store.Store
	model  *testkit.FuncModel
	id     string
}

func newRewindRig(t *testing.T, mutate func(*host.Config)) *rewindRig {
	t.Helper()
	return newRewindRigWith(t, mutate, testkit.NewFakeTool("look", "a result"))
}

func newRewindRigWith(t *testing.T, mutate func(*host.Config), look models.Tool) *rewindRig {
	t.Helper()
	model := testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		last := request.Messages[len(request.Messages)-1]
		if last.Role == models.RoleToolResult {
			return testkit.Text("answered"), nil
		}
		return testkit.ToolCalls(models.ToolCall{ID: models.ToolCallID("call-" + models.TextOf(last)), ToolID: "look", Arguments: []byte(`{}`)}), nil
	})
	rig := &rewindRig{t: t, model: model}
	rig.runner, rig.st = newRunnerWith(t, mutate, profile.AgentProfile{Name: "looker", Model: model, Tools: []models.Tool{look}})
	return rig
}

// say runs each prompt in turn.
func (r *rewindRig) say(prompts ...string) {
	r.t.Helper()
	for _, prompt := range prompts {
		r.id = runOn(r.t, r.runner, r.id, prompt).SessionID
	}
}

// compact closes everything but the last tool result and reply.
func (r *rewindRig) compact() {
	r.t.Helper()
	if result, err := r.runner.Compact(context.Background(), r.id, compaction.CompactConfig{KeepMessages: 2}); err != nil || !result.Replaced {
		r.t.Fatalf("compact = %+v, %v", result, err)
	}
}

// message is the ID of the last user Message with a text, in the whole log.
func (r *rewindRig) message(text string) models.MessageID {
	r.t.Helper()
	events, err := r.runner.Events(context.Background(), r.id)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, event := range slices.Backward(events) {
		if e, ok := event.(core.MessageCommitted); ok && models.TextOf(e.Message) == text {
			return e.Message.ID
		}
	}
	r.t.Fatalf("no message %q", text)
	return ""
}

// back goes back to before the user Message with a text.
func (r *rewindRig) back(text string) {
	r.t.Helper()
	r.backTo(r.message(text))
}

// backTo goes back to before a user Message, without the notices of a kind.
func (r *rewindRig) backTo(before models.MessageID, drop ...string) {
	r.t.Helper()
	if _, err := r.runner.Rewind(context.Background(), host.RewindRequest{SessionID: r.id, Before: before, DropNotices: drop}); err != nil {
		r.t.Fatalf("rewind to %q: %v", before, err)
	}
}

// backAfter goes back to the end of the Run of the user Message with a text.
func (r *rewindRig) backAfter(text string) {
	r.t.Helper()
	after := r.message(text)
	if rewound, err := r.runner.Rewind(context.Background(), host.RewindRequest{SessionID: r.id, After: after}); err != nil || rewound.After != after {
		r.t.Fatalf("rewind to after %q = %+v, %v", text, rewound, err)
	}
}

// waiting are the texts of the notices that wait in the Record.
func (r *rewindRig) waiting() []string {
	r.t.Helper()
	var out []string
	for _, pending := range viewOf(r.t, r.st, r.id).PendingNotices() {
		out = append(out, models.TextOf(pending.Message))
	}
	return out
}

// firstRequests are the Messages of the first request of each Run whose
// prompt was text, without the ID of the prompt itself, which is new each time.
func (r *rewindRig) firstRequests(text string) []string {
	r.t.Helper()
	var out []string
	for _, request := range r.model.Requests() {
		last := len(request.Messages) - 1
		if request.Messages[last].Role != models.RoleUser || models.TextOf(request.Messages[last]) != text {
			continue
		}
		request.Messages[last].ID = ""
		data, err := json.Marshal(request.Messages)
		if err != nil {
			r.t.Fatal(err)
		}
		out = append(out, string(data))
	}
	return out
}

// userTexts are the texts of the user Messages among messages.
func userTexts(messages []models.Message) []string {
	var out []string
	for _, message := range messages {
		if message.Role == models.RoleUser {
			out = append(out, models.TextOf(message))
		}
	}
	return out
}

// Going back before a Message sends the model what it was sent then, also when
// compactions have closed the Message since, from the copy in memory and from
// the store alike. The Session keeps its ID, its usage and its count of Runs.
func TestRewindSendsWhatTheModelWasSentThen(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*host.Config){"warm": nil, "loaded": noWarm} {
		t.Run(name, func(t *testing.T) {
			rig := newRewindRig(t, mutate)
			rig.say("one", "two", "three")
			rig.compact()
			rig.say("four", "five", "six")
			rig.compact()
			rig.say("seven")
			usage := viewOf(t, rig.st, rig.id).Usage()

			rig.back("five")
			rig.say("five")

			sent := rig.firstRequests("five")
			if len(sent) != 2 || sent[0] != sent[1] {
				t.Fatalf("the model was sent\n%s\nand after going back\n%s", sent[0], sent[len(sent)-1])
			}
			rec := viewOf(t, rig.st, rig.id)
			if runs := rec.Info().Runs; runs != 8 {
				t.Errorf("the Session counts %d Runs, want all 8", runs)
			}
			if got := rec.Usage(); got.TotalTokens < usage.TotalTokens {
				t.Errorf("usage = %+v, less than the %+v paid before", got, usage)
			}
			loaded, err := store.Open(context.Background(), rig.st.Records, rig.id)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := texts(loaded.Messages()), texts(rec.Messages()); !equal(got, want) {
				t.Errorf("a load from the last Checkpoint reads %q, the whole log %q", got, want)
			}
		})
	}
}

// A Segment closed after going back reads back the history that led to it, and
// none of what was left behind, also when the Session went back into a part it
// had left behind before.
func TestASegmentReadsBackNothingThatWasLeftBehind(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		play func(*rewindRig)
		want []string
	}{
		{"once", func(r *rewindRig) {
			r.say("one", "two", "three")
			r.back("two")
			r.say("two again", "last")
		}, []string{"one", "two again", "last"}},
		{"twice", func(r *rewindRig) {
			r.say("one", "two", "three")
			r.back("three")
			r.say("three again")
			r.back("two")
			r.say("two again", "last")
		}, []string{"one", "two again", "last"}},
		{"into a part left behind", func(r *rewindRig) {
			r.say("one", "two", "three")
			r.back("two")
			r.say("two again")
			r.back("three")
			r.say("three again", "last")
		}, []string{"one", "two", "three again", "last"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newRewindRig(t, nil)
			tc.play(rig)
			rig.compact()
			rec := viewOf(t, rig.st, rig.id)
			messages, complete, err := compaction.OriginalsOf(rec, rig.st.Records).Segment(context.Background(), 1)
			if err != nil || !complete {
				t.Fatalf("read segment 1: complete %v, %v", complete, err)
			}
			if got := userTexts(messages); !slices.Equal(got, tc.want) {
				t.Errorf("segment 1 reads back %q, want %q", got, tc.want)
			}
		})
	}
}

// A compaction after going back past another numbers its Segment anew, so the
// Segment left behind is never taken for it, from the copy in memory and from
// the store alike.
func TestACompactionAfterARewindNumbersItsSegmentAnew(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*host.Config){"warm": nil, "loaded": noWarm} {
		t.Run(name, func(t *testing.T) {
			rig := newRewindRig(t, mutate)
			rig.say("one", "two")
			rig.compact()
			rig.say("three", "four")
			rig.compact()
			rig.say("five")
			rig.back("three")
			rig.say("three again", "four again")
			rig.compact()

			var numbers []int
			events, err := rig.runner.Events(context.Background(), rig.id)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range events {
				if e, ok := event.(core.SegmentClosed); ok {
					numbers = append(numbers, e.Segment.Number)
				}
			}
			if !slices.Equal(numbers, []int{1, 2, 3}) {
				t.Errorf("the Segments are numbered %v, want 1, 2 and 3", numbers)
			}
			loaded, err := store.Open(context.Background(), rig.st.Records, rig.id)
			if err != nil {
				t.Fatal(err)
			}
			held := strings.Join(texts(loaded.Messages()), "\n")
			if !strings.Contains(held, "three again") || strings.Contains(held, "three\n") || strings.Contains(held, "five") {
				t.Errorf("the Context after the compaction holds\n%s", held)
			}
		})
	}
}

// A large result read back by its ref is the one of the history as it stands,
// and not a later one of a part left behind whose call had the same ID.
func TestALargeResultReadsBackFromTheHistoryAsItStands(t *testing.T) {
	t.Parallel()
	calls := 0
	look, err := models.NewFuncTool("look", "looks", func(context.Context, struct{}) (string, error) {
		calls++
		return fmt.Sprintf("look %d%s", calls, strings.Repeat(" more", compaction.DefaultPageBytes)), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rig := newRewindRigWith(t, nil, look)
	rig.say("one", "two", "three")
	three := rig.message("three")
	rig.back("two")
	rig.say("two")
	rig.backTo(three)
	rig.say("three again")
	rig.compact()
	message, err := compaction.OriginalsOf(viewOf(t, rig.st, rig.id), rig.st.Records).Ref(context.Background(), ref.Result("call-two"))
	if err != nil {
		t.Fatal(err)
	}
	if got := models.TextOf(message); !strings.HasPrefix(got, "look 2 ") {
		t.Errorf("the result of call-two starts with %.10q, want the second look", got)
	}
}

// A notice that waited for the Run left behind waits again, and one queued
// since, which no Run took, is dropped, as is one of a kind the caller names.
func TestRewindKeepsTheNoticesOfThatTime(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, nil)
	ctx := context.Background()
	notice := func(kind, text string) {
		t.Helper()
		if _, err := rig.runner.Notice(ctx, host.NoticeRequest{SessionID: rig.id, Kind: kind, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	rig.say("one")
	notice("news", "known then")
	notice("weather", "written anew")
	rig.say("two")
	notice("news", "queued since")

	rig.backTo(rig.message("two"), "weather")
	if waiting := rig.waiting(); !slices.Equal(waiting, []string{"known then"}) {
		t.Fatalf("notices waiting = %q, want the one of that time", waiting)
	}
	events, err := rig.runner.Events(ctx, rig.id)
	if err != nil {
		t.Fatal(err)
	}
	dropped := 0
	for _, event := range events {
		if e, ok := event.(core.MessageDropped); ok && e.Why == "rewound" {
			dropped++
		}
	}
	if dropped != 1 {
		t.Errorf("%d notices say they were dropped, want 1", dropped)
	}
	rig.say("two again")
	told := strings.Join(texts(viewOf(t, rig.st, rig.id).Messages()), "\n")
	if strings.Count(told, "known then") != 1 || strings.Contains(told, "queued since") || strings.Contains(told, "written anew") {
		t.Errorf("the model was told\n%s", told)
	}
}

// Only a Message that started a Run can be gone back to, and a refusal changes
// nothing.
func TestRewindRefusesAMessageThatStartedNoRun(t *testing.T) {
	t.Parallel()
	st := testkit.MemStore()
	model := newStagedModel(false, "first reply", "second reply")
	runner := messageRunner(t, st, "a", "", model)
	created, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	id := created.ID
	done := startRun(t, runner, id, "prompt")
	waitCall(t, model, 0)
	sent, err := runner.Send(context.Background(), host.MessageRequest{SessionID: id, Text: "steer"})
	if err != nil {
		t.Fatal(err)
	}
	close(model.release[0])
	waitCall(t, model, 1)
	close(model.release[1])
	settled(t, done)

	before := viewOf(t, st, id)
	for _, message := range []models.MessageID{models.MessageID(sent.MessageID), "no-such-message", ""} {
		if _, err := runner.Rewind(context.Background(), host.RewindRequest{SessionID: id, Before: message}); !models.IsCode(err, models.CodeInvalidArgument) {
			t.Errorf("rewind to %q = %v, want invalid_argument", message, err)
		}
	}
	if got, want := texts(viewOf(t, st, id).Messages()), texts(before.Messages()); !equal(got, want) {
		t.Errorf("the history after the refusals = %q, want %q", got, want)
	}
	if slices.Contains(storedKinds(t, st, id), core.EventKindSessionRewound) {
		t.Error("a refused call wrote a session_rewound Event")
	}
	if err := runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Rewind(context.Background(), host.RewindRequest{SessionID: id, Before: "x"}); !models.IsCode(err, host.CodeDraining) {
		t.Errorf("rewind on a draining Runner = %v", err)
	}
}

// A Session that went back goes on from the end of the part it left: the model
// is sent what it would have been sent there, also when that part was
// compacted, with the notice that waited. The part it leaves now can be gone
// on with in the same way.
func TestRewindGoesOnFromTheEndOfAPartLeftBehind(t *testing.T) {
	t.Parallel()
	for _, compacted := range []bool{false, true} {
		t.Run(fmt.Sprint("compacted ", compacted), func(t *testing.T) {
			rig := newRewindRig(t, nil)
			rig.say("a", "b", "c")
			if compacted {
				rig.compact()
			}
			if _, err := rig.runner.Notice(context.Background(), host.NoticeRequest{SessionID: rig.id, Kind: "told", Text: "waits after c"}); err != nil {
				t.Fatal(err)
			}
			want := contextOf(t, rig)
			rig.back("b")
			if got := rig.waiting(); len(got) != 0 {
				t.Fatalf("before b these notices wait: %q", got)
			}
			rig.say("d")
			other := contextOf(t, rig)
			rig.backAfter("c")
			if got := contextOf(t, rig); got != want {
				t.Errorf("after c the model is sent\n%s\nwant\n%s", got, want)
			}
			if got := rig.waiting(); !slices.Equal(got, []string{"waits after c"}) {
				t.Errorf("after c these notices wait: %q", got)
			}
			rig.backAfter("d")
			if got := contextOf(t, rig); got != other {
				t.Errorf("after d the model is sent\n%s\nwant\n%s", got, other)
			}
		})
	}
}

// contextOf is what the Session's Record holds for the model.
func contextOf(t *testing.T, rig *rewindRig) string {
	t.Helper()
	report, err := rig.runner.Inspect(context.Background(), rig.id, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(report.Request.Messages)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A Rewind takes one point: before a Message or after one.
func TestRewindRefusesTwoPoints(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, nil)
	rig.say("a", "b")
	_, err := rig.runner.Rewind(context.Background(), host.RewindRequest{SessionID: rig.id, Before: rig.message("b"), After: rig.message("a")})
	if !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("Rewind = %v, want invalid_argument", err)
	}
}

// A Rewind that names no Message is refused before the Session is taken.
func TestRewindRefusesNoPoint(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, nil)
	rig.say("a")
	_, err := rig.runner.Rewind(context.Background(), host.RewindRequest{SessionID: rig.id})
	if !models.IsCode(err, models.CodeInvalidArgument) || !strings.Contains(err.Error(), "one of Before and After") {
		t.Errorf("Rewind = %v, want invalid_argument that names both fields", err)
	}
}
