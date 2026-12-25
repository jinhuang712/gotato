package host_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// tooLongError is a provider's refusal of a request as too long.
type tooLongError struct{}

func (tooLongError) Error() string         { return "the prompt is too long" }
func (tooLongError) ContextOverflow() bool { return true }

// refusingRecap is recapModel that refuses the first request holding refuse.
func refusingRecap(refuse string) *testkit.FuncModel {
	refused := false
	return testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		if isAsk(request) {
			return testkit.Text(agentRecap), nil
		}
		if !refused && strings.Contains(said(request), refuse) {
			refused = true
			return nil, tooLongError{}
		}
		return testkit.Text("ok"), nil
	})
}

// said is the text of every Message of request.
func said(request models.ModelRequest) string {
	var b strings.Builder
	for _, message := range request.Messages {
		b.WriteString(models.TextOf(message) + "\n")
	}
	return b.String()
}

// withoutSecret is a team's ContextBuilder that hides a word from the model.
func withoutSecret(_ context.Context, snapshot core.ContextSnapshot) (core.ModelContext, error) {
	for i, message := range snapshot.Messages {
		for j, part := range message.Parts {
			snapshot.Messages[i].Parts[j].Text = strings.ReplaceAll(part.Text, "S3CRET", "[hidden]")
		}
	}
	return core.ModelContext{SystemInstructions: snapshot.SystemInstructions, Messages: snapshot.Messages}, nil
}

// The request for a Recap holds what closes, as the Agent's ContextBuilder lays
// it out, and not the prompt that waits for its reply: a model answered that
// prompt in place of the Recap. It is so before the first call of a Run and
// after a provider refused the Run's request as too long.
func TestARecapIsAskedForWithoutThePromptThatWaits(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		refuse  string
		ceiling int
		why     core.CompactionWhy
	}{
		"past the ceiling": {refuse: "nothing", ceiling: 1000, why: core.CompactionWhyPastCeiling},
		"refused":          {refuse: "which files", ceiling: -1, why: core.CompactionWhyOverflow},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, model := testkit.MemStore(), refusingRecap(tc.refuse)
			runner := runnerOf(t, host.Config{Store: st, DefaultAgent: "a", Warm: host.WarmPolicy{NoIdleCompaction: true}, Profiles: registry(t, profile.AgentProfile{
				Name: "a", Model: model, ContextBuilder: core.ContextBuilderFunc(withoutSecret),
				Compact: compaction.Compactor{CeilingTokens: tc.ceiling, Recap: compaction.ModelRecap{}},
			})})
			id := runOn(t, runner, "", "the key is S3CRET").SessionID
			runOn(t, runner, id, strings.Repeat("two ", 500))
			runOn(t, runner, id, strings.Repeat("three ", 500)+"which files did you edit?")
			if got := whysOf(t, st, id); len(got) != 1 || got[0] != tc.why {
				t.Fatalf("compactions = %v, want one %s", got, tc.why)
			}
			asks := 0
			for _, request := range model.Requests() {
				if !isAsk(request) {
					continue
				}
				asks++
				if text := said(request); strings.Contains(text, "S3CRET") || strings.Contains(text, "which files") || !strings.Contains(text, "[hidden]") {
					t.Errorf("the request for a Recap says %.300q", text)
				}
			}
			if asks != 1 || viewOf(t, st, id).Segments()[0].Recap == "" {
				t.Errorf("%d asks for a Recap, want one that gave it", asks)
			}
		})
	}
}
