package desktop_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// pricedModel is the model that says it answered, one of the built-in catalog.
const pricedModel = "claude-haiku-5-5"

// recapAsk starts the message that asks a model for a Recap.
const recapAsk = "Write a recap of"

// cachedModel answers as a provider with a prompt cache: a request reads what
// it shares with the request before it, and writes the rest. It keeps what it
// said each request used.
type cachedModel struct {
	*testkit.FuncModel

	mu     sync.Mutex
	before string
	used   []models.Usage
}

func newCachedModel(t *testing.T) *cachedModel {
	t.Helper()
	m := &cachedModel{}
	m.FuncModel = testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		usage := models.ModelEvent{Kind: models.ModelEventKindUsage, Usage: m.uses(t, request), Model: pricedModel}
		return append(testkit.Script{usage}, noteReply(t, request)...), nil
	})
	return m
}

// Config states the window and the cache of the model.
func (*cachedModel) Config() models.ModelConfig {
	return models.ModelConfig{Facts: models.ModelFacts{Window: models.WindowTokens(200_000)}}
}

// uses is what a request uses, in tokens of four bytes.
func (m *cachedModel) uses(t *testing.T, request models.ModelRequest) models.Usage {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	// The outputs differ from each other and from every other figure of the ledger.
	const bytesPerToken, fresh, firstOutput = 4, 3, 701
	raw, err := json.Marshal([]any{request.SystemInstructions, request.Tools, request.Messages})
	if err != nil {
		t.Error(err)
	}
	prompt, shared := string(raw), 0
	for shared < min(len(prompt), len(m.before)) && prompt[shared] == m.before[shared] {
		shared++
	}
	m.before = prompt
	input, read := uint64(len(prompt)/bytesPerToken), uint64(shared/bytesPerToken)
	usage := models.Usage{InputTokens: input, OutputTokens: uint64(firstOutput + len(m.used)), CacheReadTokens: read, CacheWriteTokens: input - read - min(fresh, input-read)}
	m.used = append(m.used, usage)
	return usage
}

// forget has the provider lose its cache, so the next request reuses nothing.
func (m *cachedModel) forget() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.before = ""
}

// turns are the requests of the Turns, without those that asked for a Recap,
// and what each used. A request that came in and has no usage yet is not one of
// them.
func (m *cachedModel) turns() (requests []models.ModelRequest, used []models.Usage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, request := range m.Requests()[:len(m.used)] {
		if !strings.HasPrefix(models.TextOf(request.Messages[len(request.Messages)-1]), recapAsk) {
			requests, used = append(requests, request), append(used, m.used[i])
		}
	}
	return requests, used
}

// total is what every request used together, those for a Recap included.
func (m *cachedModel) total() models.Usage {
	m.mu.Lock()
	defer m.mu.Unlock()
	var sum models.Usage
	for _, u := range m.used {
		sum.InputTokens += u.InputTokens
		sum.OutputTokens += u.OutputTokens
		sum.CacheReadTokens += u.CacheReadTokens
		sum.CacheWriteTokens += u.CacheWriteTokens
	}
	return sum
}

// noteReply reads the note when the person asks for it, writes a Recap when
// asked for one, and else answers with the number of messages it was sent.
func noteReply(t *testing.T, request models.ModelRequest) testkit.Script {
	t.Helper()
	last := request.Messages[len(request.Messages)-1]
	switch text := models.TextOf(last); {
	case strings.HasPrefix(text, recapAsk):
		return testkit.Text("## What happened\n- The note was read.\n\n## Key facts\n- The note says hello.\n")
	case last.Role == models.RoleUser && strings.Contains(text, "Read the note"):
		id := fmt.Sprintf("read-%d", len(request.Messages))
		return testkit.ToolCalls(toolCall(t, id, contract.ToolRead, contract.ReadArgs{Path: "notes.txt"}))
	}
	return testkit.Text(answerTo(request))
}

func answerTo(request models.ModelRequest) string {
	return fmt.Sprintf("Answer after %d messages.", len(request.Messages))
}
