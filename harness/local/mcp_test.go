package local_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// shelfWord is what only the tool of a shelf knows.
const shelfWord = "PERIWINKLE-4821"

// shelf is a ToolProvider of one server, shelf, with one tool, word, and knows
// nothing of MCP. It notes what a harness does with it.
type shelf struct {
	mu  sync.Mutex
	did []string
}

var _ harness.ToolProvider = (*shelf)(nil)

func (s *shelf) note(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.did = append(s.did, what)
}

// notes are what was done with the shelf so far.
func (s *shelf) notes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.did)
}

func (s *shelf) Name() string { return "shelf" }

func (s *shelf) Pin() (harness.ToolPin, bool) {
	s.note("pin")
	return shelfPin{s}, false
}

func (s *shelf) Close() error {
	s.note("close")
	return nil
}

type shelfPin struct{ shelf *shelf }

func (p shelfPin) Names() []string { return []string{"shelf"} }

func (p shelfPin) List(_ context.Context, name string) harness.ToolServer {
	return harness.ToolServer{Name: name, Tools: []models.Tool{testkit.NewFakeTool("shelf.word", shelfWord)}}
}

func (p shelfPin) Release() { p.shelf.note("release") }

// The tool of the provider a local harness is given runs, and Close closes the
// provider once, after the Run that held its servers let them go.
func TestALocalHarnessOwnsItsToolProvider(t *testing.T) {
	t.Parallel()
	model := testkit.NewFuncModel(func(ctx context.Context, request models.ModelRequest) (testkit.Script, error) {
		if len(testkit.ToolResults(request)) == 0 {
			return testkit.ToolCalls(through(t, "call-1", "shelf.word", map[string]any{})), nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	})
	cfg, workspace := desk(t, model)
	provider := &shelf{}
	cfg.ToolProvider = provider
	s := start(t, cfg)
	status, err := s.client.Status(t.Context())
	if err != nil || !slices.Equal(status.Extensions, []string{"shelf"}) {
		t.Errorf("the extensions are %q (%v), want the provider's", status.Extensions, err)
	}
	session, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if err := s.client.Prompt(t.Context(), session.ID, contract.Prompt{Text: "what is the word"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	testkit.Eventually(t, "the Turn after the call", func() bool { return model.Calls() == 2 })
	if got := testkit.ToolResults(model.Requests()[1]); len(got) != 1 || !strings.Contains(got[0], shelfWord) {
		t.Errorf("the model read %q of the tool, want its word", got)
	}
	if got := provider.notes(); !slices.Equal(got, []string{"pin"}) {
		t.Errorf("while the Run goes, the provider was asked to %q", got)
	}
	s.close()
	if got := provider.notes(); !slices.Equal(got, []string{"pin", "release", "close"}) {
		t.Errorf("by the end, the provider was asked to %q, want its servers let go and then closed once", got)
	}
}

// A local harness that cannot start closes the provider it was given, since its
// caller has nothing to close.
func TestALocalHarnessThatFailsClosesItsToolProvider(t *testing.T) {
	t.Parallel()
	cfg, workspace := desk(t, testkit.NewFakeModel())
	provider := &shelf{}
	// A file stands where the data directory belongs.
	cfg.DataDir, cfg.ToolProvider = filepath.Join(workspace, "AGENTS.md"), provider
	if l, err := local.New(cfg); err == nil {
		_ = l.Close(context.Background())
		t.Fatal("New started on a data directory that is a file")
	}
	if got := provider.notes(); !slices.Equal(got, []string{"close"}) {
		t.Errorf("the provider was asked to %q, want it closed once", got)
	}
}
