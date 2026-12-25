package workload

import (
	"context"
	"fmt"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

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
	stats       stats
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
	var p play
	if task.Model == nil {
		p.live = &liveCalls{rates: catalog.Rates{Prices: cfg.Price}, resumed: -1}
	}
	history := task.History
	if task.Pause > 0 {
		history = ownHistory(history)
	}
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: task.Name, Messages: history})
	if err != nil {
		p.fail(setupFailure(err))
		return p
	}
	p.sessionID = s.ID

	// Every number about a Run comes from its Events, as a team would
	// compute it from its own telemetry. The model's time runs from a Turn's
	// reply_started to its reply_ended, or to run_ended when the call failed,
	// and a compaction_ended says how long its Recap took; the tools' time is
	// that in which any ran, from tool_started to tool_ended; the store's time
	// is in the Instance's session_loaded and session_saved.
	storeEvents, err := subscribeStoreEvents(ctx, runner, s.ID)
	if err != nil {
		p.fail(setupFailure(err))
		return p
	}
	defer func() { _ = storeEvents.Close() }()
	answers, calls := p.playPrompts(ctx, runner, storeEvents, cfg.spend, task)
	p.readFinal(ctx, cfg.Store)
	p.addToolFailures(calls)
	if len(answers) < len(task.Prompts) {
		// A Run failed, or the cost cap stopped the play, so its answers say
		// nothing.
		return p
	}
	if err := task.Check(answers); err != nil {
		p.fail(newFailure(KindCheck, CauseModel, err.Error()))
	} else {
		p.passed = true
	}
	return p
}

func (p *play) fail(f failure) { p.failures = append(p.failures, f) }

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
// that completed and the play's tool calls. Once the spend passes its cap it
// stops.
func (p *play) playPrompts(ctx context.Context, runner *host.Runner, storeEvents core.Subscription, spend *spend, task reftasks.Task) ([]string, []core.ToolEnded) {
	o := playObserver{play: p, running: map[models.ToolCallID]bool{}}
	var answers []string
	for i, prompt := range task.Prompts {
		if spend.passed() {
			break
		}
		if task.Pause > 0 && i == len(task.Prompts)-1 {
			p.pause(ctx, runner, task)
		}
		answer, f := p.playRun(ctx, runner, prompt, &o)
		if f == nil {
			answers = append(answers, answer)
		} else {
			p.fail(spend.stopped(*f))
		}
		p.readStoreTimes(ctx, storeEvents)
	}
	return answers, o.calls
}

// playRun sends one prompt to the play's Session, counts its Run, and returns
// its final text and, when it failed, how.
func (p *play) playRun(ctx context.Context, runner *host.Runner, prompt string, o *playObserver) (string, *failure) {
	started := time.Now()
	o.started, o.requested, o.streaming = started, false, false
	clear(o.running)
	result, err := runner.StreamRun(ctx, host.RunRequest{SessionID: p.sessionID, Prompt: prompt}, func(event core.Event) error {
		o.observe(event)
		if p.live != nil {
			p.live.observe(event)
		}
		return nil
	})
	p.stats.run += time.Since(started)
	p.runs++
	p.usage = p.usage.Add(result.Result.Usage)
	return result.FinalText, runFailure(result, err)
}

// readFinal reads the Session back into p.final.
func (p *play) readFinal(ctx context.Context, st store.Store) {
	final, err := store.Open(ctx, st.Records, p.sessionID)
	if err != nil {
		p.fail(setupFailure(fmt.Errorf("reading the Session back: %w", err)))
		return
	}
	p.final = final
}

// addToolFailures counts the play's tool calls and adds a failure for each
// that failed. Its Event decides the cause, and the committed result gives it
// the text.
func (p *play) addToolFailures(calls []core.ToolEnded) {
	p.toolCalls = len(calls)
	texts := map[models.ToolCallID]string{}
	if p.final != nil {
		for _, message := range p.final.Messages() {
			if message.ToolResult != nil {
				texts[message.ToolResult.CallID] = message.ToolResult.SafeError
			}
		}
	}
	for _, call := range calls {
		if f := toolFailure(call, texts[call.CallID]); f != nil {
			p.fail(*f)
		}
	}
}

// playObserver reads the Run Events of one play into it.
type playObserver struct {
	play *play
	// calls are the tool calls that ended, running those that began and have
	// not, and anyRan is when the first of running began beside no other.
	calls   []core.ToolEnded
	running map[models.ToolCallID]bool
	anyRan  time.Time
	// ended is how many Turns ended.
	ended int
	// waiting is when the model was asked for a reply, and zero when it has
	// ended one.
	waiting time.Time
	// started, requested and streaming belong to the current Run.
	started              time.Time
	requested, streaming bool
}

func (o *playObserver) observe(event core.Event) {
	switch e := event.(type) {
	case core.TurnStarted:
		o.play.turns++
	case core.ContextBuilt:
		o.contextBuilt(e)
	case core.ReplyStarted:
		o.waiting = e.Time
	case core.TextDelta:
		o.textDelta(e)
	case core.ReplyEnded, core.ReplyCutOff, core.RunEnded:
		o.modelEnded(event.Head().Time)
	case core.ToolStarted:
		o.toolStarted(e)
	case core.ToolEnded:
		o.toolEnded(e)
	case core.CompactionEnded, core.CompactionFailed:
		o.play.stats.model += recapTime(event)
	case core.TurnEnded:
		o.turnEnded(e)
	}
}

// contextBuilt records a Turn's build, and the time to a Run's first.
func (o *playObserver) contextBuilt(e core.ContextBuilt) {
	o.play.builds = append(o.play.builds, build{messages: e.SourceMessages, prefix: e.PrefixHash})
	o.streaming = false
	if !o.requested {
		o.play.stats.beforeRequest += since(o.started, e.Time)
		o.requested = true
	}
}

// textDelta adds the model's time to its first token, at a Turn's first text.
func (o *playObserver) textDelta(e core.TextDelta) {
	if o.streaming || o.waiting.IsZero() {
		return
	}
	o.play.stats.firstToken += since(o.waiting, e.Time)
	o.play.stats.firstTokens++
	o.streaming = true
}

// modelEnded adds the model's time when its reply ended at end.
func (o *playObserver) modelEnded(end time.Time) {
	if !o.waiting.IsZero() {
		o.play.stats.model += since(o.waiting, end)
		o.waiting = time.Time{}
	}
}

// toolStarted starts the tools' time when no other tool runs.
func (o *playObserver) toolStarted(e core.ToolStarted) {
	if len(o.running) == 0 {
		o.anyRan = e.Time
	}
	o.running[e.CallID] = true
}

// toolEnded records a call, and adds the tools' time once none runs.
func (o *playObserver) toolEnded(e core.ToolEnded) {
	o.calls = append(o.calls, e)
	if !o.running[e.CallID] {
		return
	}
	delete(o.running, e.CallID)
	if len(o.running) == 0 {
		o.play.stats.tool += since(o.anyRan, e.Time)
	}
}

// recapTime is how long the model took to write the Recap of a compaction, one
// that came to nothing too.
func recapTime(end core.Event) time.Duration {
	switch e := end.(type) {
	case core.CompactionFailed:
		return elapsed(e.RecapElapsedMS)
	case core.CompactionEnded:
		if e.Compaction != nil {
			return elapsed(e.Compaction.RecapElapsedMS)
		}
	}
	return 0
}

// turnEnded adds a Turn's input and cached tokens, from the second Turn on: a
// play's first has nothing cached yet.
func (o *playObserver) turnEnded(e core.TurnEnded) {
	if o.ended > 0 {
		o.play.laterInput += e.Usage.InputTokens
		o.play.laterCached += e.Usage.CacheReadTokens
	}
	o.ended++
}

// since is the time from start to end, or 0 when the clock went back.
func since(start, end time.Time) time.Duration { return max(end.Sub(start), 0) }

// storeEventsTimeout bounds the wait for the store Events of one Run.
const storeEventsTimeout = 10 * time.Second

// readStoreTimes adds the store's time for one Run: the Instance's
// session_loaded, and the session_saved that ends the Run.
func (p *play) readStoreTimes(ctx context.Context, events core.Subscription) {
	ctx, cancel := context.WithTimeout(ctx, storeEventsTimeout)
	defer cancel()
	for {
		event, err := events.Next(ctx)
		if err != nil {
			return
		}
		switch e := event.(type) {
		case host.SessionLoaded:
			p.stats.load += elapsed(e.ElapsedMS)
		case host.SessionSaved:
			p.stats.save += elapsed(e.ElapsedMS)
			return
		}
	}
}

// elapsed is the time that an Event gives in milliseconds.
func elapsed(milliseconds float64) time.Duration {
	return time.Duration(milliseconds * float64(time.Millisecond))
}
