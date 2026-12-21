package core_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// The text of a Model's error stays on the Cause: the Message of the Run's
// error is fixed, because an adapter returns it to HTTP clients.
func TestModelErrorTextStaysOffTheMessage(t *testing.T) {
	t.Parallel()
	s, err := core.NewSession(context.Background(), core.WithModel(erroringModel{errors.New("dial tcp 10.0.0.7:443: secret-host refused")}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	_, err = s.Prompt(context.Background(), models.UserMessage("hi"))
	var re *models.RuntimeError
	if !errors.As(err, &re) || re.Code != models.CodeModelFailure {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(re.Message, "secret-host") || strings.Contains(re.Error(), "secret-host") {
		t.Fatalf("foreign text in the public error: %q", re.Error())
	}
	if !errors.Is(err, re.Cause) || !strings.Contains(re.Cause.Error(), "secret-host") {
		t.Fatalf("the Model's error is not on the Cause: %v", re.Cause)
	}
}

// The Event that ends a Run that did not complete says why, in the text a
// client may read: what a Model makes public, and the fixed text for any other
// error. A Run that completed says nothing.
func TestRunEndedSaysWhatEndedTheRun(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		model models.Model
		want  string
	}{
		{"a refusal the Model makes public", erroringModel{refusal{}}, "model: HTTP 400: too many images"},
		{"an error of another kind", erroringModel{errors.New("dial tcp 10.0.0.7:443: secret-host refused")}, "model call failed"},
		{"a Run that completed", testkit.EchoModel{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := core.NewSession(context.Background(), core.WithModel(tc.model))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close(context.Background()) }()
			seen := testkit.RecordEvents(s)
			_, _ = s.Prompt(context.Background(), models.UserMessage("hi"))
			ends := seen.OfKind(core.EventKindRunEnded)
			if len(ends) != 1 {
				t.Fatalf("%d run_ended Events, want 1", len(ends))
			}
			if got := ends[0].(core.RunEnded).Error; got != tc.want {
				t.Errorf("run_ended says %q, want %q", got, tc.want)
			}
		})
	}
}

type refusal struct{}

func (refusal) Error() string  { return "model: HTTP 400: too many images" }
func (refusal) Public() string { return "model: HTTP 400: too many images" }

type erroringModel struct{ err error }

func (m erroringModel) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	return nil, m.err
}

// Config states nothing: no window, no retention, no sampling.
func (m erroringModel) Config() models.ModelConfig { return models.ModelConfig{} }

type panicModel struct{ onStream bool }

func (m panicModel) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	if m.onStream {
		panic("boom-stream")
	}
	return panicStream{}, nil
}

// Config states nothing: no window, no retention, no sampling.
func (m panicModel) Config() models.ModelConfig { return models.ModelConfig{} }

type panicStream struct{}

func (panicStream) Recv(context.Context) (models.ModelEvent, error) { panic("boom-recv") }
func (panicStream) Close() error                                    { panic("boom-close") }

// panicJournal is a Transcript and Journal that panics in Write or Append.
type panicJournal struct {
	*holdJournal
	onWrite, onAppend bool
}

func (j *panicJournal) Capabilities() core.Capabilities { return core.Capabilities{Journal: j} }

func (j *panicJournal) Write(ctx context.Context, events []core.Event) ([]core.Event, error) {
	if j.onWrite {
		panic("boom-write")
	}
	return j.holdJournal.Write(ctx, events)
}

func (j *panicJournal) Append(m models.Message) error {
	if j.onAppend {
		panic("boom-append")
	}
	return j.holdJournal.Append(m)
}

// A panic in the Model, its stream, the Journal or the Transcript fails the Run
// instead of the process, as a panic in an extension or a Tool does: the
// Message is fixed, and the panic is on the Cause.
func TestPanicOfAModelJournalOrTranscriptFailsTheRun(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		model   models.Model
		journal *panicJournal
		code    models.ErrorCode
		message string
		panics  string
	}{
		{"Stream", panicModel{onStream: true}, nil, models.CodeModelFailure, "Model panic", "boom-stream"},
		{"Recv", panicModel{}, nil, models.CodeModelFailure, "Model panic", "boom-recv"},
		{"Write", testkit.EchoModel{}, &panicJournal{holdJournal: newHoldJournal(nil), onWrite: true}, models.CodeStoreFailure, "Journal panic", "boom-write"},
		{"Append", testkit.EchoModel{}, &panicJournal{holdJournal: newHoldJournal(nil), onAppend: true}, models.CodeInternalInvariant, "Transcript panic", "boom-append"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			options := []core.SessionOption{core.WithModel(c.model)}
			if c.journal != nil {
				options = append(options, core.WithTranscript(c.journal))
			}
			s, err := core.NewSession(context.Background(), options...)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close(context.Background()) }()
			result, err := s.Prompt(context.Background(), models.UserMessage("hi"))
			var re *models.RuntimeError
			if !errors.As(err, &re) || re.Code != c.code || re.Message != c.message {
				t.Fatalf("err = %v, want %s %q", err, c.code, c.message)
			}
			if result.Status != core.RunStatusFailed {
				t.Fatalf("status = %s", result.Status)
			}
			if re.Cause == nil || !strings.Contains(re.Cause.Error(), c.panics) {
				t.Fatalf("the panic is not on the Cause: %v", re.Cause)
			}
		})
	}
}

const privateText = "password=private-sentinel"

type fixedSet struct{ tool models.Tool }

func (s fixedSet) Spec() models.ToolSetSpec                     { return models.ToolSetSpec{Name: "catalog"} }
func (s fixedSet) Tools(context.Context) ([]models.Tool, error) { return []models.Tool{s.tool}, nil }

type rawErrorSearcher struct{}

func (rawErrorSearcher) Search(context.Context, string, []models.ToolSpec) ([]string, error) {
	return nil, errors.New("private-backend " + privateText)
}

type panicSearcher struct{}

func (panicSearcher) Search(context.Context, string, []models.ToolSpec) ([]string, error) {
	panic(privateText)
}

type publicSearchError struct{}

func (publicSearchError) Error() string  { return "private-backend " + privateText }
func (publicSearchError) Public() string { return "the index is unavailable" }

type publicErrorSearcher struct{}

func (publicErrorSearcher) Search(context.Context, string, []models.ToolSpec) ([]string, error) {
	return nil, publicSearchError{}
}

type panicStopper struct{}

func (panicStopper) Stop(context.Context, core.TurnSnapshot) (core.StopDecision, error) {
	panic(privateText)
}

// searchResultText runs a Session whose Model calls the search Tool and
// returns the text of the failed Tool Result the Model reads.
func searchResultText(t *testing.T, searcher core.ToolSearcher) string {
	t.Helper()
	ctx := context.Background()
	tool, err := models.NewFuncTool("lookup", "lookup", func(context.Context, struct{}) (string, error) { return "ok", nil })
	if err != nil {
		t.Fatal(err)
	}
	model := testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "search-call", ToolID: models.SearchToolName, Arguments: []byte(`{"queries":["lookup"]}`)}), testkit.Text("done"))
	s, err := core.NewSession(ctx, core.WithModel(model), core.WithToolSet(fixedSet{tool}), core.WithToolSearcher(searcher))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(ctx) }()
	if _, err = s.Prompt(ctx, models.UserMessage("find tool")); err != nil {
		t.Fatal(err)
	}
	for _, m := range s.Transcript().Messages() {
		if m.ToolResult != nil {
			return m.ToolResult.SafeError
		}
	}
	t.Fatal("no tool result")
	return ""
}

// A ToolSearcher's error and panic are the application's: the text is kept on
// the Cause, and the Model reads a fixed one.
func TestToolSearcherFailureTextStaysPrivate(t *testing.T) {
	t.Parallel()
	for name, searcher := range map[string]core.ToolSearcher{"error": rawErrorSearcher{}, "panic": panicSearcher{}} {
		t.Run(name, func(t *testing.T) {
			if text := searchResultText(t, searcher); text == "" || strings.Contains(text, privateText) {
				t.Fatalf("the Model reads %q", text)
			}
		})
	}
}

// A PublicError of a ToolSearcher keeps its own text.
func TestToolSearcherPublicErrorKeepsItsText(t *testing.T) {
	t.Parallel()
	text := searchResultText(t, publicErrorSearcher{})
	if !strings.Contains(text, "the index is unavailable") || strings.Contains(text, privateText) {
		t.Fatalf("the Model reads %q", text)
	}
}

// A Tool that panics does not hand what it panicked with to the Model.
func TestToolPanicTextStaysOutOfModelInput(t *testing.T) {
	t.Parallel()
	tool, err := models.NewFuncTool("probe", "a probe", func(context.Context, struct{}) (string, error) { panic(privateText) })
	if err != nil {
		t.Fatal(err)
	}
	model := testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "p1", ToolID: "probe", Arguments: []byte(`{}`)}), testkit.Text("done"))
	s, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTools(tool))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	if _, err = s.Prompt(context.Background(), models.UserMessage("probe")); err != nil {
		t.Fatal(err)
	}
	req, ok := model.LastRequest()
	if !ok {
		t.Fatal("no request")
	}
	results := testkit.ToolResults(req)
	if len(results) == 0 || strings.Contains(strings.Join(results, "\n"), privateText) {
		t.Fatalf("the Model reads %q", results)
	}
}

// An Extension that panics fails the Run with a fixed Message, and keeps what
// it panicked with on the Cause.
func TestExtensionPanicTextStaysOnTheCause(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := core.NewSession(ctx, core.WithModel(testkit.EchoModel{}), core.WithExtension(panicStopper{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(ctx) }()
	result, err := s.Prompt(ctx, models.UserMessage("hello"))
	var failure *models.RuntimeError
	if err == nil || !errors.As(err, &failure) {
		t.Fatalf("err = %v, result = %+v", err, result)
	}
	if strings.Contains(failure.Error(), privateText) || result.Error != nil && strings.Contains(result.Error.Error(), privateText) {
		t.Fatalf("the failure says %q", failure.Error())
	}
	if !strings.Contains(failure.Cause.Error(), privateText) {
		t.Fatalf("the Cause lost the panic: %v", failure.Cause)
	}
}

// hostileTranscript is a Transcript that panics in the one method named by
// panics, and offers the optional ones a Session asks of it.
type hostileTranscript struct {
	*holdJournal
	panics string
	calls  int
}

func (t *hostileTranscript) Len() int {
	if t.panics == "Len" {
		panic("boom-len")
	}
	return t.holdJournal.Len()
}

func (t *hostileTranscript) Messages() []models.Message {
	if t.panics == "Messages" {
		panic("boom-messages")
	}
	return t.holdJournal.Messages()
}

// Capabilities declares a durable Journal, so that a panic in it is one the
// Session meets again while it runs: the first call, NewSession's, answers.
func (t *hostileTranscript) Capabilities() core.Capabilities {
	t.calls++
	if t.panics == "Capabilities" && t.calls > 1 {
		panic("boom-durable")
	}
	return core.Capabilities{Journal: t, Durable: true, Events: t, Loaded: t}
}

// EventsAfter has nothing to read: the Session's Subscription does not need it here.
func (t *hostileTranscript) EventsAfter(context.Context, uint64, int) ([]core.Event, error) {
	return nil, nil
}

func (t *hostileTranscript) LoadedTools() []string {
	if t.panics == "LoadedTools" {
		panic("boom-loaded")
	}
	return nil
}

// A panic in the Transcript's Len, Messages or Durable, or in a host's
// WithRunStart function, fails the Run with a code and keeps the process.
func TestPanicInAHostReadFailsTheRun(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		with func() []core.SessionOption
		code models.ErrorCode
		text string
	}{
		{"Len", func() []core.SessionOption {
			return []core.SessionOption{core.WithTranscript(&hostileTranscript{holdJournal: newHoldJournal(nil), panics: "Len"})}
		}, models.CodeInternalInvariant, "Transcript panic"},
		{"Messages", func() []core.SessionOption {
			return []core.SessionOption{core.WithTranscript(&hostileTranscript{holdJournal: newHoldJournal(nil), panics: "Messages"})}
		}, models.CodeInternalInvariant, "Transcript panic"},
		{"Capabilities", func() []core.SessionOption {
			return []core.SessionOption{core.WithTranscript(&hostileTranscript{holdJournal: newHoldJournal(nil), panics: "Capabilities"})}
		}, models.CodeInternalInvariant, "Transcript panic"},
		{"WithRunStart", func() []core.SessionOption {
			return []core.SessionOption{withRunStart(func(models.RunID) { panic("boom-start") })}
		}, models.CodeExtensionFailure, "WithRunStart panic"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, err := core.NewSession(context.Background(), append([]core.SessionOption{core.WithModel(testkit.EchoModel{})}, c.with()...)...)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close(context.Background()) }()
			result, err := s.Prompt(context.Background(), models.UserMessage("hi"))
			var re *models.RuntimeError
			if !errors.As(err, &re) || re.Code != c.code || re.Message != c.text {
				t.Fatalf("err = %v, want %s %q", err, c.code, c.text)
			}
			if result.Status != core.RunStatusFailed {
				t.Fatalf("status = %s", result.Status)
			}
		})
	}
}

// A panic in LoadedTools fails the Session's construction, with a code.
func TestPanicInLoadedToolsFailsNewSession(t *testing.T) {
	t.Parallel()
	_, err := core.NewSession(context.Background(), core.WithModel(testkit.EchoModel{}),
		core.WithTranscript(&hostileTranscript{holdJournal: newHoldJournal(nil), panics: "LoadedTools"}))
	if !models.IsCode(err, models.CodeInternalInvariant) {
		t.Fatalf("err = %v", err)
	}
}

// panicText is a PublicError whose Public panics.
type panicText struct{}

func (panicText) Error() string  { return "x" }
func (panicText) Public() string { panic("boom-public") }

func TestPublicTextSurvivesAPanickingPublic(t *testing.T) {
	t.Parallel()
	if got := core.PublicText(panicText{}, "fallback"); got != "fallback" {
		t.Fatalf("PublicText = %q", got)
	}
}
