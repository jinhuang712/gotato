package workload

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// Config says how to drive the workload.
type Config struct {
	// Model replaces each task's fake Model when it is not nil: the live run.
	Model models.Model
	// ModelName names the Model in the report.
	ModelName string
	// Price turns token usage into a cost. A zero Price reports no cost.
	Price catalog.Prices
	// Store holds the Sessions. Nil uses a memory store; a file store times
	// loads and saves from disk.
	Store store.Store
	// Plays is how many times each task is played. Zero plays it once.
	Plays int
	// Concurrency is how many plays of a task run at once on one Runner.
	// Zero or one plays them one after another; more runs the task under
	// load.
	Concurrency int
	// SkipContextCheck leaves out the comparison of each Turn's Context with
	// an inspection, for benchmarks that measure only the plays.
	SkipContextCheck bool
	// MaxCostUSD stops the run before the next model call once the calls so
	// far cost more at Price. Zero is no cap. Plays that run at once may each
	// finish the call they are in.
	MaxCostUSD float64

	spend *spend
}

// Run plays every task and reports what it measured. A failed Run, tool call
// or check is reported, not returned; Run returns an error only when it cannot
// build a task's Runner, and ctx's own once ctx ends. The report then holds the
// tasks played before, and not the one that was cut, whose plays say nothing.
func Run(ctx context.Context, cfg Config, tasks []reftasks.Task) (Report, error) {
	cfg.Plays = max(cfg.Plays, 1)
	cfg.Concurrency = max(cfg.Concurrency, 1)
	if cfg.Store.Records == nil || cfg.Store.Liveness == nil {
		cfg.Store = memoryStore()
	}
	cfg.spend = newSpend(cfg.Price, cfg.MaxCostUSD)
	report := newReport(cfg)
	err := report.play(ctx, cfg, tasks)
	report.SpentUSD, report.StoppedAtMaxCost = cfg.spend.total(), cfg.spend.passed()
	return report, err
}

// play plays tasks in turn and adds each to the report, until the spend passes
// its cap.
func (r *Report) play(ctx context.Context, cfg Config, tasks []reftasks.Task) error {
	for _, task := range tasks {
		if cfg.spend.passed() {
			return nil
		}
		played, err := runTask(ctx, cfg, task)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("workload: %s: %w", task.Name, err)
		}
		r.addTask(played)
	}
	return nil
}

// newReport starts the report of a run of cfg.
func newReport(cfg Config) Report {
	report := Report{Model: cfg.ModelName, Plays: cfg.Plays, Concurrency: cfg.Concurrency}
	if report.Model == "" && cfg.Model == nil {
		report.Model = "fake"
	}
	if cfg.Price != (catalog.Prices{}) {
		price := cfg.Price
		report.Price = &price
	}
	return report
}

// addTask adds what one task measured to the report.
func (r *Report) addTask(task TaskReport) {
	r.Tasks = append(r.Tasks, task)
	r.ContextMismatches += task.ContextMismatches
	for _, failure := range task.Failures {
		if failure.Cause.ours() {
			r.GotatoFailures += failure.Count
		}
	}
}

func runTask(ctx context.Context, cfg Config, task reftasks.Task) (TaskReport, error) {
	model, windowed := taskModel(cfg, task)
	spec := profile.AgentProfile{
		Name:        task.Name,
		Model:       model,
		ModelName:   cfg.ModelName,
		Instruction: task.Instruction,
		Tools:       task.Tools,
		ToolSets:    task.ToolSets,
		Limits:      task.Limits,
	}
	if task.Recap {
		spec.Compact.Recap = compaction.ModelRecap{}
	}
	// A live play sends its next prompt at once, which would cancel an idle
	// compaction after its Recap call was paid for.
	warm := host.WarmPolicy{NoIdleCompaction: cfg.Model != nil}
	runner, err := host.New(WithAgents(host.Config{Store: cfg.Store, Warm: warm}, spec))
	if err != nil {
		return TaskReport{}, err
	}
	defer closeRunner(ctx, runner)
	// The inspector rebuilds each Turn's Transcript in a store of its own and
	// inspects it with the same Spec.
	inspectStore := memoryStore()
	inspector, err := host.New(WithAgents(host.Config{Store: inspectStore}, spec))
	if err != nil {
		return TaskReport{}, err
	}
	defer closeRunner(ctx, inspector)

	started := time.Now()
	plays := runPlays(ctx, runner, cfg, task)
	elapsed := time.Since(started)

	fold := newTaskFold(cfg, task, windowed, contextInspector{runner: inspector, store: inspectStore})
	for i, p := range plays {
		fold.add(ctx, i, p)
	}
	return fold.finish(elapsed), nil
}

// closeTimeout bounds the write that takes a Runner's Liveness row away.
const closeTimeout = 5 * time.Second

// closeRunner ends runner, so that a store keeps no row of it that says it is
// alive, and its warm Sessions are not beside the next task measured.
func closeRunner(ctx context.Context, runner *host.Runner) {
	// [LIVENESS] a workload that was interrupted still takes its rows away, so the time to do it is its own.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
	defer cancel()
	_ = runner.Close(ctx)
}

// taskModel returns the Model a task plays against: the live one when the
// config has it, else the task's fake. A task with a window plays against a
// fake Model that has one: the driver counts every request against it, and
// refuses one over it. That Model is returned too, or nil. A live Model is only
// given the task's window. With a cost cap, the Model refuses calls past it.
func taskModel(cfg Config, task reftasks.Task) (models.Model, *windowModel) {
	model := task.Model
	if cfg.Model != nil {
		model = cfg.Model
	}
	if cfg.spend != nil {
		model = cappedModel{Model: model, spend: cfg.spend}
	}
	switch {
	case task.Window > 0 && cfg.Model == nil:
		windowed := newWindowModel(model, task.Window)
		return windowed, windowed
	case task.Window > 0:
		return taskWindowModel{Model: model, window: task.Window}, nil
	}
	return model, nil
}

// runPlays plays the task cfg.Plays times, cfg.Concurrency at once.
func runPlays(ctx context.Context, runner *host.Runner, cfg Config, task reftasks.Task) []play {
	plays := make([]play, cfg.Plays)
	slots := make(chan struct{}, cfg.Concurrency)
	var wg sync.WaitGroup
	for i := range plays {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			plays[i] = playTask(ctx, runner, cfg, task)
		})
	}
	wg.Wait()
	return plays
}

// memoryStore is a Store of one MemoryStore, for a play that was given none.
func memoryStore() store.Store {
	m := store.NewMemoryStore()
	return store.Store{Records: m, Liveness: m}
}

// WithAgents registers agents as the Config's AgentProfiles, the first the
// default.
func WithAgents(cfg host.Config, agents ...profile.AgentProfile) host.Config {
	registry := profile.NewRegistry(nil)
	for _, agent := range agents {
		if err := registry.RegisterAgentProfileInline(agent); err != nil {
			panic(err)
		}
	}
	cfg.Profiles, cfg.DefaultAgent = registry, agents[0].Name
	return cfg
}
