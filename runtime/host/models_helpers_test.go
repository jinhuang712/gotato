package host_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	itext "github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/store"
)

// instructionOf is the instruction a request's system part starts with: what
// comes before the sentence that ends every system part. A system part
// without the sentence equals no instruction a test names.
func instructionOf(request models.ModelRequest) string {
	rest, ok := strings.CutSuffix(request.SystemInstructions, core.TagsSentence)
	if !ok {
		return "the system part does not end with the tags sentence: " + request.SystemInstructions
	}
	return strings.TrimSuffix(rest, "\n\n")
}

type filesToolSet struct{}

func (filesToolSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: "files"} }

func (filesToolSet) Tools(context.Context) ([]models.Tool, error) {
	return []models.Tool{testkit.NewFakeTool("read", "contents")}, nil
}

func toolIDsOf(request models.ModelRequest) []string {
	ids := make([]string, 0, len(request.Tools))
	for _, spec := range request.Tools {
		ids = append(ids, spec.ID)
	}
	return ids
}

// toolList is a ToolSource with a fixed set of Tools.
type toolList []models.Tool

func (l toolList) Tools(context.Context) ([]models.Tool, error) { return l, nil }

// askModel answers every request with a short reply, but holds a Recap's ask
// until its context ends, after saying it has started.
type askModel struct {
	started chan struct{}
	once    sync.Once
	reply   *testkit.FuncModel
}

func (m *askModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	if isAsk(request) {
		m.once.Do(func() { close(m.started) })
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return m.reply.Stream(ctx, request)
}

// Config states nothing: no window, no retention, no sampling.
func (m *askModel) Config() models.ModelConfig { return models.ModelConfig{} }

// gatedEcho answers "done: <prompt>" once its gate opens, and reports each
// call as it starts. A call whose context ends first fails with it.
type gatedEcho struct {
	gate    chan struct{}
	started chan string
}

func (m *gatedEcho) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	prompt := models.TextOf(request.Messages[len(request.Messages)-1])
	m.started <- prompt
	select {
	case <-m.gate:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return testkit.NewFakeModel(testkit.Text("done: "+prompt)).Stream(ctx, models.ModelRequest{})
}

// Config states nothing: no window, no retention, no sampling.
func (m *gatedEcho) Config() models.ModelConfig { return models.ModelConfig{} }

// gateModel holds every reply until its gate opens.
type gateModel struct {
	gate    chan struct{}
	started chan struct{}
	once    sync.Once
}

func (m *gateModel) Stream(ctx context.Context, _ models.ModelRequest) (models.ModelStream, error) {
	m.once.Do(func() { close(m.started) })
	select {
	case <-m.gate:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return testkit.NewFakeModel(testkit.Text("released")).Stream(ctx, models.ModelRequest{})
}

// Config states nothing: no window, no retention, no sampling.
func (m *gateModel) Config() models.ModelConfig { return models.ModelConfig{} }

// ownerModel answers "<instance>: <prompt>", after checking in the store
// that its instance holds the Session it is called for. A killed instance's
// model fails.
type ownerModel struct {
	instance   string
	store      store.Store
	dead       *atomic.Bool
	violations *atomic.Int64
	calls      *atomic.Int64
}

func (m ownerModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	if m.dead.Load() {
		return nil, errKilled
	}
	m.calls.Add(1)
	prompt := models.TextOf(request.Messages[len(request.Messages)-1])
	id, _, _ := strings.Cut(prompt, "/")
	stored, err := store.Open(ctx, m.store.Records, id)
	if err != nil {
		return nil, err
	}
	if claim := stored.Claim(); !isInstance(claim.Instance, m.instance) {
		m.violations.Add(1)
	}
	return testkit.NewFakeModel(testkit.Text(m.instance+": "+prompt)).Stream(ctx, models.ModelRequest{})
}

// Config states nothing: no window, no retention, no sampling.
func (m ownerModel) Config() models.ModelConfig { return models.ModelConfig{} }

// stagedModel answers call n with replies[n] once release[n] is closed, and
// says which call started on started. With hang set, call 0 instead streams
// "partial" and waits for its context, so there is a model call in flight to
// interrupt or stop.
type stagedModel struct {
	hang    bool
	started chan int
	release []chan struct{}
	replies []string

	mu       sync.Mutex
	calls    int
	requests [][]models.Message
}

func newStagedModel(hang bool, replies ...string) *stagedModel {
	m := &stagedModel{hang: hang, started: make(chan int, 16), replies: replies}
	for range replies {
		m.release = append(m.release, make(chan struct{}))
	}
	return m
}

func (m *stagedModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	index := m.calls
	m.calls++
	m.requests = append(m.requests, append([]models.Message(nil), request.Messages...))
	m.mu.Unlock()
	m.started <- index
	if m.hang && index == 0 {
		return &hangingStream{}, nil
	}
	select {
	case <-m.release[index]:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return testkit.NewFakeModel(testkit.Text(m.replies[index])).Stream(ctx, request)
}

// Config states nothing: no window, no retention, no sampling.
func (m *stagedModel) Config() models.ModelConfig { return models.ModelConfig{} }

func (m *stagedModel) request(call int) []models.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requests[call]
}

func waitCall(t *testing.T, m *stagedModel, want int) {
	t.Helper()
	select {
	case got := <-m.started:
		if got != want {
			t.Fatalf("model call %d started, want %d", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("model call %d never started", want)
	}
}

const agentRecap = "## What happened\n- the user asked three things\n## Key facts\n- order 42 is shipped\n"

// isAsk reports whether the last message of a request is the Recap's ask.
func isAsk(request models.ModelRequest) bool {
	n := len(request.Messages)
	return n > 0 && strings.HasPrefix(models.TextOf(request.Messages[n-1]), itext.RecapAskPrefix)
}

// recapModel answers a Recap ask with agentRecap and every other request with
// a short reply.
func recapModel() *testkit.FuncModel {
	return testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		if isAsk(request) {
			return testkit.Text(agentRecap), nil
		}
		return testkit.Text("ok"), nil
	})
}
