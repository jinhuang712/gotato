package main

import (
	"context"
	"io"

	"github.com/jinhuang712/gotato/models/catalog"
)

// changedCommand is changed: it plays the tasks a change moves on the
// change's base and on the change, the two sides' trials in turn with the
// newest baseline's model, and prints the two side by side. The tasks are
// the ones --task names, or else the ones the files the branch touched
// choose. A change to the code of a wire also plays the suite smoke on a
// model of that wire, the one --on names. It fails when a task that passed
// on the base passes no trial of the change, and when a trial of the change
// gets no answer from the model.
func changedCommand(ctx context.Context, args []string, out io.Writer) error {
	f, err := parseChangedFlags(args, out)
	if err != nil {
		return err
	}
	root := currentRepo()
	if root == "" {
		return errOutside
	}
	p := changePlan{repo: root, stamp: runStamp(), trials: f.trials, catalog: catalog.Embedded()}
	if err := p.prepare(ctx, f, out); err != nil || len(p.comparisons) == 0 || f.dryRun {
		return err
	}
	return p.play(ctx, f.maxCost, out)
}
