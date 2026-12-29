package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/eval/trace"
)

// trialsFile is the file of a run's folder that holds one JSON line per trial.
const trialsFile = "trials.jsonl"

// maxTrialLine is the longest line of trials.jsonl read, as a trace holds
// every tool call's arguments.
const maxTrialLine = 256 << 20

// The modes of the folders and files a run writes.
const (
	dirMode  = 0o755
	fileMode = 0o644
)

// trial is one play of a task that says something about the agent, as a line
// of trials.jsonl.
type trial struct {
	Task  string `json:"task"`
	Trial int    `json:"trial"`
	// Dir is the folder of the trial's raw output, under the run's folder;
	// a kept trial has none.
	Dir string `json:"dir,omitempty"`
	// CheckOutput is what the task's check printed, cut to maxCheckOutput; it
	// is absent when the check said nothing, and in trials from before it was
	// kept.
	CheckOutput string         `json:"check_output,omitempty"`
	Metrics     metrics.Result `json:"metrics"`
	Trace       trace.Trace    `json:"trace"`
}

// stripped is t without the calls' arguments, the final text and its folder:
// half of a line, which no reading needs once the trial's counts are taken.
func (t trial) stripped() trial {
	t.Dir = ""
	t.Trace.Final.Text = ""
	t.Trace.Calls = slices.Clone(t.Trace.Calls)
	for i := range t.Trace.Calls {
		t.Trace.Calls[i].Arguments = ""
	}
	return t
}

// costKnown reports whether the cost of t is known, and whole.
func (t trial) costKnown() bool {
	return t.Metrics.CostUSD != nil && t.Metrics.UnpricedRequests+t.Metrics.UnpricedSubagents == 0
}

// run is the trials of one setting, played now or read from a file. A run
// with no trial is one that did not play.
type run struct {
	// path is the folder or the file that holds the run.
	path   string
	trials []trial
	// unanswered says, of each trial whose agent got no answer from the model,
	// why. Such a trial says nothing about the agent and is not in trials.
	unanswered []string
	// record is the file of runsDir that keeps the trials of the shared tasks,
	// stripped; it is empty for a run that shares none.
	record string
	shared []string
}

// newRun is a run of tasks in the folder dir, which has played nothing. A
// private task, one from outside the repository, is not recorded.
func newRun(r repo, dir string, tasks []task.Task) *run {
	out := &run{path: dir}
	if r == "" {
		return out
	}
	for _, t := range tasks {
		if filepath.Dir(t.Dir()) == r.path(tasksDir) {
			out.shared = append(out.shared, t.ID)
		}
	}
	if len(out.shared) > 0 {
		out.record = r.path(runsDir, filepath.Base(dir)+runExt)
	}
	return out
}

// isNew refuses a run whose folder or whose record holds the trials of another
// already, since both would read as one run.
func (r *run) isNew() error {
	for _, file := range []string{filepath.Join(r.path, trialsFile), r.record} {
		if file == "" {
			continue
		}
		if _, err := os.Stat(file); err == nil {
			return fmt.Errorf("%s already holds a run; name another folder", file)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// add adds a trial to the run, to its trials.jsonl, and to its record when its
// task is a shared one.
func (r *run) add(t trial) error {
	if err := appendLine(filepath.Join(r.path, trialsFile), t); err != nil {
		return err
	}
	r.trials = append(r.trials, t)
	if !slices.Contains(r.shared, t.Task) {
		return nil
	}
	return appendLine(r.record, t.stripped())
}

// spent is what the run's trials cost, without those of unknown cost.
func (r *run) spent() float64 {
	sum := 0.0
	for _, t := range r.trials {
		if t.Metrics.CostUSD != nil {
			sum += *t.Metrics.CostUSD
		}
	}
	return sum
}

// observed reports whether a trial of the task of this id ended with its cost
// known.
func (r *run) observed(id string) bool {
	return slices.ContainsFunc(r.trials, func(t trial) bool { return t.Task == id && t.costKnown() })
}

// lastPlayed is when the run's last trial started, and the zero time when none
// says.
func (r *run) lastPlayed() time.Time {
	var last time.Time
	for _, t := range r.trials {
		if at, err := time.Parse(time.RFC3339, t.Trace.Env.Date); err == nil && at.After(last) {
			last = at
		}
	}
	return last
}

// noAnswers is an error that names how many trials got no answer and why the
// first did not, or nil when each got one.
func (r *run) noAnswers() error {
	if len(r.unanswered) == 0 {
		return nil
	}
	return fmt.Errorf("%d trials got no answer from the model and are not kept; the first: %s", len(r.unanswered), r.unanswered[0])
}

// readRun reads a run back from its folder, or from a file of its trials, such
// as a kept baseline.
func readRun(path string) (*run, error) {
	file := path
	if info, err := os.Stat(path); err != nil {
		return nil, err
	} else if info.IsDir() {
		file = filepath.Join(path, trialsFile)
	}
	trials, err := readTrials(file)
	if err != nil {
		return nil, err
	}
	return &run{path: path, trials: trials}, nil
}

// readRuns reads back the runs at paths, in their order.
func readRuns(paths []string) ([]*run, error) {
	runs := make([]*run, len(paths))
	for i, path := range paths {
		var err error
		if runs[i], err = readRun(path); err != nil {
			return nil, err
		}
	}
	return runs, nil
}

// readTrials reads the lines of a trials.jsonl.
func readTrials(path string) ([]trial, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var trials []trial
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, maxTrialLine)
	for sc.Scan() {
		var t trial
		if err := json.Unmarshal(sc.Bytes(), &t); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		trials = append(trials, t)
	}
	return trials, sc.Err()
}

// appendLine appends v to the file at path as one line of JSON, and makes the
// file's folder when it is missing.
func appendLine(path string, v any) (err error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, fileMode)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	_, err = f.Write(append(raw, '\n'))
	return err
}

// cut is text with its middle left out when it is longer than n runes, since a
// program says what it met first at the start and why it stopped at the end.
func cut(text string, n int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= n {
		return string(runes)
	}
	return string(runes[:n/2]) + " … " + string(runes[len(runes)-n/2:])
}
