package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/eval/adapter"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// meetingAdapter stands in for an agent that waits, up to a while, until
// want trials are in it at once, and counts the most that were.
type meetingAdapter struct {
	stubAdapter

	want int

	mu       sync.Mutex
	in, most int
}

func (m *meetingAdapter) Run(ctx context.Context, job adapter.Job) (adapter.Result, error) {
	m.mu.Lock()
	m.in++
	m.most = max(m.most, m.in)
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.in--
		m.mu.Unlock()
	}()
	for deadline := time.Now().Add(500 * time.Millisecond); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		m.mu.Lock()
		met := m.most >= m.want
		m.mu.Unlock()
		if met {
			break
		}
	}
	return m.stubAdapter.Run(ctx, job)
}

// stubTasks writes tasks of the ids.
func stubTasks(t *testing.T, ids ...string) []task.Task {
	t.Helper()
	root := t.TempDir()
	var tasks []task.Task
	for _, id := range ids {
		tasks = append(tasks, stubTask(t, root, id))
	}
	return tasks
}

// openPool is a pool on a machine that always has room.
func openPool(maxCost float64, seed *costs) *pool {
	p := newPool(maxCost, io.Discard, seed)
	p.room = func(int) bool { return true }
	return p
}

// knownCosts is a cost of 1 known for each of ids.
func knownCosts(ids ...string) *costs {
	var trials []trial
	for _, id := range ids {
		trials = append(trials, trialOf(trialSpec{task: id, cost: 1}))
	}
	return costsOf(&run{trials: trials})
}

// parallelOf is how many trials ran at once beside each trial of r's run, in
// the order they were kept.
func parallelOf(r *runner) []int {
	var most []int
	for _, t := range r.run.trials {
		most = append(most, t.Trace.Env.Parallel)
	}
	return most
}

// Trials whose cost is known start at once, and each says how many ran
// beside it; with no cost known, the first runs alone and the rest at once
// after it.
func TestTrialsRunAtOnce(t *testing.T) {
	tasks := stubTasks(t, "a", "b", "c")
	m := &meetingAdapter{solved: "42", want: 3}
	r := testRunner(t, m)
	if err := openPool(100, knownCosts("a", "b", "c")).play(context.Background(), slotsOf(tasks, 1, r)); err != nil {
		t.Fatal(err)
	}
	if got := parallelOf(r); m.most != 3 || !slices.Equal(got, []int{3, 3, 3}) {
		t.Errorf("at most %d at once, each saw %v; want 3", m.most, got)
	}

	tasks = stubTasks(t, "first", "b", "c", "d")
	m = &meetingAdapter{solved: "42", want: 3}
	r = testRunner(t, m)
	if err := openPool(100, &costs{}).play(context.Background(), slotsOf(tasks, 1, r)); err != nil {
		t.Fatal(err)
	}
	if got := parallelOf(r); !slices.Equal(got, []int{1, 3, 3, 3}) {
		t.Errorf("each saw %v at once, want the first alone and then 3", got)
	}
}

// The cap counts the trials running, and the one to start, at their estimated
// cost, so a pool starts no more than the cap would let run one after another.
func TestTheCapCountsTheTrialsRunning(t *testing.T) {
	tasks := stubTasks(t, "a", "b", "c", "d")
	stub := &stubAdapter{solved: "42"}
	r := testRunner(t, stub)
	err := openPool(2.5, knownCosts("a", "b", "c", "d")).play(context.Background(), slotsOf(tasks, 1, r))
	if !errors.Is(err, errCostCap) {
		t.Fatalf("err = %v, want the cost cap", err)
	}
	if stub.runs.Load() != 2 {
		t.Errorf("trials run = %d, want 2: a third would take the cost to $3, past the cap", stub.runs.Load())
	}
}

// cheapTrial is a trial of task that sent what a trial of stubAdapter sends, to
// a model of a hundredth of its price.
func cheapTrial(task string) trial {
	t := trialOf(trialSpec{task: task, trial: 1, pass: true, cost: 0.01})
	t.Trace.Env.Model, t.Trace.Env.Rates = "p/cheap", &catalog.Rates{Input: 0.01}
	t.Trace.Requests = []trace.Request{{Usage: &models.Usage{InputTokens: 1_000_000}}}
	return t
}

// What is known of a task on a cheaper model is taken at the prices of the
// model that plays it, so a cap holds from the first trial on.
func TestTheCapHoldsOnADearerModel(t *testing.T) {
	baseline := &run{trials: []trial{cheapTrial("a"), cheapTrial("b"), cheapTrial("c")}}
	stub := &stubAdapter{solved: "42"}
	r := testRunner(t, stub)
	err := openPool(1, costsOf(baseline)).play(t.Context(), slotsOf(stubTasks(t, "a", "b", "c", "d"), 1, r))
	if !errors.Is(err, errCostCap) || stub.runs.Load() != 1 {
		t.Errorf("%d trials of $1 ran under a cap of $1: %v", stub.runs.Load(), err)
	}
}

// A trial that names no tokens counts toward the cap at its estimate, and one
// that has none ends the run, since no cap would hold.
func TestATrialOfUnknownCostCountsAtItsEstimate(t *testing.T) {
	stub := &stubAdapter{solved: "42", mute: true}
	tasks := stubTasks(t, "a", "b", "c", "d")
	err := openPool(2.5, knownCosts("a", "b", "c", "d")).play(t.Context(), slotsOf(tasks, 1, testRunner(t, stub)))
	if !errors.Is(err, errCostCap) || stub.runs.Load() != 2 {
		t.Errorf("%d trials estimated at $1 ran under a cap of $2.50, want 2: %v", stub.runs.Load(), err)
	}
	stub = &stubAdapter{solved: "42", mute: true}
	log, err := playAll(t.Context(), testRunner(t, stub), 2.5, tasks...)
	if !errors.Is(err, errCostCap) || stub.runs.Load() != 1 || !strings.Contains(log, "cost of a trial is not known") {
		t.Errorf("%d trials of a cost nobody knows ran, %v:\n%s", stub.runs.Load(), err, log)
	}
}

// Trials that cost more than was known of their tasks raise what the ones to
// come are taken to cost, so a baseline of cheaper trials does not carry a run
// past its cap.
func TestTheCapLearnsThatTrialsCostMore(t *testing.T) {
	tasks := stubTasks(t, "a", "b", "c", "d", "e", "f")
	baseline := &run{}
	for _, tk := range tasks {
		baseline.trials = append(baseline.trials, trialOf(trialSpec{task: tk.ID, cost: 0.1}))
	}
	stub := &stubAdapter{solved: "42"}
	r := testRunner(t, stub)
	p := openPool(3, costsOf(baseline))
	p.room = func(running int) bool { return running < 2 }
	if err := p.play(context.Background(), slotsOf(tasks, 1, r)); !errors.Is(err, errCostCap) {
		t.Fatalf("err = %v, want the cost cap", err)
	}
	if stub.runs.Load() != 3 {
		t.Errorf("trials run = %d, want 3: each cost $1 where $0.10 was known", stub.runs.Load())
	}
}

// A machine with no room, and a model reached through a sign-in, each play
// one trial at a time.
func TestOneAtATime(t *testing.T) {
	for _, c := range []struct {
		name, model string
		room        bool
	}{{"a busy machine", "p/m", false}, {"a sign-in", "chatgpt/m", true}} {
		tasks := stubTasks(t, "a", "b", "c")
		m := &meetingAdapter{solved: "42", want: 2}
		r := testRunner(t, m)
		r.env.Model = c.model
		p := openPool(100, knownCosts("a", "b", "c"))
		p.room = func(int) bool { return c.room }
		if err := p.play(context.Background(), slotsOf(tasks, 1, r)); err != nil {
			t.Fatal(err)
		}
		if got := parallelOf(r); m.most != 1 || !slices.Equal(got, []int{1, 1, 1}) {
			t.Errorf("%s: %d at once, each saw %v", c.name, m.most, got)
		}
	}
}

// A sign-in is its provider's, so trials of two models that share one run one
// at a time too.
func TestTwoModelsOfOneSignInRunOneAtATime(t *testing.T) {
	m := &meetingAdapter{solved: "42", want: 2}
	one, other := testRunner(t, m), testRunner(t, m)
	one.env.Model, other.env.Model = "chatgpt/one", "chatgpt/other"
	if err := openPool(100, knownCosts("a")).play(t.Context(), slotsOf(stubTasks(t, "a"), 2, one, other)); err != nil {
		t.Fatal(err)
	}
	if m.most != 1 {
		t.Errorf("%d trials of one sign-in ran at once", m.most)
	}
}

// A trial is estimated at what its task cost on its model, else its known cost,
// else what the task cost on another model at the ratio of their rates, else
// what any trial cost, and at +Inf with nothing known.
func TestACostIsEstimatedFromWhatIsKnown(t *testing.T) {
	m := pricedModel{name: "p/m", rates: catalog.Rates{Input: 1}}
	c := &costs{}
	if got := c.estimate("a", m); !math.IsInf(got, 1) {
		t.Errorf("nothing known: %v", got)
	}
	spent := func(task string, usd float64) spending { return spending{model: m, task: task, usd: usd} }
	c.known = []spending{spent("a", 4), spendingOf(cheapTrial("d"), 0.01)}
	c.ended = []spending{spent("b", 1), spent("b", 3)}
	for task, want := range map[string]float64{"a": 4, "b": 2, "c": 2, "d": 1} {
		if got := c.estimate(task, m); math.Abs(got-want) > 1e-9 {
			t.Errorf("estimate(%s) = %v, want %v", task, got, want)
		}
	}
}

// The slots alternate the runners on each trial of each task, the base first.
func TestSlotsAlternateTheSides(t *testing.T) {
	base, head := &runner{}, &runner{}
	var got []string
	for _, s := range slotsOf(stubTasks(t, "a", "b"), 2, base, head) {
		side := "head"
		if s.runner == base {
			side = "base"
		}
		got = append(got, fmt.Sprintf("%s%d%s", s.task.ID, s.n, side))
	}
	want := []string{"a1base", "a1head", "a2base", "a2head", "b1base", "b1head", "b2base", "b2head"}
	if !slices.Equal(got, want) {
		t.Errorf("slots %v, want %v", got, want)
	}
}

// heldAdapter stands in for the agent of a side: it tells started of each
// trial, as "base a-1", and holds one that has a gate until the gate closes, as
// a provider does that has the agent wait.
type heldAdapter struct {
	stubAdapter

	side    string
	started chan<- string
	gates   map[string]chan struct{}
}

func (h *heldAdapter) Run(ctx context.Context, job adapter.Job) (adapter.Result, error) {
	name := h.side + " " + filepath.Base(job.OutDir)
	h.started <- name
	if gate, held := h.gates[name]; held {
		select {
		case <-gate:
		case <-ctx.Done():
		}
	}
	return h.stubAdapter.Run(ctx, job)
}

// logLines hands a test each line that a pool logs.
type logLines chan string

func (l logLines) Write(line []byte) (int, error) {
	l <- string(line)
	return len(line), nil
}

// twoSides are the runners of a base and of a head, whose trials cost usd each.
func twoSides(t *testing.T, usd ...float64) []*runner {
	t.Helper()
	sides := []*runner{testRunner(t, nil), testRunner(t, nil)}
	for i, r := range sides {
		r.env.Rates = &catalog.Rates{Input: usd[i]}
	}
	return sides
}

// playHeld plays all, the slots of two sides, with p, holding the trials that
// gates names. It returns what tells of each start, and of the end.
func playHeld(t *testing.T, p *pool, all []slot, gates map[string]chan struct{}) (<-chan string, <-chan error) {
	t.Helper()
	started, played := make(chan string, len(all)), make(chan error, 1)
	for i, side := range []string{baseSide, headSide} {
		all[i].runner.adapter = &heldAdapter{solved: "42", side: side, started: started, gates: gates}
	}
	go func() { played <- p.play(t.Context(), all) }()
	return started, played
}

// While one side of a task's first pair waits for its provider, the other
// side's cheap end starts no replica of the task, and other tasks play on.
func TestReplicasWaitForTheFirstPair(t *testing.T) {
	gate := make(chan struct{})
	all := slotsOf(stubTasks(t, "a", "b"), 3, twoSides(t, 1, 1)...)
	started, played := playHeld(t, openPool(100, knownCosts("a", "b")), all, map[string]chan struct{}{"head a-1": gate})
	var got []string
	for range 8 {
		got = append(got, testkit.Receive(t, "a trial to start beside the one that waits", started))
	}
	slices.Sort(got)
	want := []string{"base a-1", "base b-1", "base b-2", "base b-3", "head a-1", "head b-1", "head b-2", "head b-3"}
	if !slices.Equal(got, want) {
		t.Errorf("while head a-1 waits, started %q, want %q", got, want)
	}
	close(gate)
	if err := testkit.Receive(t, "the pool to end", played); err != nil {
		t.Fatal(err)
	}
	if rest := len(started); rest != 4 {
		t.Errorf("%d trials of a started after its first pair, want 4", rest)
	}
}

// A pair that has begun is completed before the replicas its wait let pass, so
// the two sides still meet the same provider.
func TestAPairThatBeganIsCompletedFirst(t *testing.T) {
	gates := map[string]chan struct{}{}
	for _, name := range []string{"base a-1", "head a-1", "base b-1", "head b-1"} {
		gates[name] = make(chan struct{})
	}
	p := openPool(100, knownCosts("a", "b"))
	p.room = func(running int) bool { return running < 2 }
	started, played := playHeld(t, p, slotsOf(stubTasks(t, "a", "b"), 2, twoSides(t, 1, 1)...), gates)
	for range 2 {
		testkit.Receive(t, "the first pair to start", started)
	}
	for _, step := range []struct{ ends, starts string }{{"base a-1", "base b-1"}, {"head a-1", "head b-1"}} {
		close(gates[step.ends])
		if got := testkit.Receive(t, "a trial to start", started); got != step.starts {
			t.Errorf("after %s, %s started, want %s", step.ends, got, step.starts)
		}
	}
	close(gates["base b-1"])
	close(gates["head b-1"])
	if err := testkit.Receive(t, "the pool to end", played); err != nil {
		t.Fatal(err)
	}
}

// A trial whose cost is not known tells nothing of the next, so the replicas
// after it go on a pair at a time.
func TestAnUnknownCostIsNoObservation(t *testing.T) {
	base, head := testRunner(t, &stubAdapter{solved: "42", mute: true}), testRunner(t, &stubAdapter{solved: "42", mute: true})
	if err := openPool(100, knownCosts("a")).play(t.Context(), slotsOf(stubTasks(t, "a"), 3, base, head)); err != nil {
		t.Fatal(err)
	}
	for _, r := range []*runner{base, head} {
		if got := parallelOf(r); len(got) != 3 || slices.Max(got) > 2 {
			t.Errorf("each saw %v at once, want 3 trials of at most 2", got)
		}
	}
}

// A history far cheaper than the trials turn out to be starts a pair of each
// task and no more, and what those cost holds the rest: 18 trials planned at
// $0.17 that cost $0.45 end near a cap of $0.20.
func TestACheapHistoryDoesNotFloodTheCap(t *testing.T) {
	baseline := &run{}
	for _, id := range []string{"a", "b", "c"} {
		baseline.trials = append(baseline.trials, trialOf(trialSpec{task: id, cost: 0.1727 / 18}))
	}
	stub := &stubAdapter{solved: "42"}
	base, head := testRunner(t, stub), testRunner(t, stub)
	for _, r := range []*runner{base, head} {
		r.env.Rates = &catalog.Rates{Input: 0.45405 / 18}
	}
	err := openPool(0.20, costsOf(baseline)).play(t.Context(), slotsOf(stubTasks(t, "a", "b", "c"), 3, base, head))
	if !errors.Is(err, errCostCap) || stub.runs.Load() != 7 {
		t.Errorf("%d trials of $0.0252 ran under a cap of $0.20, want 7: %v", stub.runs.Load(), err)
	}
}

// A trial estimated to end at the cap starts, whatever adding the costs up
// rounds to, and one estimated to end past it does not.
func TestATrialMayEndAtTheCap(t *testing.T) {
	for _, c := range []struct {
		maxCost float64
		want    int32
	}{{0.3, 3}, {0.2999, 2}, {0.3001, 3}, {0.1, 1}, {0.0999, 0}} {
		stub := &stubAdapter{solved: "42"}
		r := testRunner(t, stub)
		r.env.Rates = &catalog.Rates{Input: 0.1}
		baseline := &run{trials: []trial{trialOf(trialSpec{task: "a", cost: 0.1})}}
		err := openPool(c.maxCost, costsOf(baseline)).play(t.Context(), slotsOf(stubTasks(t, "a"), 4, r))
		if !errors.Is(err, errCostCap) || stub.runs.Load() != c.want {
			t.Errorf("%d trials of $0.10 ran under a cap of $%v, want %d: %v", stub.runs.Load(), c.maxCost, c.want, err)
		}
	}
}

// A task too dear for what is left of the cap is left out, and the cheaper
// tasks after it play.
func TestATaskPastTheCapLeavesTheOthers(t *testing.T) {
	baseline := &run{trials: []trial{trialOf(trialSpec{task: "dear", cost: 5}), trialOf(trialSpec{task: "cheap", cost: 1})}}
	r := testRunner(t, &stubAdapter{solved: "42"})
	err := openPool(2.5, costsOf(baseline)).play(t.Context(), slotsOf(stubTasks(t, "dear", "cheap"), 2, r))
	var played []string
	for _, tr := range r.run.trials {
		played = append(played, tr.Task)
	}
	if !errors.Is(err, errCostCap) || !slices.Equal(played, []string{"cheap", "cheap"}) {
		t.Errorf("played %q, want the cheap task twice: %v", played, err)
	}
}

// Each side is taken to cost what its own trials did, so cheap trials of the
// base that end first do not make room for a dear one of the change, and a side
// too dear to go on ends its task rather than leave the other to play alone.
func TestEachSideCountsAtItsOwnCost(t *testing.T) {
	for _, c := range []struct {
		base, head   float64
		bases, heads int
	}{{0.25, 0.75, 3, 3}, {0.01, 1, 3, 2}} {
		gate, ended := make(chan struct{}), make(logLines, 16)
		gates := map[string]chan struct{}{}
		for n := 2; n <= 6; n++ {
			gates[fmt.Sprintf("head a-%d", n)] = gate
		}
		p := openPool(3, knownCosts("a"))
		p.log = ended
		sides := twoSides(t, c.base, c.head)
		_, played := playHeld(t, p, slotsOf(stubTasks(t, "a"), 6, sides...), gates)
		for range 4 {
			testkit.Receive(t, "the first pair and two more of the base to end", ended)
		}
		close(gate)
		if err := testkit.Receive(t, "the pool to end", played); !errors.Is(err, errCostCap) {
			t.Errorf("err = %v, want the cost cap", err)
		}
		if bases, heads := len(sides[0].run.trials), len(sides[1].run.trials); bases != c.bases || heads != c.heads {
			t.Errorf("%d trials of $%v and %d of $%v cost $%v under a cap of $3, want %d and %d", bases, c.base, heads, c.head, p.spent, c.bases, c.heads)
		}
	}
}

// What a trial cost that ends while the machine's load is read counts before
// the next one starts.
func TestATrialThatEndsWhileTheLoadIsReadCounts(t *testing.T) {
	gate, ended := make(chan struct{}), make(logLines, 4)
	held := &heldAdapter{solved: "42", side: baseSide, started: make(chan string, 2), gates: map[string]chan struct{}{"base a-1": gate}}
	baseline := &run{trials: []trial{trialOf(trialSpec{task: "a", cost: 0.1}), trialOf(trialSpec{task: "b", cost: 0.1})}}
	p := newPool(0.5, ended, costsOf(baseline))
	p.room = func(int) bool {
		close(gate)
		testkit.Receive(t, "the trial of $1 to end", ended)
		return true
	}
	err := p.play(t.Context(), slotsOf(stubTasks(t, "a", "b"), 1, testRunner(t, held)))
	if !errors.Is(err, errCostCap) || held.runs.Load() != 1 {
		t.Errorf("%d trials ran where the first cost $1 under a cap of $0.50: %v", held.runs.Load(), err)
	}
}

// A trial whose cost is not known counts at what its own side costs, and is no
// observation of that.
func TestAnUnknownCostCountsAtItsSidesOwn(t *testing.T) {
	p := openPool(10, &costs{})
	base, head := testRunner(t, nil), testRunner(t, nil)
	unknown := trialOf(trialSpec{task: "a"})
	unknown.Metrics.CostUSD = nil
	tk := stubTasks(t, "a")[0]
	p.charge(slot{task: tk, n: 1, runner: base}, trialOf(trialSpec{task: "a", cost: 0.5}))
	p.charge(slot{task: tk, n: 1, runner: head}, unknown)
	p.charge(slot{task: tk, n: 2, runner: head}, trialOf(trialSpec{task: "a", cost: 2}))
	p.charge(slot{task: tk, n: 3, runner: head}, unknown)
	if p.spent != 0.5+0.5+2+2 {
		t.Errorf("spent $%v, want $5: the unknown trials at $0.50, all that was known, and then at $2", p.spent)
	}
}

// While the first trials of the change are held, the base's cheap ends do not
// lower what they are taken to cost below the history of their task, or that of
// other tasks for a new one, so they make no room for more tasks than the cap
// holds.
func TestAHeldSideCountsAtItsHistory(t *testing.T) {
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	for _, c := range []struct {
		known               []string
		history, base, head float64
	}{{ids, 1, 0.1, 1}, {ids, 0.75, 0.25, 0.75}, {[]string{"old", "older"}, 1, 0.1, 1}} {
		baseline := &run{}
		for _, id := range c.known {
			baseline.trials = append(baseline.trials, trialOf(trialSpec{task: id, cost: c.history}))
		}
		p, sides := openPool(3, costsOf(baseline)), twoSides(t, c.base, c.head)
		left := slotsOf(stubTasks(t, ids...), 3, sides...)
		var held []*runningTrial
		var err error
		for err == nil {
			var next int
			var started *runningTrial
			next, started, err = p.startNext(t.Context(), left)
			switch {
			case started != nil && started.runner == sides[0]:
				p.end(started, trialOf(trialSpec{task: started.task.ID, trial: started.n, cost: c.base}), nil)
			case started != nil:
				held = append(held, started)
			// Nothing more starts beside the held trials, so they end.
			default:
				for _, h := range held {
					p.end(h, trialOf(trialSpec{task: h.task.ID, trial: h.n, cost: c.head}), nil)
				}
				held = nil
			}
			if started != nil {
				left = slices.Delete(left, next, next+1)
			}
		}
		if !errors.Is(err, errCostCap) || p.spent > 3+costRounding || len(sides[1].run.trials) == 0 {
			t.Errorf("history $%v of %v: %d trials of $%v and %d of $%v cost $%.2f under a cap of $3: %v",
				c.history, c.known, len(sides[0].run.trials), c.base, len(sides[1].run.trials), c.head, p.spent, err)
		}
	}
}

// A cost known in part counts toward the cap when it is more than the estimate,
// and is no price of its side.
func TestAPartialCostIsNoPriceOfItsSide(t *testing.T) {
	p, sides, tk := openPool(10, &costs{}), twoSides(t, 1, 1), stubTasks(t, "a")[0]
	partial := trialOf(trialSpec{task: "a", cost: 3})
	partial.Metrics.UnpricedRequests = 1
	p.charge(slot{task: tk, n: 1, runner: sides[0]}, trialOf(trialSpec{task: "a", cost: 0.5}))
	p.charge(slot{task: tk, n: 1, runner: sides[1]}, partial)
	if got := p.estimate(slot{task: tk, n: 2, runner: sides[1]}); p.spent != 3.5 || got != 1.75 {
		t.Errorf("spent $%v and the next is estimated at $%v, want $3.5 and the $1.75 of both sides", p.spent, got)
	}
}
