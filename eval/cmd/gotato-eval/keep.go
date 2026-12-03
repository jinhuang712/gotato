package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/jinhuang712/gotato/eval/trace"
)

// baselineName is the form of a kept run's name.
var baselineName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

// keepOperands is what keep is given: a run and a name.
const keepOperands = 2

// baselineExt is the extension of a kept run's file.
const baselineExt = ".jsonl"

// keepCommand is keep: it writes a run's lines, without the parts no
// reading needs, to <dir>/<name>.jsonl, replacing a file of that name, so
// that report and diff read it as a baseline.
func keepCommand(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("keep", flag.ContinueOnError)
	fs.SetOutput(out)
	dir := fs.String("dir", "", "the folder to keep it in (default eval/baselines of the repository)")
	operands, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(operands) != keepOperands {
		return errors.New("keep: name a run's folder and a name for it")
	}
	run, name := operands[0], operands[1]
	if !baselineName.MatchString(name) {
		return fmt.Errorf("keep: the name %q is not of lowercase letters, digits, dots and dashes", name)
	}
	if *dir == "" {
		root := repoRoot()
		if root == "" {
			return errors.New("keep: not inside the repository; name a folder with --dir")
		}
		*dir = filepath.Join(root, "eval", "baselines")
	}
	lines, err := readSource(run)
	if err != nil {
		return err
	}
	path := filepath.Join(*dir, name+baselineExt)
	if err := writeKept(path, lines); err != nil {
		return err
	}
	fmt.Fprintf(out, "kept %d lines in %s\n", len(lines), path)
	return nil
}

// writeKept writes lines to path, each stripped, replacing what was there.
func writeKept(path string, lines []line) error {
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return err
	}
	var buf bytes.Buffer
	for _, l := range lines {
		raw, err := json.Marshal(stripped(l))
		if err != nil {
			return err
		}
		buf.Write(append(raw, '\n'))
	}
	return os.WriteFile(path, buf.Bytes(), fileMode)
}

// stripped is l without the calls' arguments, the final text and its
// folder: half of a line, which no reading needs once the trial's counts
// are taken.
func stripped(l line) line {
	l.Dir = ""
	l.Trace.Final.Text = ""
	calls := make([]trace.Call, len(l.Trace.Calls))
	for i, c := range l.Trace.Calls {
		c.Arguments = ""
		calls[i] = c
	}
	l.Trace.Calls = calls
	return l
}
