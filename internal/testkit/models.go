package testkit

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// noConfig is the Config of a fake Model: no window, no retention and no
// sampling.
type noConfig struct{}

// Config implements models.Model.
func (noConfig) Config() models.ModelConfig { return models.ModelConfig{} }

// FakeModel streams one Script per call, in order. After the last Script it
// repeats the last one, so a loop always terminates deterministically. It
// records every ModelRequest it received.
type FakeModel struct {
	noConfig
	requestLog

	scripts []Script
	// Err, when set, is returned by Stream instead of a Script.
	Err error
	// Block, when set, makes Recv wait until the channel is closed or the
	// context ends. Use it to test cancellation deterministically.
	Block <-chan struct{}
	// Delay, when set, makes Recv wait this long before every event (or until
	// the context ends), so a test can read a stream while it is still open:
	// a client that disconnects mid-stream, a resume, a cancellation.
	Delay time.Duration
}

// NewFakeModel creates a FakeModel with the given Scripts.
func NewFakeModel(scripts ...Script) *FakeModel { return &FakeModel{scripts: scripts} }

// Stream implements models.Model.
func (m *FakeModel) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	calls := m.add(request)
	if m.Err != nil {
		return nil, m.Err
	}
	if len(m.scripts) == 0 {
		return nil, errors.New("testkit: FakeModel has no scripts configured")
	}
	script := m.scripts[min(calls, len(m.scripts))-1]
	return &stream{events: script, block: m.Block, delay: m.Delay}, nil
}

// ReplayModel replays recorded ModelEvent sequences. Unlike FakeModel it
// fails with io.ErrUnexpectedEOF once the recording is exhausted, so a test
// notices when the loop makes more Model calls than were recorded.
type ReplayModel struct {
	noConfig

	mu      sync.Mutex
	scripts []Script
	calls   int
}

// NewReplayModel creates a ReplayModel from Scripts.
func NewReplayModel(scripts ...Script) *ReplayModel { return &ReplayModel{scripts: scripts} }

// Stream implements models.Model.
func (m *ReplayModel) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.calls >= len(m.scripts) {
		return nil, ErrScriptExhausted
	}
	script := m.scripts[m.calls]
	m.calls++
	return &stream{events: script}, nil
}

// Remaining reports how many recorded calls are left.
func (m *ReplayModel) Remaining() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.scripts) - m.calls
}

// FakeModel and ReplayModel each implement an Extension, which the compiler checks here.
var (
	_ models.Model = (*FakeModel)(nil)
	_ models.Model = (*ReplayModel)(nil)
)
