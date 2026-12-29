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

// replicates reports whether s and other are trials of one task on one model,
// on the same side or not.
func (s slot) replicates(other slot) bool {
	return s.task.ID == other.task.ID && s.runner.env.Model == other.runner.env.Model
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

// costRounding is what sums of costs may be off by, in US dollars, so that a
// trial that ends exactly at the cap is not taken to pass it.
const costRounding = 1e-9

// pool plays trials at once, as many as the machine and the cost cap allow:
// it starts them in order, each once the machine has room for one more and
// the cost spent, with the estimated cost of the trials running and of this
// one, is within the cap. The replicas of a task wait for its first trials to
// tell what it costs, while other tasks play. A trial may cost more than its
// estimate, so the cap holds back what starts and bounds no bill.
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
	left := slices.Clone(all)
	for len(left) > 0 {
		next, running, err := p.wait(ctx, left)
		if err != nil {
			wg.Wait()
			if errors.Is(err, errCostCap) {
				fmt.Fprintln(p.log, p.stopped(len(left), len(all)))
			}
			return err
		}
		s := left[next]
		left = slices.Delete(left, next, next+1)
		// [CONTRACT] the other side of a pair that began goes first, or replicas that may start by now would part the two.
		if next < len(left) && left[next].replicates(s) && left[next].n == s.n {
			other := left[next]
			left = slices.Insert(slices.Delete(left, next, next+1), 0, other)
		}
		wg.Go(func() {
			t, err := s.runner.trial(ctx, s.task, s.n)
			p.end(running, t, err)
		})
	}
	wg.Wait()
	return p.failed
}

// wait starts a trial of left once one may, and returns its place there, or why
// none may: a trial that failed, the context's end, or a cap that no trial left
// fits with none running.
func (p *pool) wait(ctx context.Context, left []slot) (int, *runningTrial, error) {
	for {
		if next, started, err := p.startNext(ctx, left); started != nil || err != nil {
			return next, started, err
		}
		select {
		case <-p.ended:
		case <-time.After(pollEvery):
		case <-ctx.Done():
		}
	}
}

// startNext starts the next trial of left when it may start now, and returns its
// place there. It starts none when none may yet, and says why when none ever
// may, as wait does.
func (p *pool) startNext(ctx context.Context, left []slot) (int, *runningTrial, error) {
	p.mu.Lock()
	running := len(p.running)
	p.mu.Unlock()
	// [CONCURRENCY] the load is slow to read and trials end meanwhile, so it is read with mu free and before anything is decided.
	room := running == 0 || p.room(running)
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.next(left)
	switch {
	case p.failed != nil:
		return -1, nil, p.failed
	case ctx.Err() != nil:
		return -1, nil, ctx.Err()
	// [LIVENESS] with no trial running, none will end that lets another start.
	case next < 0 && len(p.running) == 0:
		return -1, nil, errCostCap
	// [CONTRACT] a trial that runs may cost less than its estimate and leave room, or be the observation that others wait for.
	case next < 0 || p.passesCap(left[next], p.spent+p.runningCost()):
		return -1, nil, nil
	// [SECURITY] two processes that renew one sign-in at once can lose it, so the trials that use it run one at a time, whatever their models.
	case left[next].runner.signsIn() && slices.ContainsFunc(p.running, func(t *runningTrial) bool { return t.runner.signsIn() }):
		return -1, nil, nil
	// [CONCURRENCY] trials that share a busy machine measure its load, and one alone always may start.
	case len(p.running) > 0 && !room:
		return -1, nil, nil
	}
	return next, p.start(left[next]), nil
}

// next is the place in left of the first trial that waits for no observation
// and fits what is not spent, or -1; the caller holds mu.
func (p *pool) next(left []slot) int {
	return slices.IndexFunc(left, func(s slot) bool {
		// [CONTRACT] a task goes on with its first trial left or not at all, or its cheaper side would play on with nothing to compare.
		first := left[slices.IndexFunc(left, s.replicates)]
		return first.n == s.n && first.runner == s.runner && !p.unobserved(s) && !p.passesCap(s, p.spent)
	})
}

// unobserved reports whether s is to wait for what its task costs: another
// trial of the task on its model runs, on a side that has no known cost of the
// task yet. The two sides of a pair do not wait for each other. The caller
// holds mu.
func (p *pool) unobserved(s slot) bool {
	return slices.ContainsFunc(p.running, func(t *runningTrial) bool {
		return t.replicates(s) && t.n != s.n && !t.runner.run.observed(s.task.ID)
	})
}

// passesCap reports whether s is estimated to take committed past the cap; the
// caller holds mu.
func (p *pool) passesCap(s slot, committed float64) bool {
	usd := p.estimate(s)
	// [LIVENESS] a trial of a cost unknown starts under a cap not reached, or no cost would ever be known.
	if math.IsInf(usd, 1) {
		usd = 0
	}
	return committed >= p.maxCost || committed+usd > p.maxCost+costRounding
}

// estimate is what s is likely to cost: the mean of what trials of the task
// cost on its own side, or else what the costs of all say, and then no less than
// what those known before the pool played say. The caller holds mu.
func (p *pool) estimate(s slot) float64 {
	m := s.runner.priced()
	own := func(e spending) bool { return e.side == s.runner.run && e.task == s.task.ID }
	if usd, ok := meanOn(m, p.costs.ended, own); ok {
		return usd
	}
	usd := p.costs.estimate(s.task.ID, m)
	history := (&costs{known: p.costs.known}).estimate(s.task.ID, m)
	// [CONTRACT] the cheap end of one side says nothing of the other, whose trial may still run and cost what history says.
	if !math.IsInf(history, 1) {
		usd = max(usd, history*p.costs.drift(m))
	}
	return usd
}

// start counts s as running, and every running trial as having run beside as
// many as now run; the caller holds mu.
func (p *pool) start(s slot) *runningTrial {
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
	p.charge(ended.slot, t)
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
		sum += p.estimate(t.slot)
	}
	return sum
}

// charge counts what t, the trial of s, cost toward the cap, and as what its
// task costs. A cost that is not known, or not whole, counts at the estimate of
// one when that is more; the caller holds mu.
func (p *pool) charge(s slot, t trial) {
	usd := p.estimate(s)
	if known := t.Metrics.CostUSD; known != nil {
		if t.costKnown() || math.IsInf(usd, 1) || usd < *known {
			usd = *known
		}
	}
	p.spent += usd
	if !math.IsInf(usd, 1) {
		ended := spendingOf(t, usd)
		if t.costKnown() {
			ended.side = s.runner.run
		}
		p.costs.ended = append(p.costs.ended, ended)
	}
}

// stopped is the line that says why the cap left trials of all unstarted.
func (p *pool) stopped(left, all int) string {
	why := cost(p.spent) + " spent of"
	switch {
	case math.IsInf(p.spent, 1):
		why = "the cost of a trial is not known, so nothing holds"
	case p.spent < p.maxCost:
		why = cost(p.spent) + " spent, and each trial left is estimated to pass"
	}
	return fmt.Sprintf("stopped: %s the $%.2f cap; %d of %d trials not started", why, p.maxCost, left, all)
}
