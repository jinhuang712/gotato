package gotato

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// breakingStream plays its events, then fails with err, or, when err is nil,
// waits for its context to end after signalling reached.
type breakingStream struct {
	mu      sync.Mutex
	events  []models.ModelEvent
	err     error
	reached chan struct{}
}

func (s *breakingStream) Recv(ctx context.Context) (models.ModelEvent, error) {
	s.mu.Lock()
	if len(s.events) > 0 {
		event := s.events[0]
		s.events = s.events[1:]
		s.mu.Unlock()
		return event, nil
	}
	s.mu.Unlock()
	if s.err != nil {
		return models.ModelEvent{}, s.err
	}
	if s.reached != nil {
		close(s.reached)
		s.reached = nil
	}
	<-ctx.Done()
	return models.ModelEvent{}, ctx.Err()
}

func (s *breakingStream) Close() error { return nil }

// breakingModel answers its first call with a stream that breaks, and every
// later call with "again", recording each request.
type breakingModel struct {
	mu       sync.Mutex
	first    *breakingStream
	requests []models.ModelRequest
}

func (m *breakingModel) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests = append(m.requests, request)
	if len(m.requests) == 1 {
		return m.first, nil
	}
	return &testStream{events: []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "again"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}, nil
}

// Config states nothing: no window, no retention, no sampling.
func (m *breakingModel) Config() models.ModelConfig { return models.ModelConfig{} }

func (m *breakingModel) request(i int) models.ModelRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requests[i]
}

func TestCutOffReplyIsCommittedWhenTheStreamBreaks(t *testing.T) {
	streamed := []models.ModelEvent{
		{Kind: models.ModelEventKindTextDelta, Text: "hel"},
		{Kind: models.ModelEventKindReasoningDelta, Text: "thinking"},
		{Kind: models.ModelEventKindTextDelta, Text: "lo"},
		{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "call-1", ToolID: "demo.echo", Arguments: []byte(`{}`)}},
	}
	for _, tc := range []struct {
		name   string
		stream func() *breakingStream
		limits *CoreLimits
		cancel bool
		status RunStatus
		code   models.ErrorCode
	}{
		{name: "provider error", stream: func() *breakingStream {
			return &breakingStream{events: append([]models.ModelEvent(nil), streamed...), err: errors.New("connection reset")}
		}, status: RunStatusFailed, code: models.CodeModelFailure},
		{name: "canceled", stream: func() *breakingStream {
			return &breakingStream{events: append([]models.ModelEvent(nil), streamed...), reached: make(chan struct{})}
		}, cancel: true, status: RunStatusCanceled, code: models.CodeCanceled},
		{name: "deadline", stream: func() *breakingStream {
			return &breakingStream{events: append([]models.ModelEvent(nil), streamed...), reached: make(chan struct{})}
		}, limits: &CoreLimits{ModelCallDeadline: 20 * time.Millisecond}, status: RunStatusDeadlineExceeded, code: models.CodeDeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := tc.stream()
			reached := stream.reached
			transcript := &recordingTranscript{}
			options := []SessionOption{WithModel(&breakingModel{first: stream}), WithTranscript(transcript)}
			if tc.limits != nil {
				limits := DefaultLimits()
				limits.ModelCallDeadline = tc.limits.ModelCallDeadline
				options = append(options, WithLimits(limits))
			}
			session, err := NewSession(context.Background(), options...)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(context.Background()) }()
			if tc.cancel {
				// Abort cancels the Run and still returns its settled result,
				// as host.Runner does for a cancel request.
				go func() {
					<-reached
					session.Abort()
				}()
			}
			result, err := session.Prompt(context.Background(), models.UserMessage("hi"))
			if err == nil || result.Status != tc.status || result.Error == nil || result.Error.Code != tc.code {
				t.Fatalf("result = %+v, err = %v; want %s with %s", result, err, tc.status, tc.code)
			}
			messages := transcript.Messages()
			if len(messages) != 2 {
				t.Fatalf("transcript = %+v, want the prompt and the cut-off reply", messages)
			}
			reply := messages[1]
			if reply.Role != models.RoleAssistant || reply.StopReason != models.StopReasonCutOff || models.TextOf(reply) != "hello" {
				t.Fatalf("cut-off reply = %+v", reply)
			}
			if len(reply.Parts) != 1 || len(reply.ToolCalls) != 0 || models.ReasoningOf(reply) != "" {
				t.Fatalf("cut-off reply keeps only its text: %+v", reply)
			}
		})
	}
}

func TestStreamThatBreaksBeforeAnyTextCommitsNothing(t *testing.T) {
	stream := &breakingStream{events: []models.ModelEvent{{Kind: models.ModelEventKindReasoningDelta, Text: "thinking"}}, err: errors.New("connection reset")}
	transcript := &recordingTranscript{}
	session, err := NewSession(context.Background(), WithModel(&breakingModel{first: stream}), WithTranscript(transcript))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	if _, err := session.Prompt(context.Background(), models.UserMessage("hi")); err == nil {
		t.Fatal("Prompt succeeded on a broken stream")
	}
	if messages := transcript.Messages(); len(messages) != 1 || messages[0].Role != models.RoleUser {
		t.Fatalf("transcript = %+v, want only the prompt", messages)
	}
}

func TestCutOffReplyIsNotSentToTheModel(t *testing.T) {
	model := &breakingModel{first: &breakingStream{events: []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "half an answ"}}, err: errors.New("connection reset")}}
	transcript := &recordingTranscript{}
	session, err := NewSession(context.Background(), WithModel(model), WithTranscript(transcript))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	if _, err := session.Prompt(context.Background(), models.UserMessage("first")); err == nil {
		t.Fatal("Prompt succeeded on a broken stream")
	}
	if _, err := session.Prompt(context.Background(), models.UserMessage("second")); err != nil {
		t.Fatal(err)
	}
	request := model.request(1)
	if len(request.Messages) != 2 || models.TextOf(request.Messages[0]) != "first" || models.TextOf(request.Messages[1]) != "second" {
		t.Fatalf("second request = %+v, want both prompts and no cut-off reply", request.Messages)
	}
	if got := len(transcript.Messages()); got != 4 {
		t.Fatalf("transcript has %d Messages, want 4 with the cut-off reply kept", got)
	}
}

func TestContinueAfterACutOffReplyAsksAgain(t *testing.T) {
	model := &breakingModel{first: &breakingStream{events: []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "half"}}, err: errors.New("connection reset")}}
	transcript := &recordingTranscript{}
	session, err := NewSession(context.Background(), WithModel(model), WithTranscript(transcript))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	if _, err := session.Prompt(context.Background(), models.UserMessage("question")); err == nil {
		t.Fatal("Prompt succeeded on a broken stream")
	}
	result, err := session.Continue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.FinalMessage == nil || models.TextOf(*result.FinalMessage) != "again" {
		t.Fatalf("Continue = %+v", result)
	}
	if request := model.request(1); len(request.Messages) != 1 || models.TextOf(request.Messages[0]) != "question" {
		t.Fatalf("Continue sent %+v, want the question alone", request.Messages)
	}
	messages := transcript.Messages()
	if len(messages) != 3 || messages[1].StopReason != models.StopReasonCutOff || models.TextOf(messages[2]) != "again" {
		t.Fatalf("transcript = %+v", messages)
	}
}

func TestForModelLeavesOutCutOffReplies(t *testing.T) {
	cut := models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "half"}}, StopReason: models.StopReasonCutOff}
	out := ForModel([]models.Message{models.UserMessage("q"), cut, models.UserMessage("again")})
	if len(out) != 2 || models.TextOf(out[0]) != "q" || models.TextOf(out[1]) != "again" {
		t.Fatalf("ForModel = %+v", out)
	}
}

func TestReplyModelIsRecordedAndNeverSent(t *testing.T) {
	model := &testModel{scripts: [][]models.ModelEvent{
		{{Kind: models.ModelEventKindTextDelta, Text: "first"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn, Model: "fallback-model"}},
		{{Kind: models.ModelEventKindTextDelta, Text: "second"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}},
	}}
	transcript := &recordingTranscript{}
	session, err := NewSession(context.Background(), WithModel(model), WithTranscript(transcript))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	for _, prompt := range []string{"one", "two"} {
		if _, err := session.Prompt(context.Background(), models.UserMessage(prompt)); err != nil {
			t.Fatal(err)
		}
	}
	messages := transcript.Messages()
	if len(messages) != 4 || messages[1].Model != "fallback-model" || messages[3].Model != "" {
		t.Fatalf("transcript = %+v, want the first reply's model only", messages)
	}
	for _, sent := range model.lastRequest().Messages {
		if sent.Model != "" {
			t.Fatalf("request carries a reply's model: %+v", sent)
		}
	}
}
