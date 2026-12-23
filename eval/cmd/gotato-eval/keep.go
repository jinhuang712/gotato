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
)

// baselineName is the form of a kept run's name.
var baselineName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

// keepOperands is what keep is given: a run and a name.
const keepOperands = 2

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
	path, name := operands[0], operands[1]
	if !baselineName.MatchString(name) {
		return fmt.Errorf("keep: the name %q is not of lowercase letters, digits, dots and dashes", name)
	}
	folder, err := currentRepo().folder(*dir, baselinesDir)
	if err != nil {
		return fmt.Errorf("keep: %w", err)
	}
	kept, err := readRun(path)
	if err != nil {
		return err
	}
	file := filepath.Join(folder, name+runExt)
	if err := writeKept(file, kept.trials); err != nil {
		return err
	}
	fmt.Fprintf(out, "kept %d lines in %s\n", len(kept.trials), file)
	return nil
}

// writeKept writes trials to path, each stripped, replacing what was there.
func writeKept(path string, trials []trial) error {
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, t := range trials {
		if err := enc.Encode(t.stripped()); err != nil {
			return err
		}
	}
	return os.WriteFile(path, buf.Bytes(), fileMode)
}
