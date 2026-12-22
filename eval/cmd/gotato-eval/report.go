package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/jinhuang712/gotato/eval/task"
)

// readSource reads the trials of a run's folder, from its trials.jsonl, or
// of a file of lines, such as a kept baseline.
func readSource(path string) ([]line, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		path = filepath.Join(path, trialsFile)
	}
	return readLines(path)
}

// parseArgs parses fs over args, with its flags before, between or after
// the operands, and returns the operands.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var operands []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return operands, nil
		}
		operands = append(operands, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// reportCommand is report: it reads a run's trials, from its folder or a
// kept file, and prints its table, or its JSON under --json, and under
// --html writes the curves of its trials to a page.
func reportCommand(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(out)
	asJSON := fs.Bool("json", false, "print the report as JSON")
	page := fs.String("html", "", "also write the curves of the run's trials to this HTML file")
	operands, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(operands) != 1 {
		return errors.New("report: name a run's folder or a kept file")
	}
	lines, err := readSource(operands[0])
	if err != nil {
		return err
	}
	if *page != "" {
		head := pageHead{heading: "Curves of a run", title: filepath.Base(filepath.Clean(operands[0]))}
		if err := writePage(*page, head, runTrials(lines)); err != nil {
			return err
		}
	}
	rep := summarize(lines)
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	return printReport(out, rep)
}

// maxTrialLine is the longest line of trials.jsonl read, as a trace holds
// every tool call's arguments.
const maxTrialLine = 256 << 20

// readLines reads the lines of a trials.jsonl.
func readLines(path string) ([]line, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var lines []line
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, maxTrialLine)
	for sc.Scan() {
		var l line
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		lines = append(lines, l)
	}
	return lines, sc.Err()
}

// listCommand is list: it prints every task with its suites and purpose.
func listCommand(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(out)
	tasksDir := fs.String("tasks", "", "the folder of tasks (default eval/tasks of the repository)")
	extra := fs.String("extra-tasks", "", "a folder of more tasks")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dirs := []string{orDefault(*tasksDir, filepath.Join(repoRoot(), "eval", "tasks"))}
	if *extra != "" {
		dirs = append(dirs, *extra)
	}
	tasks, err := task.LoadAll(dirs...)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TASK\tSUITES\tLIMIT\tPURPOSE")
	for _, t := range tasks {
		fmt.Fprintf(w, "%s\t%s\t%ds\t%s\n", t.ID, strings.Join(t.Suites, ","), t.LimitSeconds, t.Purpose)
	}
	return w.Flush()
}
