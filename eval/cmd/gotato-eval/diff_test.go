package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// diffOf runs diff on args and returns what it printed and its error.
func diffOf(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out strings.Builder
	err := diffCommand(args, &out)
	return out.String(), err
}

// The head names each side's setting and what differs; a reading whose
// spreads share no value on sides of two trials each is marked, one that
// overlaps is not, and tasks on one side only are named.
func TestDiffMarksReadingsThatMoved(t *testing.T) {
	a := writeRun(t,
		trialLine(trialSpec{task: "t", trial: 1, pass: true, requests: 4, cost: 1, edits: 2, variant: "base"}),
		trialLine(trialSpec{task: "t", trial: 2, pass: true, requests: 5, cost: 1, edits: 3, variant: "base"}),
		trialLine(trialSpec{task: "gone", trial: 1, pass: true, requests: 1, cost: 1, variant: "base"}))
	b := writeRun(t,
		trialLine(trialSpec{task: "t", trial: 1, pass: true, requests: 9, cost: 1, edits: 3, variant: "short-prompt"}),
		trialLine(trialSpec{task: "t", trial: 2, pass: true, requests: 11, cost: 1, edits: 4, variant: "short-prompt"}),
		trialLine(trialSpec{task: "new", trial: 1, pass: true, requests: 1, cost: 1, variant: "short-prompt"}))
	text, err := diffOf(t, a, b)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"variant=base", "commit=0123456789ab", "differ: variant\n", "only in A: gone", "only in B: new"} {
		if !strings.Contains(text, want) {
			t.Errorf("diff does not hold %q:\n%s", want, text)
		}
	}
	if row := rowNamed(text, "requests"); !strings.HasSuffix(row, changedMark) || !strings.Contains(row, "4.5 [4–5]") {
		t.Errorf("the requests row moved apart and is %q", row)
	}
	if row := rowNamed(text, "edits"); strings.HasSuffix(row, changedMark) {
		t.Errorf("the edits overlap and are marked: %q", row)
	}
	if !strings.Contains(rowNamed(text, "pass"), "2/2") {
		t.Errorf("no pass row:\n%s", text)
	}
}

// rowNamed is the first row of text that starts with name, trimmed.
func rowNamed(text, name string) string {
	for row := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(row), name+" ") {
			return strings.TrimSpace(row)
		}
	}
	return ""
}

// With a single trial on a side nothing is marked, and the head says so
// once; a task that passed in A and passes no trial in B is an error,
// after the whole comparison is printed.
func TestDiffFailsOnALostPass(t *testing.T) {
	a := writeRun(t, trialLine(trialSpec{task: "t", trial: 1, pass: true, requests: 1, cost: 1}))
	b := writeRun(t, trialLine(trialSpec{task: "t", trial: 1, requests: 50, cost: 9}))
	text, err := diffOf(t, a, b)
	if err == nil || !strings.Contains(err.Error(), "t") {
		t.Fatalf("err = %v, want the lost task named", err)
	}
	if strings.Count(text, "no change is marked") != 1 || strings.Contains(text, changedMark) {
		t.Errorf("a side of one trial:\n%s", text)
	}
	if !strings.Contains(rowNamed(text, "cost_usd"), "$9.0000") {
		t.Errorf("the comparison was not printed whole:\n%s", text)
	}
}

// diff --html draws both runs on one page: A's trials in the first color,
// B's in the second, each side named by its variant in the legend and in
// the table of trials.
func TestDiffWritesOnePageOfBoth(t *testing.T) {
	smallA := smallRun()[:2]
	for i := range smallA {
		smallA[i].Trace.Env.Variant = "base"
	}
	a, b := writeRun(t, smallA...), writeRun(t, smallRun()[:2]...)
	page := filepath.Join(t.TempDir(), "diff.html")
	if _, err := diffOf(t, "--html", page, a, b); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	checkWellFormed(t, text)
	for _, want := range []string{"</svg>base</span>", "</svg>B</span>", "<td>base trial 2</td>", "<td>B trial 1</td>", "stroke:var(--s2)"} {
		if !strings.Contains(text, want) {
			t.Errorf("the page does not hold %q", want)
		}
	}
	if strings.Contains(text, "var(--s3)\"") || strings.Contains(text, "stroke:var(--s3)") {
		t.Error("a third color is drawn on a page of two runs")
	}
}

// Each side is named alike only by its letter, and by its variant when it
// has one of its own.
func TestSideLabels(t *testing.T) {
	named := func(variant string) side {
		return side{lines: []line{trialLine(trialSpec{task: "t", trial: 1, pass: true, requests: 1, cost: 1, variant: variant})}}
	}
	cases := []struct {
		a, b string
		want [sides]string
	}{
		{"", "", [sides]string{"A", "B"}},
		{"x", "", [sides]string{"x", "B"}},
		{"x", "x", [sides]string{"A", "B"}},
		{"x", "y", [sides]string{"x", "y"}},
	}
	for _, c := range cases {
		if got := sideLabels(named(c.a), named(c.b)); got != c.want {
			t.Errorf("sideLabels(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// The head names the most trials each run played at once, and says they
// differ, since the time a trial takes moves with them.
func TestDiffSaysHowManyRanAtOnce(t *testing.T) {
	at := func(parallel ...int) []line {
		var lines []line
		for i, n := range parallel {
			l := trialLine(trialSpec{task: "t", trial: i + 1, pass: true, requests: 4, cost: 1})
			l.Trace.Env.Parallel = n
			lines = append(lines, l)
		}
		return lines
	}
	text, err := diffOf(t, writeRun(t, at(0, 0)...), writeRun(t, at(2, 3, 1)...))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"parallel=-", "parallel=3", "differ: parallel\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("diff does not hold %q:\n%s", want, text)
		}
	}
}
