package core

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// retryThenReply is a Model whose stream reports one retry to the Session,
// after it sent before, and then sends its reply.
type retryThenReply struct{ before string }

func (m retryThenReply) Config() models.ModelConfig { return models.ModelConfig{} }

func (m retryThenReply) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	var events []models.ModelEvent
	if m.before != "" {
		events = append(events, models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: m.before})
	}
	return &retryStream{retryAt: len(events), events: append(events, finalScript("done")...)}, nil
}

// retryStream reports a retry before the event at retryAt, once.
type retryStream struct {
	events   []models.ModelEvent
	retryAt  int
	next     int
	reported bool
}

func (s *retryStream) Recv(ctx context.Context) (models.ModelEvent, error) {
	if s.next == s.retryAt && !s.reported {
		s.reported = true
		models.ReportModelRetry(ctx, models.ModelRetry{Attempt: 1, Error: "the stream was cut off"})
	}
	if s.next >= len(s.events) {
		return models.ModelEvent{}, io.EOF
	}
	event := s.events[s.next]
	s.next++
	return event, nil
}

func (s *retryStream) Close() error { return nil }

// A model_retried that the Journal refuses fails the Run, as the write of any
// step does: the Run does not go on to complete over a Record that lacks the
// Events of the retry, whether the Journal stops at its first failure or not.
func TestAModelRetryWhoseWriteFailsFailsTheRun(t *testing.T) {
	t.Parallel()
	for name, before := range map[string]string{"before any output": "", "after some output": "partial"} {
		t.Run(name, func(t *testing.T) {
			journal := &journalTranscript{failAt: EventKindModelRetried, failErr: errors.New("journal down")}
			session, err := NewSession(context.Background(), WithModel(retryThenReply{before: before}), WithTranscript(journal))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(context.Background()) }()
			result, err := session.Prompt(context.Background(), models.UserMessage("go"))
			if err == nil || result.Error == nil || result.Error.Code != models.CodeStoreFailure {
				t.Fatalf("result = %+v, err = %v; want %s", result, err, models.CodeStoreFailure)
			}
			if result.Status != RunStatusFailed {
				t.Fatalf("status = %s, want %s", result.Status, RunStatusFailed)
			}
		})
	}
}
