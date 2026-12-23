package core

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jinhuang712/gotato/models"
)

type namedTool struct {
	id      string
	hold    chan struct{}
	arrive  chan string
	tracker *concurrencyTracker
	seq     bool
}

func (t *namedTool) Spec() models.ToolSpec {
	return models.ToolSpec{
		ID:          t.id,
		Sequential:  t.seq,
		InputSchema: []byte(`{"type":"object","properties":{},"additionalProperties":false}`),
	}
}

func (t *namedTool) Execute(ctx context.Context, _ models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if t.tracker != nil {
		t.tracker.enter()
		defer t.tracker.leave()
	}
	if t.arrive != nil {
		t.arrive <- t.id
	}
	if t.hold != nil {
		select {
		case <-t.hold:
		case <-ctx.Done():
			return models.ToolResult{}, ctx.Err()
		}
	}
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: t.id}}}, nil
}

type concurrencyTracker struct {
	mu     sync.Mutex
	active int
	peak   int
}

func (c *concurrencyTracker) enter() {
	c.mu.Lock()
	c.active++
	if c.active > c.peak {
		c.peak = c.active
	}
	c.mu.Unlock()
}

func (c *concurrencyTracker) leave() {
	c.mu.Lock()
	c.active--
	c.mu.Unlock()
}

func (c *concurrencyTracker) activeValue() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active
}

func (c *concurrencyTracker) peakValue() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.peak
}

type stubToolSet struct {
	name  string
	tools []models.Tool
	err   error
	calls int
}

func (s *stubToolSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: s.name} }

func (s *stubToolSet) Tools(_ context.Context) ([]models.Tool, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return s.tools, nil
}

// docTool is a Tool with a description that counts its runs.
type docTool struct {
	id, description string
	effect          models.ToolEffect
	runs            atomic.Int32
}

func (t *docTool) Spec() models.ToolSpec {
	return models.ToolSpec{
		ID: t.id, Description: t.description, Effect: t.effect,
		InputSchema: []byte(`{"type":"object","properties":{},"additionalProperties":false}`),
	}
}

func (t *docTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	t.runs.Add(1)
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "ran " + t.id}}}, nil
}

type describedSet struct {
	name, description string
	tools             []models.Tool
}

func (s *describedSet) Spec() models.ToolSetSpec {
	return models.ToolSetSpec{Name: s.name, Description: s.description}
}

func (s *describedSet) Tools(context.Context) ([]models.Tool, error) { return s.tools, nil }

func ordersSet() (*describedSet, map[string]*docTool) {
	tools := map[string]*docTool{
		"lookup": {id: "lookup", description: "Look up one order by its number", effect: models.ToolEffectRead},
		"list":   {id: "list_open", description: "List the open orders of a customer", effect: models.ToolEffectRead},
		"refund": {id: "refund", description: "Refund a payment for an order", effect: models.ToolEffectWriteExternal},
	}
	return &describedSet{name: "orders", description: "Order lookup and refunds",
		tools: []models.Tool{tools["lookup"], tools["list"], tools["refund"]}}, tools
}

// bigTool returns a Result of size bytes of text.
type bigTool struct{ size int }

func (t bigTool) Spec() models.ToolSpec { return (&scriptedTool{}).Spec() }

func (t bigTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{Executed: true, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: strings.Repeat("x", t.size)}}}, nil
}

// scriptedTool is the Tool "demo.echo": it answers "tool-ok" and counts its
// runs.
type scriptedTool struct {
	calls int
	mu    sync.Mutex
}

func (t *scriptedTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "demo.echo", InputSchema: []byte(`{"type":"object","required":["value"],"properties":{"value":{"type":"string"}},"additionalProperties":false}`)}
}

func (t *scriptedTool) Execute(_ context.Context, _ models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	t.mu.Lock()
	t.calls++
	t.mu.Unlock()
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "tool-ok"}}}, nil
}

func (t *scriptedTool) count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.calls
}

// countingPre is a PreToolUse that allows every call and counts them.
type countingPre struct{ calls atomic.Int32 }

func (p *countingPre) Before(context.Context, models.ToolUse) (PreToolDecision, error) {
	p.calls.Add(1)
	return PreToolDecision{}, nil
}
