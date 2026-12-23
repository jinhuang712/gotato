package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// baselineName is the form of a kept run's name.
var baselineName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

// bindKeep is keep: it writes a run's trials, without the parts no reading
// needs, to <dir>/<name>.jsonl, replacing a file of that name, so that report
// and diff read it as a baseline.
func bindKeep(fs *flag.FlagSet) action {
	dir := fs.String("dir", "", "the `folder` to keep it in (default eval/baselines of the repository)")
	return func(_ context.Context, operands []string, out io.Writer) error {
		path, name := operands[0], operands[1]
		if !baselineName.MatchString(name) {
			return fmt.Errorf("the name %q is not of lowercase letters, digits, dots and dashes", name)
		}
		folder, err := currentRepo().folder(*dir, baselinesDir)
		if err != nil {
			return err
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
