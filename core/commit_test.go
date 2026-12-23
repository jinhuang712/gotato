package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// Every message that may wait is refused in the same way when its caller has
// already given up: nothing is queued, and nothing is written.
func TestAnEndedContextQueuesNothing(t *testing.T) {
	t.Parallel()
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	for name, send := range map[string]func(*Session) error{
		"steer":     func(s *Session) error { return s.Steer(ended, models.UserMessage("late")) },
		"follow-up": func(s *Session) error { return s.FollowUp(ended, models.UserMessage("late")) },
		"notice":    func(s *Session) error { _, err := s.Notice(ended, "weather", "late"); return err },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			journal := &journalTranscript{}
			session, err := NewSession(context.Background(), WithModel(&testModel{}), WithTranscript(journal))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(context.Background()) }()
			if err := send(session); !models.IsCode(err, models.CodeCanceled) || !models.NotRun(err) {
				t.Fatalf("err = %v, want canceled, NotRun", err)
			}
			if kinds := journal.kinds(); len(kinds) != 0 {
				t.Fatalf("stored %v, want nothing", kinds)
			}
		})
	}
}

// refusingTranscript refuses every Cut-off reply.
type refusingTranscript struct{ recordingTranscript }

func (t *refusingTranscript) Append(message models.Message) error {
	if message.StopReason == models.StopReasonCutOff {
		return errors.New("no room")
	}
	return t.recordingTranscript.Append(message)
}

// An Interrupt keeps the text the reply had sent. When the Transcript refuses
// it, the Run fails: it does not go on as if the reply had never been there.
func TestAnInterruptWhoseCutOffReplyIsLostFailsTheRun(t *testing.T) {
	t.Parallel()
	reached := make(chan struct{})
	model := &breakingModel{first: &breakingStream{
		events:  []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "the first half"}},
		reached: reached,
	}}
	session, err := NewSession(context.Background(), WithModel(model), WithTranscript(&refusingTranscript{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	done := goPrompt(context.Background(), session, "go")
	select {
	case <-reached:
	case <-time.After(time.Second):
		t.Fatal("the reply never began")
	}
	if err := session.Interrupt(context.Background(), models.UserMessage("stop that")); err != nil {
		t.Fatal(err)
	}
	if response := awaitRun(t, done); response.result.Status != RunStatusFailed || !models.IsCode(response.err, models.CodeInternalInvariant) {
		t.Fatalf("status = %s, err = %v; want a failed Run", response.result.Status, response.err)
	}
}
