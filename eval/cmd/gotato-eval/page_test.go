package main

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// request is a request of prompt with its input and cache tokens.
func request(prompt int, input, read, write uint64) trace.Request {
	return trace.Request{
		Prompt: prompt,
		Usage:  &models.Usage{InputTokens: input, OutputTokens: 50, CacheReadTokens: read, CacheWriteTokens: write},
	}
}

// smallRun is the trials of a run of two tasks: one of two trials of two
// prompts with marks, and one of a single trial that reports no tokens.
func smallRun() []trial {
	rates := &catalog.Rates{Input: 1, CacheRead: 0.1, CacheWrite: 1.25, Output: 5}
	first := trace.Trace{
		Requests: []trace.Request{request(1, 3000, 0, 3000), request(1, 4000, 3000, 1000), request(2, 4500, 4000, 500), request(2, 2000, 0, 2000)},
		Marks:    []trace.Mark{{Kind: trace.MarkLargeResult, Before: 1, Tool: "bash", Bytes: 40000}, {Kind: trace.MarkCompaction, Before: 3}},
		Env:      trace.Env{Rates: rates},
	}
	second := trace.Trace{Requests: []trace.Request{request(1, 3000, 0, 3000), request(2, 3500, 3000, 500)}, Env: trace.Env{Rates: rates}}
	blind := trace.Trace{Requests: []trace.Request{{Prompt: 1}}}
	var trials []trial
	for i, tr := range []trace.Trace{first, second, blind} {
		id, n := "context-task", i+1
		if i == 2 {
			id, n = "<other> & task", 1
		}
		trials = append(trials, trial{Task: id, Trial: n, Trace: tr, Metrics: metrics.Of(tr, metrics.Verdict{Pass: true}, nil)})
	}
	return trials
}

// A trial that tells its parts gets the three curves by part beside the
// others, and the table names its largest closable part.
func TestThePageDrawsThePartsOfATrialThatTellsThem(t *testing.T) {
	trials := smallRun()
	for i := range trials[0].Trace.Requests {
		trials[0].Trace.Requests[i].Parts = []trace.Part{
			{Group: trace.GroupFixed, Kind: "tools", Name: "bash", Tokens: 10},
			{Group: trace.GroupClosable, Kind: "tool_result", Name: "bash", Tokens: 30},
		}
	}
	path := filepath.Join(t.TempDir(), "curves.html")
	if err := writePage(path, pageHead{heading: "Curves of a run", title: "run-1"}, runTrials(trials)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	page := string(raw)
	checkWellFormed(t, page)
	if n := strings.Count(page, `<svg class="chart"`); n != 6+3 {
		t.Errorf("%d charts, want 6 for the task whose trial tells its parts and 3 for the other", n)
	}
	if !strings.Contains(page, "Prompt tokens a compaction closes") || !strings.Contains(page, "tool_result bash 75") {
		t.Error("the page lacks the closable curve or the largest part")
	}
}

// The page of a run is well-formed markup with no script and no outside
// asset, holds a chart per task and curve, a line per trial that reports
// the curve, the marks of the trials, and colors for the dark scheme too.
func TestThePageDrawsEachTasksCurves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "curves.html")
	if err := writePage(path, pageHead{heading: "Curves of a run", title: "run-1"}, runTrials(smallRun())); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	page := string(raw)
	checkWellFormed(t, page)
	if n := strings.Count(page, `<svg class="chart"`); n != 2*3 {
		t.Errorf("%d charts, want 3 per task for 2 tasks", n)
	}
	// Two trials on each of the first task's three charts; the other task has
	// no values to draw.
	if n := strings.Count(page, `<path class="line"`); n != 2*3 {
		t.Errorf("%d lines, want 6", n)
	}
	if n := strings.Count(page, `class="mark compaction"`); n != 3+2 {
		t.Errorf("%d compaction marks, want one per chart of the first task and one in each task's legend", n)
	}
	for _, want := range []string{"prefers-color-scheme: dark", "&lt;other&gt; &amp; task", "Tool Result of 40,000 bytes from bash", "prompt 2 starts at request 3"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not hold %q", want)
		}
	}
	for _, banned := range []string{"<script", "http://", "https://", "<link"} {
		if strings.Contains(page, banned) {
			t.Errorf("the page holds %q", banned)
		}
	}
}

// Each kind of mark has a name and a dash of its own, so a compaction that
// failed is not read as one that shortened the Context.
func TestEachKindOfMarkIsDrawnAsWhatItIs(t *testing.T) {
	trials := smallRun()[:1]
	trials[0].Trace.Marks = []trace.Mark{
		{Kind: trace.MarkCompaction, Before: 1},
		{Kind: trace.MarkCompactionFailed, Before: 2, Cause: "model_failure"},
		{Kind: "later_kind", Before: 3},
	}
	path := filepath.Join(t.TempDir(), "curves.html")
	if err := writePage(path, pageHead{heading: "h", title: "t"}, runTrials(trials)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	page := string(raw)
	checkWellFormed(t, page)
	for _, want := range []string{
		"before request 2: compaction<", "before request 3: compaction that failed, model_failure<",
		"before request 4: a mark of the unknown kind later_kind<",
		".mark.compaction_failed{stroke-dasharray:", "</svg>compaction that failed</span>",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not hold %q", want)
		}
	}
}

// checkWellFormed fails unless page, past its doctype, parses as XML.
func checkWellFormed(t *testing.T, page string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(page))
	for {
		_, err := d.Token()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatalf("the page is not well-formed: %v", err)
		}
	}
}

// report --html writes the page beside the table, which holds the curves'
// numbers.
func TestReportWritesThePage(t *testing.T) {
	dir := t.TempDir()
	for _, l := range smallRun() {
		if err := appendLine(filepath.Join(dir, trialsFile), l); err != nil {
			t.Fatal(err)
		}
	}
	page := filepath.Join(dir, "curves.html")
	var out strings.Builder
	if err := dispatch(t.Context(), []string{"report", dir, "--html", page}, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(page); err != nil {
		t.Errorf("no page: %v", err)
	}
	if !strings.Contains(out.String(), "GROWTH/REQ") || !strings.Contains(out.String(), "CACHE BREAKS") {
		t.Errorf("the table has no curve numbers:\n%s", out.String())
	}
}
