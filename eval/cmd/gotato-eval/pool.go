package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/eval/adapter"
	"github.com/jinhuang712/gotato/eval/task"
)

// pollEvery is how often a pool that waits for the machine reads its load
// again, when no trial ends before.
const pollEvery = 2 * time.Second

// turn is one trial of a run: a task, the trial's number, and the runner
// that plays it.
type turn struct {
	task task.Task
	n    int
	side *runner
}

// turnsOf is every trial of tasks in the order it is started: each trial of
// each task on each side in turn, so that the two sides of a comparison
// start each trial together and meet the same provider.
func turnsOf(tasks []task.Task, trials int, sides []*runner) []turn {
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

// pool plays turns at once, as many as the machine and the cost cap allow:
// it starts them in order, each once the machine has room for one more and
// the cost spent, with the estimated cost of the trials running, is under the
// cap.
type pool struct {
	maxCost float64
	log     io.Writer
	// room reports whether the machine can take one more trial beside the
	// running ones.
	room func(running int) bool

	mu      sync.Mutex
	costs   *costs
	running []*playing
	spent   float64
	failed  error
	// ended wakes a pool that waits, when a trial ends.
	ended chan struct{}
}

// playing is a trial being played: its task and model, and the most trials
// that have run at once while it ran, itself among them.
type playing struct {
	task, model string
	most        int
}

// newPool is a pool under maxCost on this machine, with seed the costs known
// before any trial ends.
func newPool(maxCost float64, log io.Writer, seed *costs) *pool {
	if seed == nil {
		seed = &costs{}
	}
	return &pool{maxCost: maxCost, log: log, room: machineRoom, costs: seed, ended: make(chan struct{}, 1)}
}

// play plays all, and returns once every trial it started has ended: with
// the first error a trial met, with errCostCap when the cap left trials
// unstarted, or with the context's error.
func (p *pool) play(ctx context.Context, all []turn) error {
	var wg sync.WaitGroup
	for i, tn := range all {
		if err := p.wait(ctx, tn); err != nil {
			wg.Wait()
			if errors.Is(err, errCostCap) {
				fmt.Fprintf(p.log, "stopped: $%.4f spent of the $%.2f cap; %d of %d trials not started\n", p.spent, p.maxCost, len(all)-i, len(all))
			}
			return err
		}
		pl := p.start(tn)
		wg.Go(func() {
			l, err := tn.side.trial(ctx, tn.task, tn.n)
			p.end(tn, pl, l, err)
		})
	}
	wg.Wait()
	return p.failed
}

// wait returns once tn may start, or with why it may not: a trial that
// failed, the context's end, or the cap reached with no trial running.
func (p *pool) wait(ctx context.Context, tn turn) error {
	for {
		if ready, err := p.ready(ctx, tn); ready || err != nil {
			return err
		}
		select {
		case <-p.ended:
		case <-time.After(pollEvery):
		case <-ctx.Done():
		}
	}
}

// ready reports whether tn may start now, or why it never may, as wait says.
func (p *pool) ready(ctx context.Context, tn turn) (bool, error) {
	p.mu.Lock()
	failed, running := p.failed, len(p.running)
	committed := p.spent + p.runningCost()
	alone := adapter.SignsIn(tn.side.model) && p.runs(tn.side.model)
	p.mu.Unlock()
	switch {
	case failed != nil:
		return false, failed
	case ctx.Err() != nil:
		return false, ctx.Err()
	case committed >= p.maxCost && running == 0:
		return false, errCostCap
	case committed >= p.maxCost:
		return false, nil
	// [SECURITY] two processes that renew one sign-in at once can lose it, so its trials run one at a time.
	case alone:
		return false, nil
	}
	return running == 0 || p.room(running), nil
}

// start counts tn as running, and every running trial as having run beside
// as many as now run.
func (p *pool) start(tn turn) *playing {
	p.mu.Lock()
	defer p.mu.Unlock()
	pl := &playing{task: tn.task.ID, model: tn.side.model}
	p.running = append(p.running, pl)
	for _, other := range p.running {
		other.most = max(other.most, len(p.running))
	}
	return pl
}

// end records the trial of tn that pl was: its line, with how many ran at
// once, kept and noted, or its error, which ends the pool.
func (p *pool) end(tn turn, pl *playing, l line, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	defer p.wake()
	p.running = slices.DeleteFunc(p.running, func(other *playing) bool { return other == pl })
	if err == nil {
		l.Trace.Env.Parallel = pl.most
		err = tn.side.keep(tn.task, l)
	}
	if err != nil {
		p.failed = cmp.Or(p.failed, err)
		return
	}
	if l.Metrics.CostUSD != nil {
		p.spent += *l.Metrics.CostUSD
		p.costs.add(l.Task, *l.Metrics.CostUSD)
	}
	tn.side.note(l)
}

// wake tells a waiting pool that a trial ended, and drops the word when one
// is already waiting to be read.
func (p *pool) wake() {
	select {
	case p.ended <- struct{}{}:
	default:
	}
}

// runningCost is the estimated cost of the running trials; the caller holds
// mu.
func (p *pool) runningCost() float64 {
	sum := 0.0
	for _, pl := range p.running {
		sum += p.costs.estimate(pl.task)
	}
	return sum
}

// runs reports whether a trial of model is running; the caller holds mu.
func (p *pool) runs(model string) bool {
	return slices.ContainsFunc(p.running, func(pl *playing) bool { return pl.model == model })
}

// costs is what trials cost, by task, to estimate a trial before it ends:
// the trials that ended, and the costs known before, such as a baseline's.
type costs struct {
	ended, known map[string][]float64
}

// add counts a trial of task that cost cost.
func (c *costs) add(task string, cost float64) {
	if c.ended == nil {
		c.ended = map[string][]float64{}
	}
	c.ended[task] = append(c.ended[task], cost)
}

// know counts cost as known of a trial of task before any ends.
func (c *costs) know(task string, cost float64) {
	if c.known == nil {
		c.known = map[string][]float64{}
	}
	c.known[task] = append(c.known[task], cost)
}

// estimate is what a trial of task is likely to cost: the mean of its
// trials that ended, or else of its known costs, or else of every trial that
// ended, or else of every known cost. A known cost is raised by drift. With
// none of them it is +Inf, so that a trial of a cost unknown runs alone until
// it ends.
func (c *costs) estimate(task string) float64 {
	ended, known := c.ended[task], c.known[task]
	switch {
	case len(ended) > 0:
		return mean(ended)
	case len(known) > 0:
		return mean(known) * c.drift()
	case len(c.ended) > 0:
		return mean(allOf(c.ended))
	case len(c.known) > 0:
		return mean(allOf(c.known))
	}
	return math.Inf(1)
}

// drift is how many times what was known of their tasks the trials that ended
// cost, and at least 1: a run whose trials cost more than those of its
// baseline is taken to go on so, and one whose trials cost less may not.
func (c *costs) drift() float64 {
	ended, known := 0.0, 0.0
	for task, costs := range c.ended {
		if before := c.known[task]; len(before) > 0 {
			ended += mean(costs)
			known += mean(before)
		}
	}
	if known == 0 {
		return 1
	}
	return max(1, ended/known)
}

// allOf is every cost of byTask.
func allOf(byTask map[string][]float64) []float64 {
	var all []float64
	for _, costs := range byTask {
		all = append(all, costs...)
	}
	return all
}

// mean is the mean of values, which are not empty.
func mean(values []float64) float64 {
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}
