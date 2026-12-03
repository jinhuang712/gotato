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
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/provider"
)

// pair is a play with the two runners that play it, the base's and the
// change's.
type pair struct {
	play  play
	sides [2]*runner
}

// playBoth builds gotato-run on each side, plays each trial of each play on
// the base and then on the change, under maxCost for all of them, and prints
// each play's two runs side by side.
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
	var played error
	for _, pr := range pairs {
		if played = playInTurn(ctx, turnsOf(pr.play.tasks, p.trials, pr.sides), pairs, maxCost); played != nil {
			break
		}
	}
	if played != nil && !errors.Is(played, errCostCap) {
		return played
	}
	return errors.Join(played, reportPairs(out, pairs))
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
	rates := catalog.Rates{}
	if pl.rates != nil {
		rates = *pl.rates
	} else if !strings.HasPrefix(pl.model, provider.ChatGPT+"/") {
		// [CONTRACT] only a ChatGPT plan costs nothing per call; any other model without rates would run past the cap, so it is refused.
		return [2]*runner{}, fmt.Errorf("the model %s has no rates in the catalog, so its cost cannot be capped", pl.model)
	}
	var sides [2]*runner
	for i, name := range []string{baseSide, headSide} {
		dir := filepath.Join(p.root, "eval", "results", pl.runName(set.stamp, name))
		f := runFlags{model: pl.model, trials: p.trials, maxCost: set.maxCost, variant: name, out: dir, gotatoRun: set.bins[i]}
		r, err := newRunner(ctx, f, p.root, rates, out)
		if err != nil {
			return sides, err
		}
		if pl.rates == nil {
			r.env.Rates = nil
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

// turn is one trial of a comparison: a task, the trial's number, and the
// side that plays it.
type turn struct {
	task task.Task
	n    int
	side *runner
}

// turnsOf is every trial of tasks in the order it is played: each trial of
// each task on the base and then on the change, so a drift of the provider
// over the run falls on both sides.
func turnsOf(tasks []task.Task, trials int, sides [2]*runner) []turn {
	var all []turn
	for _, t := range tasks {
		for n := 1; n <= trials; n++ {
			for _, r := range sides {
				all = append(all, turn{task: t, n: n, side: r})
			}
		}
	}
	return all
}

// playInTurn plays turns in order, and starts no trial once the cost of
// every play in pairs reaches maxCost.
func playInTurn(ctx context.Context, all []turn, pairs []pair, maxCost float64) error {
	for i, tn := range all {
		if spent := totalSpent(pairs); spent >= maxCost {
			fmt.Fprintf(tn.side.log, "stopped: $%.4f spent of the $%.2f cap; %d of %d trials not started\n", spent, maxCost, len(all)-i, len(all))
			return errCostCap
		}
		l, err := tn.side.trial(ctx, tn.task, tn.n)
		if err != nil {
			return err
		}
		fmt.Fprintf(tn.side.log, "%s ", tn.side.env.Variant)
		tn.side.note(l)
	}
	return nil
}

// totalSpent is what every runner of pairs has spent.
func totalSpent(pairs []pair) float64 {
	sum := 0.0
	for _, pr := range pairs {
		sum += pr.sides[0].spent + pr.sides[1].spent
	}
	return sum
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
