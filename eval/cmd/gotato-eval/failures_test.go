package main

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/trace"
)

// The failed compactions of a task count as a reading, but for those
// canceled, and their texts are printed under the table, the most common
// first, in report and in diff.
func TestFailedCompactionsAreCountedAndSaid(t *testing.T) {
	failed := func(cause, text string) trace.Mark {
		return trace.Mark{Kind: trace.MarkCompactionFailed, Cause: cause, Error: text}
	}
	l := trialOf(trialSpec{task: "long", trial: 1, pass: true, requests: 4, cost: 1})
	l.Trace.Marks = []trace.Mark{failed("model_failure", "HTTP 400: missing header"), failed("model_failure", "HTTP 400: missing header"), failed("deadline_exceeded", ""), failed("canceled", "")}
	l.Metrics = metrics.Of(l.Trace, metrics.Verdict{Pass: true}, nil)
	if l.Metrics.CompactionFailures != 3 {
		t.Errorf("compaction_failures = %d, want 3: the canceled one is not a failure", l.Metrics.CompactionFailures)
	}
	var out strings.Builder
	if err := printReport(&out, summarize([]trial{l})); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"long: compactions failed 2× model_failure: HTTP 400: missing header\n", "long: compactions failed 1× deadline_exceeded\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the report does not say %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "canceled") {
		t.Errorf("the report counts a canceled compaction:\n%s", out.String())
	}
	text, err := diffOf(t, writeRun(t, trialOf(trialSpec{task: "long", trial: 1, pass: true, requests: 4, cost: 1})), writeRun(t, l))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "B long: compactions failed 2× model_failure: HTTP 400: missing header\n") {
		t.Errorf("diff does not say why B's compactions failed:\n%s", text)
	}
}
