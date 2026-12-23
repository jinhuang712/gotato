package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/eval/adapter"
	"github.com/jinhuang712/gotato/eval/task"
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
	c := &costs{}
	for _, id := range ids {
		c.know(id, 1)
	}
	return c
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

// The cap counts the trials running at their estimated cost, so a pool
// starts no more than the cap would let run one after another.
func TestTheCapCountsTheTrialsRunning(t *testing.T) {
	tasks := stubTasks(t, "a", "b", "c", "d")
	stub := &stubAdapter{solved: "42"}
	r := testRunner(t, stub)
	err := openPool(2.5, knownCosts("a", "b", "c", "d")).play(context.Background(), slotsOf(tasks, 1, r))
	if !errors.Is(err, errCostCap) {
		t.Fatalf("err = %v, want the cost cap", err)
	}
	if stub.runs.Load() != 3 {
		t.Errorf("trials run = %d, want 3: the third takes the cost to $3, past the cap", stub.runs.Load())
	}
}

// Trials that cost more than was known of their tasks raise what the ones to
// come are taken to cost, so a baseline of cheaper trials does not carry a run
// past its cap.
func TestTheCapLearnsThatTrialsCostMore(t *testing.T) {
	tasks := stubTasks(t, "a", "b", "c", "d", "e", "f")
	seed := &costs{}
	for _, tk := range tasks {
		seed.know(tk.ID, 0.1)
	}
	stub := &stubAdapter{solved: "42"}
	r := testRunner(t, stub)
	p := openPool(3, seed)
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

// A trial is estimated at what its task cost, else its known cost, else what
// any trial cost, and at +Inf with nothing known.
func TestACostIsEstimatedFromWhatIsKnown(t *testing.T) {
	c := &costs{}
	if got := c.estimate("a"); !math.IsInf(got, 1) {
		t.Errorf("nothing known: %v", got)
	}
	c.know("a", 4)
	c.add("b", 1)
	c.add("b", 3)
	for task, want := range map[string]float64{"a": 4, "b": 2, "c": 2} {
		if got := c.estimate(task); got != want {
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
