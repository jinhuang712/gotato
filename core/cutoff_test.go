package core

import (
	"context"
	"errors"
	"io"
	"slices"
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
	t.Parallel()
	streamed := []models.ModelEvent{
		{Kind: models.ModelEventKindTextDelta, Text: "hel"},
		{Kind: models.ModelEventKindReasoningDelta, Text: "thinking"},
		{Kind: models.ModelEventKindTextDelta, Text: "lo"},
		{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "call-1", ToolID: "demo.echo", Arguments: []byte(`{}`)}},
	}
	for _, tc := range []struct {
		name   string
		stream func() *breakingStream
		limits *Limits
		cancel bool
		status RunStatus
		code   models.ErrorCode
		told   string
	}{
		{name: "provider error", stream: func() *breakingStream {
			return &breakingStream{events: append([]models.ModelEvent(nil), streamed...), err: errors.New("connection reset")}
		}, status: RunStatusFailed, code: models.CodeModelFailure, told: "The reply above was cut off here due to a stream error."},
		{name: "ended with no done", stream: func() *breakingStream {
			return &breakingStream{events: append([]models.ModelEvent(nil), streamed...), err: io.EOF}
		}, status: RunStatusFailed, code: models.CodeModelProtocolFailure, told: "The reply above was cut off here due to a stream error."},
		{name: "canceled", stream: func() *breakingStream {
			return &breakingStream{events: append([]models.ModelEvent(nil), streamed...), reached: make(chan struct{})}
		}, cancel: true, status: RunStatusCanceled, code: models.CodeCanceled, told: "The reply above was cut off here due to user interrupt."},
		{name: "deadline", stream: func() *breakingStream {
			return &breakingStream{events: append([]models.ModelEvent(nil), streamed...), reached: make(chan struct{})}
		}, limits: &Limits{ModelCallDeadline: 20 * time.Millisecond}, status: RunStatusDeadlineExceeded,
			code: models.CodeDeadlineExceeded, told: "The reply above was cut off here due to a time limit."},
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
			if len(messages) != 3 {
				t.Fatalf("transcript = %+v, want the prompt, the cut-off reply and the notice of its cut", messages)
			}
			reply := messages[1]
			if reply.Role != models.RoleAssistant || reply.StopReason != models.StopReasonCutOff || models.TextOf(reply) != "hello" {
				t.Fatalf("cut-off reply = %+v", reply)
			}
			if len(reply.Parts) != 1 || len(reply.ToolCalls) != 0 || models.ReasoningOf(reply) != "" {
				t.Fatalf("cut-off reply keeps only its text: %+v", reply)
			}
			notice := messages[2]
			if notice.Role != models.RoleNotice || notice.Notice == nil || notice.Notice.Kind != NoticeReplyCutOff ||
				notice.Notice.Source != models.NoticeSourceGotato || models.TextOf(notice) != tc.told {
				t.Fatalf("notice of the cut = %+v, want %q", notice, tc.told)
			}
		})
	}
}

func TestStreamThatBreaksBeforeAnyTextCommitsNothing(t *testing.T) {
	t.Parallel()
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

func TestACutOffReplyIsSentWithTheNoticeOfItsCut(t *testing.T) {
	t.Parallel()
	model := &breakingModel{first: &breakingStream{events: []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "half an answ"}}, err: errors.New("connection reset")}}
	transcript := &recordingTranscript{}
	session, err := NewSession(context.Background(), WithModel(model), WithTranscript(transcript))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	seen := recordAll(t, session)
	if _, err := session.Prompt(context.Background(), models.UserMessage("first")); err == nil {
		t.Fatal("Prompt succeeded on a broken stream")
	}
	if _, err := session.Prompt(context.Background(), models.UserMessage("second")); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"user:first",
		"assistant:half an answ",
		`notice:<system:reply_cut_off>The reply above was cut off here due to a stream error.</system:reply_cut_off>`,
		"user:second",
	}
	if got := roles(model.request(1).Messages); !slices.Equal(got, want) {
		t.Fatalf("second request = %q, want %q", got, want)
	}
	if got := len(transcript.Messages()); got != 5 {
		t.Fatalf("transcript has %d Messages, want 5 with the cut-off reply and its notice kept", got)
	}
	// The notice names the Event of the cut it tells.
	var cutNumber, causedBy uint64
	for _, event := range seen.events() {
		switch e := event.(type) {
		case ReplyCutOff:
			cutNumber = e.Number
		case NoticeCommitted:
			causedBy = e.Message.Notice.CausedBy
		}
	}
	if cutNumber == 0 || causedBy != cutNumber {
		t.Fatalf("the notice is caused by Event %d, want the reply_cut_off, Event %d", causedBy, cutNumber)
	}
}

func TestACutThatNobodyAskedForNamesNoCause(t *testing.T) {
	t.Parallel()
	stream := &breakingStream{events: []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "half"}}, reached: make(chan struct{})}
	reached := stream.reached
	transcript := &recordingTranscript{}
	session, err := NewSession(context.Background(), WithModel(&breakingModel{first: stream}), WithTranscript(transcript))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	// The caller's context ends: no Abort and no Interrupt asked for the cut.
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-reached
		cancel()
	}()
	if _, err := session.Prompt(ctx, models.UserMessage("hi")); err == nil {
		t.Fatal("Prompt succeeded on a canceled context")
	}
	messages := transcript.Messages()
	if len(messages) != 3 || models.TextOf(messages[2]) != "The reply above was cut off here." {
		t.Fatalf("transcript = %+v, want a notice that names no cause", messages)
	}
}

func TestACutOffReplyOfWhiteSpaceAloneIsNotSent(t *testing.T) {
	t.Parallel()
	model := &breakingModel{first: &breakingStream{events: []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "\n\n"}}, err: errors.New("connection reset")}}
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
	if got, want := roles(model.request(1).Messages), []string{"user:first", "user:second"}; !slices.Equal(got, want) {
		t.Fatalf("second request = %q, want %q: a provider refuses a reply of white space alone", got, want)
	}
	if got := len(transcript.Messages()); got != 4 {
		t.Fatalf("transcript has %d Messages, want 4: the cut-off reply is kept and no notice follows it", got)
	}
}

func TestContinueAfterACutOffReplyGoesOnFromIt(t *testing.T) {
	t.Parallel()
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
	want := []string{"user:question", "assistant:half", `notice:<system:reply_cut_off>The reply above was cut off here due to a stream error.</system:reply_cut_off>`}
	if got := roles(model.request(1).Messages); !slices.Equal(got, want) {
		t.Fatalf("Continue sent %q, want %q", got, want)
	}
	messages := transcript.Messages()
	if len(messages) != 4 || messages[1].StopReason != models.StopReasonCutOff || models.TextOf(messages[3]) != "again" {
		t.Fatalf("transcript = %+v", messages)
	}
}

func TestContinueAfterACutOffReplyWithNoNoticeAsksAgain(t *testing.T) {
	t.Parallel()
	cut := models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "half"}}, StopReason: models.StopReasonCutOff}
	if err := validateContinuable([]models.Message{models.UserMessage("question"), cut}); err != nil {
		t.Fatalf("a Transcript that ends in a Cut-off reply nobody told is continued from the question: %v", err)
	}
}

func TestForModelSendsACutOffReplyOnlyWithItsNotice(t *testing.T) {
	t.Parallel()
	cut := models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "half"}}, StopReason: models.StopReasonCutOff}
	// A reply whose stream was sent again has no notice: the reply after it
	// is the answer, and the model is not sent the same words twice.
	out := ForModel([]models.Message{models.UserMessage("q"), cut, models.UserMessage("again")})
	if len(out) != 2 || models.TextOf(out[0]) != "q" || models.TextOf(out[1]) != "again" {
		t.Fatalf("ForModel = %+v, want the cut-off reply left out", out)
	}
	told := newNotice(models.NoticeSourceGotato, NoticeReplyCutOff, textContent("The reply above was cut off here."))
	out = ForModel([]models.Message{models.UserMessage("q"), cut, told, models.UserMessage("again")})
	if len(out) != 4 || out[1].Role != models.RoleAssistant || models.TextOf(out[1]) != "half" || out[1].StopReason != "" {
		t.Fatalf("ForModel = %+v, want the cut-off reply sent before its notice", out)
	}
	if want := `<system:reply_cut_off>The reply above was cut off here.</system:reply_cut_off>`; models.TextOf(out[2]) != want {
		t.Fatalf("notice = %q, want %q", models.TextOf(out[2]), want)
	}
	// Another notice does not tell the cut.
	other := newNotice(models.NoticeSourceService, "note", textContent("something else"))
	if out = ForModel([]models.Message{models.UserMessage("q"), cut, other}); len(out) != 2 {
		t.Fatalf("ForModel = %+v, want the cut-off reply left out before a notice of another kind", out)
	}
}

func TestReplyModelIsRecordedAndNeverSent(t *testing.T) {
	t.Parallel()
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
