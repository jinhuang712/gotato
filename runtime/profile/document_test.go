package profile_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/profile"
)

func TestAStoredDocumentMustBeWhatItSays(t *testing.T) {
	ctx := context.Background()
	for name, doc := range map[string]string{
		"unknown field": `{"model":"a","tools_and_more":["x"]}`,
		"other name":    `{"name":"other","model":"a"}`,
		"bad timeout":   `{"model":"a","run_timeout":"soon"}`,
		"bad cap":       `{"model":"a","max_effect":"root"}`,
		"bad mode":      `{"model":"a","toolsets":[{"name":"docs","mode":"wide"}]}`,
		"bad zone":      `{"model":"a","compact":{"location":"Mars/Base"}}`,
		"trailing":      `{"model":"a"} {}`,
		"trailing end":  `{"model":"a"}]}`,
		"not json":      `model: a`,
	} {
		reg := profile.NewRegistry(catalog(t))
		if err := reg.RegisterAgentProfileWithStore("p", definitionsWith(t, profile.KindAgentProfile, "p", doc)); err != nil {
			t.Fatal(err)
		}
		if _, err := reg.AgentProfile(ctx, "p"); !models.IsCode(err, models.CodeInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A profile that says nothing of its compaction leaves it out of its document,
// so the policy of the host that reads it holds.
func TestADocumentLeavesOutACompactionThatSetsNothing(t *testing.T) {
	t.Parallel()
	p := inline()
	p.Compact = compaction.Compactor{}
	doc, err := profile.EncodeAgentProfile(p)
	if err != nil || strings.Contains(string(doc), "compact") {
		t.Errorf("document = %s, %v; want no compaction", doc, err)
	}
}

func TestAgentProfileDocumentRoundTrips(t *testing.T) {
	p := inline()
	p.Limits = &core.Limits{MaxMessages: 7}
	p.Compact.SoftCeilingTokens = -1
	doc, err := profile.EncodeAgentProfile(p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := profile.DecodeAgentProfile("writer", doc, catalog(t))
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "writer" || got.ModelName != "a" || got.Instruction != "write" || len(got.Tools) != 2 || len(got.ToolSets) != 2 ||
		got.ToolSets[1].Mode != profile.ToolSetFolded || got.MaxEffect != p.MaxEffect || got.RunTimeout != p.RunTimeout ||
		got.Sampling != p.Sampling || got.Limits.MaxMessages != 7 || got.Compact.SoftCeilingTokens != -1 {
		t.Fatalf("%+v", got)
	}
	for name, mutate := range map[string]func(*profile.AgentProfile){
		"tool sources":  func(p *profile.AgentProfile) { p.ToolSources = []core.ToolSource{core.ToolSource(nil)} },
		"extension":     func(p *profile.AgentProfile) { p.Extensions = []any{1} },
		"read back":     func(p *profile.AgentProfile) { p.ReadBack = noReadBack{} },
		"context":       func(p *profile.AgentProfile) { p.ContextBuilder = core.FullHistoryContext() },
		"nameless zone": func(p *profile.AgentProfile) { p.Compact.Location = time.FixedZone("", 3600) },
		"unknown zone":  func(p *profile.AgentProfile) { p.Compact.Location = time.FixedZone("X", 3600) },
		"local zone":    func(p *profile.AgentProfile) { p.Compact.Location = time.Local },
		"no model name": func(p *profile.AgentProfile) { p.ModelName = "" },
	} {
		bad := inline()
		mutate(&bad)
		if _, err := profile.EncodeAgentProfile(bad); !errors.Is(err, profile.ErrNotData) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTaskSpecDocumentRoundTrips(t *testing.T) {
	temp := 0.2
	spec := profile.TaskSpec{Name: "daily", Profile: "writer", Background: "Today: report.", Tools: []string{"search"}, ToolSets: []string{},
		MaxEffect: models.ToolEffectRead, RunTimeout: time.Minute, Sampling: models.Sampling{MaxTokens: 9, Temperature: &temp}}
	doc, err := encodeTaskSpec(spec)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeTaskSpec("daily", doc)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "daily" || got.Profile != "writer" || got.Background != spec.Background || !slices.Equal(got.Tools, spec.Tools) ||
		got.Tools == nil || got.ToolSets == nil || len(got.ToolSets) != 0 || got.MaxEffect != spec.MaxEffect || got.RunTimeout != time.Minute ||
		got.Sampling.MaxTokens != 9 || *got.Sampling.Temperature != 0.2 {
		t.Fatalf("%+v", got)
	}
	bare, err := decodeTaskSpec("t", []byte(`{"profile":"p"}`))
	if err != nil || bare.Tools != nil || bare.ToolSets != nil {
		t.Fatalf("absent tools keep all (nil): %+v, %v", bare, err)
	}
	if _, err := decodeTaskSpec("t", []byte(`{"profile":"p","facts":{}}`)); err == nil {
		t.Fatal("a TaskSpec cannot carry a model's Facts")
	}
}
