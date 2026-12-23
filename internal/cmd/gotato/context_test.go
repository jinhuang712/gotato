package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"

	itext "github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// --min-tokens skips a stretch too short to compact and says so; --keep-messages 0
// (the default) keeps the latest Run's Turns; --recap truncate asks for a Recap.
func TestContextCompactMinTokensAndTheDefaultTail(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	id := h.newSession()
	for _, prompt := range []string{"one", "two", "three"} {
		h.ok("run", "--session", id, "--quiet", prompt)
	}
	type answer struct {
		Replaced       bool   `json:"replaced"`
		Reason         string `json:"reason"`
		MessagesBefore int    `json:"messages_before"`
		MessagesAfter  int    `json:"messages_after"`
		Compaction     *struct {
			Segment     int `json:"segment"`
			ReplacedMsg int `json:"replaced_messages"`
		} `json:"compaction"`
	}
	var skipped answer
	h.mustJSON(h.ok("context", "compact", id, "--min-tokens", "100000", "--json"), &skipped)
	if skipped.Replaced || skipped.Reason != "below_min_tokens" || skipped.Compaction != nil || skipped.MessagesAfter != skipped.MessagesBefore {
		t.Fatalf("below --min-tokens: %+v", skipped)
	}
	if code, _, errOut := h.run("context", "compact", id, "--min-tokens", "-1", "--json"); code != ExitUsage {
		t.Fatalf("a negative --min-tokens exits %d (%s), want usage", code, errOut)
	}
	var done answer
	h.mustJSON(h.ok("context", "compact", id, "--min-tokens", "1", "--json"), &done)
	// No --keep-messages: the latest Run ("three" and its reply) stays, four Messages close.
	if !done.Replaced || done.Compaction == nil || done.Compaction.Segment != 1 || done.Compaction.ReplacedMsg != 4 || done.MessagesAfter != 6 {
		t.Fatalf("compact: %+v", done)
	}
	var again answer
	h.mustJSON(h.ok("context", "compact", id, "--json"), &again)
	if again.Replaced || again.Reason != "nothing_to_close" {
		t.Fatalf("compact again: %+v", again)
	}
	h.ok("run", "--session", id, "--quiet", "four")
	var withRecap struct {
		Compaction struct {
			Recap string `json:"recap"`
		} `json:"compaction"`
	}
	h.mustJSON(h.ok("context", "compact", id, "--recap", "truncate", "--json"), &withRecap)
	if withRecap.Compaction.Recap != "truncate" {
		t.Fatalf("recap = %q", withRecap.Compaction.Recap)
	}
}

// --recap model has the session's Agent write the Recap on the Context the
// next call would send; the default writes none, and a model that does not
// follow the five headings leaves the Segment without one.
func TestContextCompactRecapModelIsAChoice(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	type answer struct {
		Replaced   bool `json:"replaced"`
		Compaction struct {
			Segment int    `json:"segment"`
			Recap   string `json:"recap"`
		} `json:"compaction"`
	}
	for name, tc := range map[string]struct {
		model string
		args  []string
		recap string
	}{
		"default is none":    {"demo", nil, "none"},
		"demo writes one":    {"demo", []string{"--recap", "model"}, "model:demo"},
		"echo does not":      {"echo", []string{"--recap", "model"}, "none"},
		"output limit given": {"demo", []string{"--recap", "model", "--recap-max-tokens", "4000"}, "model:demo"},
	} {
		id := h.newSession("--model", tc.model)
		for _, prompt := range []string{"one", "two", "three"} {
			h.ok("run", "--session", id, "--model", tc.model, "--quiet", prompt)
		}
		var got answer
		h.mustJSON(h.ok(append([]string{"context", "compact", id, "--model", tc.model, "--json"}, tc.args...)...), &got)
		if !got.Replaced || got.Compaction.Segment != 1 || got.Compaction.Recap != tc.recap {
			t.Errorf("%s: %+v, want recap %q", name, got, tc.recap)
		}
		var doc struct {
			Messages []models.Message `json:"messages"`
		}
		h.mustJSON(h.ok("session", "show", id, "--json"), &doc)
		hasRecap := false
		for _, m := range doc.Messages {
			text := models.TextOf(m)
			hasRecap = hasRecap || strings.Contains(text, "<recap n=\"1\">")
			if strings.Contains(text, itext.RecapAskPrefix) {
				t.Errorf("%s: the ask was stored", name)
			}
		}
		if hasRecap != (tc.recap != "none") {
			t.Errorf("%s: recap in the Context = %v", name, hasRecap)
		}
	}
}

// Once a Session has a Segment its tool list holds read_segment, and when the
// Segments pass the default budget (32K tokens, as no model window is known),
// the compaction that closed the last one merges the oldest and says so in
// `merge`; the Context then opens with the merged Segment.
func TestContextCompactMergesTheOldestSegmentsPastTheDefaultBudget(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	id := h.newSession("--model", "echo")

	type inspected struct {
		Request struct {
			Tools    []struct{ ID string } `json:"tools"`
			Messages []struct {
				Parts []struct{ Text string } `json:"parts"`
			} `json:"messages"`
		} `json:"request"`
	}
	toolIDs := func() []string {
		var report inspected
		h.mustJSON(h.ok("context", "inspect", id, "--json"), &report)
		var ids []string
		for _, tool := range report.Request.Tools {
			ids = append(ids, tool.ID)
		}
		return ids
	}
	if !slices.Contains(toolIDs(), "read_segment") {
		t.Fatal("read_segment is not offered from the start")
	}

	type answer struct {
		Replaced bool `json:"replaced"`
		Merge    *struct {
			Merged       bool   `json:"merged"`
			Reason       string `json:"reason"`
			Segment      int    `json:"segment"`
			Replaced     []int  `json:"replaced"`
			Recap        string `json:"recap"`
			BudgetTokens int    `json:"budget_tokens"`
		} `json:"merge"`
	}
	// Each Run is a question just under 1K tokens, so it is not folded, and the echo of it; the default
	// tail keeps the latest Run, so each compaction closes the Run before.
	long := strings.Repeat("a long question about the batch ", 120)
	var merged *answer
	mergedAt := 0
	for run := 1; run <= 18; run++ {
		h.ok("run", "--session", id, "--model", "echo", "--quiet", long)
		if run == 1 {
			continue
		}
		var got answer
		h.mustJSON(h.ok("context", "compact", id, "--model", "echo", "--json"), &got)
		if !got.Replaced {
			t.Fatalf("compaction %d closed nothing: %+v", run-1, got)
		}
		if got.Merge != nil && merged == nil {
			merged, mergedAt = &got, run-1
		}
		if run == 2 {
			if got.Merge != nil {
				t.Fatalf("the first Segment was merged: %+v", got.Merge)
			}
			found := false
			for _, tool := range toolIDs() {
				found = found || tool == "read_segment"
			}
			if !found {
				t.Fatal("read_segment is not offered once the Session has a Segment")
			}
		}
	}
	// Sixteen Segments of about 2K tokens pass 32K; the merge takes the oldest
	// down to half the budget, and the next Segment then fits.
	if merged == nil || mergedAt != 16 || !merged.Merge.Merged || merged.Merge.Segment != 17 || len(merged.Merge.Replaced) < 2 || merged.Merge.Replaced[0] != 1 ||
		merged.Merge.Recap != "digest" || merged.Merge.BudgetTokens != 32000 {
		t.Fatalf("compaction 16 did not merge the oldest: %+v at %d", merged, mergedAt)
	}
	var report inspected
	h.mustJSON(h.ok("context", "inspect", id, "--json"), &report)
	if first := report.Request.Messages[0].Parts[0].Text; !strings.HasPrefix(first, `<segment n="1-`) {
		t.Fatalf("the Context opens with %q, want the merged Segment", first)
	}
	// The originals stay in the Record: the compactions are listed, merge last.
	var doc struct {
		Compactions []struct {
			Segment int   `json:"segment"`
			Merged  []int `json:"merged"`
		} `json:"compactions"`
	}
	h.mustJSON(h.ok("session", "show", id, "--json"), &doc)
	if n := len(doc.Compactions); n != 18 || doc.Compactions[16].Segment != 17 || len(doc.Compactions[16].Merged) < 2 || doc.Compactions[17].Segment != 18 {
		t.Fatalf("compactions = %+v, want 16 closings, the merge, and one more closing", doc.Compactions)
	}
}

// checkInspectedParts checks that the inspection of the Session id sizes its
// instruction, tools, prompt and reply as parts, in JSON and in its text.
func checkInspectedParts(t *testing.T, h *harness, id string) {
	t.Helper()
	var parts struct {
		Parts []struct {
			Kind   string `json:"kind"`
			Tokens int    `json:"tokens"`
		} `json:"parts"`
	}
	h.mustJSON(h.ok("context", "inspect", id, "--json"), &parts)
	sized := map[string]bool{}
	for _, part := range parts.Parts {
		sized[part.Kind] = part.Tokens > 0
	}
	if !sized["instruction"] || !sized["tools"] || !sized["user"] || !sized["reply"] {
		t.Fatalf("parts = %+v", parts)
	}
	text := h.ok("context", "inspect", id)
	for _, want := range []string{"parts (estimate, tokens):", "fixed", "instruction", "tools", "closable", "user", "reply", "%", "compact_ceiling_tokens"} {
		if !strings.Contains(text, want) {
			t.Fatalf("inspect text lacks %q:\n%s", want, text)
		}
	}
}

func TestContextInspectBuildCompact(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	id := h.newSession()
	for _, prompt := range []string{"one", "two", "three"} {
		h.ok("run", "--session", id, "--quiet", prompt)
	}
	type report struct {
		Strategy         string `json:"strategy"`
		SourceMessages   int    `json:"source_messages"`
		SelectedMessages int    `json:"selected_messages"`
		ApproxTokens     int    `json:"approx_tokens"`
		PrefixHash       string `json:"prefix_hash"`
		Request          struct {
			SystemInstructions string                   `json:"system_instructions"`
			Messages           []models.Message         `json:"messages"`
			Tools              []models.ToolSpec        `json:"tools"`
			CacheBreakpoints   []models.CacheBreakpoint `json:"cache_breakpoints"`
		} `json:"request"`
	}
	var first report
	h.mustJSON(h.ok("context", "inspect", id, "--json"), &first)
	if first.Strategy != "full_history" || first.SourceMessages != 6 || first.SelectedMessages != 6 || first.ApproxTokens == 0 || len(first.PrefixHash) != 16 {
		t.Fatalf("report = %+v", first)
	}
	// The two tools of the Agent, and read_result + read_segment, which every Agent with a tool gets from Turn 1.
	if len(first.Request.Tools) != 4 || len(first.Request.CacheBreakpoints) != 3 {
		t.Fatalf("request = %+v", first.Request)
	}
	checkInspectedParts(t, h, id)
	var second report
	h.mustJSON(h.ok("context", "inspect", id, "--json"), &second)
	if second.PrefixHash != first.PrefixHash {
		t.Fatalf("prefix hash unstable: %s vs %s", first.PrefixHash, second.PrefixHash)
	}
	// A Turn's request is its history and nothing else.
	out := h.ok("run", "--session", id, "--events", "jsonl", "four")
	sawBuild := false
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if event, err := core.UnmarshalEvent([]byte(line)); err == nil && event.Kind() == core.EventKindContextBuilt {
			sawBuild = true
			if strings.Contains(line, "panel_bytes") {
				t.Fatalf("context_built still reports panel_bytes: %s", line)
			}
		}
	}
	if !sawBuild {
		t.Fatal("the run emitted no context_built")
	}
	// build prints the request only.
	var built models.ModelRequest
	h.mustJSON(h.ok("context", "build", id, "--json"), &built)
	if len(built.Messages) != 8 || built.SystemInstructions == "" {
		t.Fatalf("built = %+v", built)
	}
	var result struct {
		Replaced       bool `json:"replaced"`
		MessagesBefore int  `json:"messages_before"`
		MessagesAfter  int  `json:"messages_after"`
		TokensBefore   int  `json:"tokens_before"`
		TokensAfter    int  `json:"tokens_after"`
		Compaction     struct {
			Segment int    `json:"segment"`
			Recap   string `json:"recap"`
		} `json:"compaction"`
	}
	// Three Runs close into Segment 1 (six Messages), two stay.
	h.mustJSON(h.ok("context", "compact", id, "--keep-messages", "2", "--json"), &result)
	if !result.Replaced || result.MessagesBefore != 8 || result.MessagesAfter != 8 || result.Compaction.Segment != 1 || result.Compaction.Recap != "none" {
		t.Fatalf("compact = %+v", result)
	}
	var doc struct {
		Messages    []models.Message `json:"messages"`
		Compactions []any            `json:"compactions"`
	}
	h.mustJSON(h.ok("session", "show", id, "--json"), &doc)
	if len(doc.Messages) != 8 || len(doc.Compactions) != 1 {
		t.Fatalf("doc after compact: %d messages, %d compactions", len(doc.Messages), len(doc.Compactions))
	}
	// The compacted session keeps running.
	var outcome runOutcome
	h.mustJSON(h.ok("run", "--session", id, "--json", "five"), &outcome)
	if outcome.Status != core.RunStatusCompleted || outcome.Messages != 10 {
		t.Fatalf("run after compact = %+v", outcome)
	}
}

func TestAutoCompactViaCLI(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	id := h.newSession("--compact-ceiling", "20000")
	var outcome runOutcome
	compacted := false
	for i := 0; i < 8 && !compacted; i++ {
		// A prompt past 1K tokens is folded in a Segment, so a compaction shrinks it.
		h.mustJSON(h.ok("run", "--session", id, "--json", strings.Repeat("word ", 4000)), &outcome)
		compacted = outcome.Compacted
	}
	if !compacted {
		t.Fatalf("auto compaction never triggered: %+v", outcome)
	}
	var doc struct {
		Compactions []any `json:"compactions"`
	}
	h.mustJSON(h.ok("session", "show", id, "--json"), &doc)
	if len(doc.Compactions) == 0 {
		t.Fatal("no compaction recorded")
	}
}

func TestContextInspectShowsTheCeiling(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	id := h.newSession()
	var fields map[string]any
	h.mustJSON(h.ok("context", "inspect", id, "--json"), &fields)
	if got, ok := fields["compact_ceiling_tokens"]; !ok || got != float64(0) {
		t.Fatalf("json compact_ceiling_tokens = %v, present %v; want 0", got, ok)
	}
	if text := h.ok("context", "inspect", id); !strings.Contains(text, "compact_ceiling_tokens 0 (off") {
		t.Fatalf("text output has no ceiling line:\n%s", text)
	}
	if text := h.ok("context", "inspect", h.newSession("--compact-ceiling", "20000")); !strings.Contains(text, "compact_ceiling_tokens 20000\n") {
		t.Fatalf("text output = %s", text)
	}
}
