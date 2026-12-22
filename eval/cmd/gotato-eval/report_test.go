package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/trace"
)

// trialLine is a trial of id with the given readings, run under variant.
func trialLine(id string, trial int, pass bool, requests int, cost float64, edits int, variant string) line {
	return line{
		Task: id, Trial: trial, Dir: id,
		Metrics: metrics.Result{Pass: pass, Requests: requests, CostUSD: &cost, Counts: map[string]int{"edits": edits}},
		Trace: trace.Trace{
			Calls: []trace.Call{{Tool: "edit", Arguments: `{"path":"a"}`}},
			Final: trace.Final{Text: "done"},
			Env:   trace.Env{Variant: variant, Commit: "0123456789abcdef", Model: "p/m"},
		},
	}
}

// writeRun writes lines as a run's trials.jsonl in a new folder, and
// returns the folder.
func writeRun(t *testing.T, lines ...line) string {
	t.Helper()
	dir := t.TempDir()
	for _, l := range lines {
		if err := appendLine(filepath.Join(dir, trialsFile), l); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A task's row is the median of each reading with its spread, a reading no
// trial reports is shown as absent, the counts go under the table, and the
// last line is the run's total.
func TestReportReadsMedians(t *testing.T) {
	dir := writeRun(t,
		trialLine("a", 1, true, 4, 0.5, 2, ""),
		trialLine("a", 2, false, 10, 1, 6, ""),
		trialLine("a", 3, true, 6, 1.5, 3, ""),
		trialLine("b", 1, true, 7, 1, 1, ""),
	)
	var out strings.Builder
	if err := reportCommand([]string{dir}, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"2/3", "6 [4–10]", "$1.0000 [$0.5000–$1.5000]", "a: edits=3 [2–6]", "b: edits=1\n",
		"total: 4 trials, 3 passes, $4.0000 spent, $1.3333 per pass"} {
		if !strings.Contains(text, want) {
			t.Errorf("the report does not hold %q:\n%s", want, text)
		}
	}
	rowB := text[strings.Index(text, "\nb ")+1:]
	if strings.Contains(rowB[:strings.Index(rowB, "\n")], "[") {
		t.Errorf("a task of one trial shows a spread:\n%s", text)
	}
}

// --json prints the same structure: the sum spent, and a spread per
// reading, with no reading that no trial reports.
func TestReportAsJSON(t *testing.T) {
	dir := writeRun(t, trialLine("a", 1, true, 4, 0.5, 2, ""), trialLine("a", 2, true, 8, 1.5, 2, ""))
	var out strings.Builder
	if err := reportCommand([]string{"--json", dir}, &out); err != nil {
		t.Fatal(err)
	}
	var rep runReport
	if err := json.Unmarshal([]byte(out.String()), &rep); err != nil {
		t.Fatal(err)
	}
	a := rep.Tasks[0]
	if *a.CostUSD != 2 || a.Readings["requests"] != (metrics.Spread{Median: 6, Min: 4, Max: 8, N: 2}) {
		t.Errorf("task a: cost %v, readings %+v", *a.CostUSD, a.Readings)
	}
	if _, ok := a.Readings["wall_seconds"]; ok {
		t.Error("a reading no trial reports is present")
	}
	if rep.Total.Trials != 2 || *rep.Total.CostPerSuccess != 1 {
		t.Errorf("total %+v", rep.Total)
	}
}

func TestReportShowsCompactionSecondsColumn(t *testing.T) {
	l := trialLine("compact-task", 1, true, 10, 0.25, 0, "")
	secs := 12.8
	l.Metrics.Compactions = 1
	l.Metrics.CompactionSeconds = &secs
	dir := writeRun(t, l)
	var out strings.Builder
	if err := reportCommand([]string{dir}, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "COMPACTION S") || !strings.Contains(text, "12.8") {
		t.Errorf("report missing COMPACTION S or 12.8:\n%s", text)
	}
}

// These readings come from the saved trace, including for runs made before
// the report displayed them. Missing measurements must not look like zero.
func TestContextReadingsFromSavedTraces(t *testing.T) {
	l := trialLine("long", 1, true, 3, 0.01, 0, "")
	zero, first, second := 0, 400, 15
	l.Trace.Requests = []trace.Request{{ToolResultBytes: &zero}, {ToolResultBytes: &first}, {ToolResultBytes: &second}}
	l.Trace.Marks = []trace.Mark{
		{Kind: trace.MarkCompaction, TokensBefore: 950, TokensAfter: 450},
		{Kind: trace.MarkCompactionFailed, Cause: "canceled"},
		{Kind: trace.MarkCompaction, Merged: 2, TokensBefore: 450, TokensAfter: 470, RecapError: "empty_recap"},
	}
	old := trialLine("long", 2, true, 2, 0.01, 0, "")
	old.Trace.Requests = []trace.Request{{ToolResultBytes: &first}, {}}
	old.Trace.Marks = []trace.Mark{{Kind: trace.MarkCompaction}}
	got := summarize([]line{stripped(l), old}).Tasks[0].Readings
	for key, want := range map[string]float64{"tool_result_bytes": 415, "compaction_tokens_removed": 480} {
		if v := got[key]; v.N != 1 || v.Median != want {
			t.Errorf("%s = %+v, want a single measurement of %g", key, v, want)
		}
	}
}

func TestReportShowsSubagentAndPeakContextColumns(t *testing.T) {
	l := trialLine("sub-task", 1, true, 5, 0.015, 0, "")
	peak := 24500
	subCost := 0.0042
	spawnMS := 29.5
	l.Metrics.PeakContextTokens = &peak
	l.Metrics.Subagents = 3
	l.Metrics.SubagentTurns = 7
	l.Metrics.SubagentCostUSD = &subCost
	l.Metrics.SpawnLatencyMS = &spawnMS
	dir := writeRun(t, l)
	var out strings.Builder
	if err := reportCommand([]string{dir}, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"PEAK CTX", "SUBAGENTS", "SUB TURNS", "SUB COST", "SPAWN MS", "24500", "$0.0042", "29.5"} {
		if !strings.Contains(text, want) {
			t.Errorf("report missing %q:\n%s", want, text)
		}
	}
}
