package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/trace"
)

// trialSpec is what tells one test trial from another: the trial of a task,
// its readings, and the variant it ran under.
type trialSpec struct {
	task     string
	trial    int
	pass     bool
	requests int
	cost     float64
	edits    int
	variant  string
}

// trialOf is the trial that s describes.
func trialOf(s trialSpec) trial {
	return trial{
		Task: s.task, Trial: s.trial, Dir: s.task,
		Metrics: metrics.Result{Pass: s.pass, Requests: s.requests, CostUSD: &s.cost, Counts: map[string]int{"edits": s.edits}},
		Trace: trace.Trace{
			Calls: []trace.Call{{Tool: "edit", Arguments: `{"path":"a"}`}},
			Final: trace.Final{Text: "done"},
			Env:   trace.Env{Variant: s.variant, Commit: "0123456789abcdef", Model: "p/m"},
		},
	}
}

// writeRun writes trials as a run's trials.jsonl in a new folder, and returns
// the folder.
func writeRun(t *testing.T, trials ...trial) string {
	t.Helper()
	dir := t.TempDir()
	for _, l := range trials {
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
		trialOf(trialSpec{task: "a", trial: 1, pass: true, requests: 4, cost: 0.5, edits: 2}),
		trialOf(trialSpec{task: "a", trial: 2, requests: 10, cost: 1, edits: 6}),
		trialOf(trialSpec{task: "a", trial: 3, pass: true, requests: 6, cost: 1.5, edits: 3}),
		trialOf(trialSpec{task: "b", trial: 1, pass: true, requests: 7, cost: 1, edits: 1}),
	)
	var out strings.Builder
	if err := dispatch(t.Context(), []string{"report", dir}, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"2/3", "6 [4–10]", "$1.0000 [$0.5000–$1.5000]", "a: edits=3 [2–6]", "b: edits=1\n",
		"total: 4 trials, 3 passes, $4.0000 spent, $1.3333 per pass"} {
		if !strings.Contains(text, want) {
			t.Errorf("the report does not hold %q:\n%s", want, text)
		}
	}
	_, fromB, found := strings.Cut(text, "\nb ")
	rowB, _, ended := strings.Cut(fromB, "\n")
	if !found || !ended {
		t.Fatalf("the report has no row for task b:\n%s", text)
	}
	if strings.Contains(rowB, "[") {
		t.Errorf("a task of one trial shows a spread:\n%s", text)
	}
}

// --json prints the same structure: the sum spent, and a spread per
// reading, with no reading that no trial reports.
func TestReportAsJSON(t *testing.T) {
	dir := writeRun(t, trialOf(trialSpec{task: "a", trial: 1, pass: true, requests: 4, cost: 0.5, edits: 2}), trialOf(trialSpec{task: "a", trial: 2, pass: true, requests: 8, cost: 1.5, edits: 2}))
	var out strings.Builder
	if err := dispatch(t.Context(), []string{"report", "--json", dir}, &out); err != nil {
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
	l := trialOf(trialSpec{task: "compact-task", trial: 1, pass: true, requests: 10, cost: 0.25})
	secs := 12.8
	l.Metrics.Compactions = 1
	l.Metrics.CompactionSeconds = &secs
	dir := writeRun(t, l)
	var out strings.Builder
	if err := dispatch(t.Context(), []string{"report", dir}, &out); err != nil {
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
	l := trialOf(trialSpec{task: "long", trial: 1, pass: true, requests: 3, cost: 0.01})
	zero, first, second := 0, 400, 15
	l.Trace.Requests = []trace.Request{{ToolResultBytes: &zero}, {ToolResultBytes: &first}, {ToolResultBytes: &second}}
	l.Trace.Marks = []trace.Mark{
		{Kind: trace.MarkCompaction, TokensBefore: 950, TokensAfter: 450},
		{Kind: trace.MarkCompactionFailed, Cause: "canceled"},
		{Kind: trace.MarkCompaction, Merged: 2, TokensBefore: 450, TokensAfter: 470, RecapError: "empty_recap"},
	}
	old := trialOf(trialSpec{task: "long", trial: 2, pass: true, requests: 2, cost: 0.01})
	old.Trace.Requests = []trace.Request{{ToolResultBytes: &first}, {}}
	old.Trace.Marks = []trace.Mark{{Kind: trace.MarkCompaction}}
	got := summarize([]trial{l.stripped(), old}).Tasks[0].Readings
	for key, want := range map[string]float64{"tool_result_bytes": 415, "compaction_tokens_removed": 480} {
		if v := got[key]; v.N != 1 || v.Median != want {
			t.Errorf("%s = %+v, want a single measurement of %g", key, v, want)
		}
	}
	// One of the two trials closed a Segment without its Recap.
	if v := got["failed_recaps"]; v.N != 2 || v.Min != 0 || v.Max != 1 {
		t.Errorf("failed_recaps = %+v, want 0 and 1", v)
	}
}

func TestReportShowsSubagentAndPeakContextColumns(t *testing.T) {
	l := trialOf(trialSpec{task: "sub-task", trial: 1, pass: true, requests: 5, cost: 0.015})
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
	if err := dispatch(t.Context(), []string{"report", dir}, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"PEAK CTX", "SUBAGENTS", "SUB TURNS", "SUB COST", "SPAWN MS", "24500", "$0.0042", "29.5"} {
		if !strings.Contains(text, want) {
			t.Errorf("report missing %q:\n%s", want, text)
		}
	}
}

// The cost per success is the cost of every trial over the ones that passed. It
// is absent when none passed, and with the cost when a trial's is not known.
func TestTheCostPerSuccess(t *testing.T) {
	passed := trial{Metrics: metrics.Result{Pass: true, CostUSD: new(1.0)}}
	failed := trial{Metrics: metrics.Result{CostUSD: new(3.0)}}
	unpriced := trial{Metrics: metrics.Result{Pass: true}}
	if got := totalOf([]trial{passed, failed}); got.CostPerSuccess == nil || *got.CostPerSuccess != 4 {
		t.Errorf("a pass and a failure total %+v, want 4 per success", got)
	}
	if got := totalOf([]trial{failed}); got.CostPerSuccess != nil || *got.CostUSD != 3 {
		t.Errorf("a failure alone totals %+v", got)
	}
	if got := totalOf([]trial{passed, unpriced, failed}); got.CostUSD != nil || got.CostPerSuccess != nil {
		t.Errorf("trials of unknown cost total %+v", got)
	}
}
