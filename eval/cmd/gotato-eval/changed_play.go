package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/eval/adapter"
)

// pair is a play with the two runners that play it, the base's and the
// change's.
type pair struct {
	play  play
	sides [2]*runner
}

// playBoth builds gotato-run on each side, plays each trial of each play on
// the base and on the change, starting the two together when the machine
// and maxCost, which holds for all of them, allow, and prints each play's
// two runs side by side.
func playBoth(ctx context.Context, p changePlan, maxCost float64, out io.Writer) error {
	stamp := time.Now().Format("20060102-150405")
	bins, err := buildSides(ctx, p, stamp)
	if err != nil {
		return err
	}
	var pairs []pair
	for _, pl := range p.plays {
		sides, err := newSides(ctx, p, pl, runSetting{stamp: stamp, bins: bins, maxCost: maxCost}, out)
		if err != nil {
			return err
		}
		pairs = append(pairs, pair{play: pl, sides: sides})
	}
	var all []turn
	for _, pr := range pairs {
		all = append(all, turnsOf(pr.play.tasks, p.trials, pr.sides[:])...)
	}
	played := newPool(maxCost, out, baselineCosts(p.baseline.report)).play(ctx, all)
	if played != nil && !errors.Is(played, errCostCap) {
		return played
	}
	return errors.Join(played, reportPairs(out, pairs))
}

// baselineCosts is the cost of a trial of each task of baseline, known
// before any trial of a comparison ends.
func baselineCosts(baseline runReport) *costs {
	byTask, average := costPerTrial(baseline)
	c := &costs{}
	for task, cost := range byTask {
		c.know(task, cost)
	}
	if len(byTask) == 0 && average > 0 {
		c.know("", average)
	}
	return c
}

// runSetting is what every play of a comparison shares.
type runSetting struct {
	stamp   string
	bins    [2]string
	maxCost float64
}

// buildSides builds gotato-run once for the base and once for the change.
func buildSides(ctx context.Context, p changePlan, stamp string) ([2]string, error) {
	var bins [2]string
	for i, name := range []string{baseSide, headSide} {
		bin, err := buildSide(ctx, p, name, filepath.Join(p.root, "eval", "results", stamp+"-"+name+"-bin"))
		if err != nil {
			return bins, err
		}
		bins[i] = bin
	}
	return bins, nil
}

// newSides makes the two runners of a play, each recording to a file named
// for the play, the wire in it, and the side.
func newSides(ctx context.Context, p changePlan, pl play, set runSetting, out io.Writer) ([2]*runner, error) {
	// [CONTRACT] a model without rates would run past the cap, so its play is refused.
	if pl.rates == nil {
		return [2]*runner{}, fmt.Errorf("the model %s has no rates in the catalog, so its cost cannot be capped", pl.model)
	}
	rates := *pl.rates
	var sides [2]*runner
	for i, name := range []string{baseSide, headSide} {
		dir := filepath.Join(p.root, "eval", "results", pl.runName(set.stamp, name))
		f := runFlags{model: pl.model, trials: p.trials, maxCost: set.maxCost, variant: name, out: dir, gotatoRun: set.bins[i]}
		r, err := f.newRunner(ctx, p.root, pl.tasks, rates, out)
		if err != nil {
			return sides, err
		}
		sides[i] = r
	}
	return sides, nil
}

// buildSide builds gotato-run into dir: the change from the working tree,
// and the base from a checkout of the fork in dir, removed once built.
func buildSide(ctx context.Context, p changePlan, name, dir string) (string, error) {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return "", err
	}
	if name == headSide {
		return adapter.BuildGotato(ctx, filepath.Join(p.root, "harness"), dir)
	}
	src := filepath.Join(dir, "src")
	if _, err := git(p.root, "worktree", "add", "--detach", src, p.fork); err != nil {
		return "", err
	}
	bin, err := adapter.BuildGotato(ctx, filepath.Join(src, "harness"), dir)
	if _, rmErr := git(p.root, "worktree", "remove", "--force", src); rmErr != nil {
		return "", errors.Join(err, rmErr)
	}
	return bin, err
}

// reportPairs prints each play's two runs side by side, and fails when a task
// that passed on a base passes no trial of its change.
func reportPairs(out io.Writer, pairs []pair) error {
	var lost []error
	for _, pr := range pairs {
		a, err := readSide(pr.sides[0].dir)
		if err != nil {
			return err
		}
		b, err := readSide(pr.sides[1].dir)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "\n%s\n", pr.play.label())
		if baseRefusesModel(a, pr.play.model) {
			// [WORKAROUND] a base that lacks the provider cannot play it; the change's run stands alone, until a base has the provider.
			fmt.Fprintf(out, "the base does not know %s, so every base trial failed; the change's run is kept alone, in %s\n", pr.play.model, pr.sides[1].record)
			lost = append(lost, os.Remove(pr.sides[0].record))
			continue
		}
		if err := printDiff(out, a, b); err != nil {
			return err
		}
		fmt.Fprintf(out, "\nrecorded in %s and %s; commit them with the change\n", pr.sides[0].record, pr.sides[1].record)
		lost = append(lost, lostPasses(a, b))
	}
	return errors.Join(lost...)
}

// baseRefusesModel reports whether every trial of the base failed because
// the harness built from the base does not offer model: its provider did not
// exist there yet.
func baseRefusesModel(base side, model string) bool {
	if len(base.lines) == 0 {
		return false
	}
	want := "model " + model + " is not offered"
	for _, l := range base.lines {
		text, err := os.ReadFile(filepath.Join(base.path, l.Dir, "stderr.txt"))
		if err != nil || !strings.Contains(string(text), want) {
			return false
		}
	}
	return true
}
