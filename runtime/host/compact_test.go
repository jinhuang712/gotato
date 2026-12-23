package host_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// windowedEcho is a Model that says how large its window is, and where its
// higher price starts.
type windowedEcho struct {
	testkit.EchoModel

	window, tier int
}

func (m windowedEcho) Config() models.ModelConfig {
	return models.ModelConfig{Facts: models.ModelFacts{Window: models.WindowTokens(m.window), PriceTierTokens: m.tier}}
}

// A compaction on demand takes what the call leaves unset from the Agent: its
// Recap writer, its time zone, and the Model's window.
func TestRunnerCompactTakesTheAgentsCompactionSettings(t *testing.T) {
	t.Parallel()
	zone := time.FixedZone("UTC+8", 8*3600)
	agent := profile.AgentProfile{Name: "echo", Model: windowedEcho{window: 1 << 20}, Compact: compaction.Compactor{CompactPolicy: compaction.CompactPolicy{Location: zone}, Recap: compaction.TruncateRecap{}}}
	runner, st := newRunner(t, agent)
	ctx := context.Background()
	var id string
	for _, prompt := range []string{"one", "two", "three"} {
		result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: prompt})
		if err != nil {
			t.Fatal(err)
		}
		id = result.SessionID
	}
	skipped, err := runner.Compact(ctx, id, compaction.CompactConfig{MinTokens: 1 << 20})
	if err != nil || skipped.Replaced || skipped.Reason != compaction.CompactReasonBelowMinTokens {
		t.Fatalf("below min_tokens = %+v, %v", skipped, err)
	}
	result, err := runner.Compact(ctx, id, compaction.CompactConfig{})
	if err != nil || !result.Replaced || result.Compaction.Recap != "truncate" {
		t.Fatalf("compact = %+v, %v", result, err)
	}
	rec, err := store.View(ctx, st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	segments := rec.Segments()
	if len(segments) != 1 || !strings.Contains(models.TextOf(segments[0].Messages[0]), "+08:00") {
		t.Fatalf("Segments = %+v, want times in the Agent's zone", segments)
	}
	if tail := rec.Tail(); len(tail) != 2 || models.TextOf(tail[0]) != "three" {
		t.Fatalf("tail = %+v, want the latest Run", tail)
	}
}

// A model that says its window is compacted past the default ceiling, the
// window less its reserve, with no ceiling set; the Agent's own ceiling wins,
// and a ceiling stored in a Session's metadata is ignored.
func TestTheModelsWindowGivesTheDefaultCeiling(t *testing.T) {
	t.Parallel()
	runner, store := newRunner(t,
		profile.AgentProfile{Name: "echo", Model: windowedEcho{window: 200_000}},
		profile.AgentProfile{Name: "capped", Model: windowedEcho{window: 200_000}, Compact: compaction.Compactor{CompactPolicy: compaction.CompactPolicy{CeilingTokens: 9000}}})
	ctx := context.Background()
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	report, err := runner.Inspect(ctx, first.SessionID, host.InspectConfig{})
	if err != nil || report.CompactCeilingTokens != 180_000 {
		t.Fatalf("ceiling = %d, %v; want 180000 from the window", report.CompactCeilingTokens, err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Agent: "capped", Prompt: "again"}); err != nil {
		t.Fatal(err)
	}
	if report, err = runner.Inspect(ctx, first.SessionID, host.InspectConfig{}); err != nil || report.CompactCeilingTokens != 9000 {
		t.Fatalf("ceiling = %d, %v; want the Agent's 9000", report.CompactCeilingTokens, err)
	}
	// A Record of an earlier version may still carry a ceiling of its own; the
	// Runner ignores it, and the window gives the ceiling.
	old := plant(t, store, record.WithMetadata(map[string]string{metaAgentKey: "echo", metaCeilingKey: "100"}))
	if report, err = runner.Inspect(ctx, old, host.InspectConfig{}); err != nil || report.CompactCeilingTokens != 180_000 {
		t.Fatalf("ceiling = %d, %v; want 180000: a stored ceiling is ignored", report.CompactCeilingTokens, err)
	}
	// Without a window there is no ceiling.
	plain, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
	one, err := plain.Run(ctx, host.RunRequest{Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if report, err = plain.Inspect(ctx, one.SessionID, host.InspectConfig{}); err != nil || report.CompactCeilingTokens != 0 {
		t.Fatalf("ceiling = %d, %v; want none", report.CompactCeilingTokens, err)
	}
}

// A model that says where its higher price starts gives the soft ceiling, so a
// Session past it compacts at the start of a Run; an Agent's negative soft
// ceiling turns it off.
func TestTheModelsPriceTierGivesTheSoftCeiling(t *testing.T) {
	t.Parallel()
	runner, st := newRunner(t,
		profile.AgentProfile{Name: "tiered", Model: windowedEcho{window: 200_000, tier: 50}},
		profile.AgentProfile{Name: "flat", Model: windowedEcho{window: 200_000, tier: 50}, Compact: compaction.Compactor{CompactPolicy: compaction.CompactPolicy{SoftCeilingTokens: -1}}})
	ctx := context.Background()
	for agent, want := range map[string]bool{"tiered": true, "flat": false} {
		var id string
		for _, word := range []string{"one", "two", "three"} {
			result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Agent: agent, Prompt: strings.Repeat(word+" ", 100)})
			if err != nil {
				t.Fatal(err)
			}
			id = result.SessionID
		}
		rec, err := store.View(ctx, st.Records, id)
		if err != nil {
			t.Fatal(err)
		}
		compacted := false
		for _, event := range rec.Events() {
			if ended, ok := event.(core.CompactionEnded); ok && ended.Why == core.CompactionWhyPastSoftCeiling {
				compacted = true
			}
		}
		if compacted != want {
			t.Errorf("%s: compacted past the soft ceiling = %v, want %v", agent, compacted, want)
		}
		// The inspection puts the soft ceiling and the window beside the parts.
		report, err := runner.Inspect(ctx, id, host.InspectConfig{})
		if err != nil {
			t.Fatal(err)
		}
		soft := map[bool]int{true: 50, false: 0}[want]
		if report.CompactSoftCeilingTokens != soft || report.WindowTokens != 200_000 || len(report.Parts) == 0 {
			t.Errorf("%s: soft ceiling %d, window %d, %d parts; want %d, 200000 and some",
				agent, report.CompactSoftCeilingTokens, report.WindowTokens, len(report.Parts), soft)
		}
	}
}

// A model priced alike at every size has a soft ceiling of 400K tokens when its
// ceiling is higher; a price tier, and the Agent's own, come before it.
func TestAModelPricedAlikeHasTheDefaultSoftCeiling(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		model  windowedEcho
		policy compaction.CompactPolicy
		want   int
	}{
		{"a large window", windowedEcho{window: 1_000_000}, compaction.CompactPolicy{}, 400_000},
		{"a price tier", windowedEcho{window: 1_000_000, tier: 100_000}, compaction.CompactPolicy{}, 100_000},
		{"the Agent's own", windowedEcho{window: 1_000_000, tier: 100_000}, compaction.CompactPolicy{SoftCeilingTokens: 600_000}, 600_000},
		{"turned off", windowedEcho{window: 1_000_000}, compaction.CompactPolicy{SoftCeilingTokens: -1}, 0},
		{"a ceiling below it", windowedEcho{window: 200_000}, compaction.CompactPolicy{}, 0},
		{"the Agent's ceiling below it", windowedEcho{window: 1_000_000}, compaction.CompactPolicy{CeilingTokens: 300_000}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: c.model, Compact: compaction.Compactor{CompactPolicy: c.policy}})
			first, err := runner.Run(context.Background(), host.RunRequest{Prompt: "hi"})
			if err != nil {
				t.Fatal(err)
			}
			report, err := runner.Inspect(context.Background(), first.SessionID, host.InspectConfig{})
			if err != nil || report.CompactSoftCeilingTokens != c.want {
				t.Fatalf("soft ceiling = %d, %v; want %d", report.CompactSoftCeilingTokens, err, c.want)
			}
		})
	}
}

// A ModelRecap written as a pointer gets the Agent's Model like the value does.
func TestRunnerCompactFillsTheModelOfAPointerModelRecap(t *testing.T) {
	t.Parallel()
	recap := &compaction.ModelRecap{}
	runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: windowedEcho{window: 1 << 20}, Compact: compaction.Compactor{Recap: recap}})
	ctx := context.Background()
	var id string
	for _, prompt := range []string{"one", "two", "three"} {
		result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: prompt})
		if err != nil {
			t.Fatal(err)
		}
		id = result.SessionID
	}
	result, err := runner.Compact(ctx, id, compaction.CompactConfig{})
	if errors.Is(err, compaction.ErrNoRecapModel) {
		t.Fatalf("compact = %+v, %v: the pointer ModelRecap got no Model", result, err)
	}
	if recap.Model != nil {
		t.Fatal("the caller's ModelRecap was changed")
	}
}
