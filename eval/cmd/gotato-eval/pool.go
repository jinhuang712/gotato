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

	"github.com/jinhuang712/gotato/eval/task"
)

// errCostCap is a run that stopped at its --max-cost.
var errCostCap = errors.New("the run stopped at its --max-cost")

// pollEvery is how often a pool that waits for the machine reads its load
// again, when no trial ends before.
const pollEvery = 2 * time.Second

// slot is a trial to play: a task, the trial's number, and the runner that
// plays it.
type slot struct {
	task   task.Task
	n      int
	runner *runner
}

// slotsOf is every trial of tasks in the order it is started: each trial of
// each task on each runner in turn, so that the two sides of a comparison
// start each trial together and meet the same provider.
func slotsOf(tasks []task.Task, trials int, runners ...*runner) []slot {
	var all []slot
	for _, t := range tasks {
		for n := 1; n <= trials; n++ {
			for _, r := range runners {
				all = append(all, slot{task: t, n: n, runner: r})
			}
		}
	}
	return all
}

// pool plays trials at once, as many as the machine and the cost cap allow:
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
	running []*runningTrial
	spent   float64
	failed  error
	// ended wakes a pool that waits, when a trial ends.
	ended chan struct{}
}

// runningTrial is a trial being played, and the most trials that have run at
// once while it ran, itself among them.
type runningTrial struct {
	slot

	most int
}

// newPool is a pool under maxCost on this machine, with seed the costs known
// before any trial ends.
func newPool(maxCost float64, log io.Writer, seed *costs) *pool {
	return &pool{maxCost: maxCost, log: log, room: machineRoom, costs: seed, ended: make(chan struct{}, 1)}
}

// play plays all, and returns once every trial it started has ended: with the
// first error a trial met, with errCostCap when the cap left trials unstarted,
// or with the context's error.
func (p *pool) play(ctx context.Context, all []slot) error {
	var wg sync.WaitGroup
	for i, s := range all {
		if err := p.wait(ctx, s); err != nil {
			wg.Wait()
			if errors.Is(err, errCostCap) {
				fmt.Fprintln(p.log, p.stopped(len(all)-i, len(all)))
			}
			return err
		}
		running := p.start(s)
		wg.Go(func() {
			t, err := s.runner.trial(ctx, s.task, s.n)
			p.end(running, t, err)
		})
	}
	wg.Wait()
	return p.failed
}

// wait returns once s may start, or with why it may not: a trial that failed,
// the context's end, or the cap reached with no trial running.
func (p *pool) wait(ctx context.Context, s slot) error {
	for {
		if ready, err := p.ready(ctx, s); ready || err != nil {
			return err
		}
		select {
		case <-p.ended:
		case <-time.After(pollEvery):
		case <-ctx.Done():
		}
	}
}

// ready reports whether s may start now, or why it never may, as wait says.
func (p *pool) ready(ctx context.Context, s slot) (bool, error) {
	p.mu.Lock()
	failed, running := p.failed, len(p.running)
	committed := p.spent + p.runningCost()
	alone := s.runner.signsIn() && slices.ContainsFunc(p.running, func(t *runningTrial) bool { return t.runner.signsIn() })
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
	// [SECURITY] two processes that renew one sign-in at once can lose it, so the trials that use it run one at a time, whatever their models.
	case alone:
		return false, nil
	}
	return running == 0 || p.room(running), nil
}

// start counts s as running, and every running trial as having run beside as
// many as now run.
func (p *pool) start(s slot) *runningTrial {
	p.mu.Lock()
	defer p.mu.Unlock()
	started := &runningTrial{slot: s}
	p.running = append(p.running, started)
	for _, other := range p.running {
		other.most = max(other.most, len(p.running))
	}
	return started
}

// end takes ended out of the running trials. Its trial t, with how many ran at
// once, goes to its run and its cost to the pool's; a trial with no answer goes
// to the run as that; and any other error ends the pool.
func (p *pool) end(ended *runningTrial, t trial, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	defer p.wake()
	p.running = slices.DeleteFunc(p.running, func(other *runningTrial) bool { return other == ended })
	r := ended.runner
	if none, ok := errors.AsType[unansweredError](err); ok {
		r.run.unanswered = append(r.run.unanswered, none.why)
		p.note(ended.slot, none.Error())
		return
	}
	if err == nil {
		t.Trace.Env.Parallel = ended.most
		err = r.run.add(t)
	}
	if err != nil {
		p.failed = cmp.Or(p.failed, err)
		return
	}
	p.charge(t, r.priced())
	p.note(ended.slot, t.note())
}

// note writes a line about the trial of s to the log, after its run's variant
// when it has one.
func (p *pool) note(s slot, text string) {
	if variant := s.runner.env.Variant; variant != "" {
		fmt.Fprintf(p.log, "%s ", variant)
	}
	fmt.Fprintf(p.log, "%s #%d  %s\n", s.task.ID, s.n, text)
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
	for _, t := range p.running {
		sum += p.costs.estimate(t.task.ID, t.runner.priced())
	}
	return sum
}

// charge counts what t cost on m toward the cap, and as what its task costs. A
// cost that is not known, or not whole, counts at the estimate of one when that
// is more; the caller holds mu.
func (p *pool) charge(t trial, m pricedModel) {
	usd := p.costs.estimate(t.Task, m)
	if known := t.Metrics.CostUSD; known != nil {
		whole := t.Metrics.UnpricedRequests+t.Metrics.UnpricedSubagents == 0
		if whole || math.IsInf(usd, 1) || usd < *known {
			usd = *known
		}
	}
	p.spent += usd
	if !math.IsInf(usd, 1) {
		p.costs.ended = append(p.costs.ended, spendingOf(t, usd))
	}
}

// stopped is the line that says why the cap left trials of all unstarted.
func (p *pool) stopped(left, all int) string {
	why := cost(p.spent) + " spent of"
	if math.IsInf(p.spent, 1) {
		why = "the cost of a trial is not known, so nothing holds"
	}
	return fmt.Sprintf("stopped: %s the $%.2f cap; %d of %d trials not started", why, p.maxCost, left, all)
}
