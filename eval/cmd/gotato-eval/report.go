package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"path/filepath"
)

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
