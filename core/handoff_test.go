package core

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A Run a host starts with a message that waited commits it with the source it
// was queued under, an Interrupt as a Steer, and a Prompt stays a prompt.
func TestRunNextCommitsTheQueuedSource(t *testing.T) {
	t.Parallel()
	waits := &inbox{}
	s, err := NewSession(context.Background(), WithModel(&recordingModel{scripts: [][]models.ModelEvent{finalScript("a"), finalScript("b"), finalScript("c"), finalScript("d")}}), withInbox(waits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	seen := recordAll(t, s)
	if _, err := s.Prompt(context.Background(), models.UserMessage("p")); err != nil {
		t.Fatal(err)
	}
	for _, source := range []MessageSource{MessageSourceSteer, MessageSourceFollowUp, MessageSourceInterrupt} {
		waits.items = []control{newControl(models.UserMessage(string(source)), source)}
		s.fillInbox(nil)
		if _, err := s.runNext(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]MessageSource{}
	for _, event := range seen.events() {
		if e, ok := event.(MessageCommitted); ok && e.Message.Role == models.RoleUser {
			got[models.TextOf(e.Message)] = e.Source
		}
	}
	want := map[string]MessageSource{"p": MessageSourcePrompt, "steer": MessageSourceSteer, "follow_up": MessageSourceFollowUp, "interrupt": MessageSourceSteer}
	for text, source := range want {
		if got[text] != source {
			t.Errorf("%q was committed as %q, want %q", text, got[text], source)
		}
	}
}

// A message that waited and starts a Run is reported once more and no oftener:
// committed, or dropped when the Run never took it.
func TestTheMessageThatStartsARunIsReportedOnce(t *testing.T) {
	t.Parallel()
	refused := errors.New("refused")
	// The second Turn starts with a Context that a compaction has taken the message out of.
	compacts := preparerFunc(func(_ context.Context, p PendingTurn) (TurnPrepared, error) {
		held, ok := p.Transcript.(*editableTranscript)
		if ok && p.Turn > 1 {
			held.messages = append([]models.Message{models.UserMessage("SEGMENT")}, held.messages[len(held.messages)-2:]...)
		}
		return TurnPrepared{Changed: p.Turn > 1}, nil
	})
	for _, c := range []struct {
		name    string
		options []SessionOption
		before  func(cancel context.CancelFunc)
		want    []EventKind
	}{
		{"the Run compacts and then fails", []SessionOption{WithTools(&scriptedTool{}), WithExtension(compacts)}, nil, []EventKind{EventKindMessageCommitted}},
		{"the Run fails before it takes it", []SessionOption{withRunStart(func(models.RunID) { panic("refused") })}, nil, []EventKind{EventKindMessageDropped}},
		{"no Run begins", nil, func(cancel context.CancelFunc) { cancel() }, []EventKind{EventKindMessageDropped}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			waits := &inbox{}
			options := append([]SessionOption{WithModel(&callModel{steps: []any{toolCallScript(), refused}}), WithTranscript(&editableTranscript{}), withInbox(waits)}, c.options...)
			s, err := NewSession(context.Background(), options...)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close(context.Background()) }()
			waiting := newControl(models.UserMessage("go on"), MessageSourceFollowUp)
			waiting.message.ID, waiting.number = "waiting", 1
			waits.items = []control{waiting}
			s.fillInbox(nil)
			seen := recordAll(t, s)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if c.before != nil {
				c.before(cancel)
			}
			if _, err := s.runNext(ctx); err == nil {
				t.Fatal("the Run did not fail")
			}
			var got []EventKind
			for _, event := range seen.events() {
				switch e := event.(type) {
				case MessageCommitted:
					if e.Message.ID == "waiting" {
						got = append(got, e.Kind())
					}
				case MessageDropped:
					if e.MessageID == "waiting" && e.Why == DropWhyRunFailed {
						got = append(got, e.Kind())
					}
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("reported as %v, want %v", got, c.want)
			}
		})
	}
}
