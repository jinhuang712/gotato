package core_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// declaredTranscript is a Transcript whose declaration a test chooses.
type declaredTranscript struct {
	messages []models.Message
	caps     core.Capabilities
}

func (t *declaredTranscript) Len() int                        { return len(t.messages) }
func (t *declaredTranscript) Messages() []models.Message      { return t.messages }
func (t *declaredTranscript) Capabilities() core.Capabilities { return t.caps }
func (t *declaredTranscript) Append(m models.Message) error {
	t.messages = append(t.messages, m)
	return nil
}

// A wrapper over a Transcript that is not a Journal in its own right.
type hidingWrapper struct{ core.Transcript }

// A Transcript that declares Durable must declare the Journal and the Events a
// store needs; one that does not is refused at NewSession, naming
// what it lacks, not found out weeks later as a Session that stores less.
func TestNewSessionRefusesDurableWithoutJournalAndEvents(t *testing.T) {
	t.Parallel()
	rec := record.New()
	cases := []struct {
		name    string
		caps    core.Capabilities
		missing string
	}{
		{"nothing", core.Capabilities{Durable: true}, "Journal, Events"},
		{"no Journal", core.Capabilities{Durable: true, Events: rec}, "Journal"},
		{"no Events", core.Capabilities{Durable: true, Journal: rec}, "Events"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := core.NewSession(context.Background(), core.WithModel(testkit.EchoModel{}), core.WithTranscript(&declaredTranscript{caps: c.caps}))
			if !models.IsCode(err, models.CodeInvalidArgument) || !strings.Contains(err.Error(), "without "+c.missing) {
				t.Fatalf("err = %v, want invalid_argument naming %q", err, c.missing)
			}
		})
	}
}

// A wrapper that hides the Journal of a durable Transcript while it still says
// Durable (it forwards the declaration of the Transcript it wraps, as one that
// embeds the interface does, but changes it) is refused.
func TestNewSessionRefusesAWrapperThatHidesTheJournalWhileDurable(t *testing.T) {
	t.Parallel()
	inner := &declaredTranscript{caps: core.Capabilities{Durable: true}}
	_, err := core.NewSession(context.Background(), core.WithModel(testkit.EchoModel{}), core.WithTranscript(hidingWrapper{inner}))
	if !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("err = %v, want invalid_argument", err)
	}

	// A wrapper that embeds the concrete type forwards every part, and is accepted.
	forwarding := struct{ *record.Record }{record.New()}
	s, err := core.NewSession(context.Background(), core.WithModel(testkit.EchoModel{}), core.WithTranscript(forwarding))
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close(context.Background())
}

// A Transcript that declares nothing is a Session that stores nothing, and says
// so: it is accepted, and its Events are numbered in memory.
func TestNewSessionAcceptsATranscriptThatStoresNothing(t *testing.T) {
	t.Parallel()
	s, err := core.NewSession(context.Background(), core.WithModel(testkit.EchoModel{}), core.WithTranscript(&declaredTranscript{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	if _, err := s.Prompt(context.Background(), models.UserMessage("hi")); err != nil {
		t.Fatal(err)
	}
}

// A Transcript's declared ID is the Session's.
func TestSessionTakesTheDeclaredID(t *testing.T) {
	t.Parallel()
	s, err := core.NewSession(context.Background(), core.WithModel(testkit.EchoModel{}), core.WithTranscript(&declaredTranscript{caps: core.Capabilities{ID: "declared-id"}}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	if s.ID() != "declared-id" {
		t.Fatalf("ID = %q", s.ID())
	}
}

// A single-valued option given twice is refused, naming it, and builds nothing:
// the later one would otherwise replace the earlier one in silence.
func TestNewSessionRefusesASingleValuedOptionGivenTwice(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		option func() core.SessionOption
	}{
		{"WithModel", func() core.SessionOption { return core.WithModel(testkit.EchoModel{}) }},
		{"WithInstruction", func() core.SessionOption { return core.WithInstruction("x") }},
		{"WithSampling", func() core.SessionOption { return core.WithSampling(models.Sampling{}) }},
		{"WithCacheKey", func() core.SessionOption { return core.WithCacheKey("k") }},
		{"WithMaxEffect", func() core.SessionOption { return core.WithMaxEffect(models.ToolEffectRead) }},
		{"WithLimits", func() core.SessionOption { return core.WithLimits(core.Limits{}) }},
		{"WithContextBuilder", func() core.SessionOption { return core.WithContextBuilder(core.FullHistoryContext()) }},
		{"WithToolFilter", func() core.SessionOption { return core.WithToolFilter(func(string) bool { return true }) }},
		{"WithReadBack", func() core.SessionOption { return core.WithReadBack(pagedReadBack{}) }},
		{"WithToolSearcher", func() core.SessionOption { return core.WithToolSearcher(noSearcher{}) }},
		{"WithTranscript", func() core.SessionOption { return core.WithTranscript(&declaredTranscript{}) }},
		{"WithFeed", func() core.SessionOption { return withFeed(newFeed(nil)) }},
		{"WithRequestID", func() core.SessionOption { return withRequestID("r") }},
		{"WithDeferToolSets", withDeferToolSets},
		{"WithRunStart", func() core.SessionOption { return withRunStart(func(models.RunID) {}) }},
		{"WithInbox", func() core.SessionOption { return withInbox(newInbox()) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			options := []core.SessionOption{c.option(), c.option()}
			if c.name != "WithModel" {
				options = append(options, core.WithModel(testkit.EchoModel{}))
			}
			s, err := core.NewSession(context.Background(), options...)
			if err == nil {
				_ = s.Close(context.Background())
				t.Fatal("NewSession built a Session with the option given twice")
			}
			if !models.IsCode(err, models.CodeInvalidArgument) || !strings.Contains(err.Error(), c.name+" was given twice") {
				t.Fatalf("err = %v, want invalid_argument naming %s", err, c.name)
			}
		})
	}
}

// pagedReadBack is a ReadBack with a page size and no Tools.
type pagedReadBack struct{}

func (pagedReadBack) Tools(context.Context) ([]models.Tool, error) { return nil, nil }
func (pagedReadBack) PageBytes() int                               { return 1 }

// noSearcher is a ToolSearcher that finds nothing.
type noSearcher struct{}

func (noSearcher) Search(context.Context, string, []models.ToolSpec) ([]string, error) {
	return nil, nil
}

// An option given nil is refused by its own name, so a value that was never set
// does not pass for a setting.
func TestNewSessionRefusesAnOptionGivenNil(t *testing.T) {
	t.Parallel()
	for name, option := range map[string]core.SessionOption{
		"WithModel": core.WithModel(nil), "WithTools": core.WithTools(nil), "WithContextBuilder": core.WithContextBuilder(nil),
		"WithExtension": core.WithExtension(nil), "WithTranscript": core.WithTranscript(nil), "WithReadBack": core.WithReadBack(nil),
		"WithToolSet": core.WithToolSet(nil), "WithFoldedToolSet": core.WithFoldedToolSet(nil), "WithActiveToolSet": core.WithActiveToolSet(nil),
		"WithToolSource": core.WithToolSource(nil), "WithPickSource": core.WithPickSource(nil), "WithToolSearcher": core.WithToolSearcher(nil),
		"WithToolFilter": core.WithToolFilter(nil), "WithRunStart": withRunStart(nil), "WithFeed": withFeed(nil), "WithInbox": withInbox(nil),
	} {
		_, err := core.NewSession(t.Context(), option)
		if !models.IsCode(err, models.CodeInvalidArgument) || !strings.Contains(err.Error(), "("+name+")") {
			t.Errorf("%s(nil): err = %v, want invalid_argument naming it", name, err)
		}
	}
}

// The options that add, rather than set, may be given again.
func TestNewSessionTakesTheOptionsThatAddMoreThanOnce(t *testing.T) {
	t.Parallel()
	twice := slices.Repeat([]core.SessionOption{core.WithTools(), core.WithExtension(sampleStopper{})}, 2)
	s, err := core.NewSession(context.Background(), append(twice, core.WithModel(testkit.EchoModel{}))...)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close(context.Background())
}

type sampleStopper struct{}

func (sampleStopper) Stop(context.Context, core.TurnSnapshot) (core.StopDecision, error) {
	return core.StopDecision{}, nil
}
