// Package workload drives the reference workload that GOALS.md measures
// through a host.Runner, and reports what it saw: how each task went, every
// failed Run, tool call and check with its cause, token usage and cost, the
// time Gotato adds per Turn next to the model's own time, the time to load a
// Session, and whether each Turn's Context matches an inspection of the
// Transcript it was built from (O9).
//
// In CI the tasks from reftasks.ReferenceTasks run with their fake Models. The
// live run passes a real Model and its price:
//
//	report, err := workload.Run(ctx, workload.Config{
//	    Model:     client,
//	    ModelName: "your-model",
//	    Price:     workload.Price{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75},
//	}, reftasks.ReferenceTasks())
//
// Every number about a Run comes from the Runner's Events and RunResults,
// including the store's time to load and save the Session (session_loaded and
// session_saved), so a team can compute the same numbers from its own
// telemetry.
package workload

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// Config says how to drive the workload.
type Config struct {
	// Model replaces each task's fake Model when it is not nil: the live run.
	Model models.Model
	// ModelName names the Model in the report.
	ModelName string
	// Price turns token usage into a cost. A zero Price reports no cost.
	Price Price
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
// build a task's Runner.
func Run(ctx context.Context, cfg Config, tasks []reftasks.Task) (Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg.Plays = max(cfg.Plays, 1)
	cfg.Concurrency = max(cfg.Concurrency, 1)
	if cfg.Store.Records == nil || cfg.Store.Liveness == nil {
		cfg.Store = memoryStore()
	}
	cfg.spend = newSpend(cfg.Price, cfg.MaxCostUSD)
	report := newReport(cfg)
	for _, task := range tasks {
		if cfg.spend.passed() {
			break
		}
		taskReport, err := runTask(ctx, cfg, task)
		if err != nil {
			return report, fmt.Errorf("workload: %s: %w", task.Name, err)
		}
		report.addTask(taskReport)
	}
	report.SpentUSD, report.StoppedAtMaxCost = cfg.spend.total(), cfg.spend.passed()
	return report, nil
}

// newReport starts the report of a run of cfg.
func newReport(cfg Config) Report {
	report := Report{Model: cfg.ModelName, Plays: cfg.Plays, Concurrency: cfg.Concurrency}
	if report.Model == "" && cfg.Model == nil {
		report.Model = "fake"
	}
	if cfg.Price != (Price{}) {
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
		if failure.Cause == CauseGotato || failure.Cause == CauseStore {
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
	runner, err := host.New(WithAgents(host.Config{Store: cfg.Store, Warm: warm}, []profile.AgentProfile{spec}...))
	if err != nil {
		return TaskReport{}, err
	}
	// The inspector rebuilds each Turn's Transcript in a store of its own and
	// inspects it with the same Spec.
	inspectStore := memoryStore()
	inspector, err := host.New(WithAgents(host.Config{Store: inspectStore}, []profile.AgentProfile{spec}...))
	if err != nil {
		return TaskReport{}, err
	}

	started := time.Now()
	plays := runPlays(ctx, runner, cfg, task)
	elapsed := time.Since(started)

	fold := newTaskFold(cfg, task, windowed, contextInspector{runner: inspector, store: inspectStore})
	for i, p := range plays {
		fold.add(ctx, i, p)
	}
	return fold.finish(elapsed), nil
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
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer func() { <-slots }()
			plays[i] = playTask(ctx, runner, cfg, task)
		}(i)
	}
	wg.Wait()
	return plays
}

// play is what one play of a task saw.
type play struct {
	passed      bool
	runs        int
	turns       int
	toolCalls   int
	usage       models.Usage
	laterInput  uint64
	laterCached uint64
	builds      []build
	failures    []failure
	stats       *stats
	final       *record.Record
	sessionID   string
	// live holds the model calls of a task that only a real Model plays, and
	// is nil for the others.
	live *liveCalls
}

// build is one Turn's context_built Event: how many committed Messages the
// Context was built from, and the prefix hash of the request.
type build struct {
	messages int
	prefix   string
}

func playTask(ctx context.Context, runner *host.Runner, cfg Config, task reftasks.Task) play {
	p := play{stats: &stats{}}
	if task.Model == nil {
		p.live = &liveCalls{price: cfg.Price, resumed: -1}
	}
	history := task.History
	if task.Pause > 0 {
		history = ownHistory(history)
	}
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: task.Name, Messages: history})
	if err != nil {
		p.failures = append(p.failures, failure{kind: KindSetup, cause: CauseStore, message: err.Error()})
		return p
	}
	p.sessionID = s.ID

	// Every number about a Run comes from its Events, as a team would
	// compute it from its own telemetry. The model's time runs from a Turn's
	// context_built to its reply_ended, or to run_ended when the call failed;
	// a tool's time runs from tool_started to tool_ended; the store's time is
	// in the Instance's session_loaded and session_saved.
	storeEvents, err := subscribeStoreEvents(ctx, runner, s.ID)
	if err != nil {
		p.failures = append(p.failures, failure{kind: KindSetup, cause: CauseStore, message: err.Error()})
		return p
	}
	defer func() { _ = storeEvents.Close() }()
	answers, calls := p.playPrompts(ctx, runner, storeEvents, cfg.spend, task)
	// The committed tool results add the text of each failure to the
	// report; the Events have already decided its cause.
	results := map[models.ToolCallID]models.ToolResult{}
	p.readFinal(ctx, cfg.Store, s.ID, results)
	p.addToolFailures(calls, results)
	if len(answers) < len(task.Prompts) {
		// The cost cap stopped the play, so its answers say nothing.
		return p
	}
	if err := task.Check(answers); err != nil {
		p.failures = append(p.failures, failure{kind: KindCheck, cause: CauseModel, message: err.Error()})
	} else {
		p.passed = true
	}
	return p
}

// subscribeStoreEvents subscribes to the Instance's session_loaded and
// session_saved Events of one Session.
func subscribeStoreEvents(ctx context.Context, runner *host.Runner, id string) (core.Subscription, error) {
	return runner.SubscribeInstance(ctx, core.SubscribeFilter(func(event core.Event) bool {
		switch event.(type) {
		case host.SessionLoaded, host.SessionSaved:
			return event.Head().SessionID == models.SessionID(id)
		}
		return false
	}))
}

// playPrompts runs each prompt of task on the play's Session in turn, after
// the task's pause when it is the last, and returns the final texts of the Runs
// and the play's tool calls. Once the spend passes its cap it stops, and returns
// fewer texts than the task has prompts.
func (p *play) playPrompts(ctx context.Context, runner *host.Runner, storeEvents core.Subscription, spend *spend, task reftasks.Task) ([]string, []toolCall) {
	o := playObserver{}
	toolStarts := map[models.ToolCallID]time.Time{}
	var answers []string
	for i, prompt := range task.Prompts {
		if spend.passed() {
			break
		}
		if task.Pause > 0 && i == len(task.Prompts)-1 {
			p.pause(ctx, runner, p.sessionID, task)
		}
		answer, f := p.playRun(ctx, runner, prompt, &o, toolStarts)
		if f != nil && spend.passed() {
			p.failures = append(p.failures, failure{kind: KindRun, cause: CauseLimit, code: "max_cost", message: errMaxCost.Error()})
			break
		}
		if f != nil {
			p.failures = append(p.failures, *f)
		}
		answers = append(answers, answer)
		readStoreTimes(ctx, storeEvents, p.stats)
	}
	return answers, o.calls
}

// playRun sends one prompt to the play's Session, counts its Run, and returns
// its final text and, when it failed, how.
func (p *play) playRun(ctx context.Context, runner *host.Runner, prompt string, o *playObserver, toolStarts map[models.ToolCallID]time.Time) (string, *failure) {
	started := time.Now()
	o.started, o.requested, o.streaming = started, false, false
	result, err := runner.StreamRun(ctx, host.RunRequest{SessionID: p.sessionID, Prompt: prompt}, func(event core.Event) error {
		o.observe(p, toolStarts, event)
		if p.live != nil {
			p.live.observe(event)
		}
		return nil
	})
	p.stats.addRun(time.Since(started))
	p.runs++
	p.usage = addUsage(p.usage, result.Result.Usage)
	if f, failed := runFailure(result, err); failed {
		return result.FinalText, &f
	}
	return result.FinalText, nil
}

// readFinal reads the Session back into p.final and its committed tool
// results by call into results.
func (p *play) readFinal(ctx context.Context, st store.Store, id string, results map[models.ToolCallID]models.ToolResult) {
	final, err := store.Open(ctx, st.Records, id)
	if err != nil {
		p.failures = append(p.failures, failure{kind: KindSetup, cause: CauseStore, message: "reading the Session back: " + err.Error()})
		return
	}
	p.final = final
	for _, message := range final.Messages() {
		if message.ToolResult != nil {
			results[message.ToolResult.CallID] = *message.ToolResult
		}
	}
}

// addToolFailures counts the play's tool calls and adds a failure for each
// that failed.
func (p *play) addToolFailures(calls []toolCall, results map[models.ToolCallID]models.ToolResult) {
	p.toolCalls = len(calls)
	for _, call := range calls {
		var committed *models.ToolResult
		if result, ok := results[call.id]; ok {
			committed = &result
		}
		if f, failed := toolFailure(call, committed); failed {
			p.failures = append(p.failures, f)
		}
	}
}

// playObserver reads one play's Run Events into its play. It holds no
// pointer to the play or to the tool start times, so that neither leaves the
// stack.
type playObserver struct {
	calls   []toolCall
	waiting time.Time
	turn    int
	// started, requested and streaming belong to the current Run.
	started              time.Time
	requested, streaming bool
}

// observe reads one Run Event into p; toolStarts holds when each tool call
// started.
func (o *playObserver) observe(p *play, toolStarts map[models.ToolCallID]time.Time, event core.Event) {
	switch e := event.(type) {
	case core.TurnStarted:
		p.turns++
	case core.ContextBuilt:
		o.contextBuilt(p, e)
	case core.TextDelta:
		o.textDelta(p, e)
	case core.ReplyEnded:
		o.modelEnded(p, e.Time)
	case core.ToolStarted:
		toolStarts[e.CallID] = e.Time
	case core.ToolEnded:
		o.toolEnded(p, toolStarts, e)
	case core.TurnEnded:
		o.turnEnded(p, e)
	case core.ReplyCutOff:
		o.modelEnded(p, e.Time)
	case core.RunEnded:
		o.modelEnded(p, e.Time)
	}
}

// contextBuilt records a Turn's build and starts the model's time.
func (o *playObserver) contextBuilt(p *play, e core.ContextBuilt) {
	p.builds = append(p.builds, build{messages: e.SourceMessages, prefix: e.PrefixHash})
	o.waiting, o.streaming = e.Time, false
	if !o.requested {
		p.stats.addBeforeRequest(e.Time.Sub(o.started))
		o.requested = true
	}
}

// textDelta adds the model's time to its first token.
func (o *playObserver) textDelta(p *play, e core.TextDelta) {
	// The first text delta of a Turn: the model's time to its
	// first token.
	if !o.streaming && !o.waiting.IsZero() {
		p.stats.addFirstToken(e.Time.Sub(o.waiting))
		o.streaming = true
	}
}

// modelEnded adds the model's time when the model's reply ended at end.
func (o *playObserver) modelEnded(p *play, end time.Time) {
	if !o.waiting.IsZero() {
		p.stats.addModel(end.Sub(o.waiting))
		o.waiting = time.Time{}
	}
}

// toolEnded adds a tool's time and records its call.
func (o *playObserver) toolEnded(p *play, toolStarts map[models.ToolCallID]time.Time, e core.ToolEnded) {
	if since, ok := toolStarts[e.CallID]; ok {
		p.stats.addTool(e.Time.Sub(since))
	}
	o.calls = append(o.calls, toolCall{id: e.CallID, toolID: e.ToolID, status: string(e.Status), executed: e.Executed})
}

// turnEnded adds a later Turn's input and cached tokens.
func (o *playObserver) turnEnded(p *play, e core.TurnEnded) {
	// A play's first Turn has nothing cached yet; B1 counts
	// from the second on.
	if o.turn > 0 {
		p.laterInput += e.Usage.InputTokens
		p.laterCached += e.Usage.CacheReadTokens
	}
	o.turn++
}

// storeEventsTimeout bounds the wait for the store Events of one Run.
const storeEventsTimeout = 10 * time.Second

// readStoreTimes adds the store's time for one Run: the Instance's
// session_loaded, and the session_saved that ends the Run.
func readStoreTimes(ctx context.Context, events core.Subscription, stats *stats) {
	ctx, cancel := context.WithTimeout(ctx, storeEventsTimeout)
	defer cancel()
	for {
		event, err := events.Next(ctx)
		if err != nil {
			return
		}
		switch e := event.(type) {
		case host.SessionLoaded:
			stats.addLoad(time.Duration(e.ElapsedMS * float64(time.Millisecond)))
		case host.SessionSaved:
			stats.addSave(time.Duration(e.ElapsedMS * float64(time.Millisecond)))
			return
		}
	}
}

// toolCall is one tool_ended Event.
type toolCall struct {
	id       models.ToolCallID
	toolID   string
	status   string
	executed bool
}

func addUsage(a, b models.Usage) models.Usage {
	return models.Usage{
		InputTokens:      a.InputTokens + b.InputTokens,
		OutputTokens:     a.OutputTokens + b.OutputTokens,
		TotalTokens:      a.TotalTokens + b.TotalTokens,
		CacheReadTokens:  a.CacheReadTokens + b.CacheReadTokens,
		CacheWriteTokens: a.CacheWriteTokens + b.CacheWriteTokens,
	}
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
