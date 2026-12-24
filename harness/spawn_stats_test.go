package harness

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestSpawnWaitEmitsZeroTokenTelemetryMetadata(t *testing.T) {
	t.Parallel()
	probe := testkit.NewFakeTool("child_probe", "probe-ok")
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		results := testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "telemetry-parent") && len(results) == 0:
			return testkit.ToolCalls(
				spawnOf(t, "sp-ok", contract.SpawnArgs{Prompt: "worker-stats"}),
				spawnOf(t, "sp-bg", contract.SpawnArgs{Prompt: "worker-bg", Mode: contract.SpawnModeNotify}),
				spawnOf(t, "sp-fail", contract.SpawnArgs{Prompt: "worker-fail"}),
			), nil
		case strings.Contains(user, "telemetry-parent"):
			return testkit.Text("parent-done"), nil
		case strings.Contains(user, "worker-stats") && len(results) == 0:
			return withUsage(
				testkit.ToolCalls(models.ToolCall{ID: "p1", ToolID: "child_probe", Arguments: json.RawMessage(`{}`)}),
				models.Usage{InputTokens: 1200, OutputTokens: 80, CacheReadTokens: 1000, CacheWriteTokens: 50},
			), nil
		case strings.Contains(user, "worker-stats"):
			return withUsage(
				testkit.Text("worker-finished"),
				models.Usage{InputTokens: 1500, OutputTokens: 40, CacheReadTokens: 1200},
			), nil
		case strings.Contains(user, "worker-fail"):
			return testkit.Script{}, errors.New("boom-child")
		default:
			return testkit.Text("bg-done"), nil
		}
	}, func(c *testConfig) {
		c.Tools = []models.Tool{probe}
	})

	ws := t.TempDir()
	parent := r.create(ws)
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "telemetry-parent"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "parent completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) >= 1 })

	trOK, _ := r.findToolResult(parent.ID, "sp-ok")
	if trOK == nil {
		t.Fatal("missing sp-ok tool result")
	}
	wantMeta := map[string]string{
		contract.MetaSpawnMode:        contract.SpawnModeWait,
		contract.MetaRunStatus:        string(core.RunStatusCompleted),
		contract.MetaChildTurns:       "2",
		contract.MetaChildToolCalls:   "1",
		contract.MetaInputTokens:      "2700",
		contract.MetaOutputTokens:     "120",
		contract.MetaCacheReadTokens:  "2200",
		contract.MetaCacheWriteTokens: "50",
		contract.MetaChildPeakTokens:  "1500",
	}
	for k, want := range wantMeta {
		if got := trOK.Metadata[k]; got != want {
			t.Errorf("sp-ok metadata[%s] = %q, want %q (all=%v)", k, got, want, trOK.Metadata)
		}
	}
	assertValidLatencyMeta(t, trOK.Metadata, "sp-ok")

	trBG, _ := r.findToolResult(parent.ID, "sp-bg")
	if trBG == nil {
		t.Fatal("missing sp-bg tool result")
	}
	assertValidLatencyMeta(t, trBG.Metadata, "sp-bg")

	trFail, _ := r.findToolResult(parent.ID, "sp-fail")
	if trFail == nil {
		t.Fatal("missing sp-fail tool result")
	}
	assertValidLatencyMeta(t, trFail.Metadata, "sp-fail")
}

func withUsage(s testkit.Script, u models.Usage) testkit.Script {
	s[len(s)-1].Usage = u
	return s
}

func assertValidLatencyMeta(t *testing.T, meta map[string]string, label string) {
	t.Helper()
	raw := meta[contract.MetaSpawnLatencyMS]
	lat, err := strconv.ParseFloat(raw, 64)
	if err != nil || lat < 0 {
		t.Errorf("%s %s = %q (err=%v), want non-negative float", label, contract.MetaSpawnLatencyMS, raw, err)
	}
}

func TestSpawnStatsIncludesCompactionRecapAndCutOffUsage(t *testing.T) {
	t.Parallel()
	stats := newSpawnStats(time.Now().Add(-5*time.Millisecond), nil)
	stats.observe(core.RunStarted{})
	stats.observe(core.TurnStarted{})
	// One Turn, whose first reply broke off and was sent for again.
	stats.observe(core.ReplyCutOff{Message: models.Message{Usage: models.Usage{InputTokens: 900, CacheReadTokens: 500}}})
	stats.observe(core.ReplyEnded{Message: models.Message{Usage: models.Usage{OutputTokens: 30}}})
	stats.observe(core.CompactionEnded{
		Compaction: &core.Compaction{
			RecapUsage: &models.Usage{InputTokens: 2000, OutputTokens: 150, CacheWriteTokens: 100},
		},
	})
	stats.observe(core.CompactionFailed{
		RecapUsage: &models.Usage{InputTokens: 400, OutputTokens: 20},
	})
	meta := map[string]string{}
	stats.writeMetadata(meta)
	want := map[string]string{
		contract.MetaChildTurns:       "1",
		contract.MetaInputTokens:      "3300",
		contract.MetaOutputTokens:     "200",
		contract.MetaCacheReadTokens:  "500",
		contract.MetaCacheWriteTokens: "100",
		contract.MetaChildPeakTokens:  "2000",
	}
	for k, w := range want {
		if got := meta[k]; got != w {
			t.Errorf("meta[%s] = %q, want %q", k, got, w)
		}
	}
	assertValidLatencyMeta(t, meta, "recap-stats")

	// The Run counts a reply that was replaced and left no Event of its own.
	stats.observe(core.RunEnded{Usage: models.Usage{InputTokens: 1800, OutputTokens: 70, CacheReadTokens: 500}})
	stats.writeMetadata(meta)
	if in, out := meta[contract.MetaInputTokens], meta[contract.MetaOutputTokens]; in != "4200" || out != "240" {
		t.Errorf("once the Run ended, it used %s tokens in and %s out, want its 1800 and 70 with the Recaps", in, out)
	}
}
