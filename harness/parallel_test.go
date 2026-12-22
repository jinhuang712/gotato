package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

type barrierTool struct {
	id         string
	sequential bool
	target     int
	mu         sync.Mutex
	active     int
	maxActive  int
	arrived    chan struct{}
}

func (b *barrierTool) Spec() models.ToolSpec {
	return models.ToolSpec{
		ID:          b.id,
		Name:        b.id,
		Description: "test tool",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Effect:      models.ToolEffectRead,
		Sequential:  b.sequential,
	}
}

func (b *barrierTool) Execute(ctx context.Context, _ models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	b.mu.Lock()
	b.active++
	if b.active > b.maxActive {
		b.maxActive = b.active
	}
	reached := b.active >= b.target
	if reached {
		select {
		case <-b.arrived:
		default:
			close(b.arrived)
		}
	}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.active--
		b.mu.Unlock()
	}()
	if !b.sequential {
		select {
		case <-b.arrived:
		case <-ctx.Done():
			return models.ToolResult{}, ctx.Err()
		case <-time.After(2 * time.Second):
			return failedToolResult("barrier timed out: tools did not overlap"), nil
		}
	} else {
		time.Sleep(15 * time.Millisecond)
	}
	return okToolResult("ok"), nil
}

func TestHarnessRunsNonSequentialToolsInParallel(t *testing.T) {
	t.Parallel()
	par := &barrierTool{id: "par_probe", target: 3, arrived: make(chan struct{})}
	var seqActive, seqPeak atomic.Int32
	seqTool := &proxyTool{
		spec: models.ToolSpec{
			ID:          "seq_probe",
			Name:        "seq_probe",
			Description: "sequential probe",
			InputSchema: json.RawMessage(`{"type":"object"}`),
			Effect:      models.ToolEffectWriteLocal,
			Sequential:  true,
		},
		run: func(_ context.Context, _ models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
			cur := seqActive.Add(1)
			for {
				prev := seqPeak.Load()
				if cur <= prev || seqPeak.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			seqActive.Add(-1)
			return okToolResult("seq"), nil
		},
	}

	model := testkit.NewFakeModel(
		testkit.ToolCalls(
			models.ToolCall{ID: "p1", ToolID: "par_probe", Arguments: json.RawMessage(`{}`)},
			models.ToolCall{ID: "p2", ToolID: "par_probe", Arguments: json.RawMessage(`{}`)},
			models.ToolCall{ID: "p3", ToolID: "par_probe", Arguments: json.RawMessage(`{}`)},
			models.ToolCall{ID: "s1", ToolID: "seq_probe", Arguments: json.RawMessage(`{}`)},
			models.ToolCall{ID: "s2", ToolID: "seq_probe", Arguments: json.RawMessage(`{}`)},
		),
		testkit.Text("done"),
	)
	r := newRig(t, model, func(c *testConfig) {
		c.Tools = []models.Tool{par, seqTool}
	})
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "go"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	eventually(t, "parallel run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	if par.maxActive < 3 {
		t.Fatalf("parallel maxActive = %d, want 3", par.maxActive)
	}
	if seqPeak.Load() != 1 {
		t.Fatalf("sequential peak = %d, want 1", seqPeak.Load())
	}
}

func TestFrozenMCPPreservesSequentialFlag(t *testing.T) {
	t.Parallel()
	in := frozenMCP{Proxies: true, Tools: []frozenMCPTool{
		{ID: "srv.read", Effect: models.ToolEffectRead, Sequential: false},
		{ID: "srv.write", Effect: models.ToolEffectWriteExternal, Sequential: true},
	}}
	var got frozenMCP
	if err := json.Unmarshal([]byte(factsInput{metadata: map[string]string{contract.SessionMCPTools: in.encode()}}.mcpPrefix()), &got); err != nil || !got.Proxies || len(got.Tools) != 2 {
		t.Fatalf("the stored prefix reads back as %+v, %v", got, err)
	}
	if got.Tools[0].spec().Sequential || !got.Tools[1].spec().Sequential {
		t.Fatalf("sequential flags = [%v, %v], want [false, true]", got.Tools[0].spec().Sequential, got.Tools[1].spec().Sequential)
	}
	if got.encode() != in.encode() {
		t.Fatal("the frozen tools encode to other bytes after a round trip")
	}
	got.Tools[1].Sequential = false
	if got.encode() == in.encode() {
		t.Fatal("the encoded form ignores a Sequential change")
	}
}
