package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
)

// bindReport is report: it reads a run's trials, from its folder or a kept
// file, and prints its table, or its JSON under --json, and under --html writes
// the curves of its trials to a page.
func bindReport(fs *flag.FlagSet) action {
	asJSON := fs.Bool("json", false, "print the report as JSON")
	page := fs.String("html", "", "also write the curves of the run's trials to this HTML `file`")
	return func(_ context.Context, operands []string, out io.Writer) error {
		read, err := readRun(operands[0])
		if err != nil {
			return err
		}
		if *page != "" {
			head := pageHead{heading: "Curves of a run", title: filepath.Base(filepath.Clean(operands[0]))}
			if err := writePage(*page, head, runTrials(read.trials)); err != nil {
				return err
			}
		}
		rep := summarize(read.trials)
		if *asJSON {
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			return enc.Encode(rep)
		}
		return printReport(out, rep)
	}
}
