package core

import (
	"context"
	"errors"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// toolSignal carries one worker's report back to the Session goroutine, which
// is the only place Events are staged. A report is a progress text (update) or
// the final result of the call at its index among the plans.
type toolSignal struct {
	index  int
	update bool
	text   string
	result models.ToolResult
}

// signalsPerCall sizes the buffer of a group's signals: this many for each
// call of the group, and this many more.
const signalsPerCall = 4

// toolGroupRun is the Session goroutine's side of one group: it settles
// outcomes, stages their Events, and waits for the workers' signals.
type toolGroupRun struct {
	run      *run
	plans    []toolPlan
	group    []int
	outcomes map[int]models.ToolResult
	launched time.Time
}

// executeToolGroup runs one group of admitted Tools and returns their outcomes
// by plan index. A ToolEnded is staged as each outcome becomes known, so they
// follow actual completion order while the Session goroutine waits here;
// results commit in source order later.
func (r *run) executeToolGroup(plans []toolPlan, group []int) map[int]models.ToolResult {
	g := &toolGroupRun{
		run: r, plans: plans, group: group,
		outcomes: make(map[int]models.ToolResult, len(group)),
		launched: time.Now(),
	}
	if r.ctx.Err() != nil {
		// A Run canceled before this group started never launches it: a Tool
		// that ignores its context would still carry out its side effect.
		for _, index := range group {
			g.settle(index, models.ToolResult{CallID: plans[index].call.ID})
		}
		return g.outcomes
	}
	signals := make(chan toolSignal, (len(group)+1)*signalsPerCall)
	for _, index := range group {
		go r.runTool(index, plans[index], signals)
	}
	g.collect(signals)
	return g.outcomes
}

// settle records one outcome, which says so when the end of the Run cut the
// call, and stages its ToolEnded. Commitment happens later, in assistant source
// order.
func (g *toolGroupRun) settle(index int, result models.ToolResult) {
	result = g.run.canceledOutcome(result)
	g.outcomes[index] = result
	ended := toolEnded(g.run.header(), g.plans[index].call, result)
	ended.ElapsedMS = millis(time.Since(g.launched))
	g.run.s.stage(ended)
}

// collect waits for the workers' signals until every call of the group has an
// outcome. Every worker reports one result, a canceled one within the grace of
// Limits.endedCallGrace, so a Tool that ignores its context does not hold a
// canceled Run, and no worker is left sending.
func (g *toolGroupRun) collect(signals chan toolSignal) {
	for len(g.outcomes) < len(g.group) {
		select {
		case <-g.run.ctx.Done():
			g.drain(signals)
			g.collectCanceled(signals)
		case signal := <-signals:
			g.handle(signal)
		}
	}
}

// collectCanceled waits for the results a canceled group still misses, and
// settles them in source order. A Tool that ran may have carried out its side
// effect before it saw the cancellation, so each is recorded as executed.
func (g *toolGroupRun) collectCanceled(signals chan toolSignal) {
	rest := make(map[int]models.ToolResult, len(g.group))
	for len(g.outcomes)+len(rest) < len(g.group) {
		if signal := <-signals; !signal.update {
			rest[signal.index] = signal.result
		}
	}
	for _, index := range g.group {
		if result, ok := rest[index]; ok {
			g.settle(index, result)
		}
	}
}

// drain settles the results already waiting in signals, without blocking.
func (g *toolGroupRun) drain(signals chan toolSignal) {
	for range cap(signals) {
		select {
		case signal := <-signals:
			if !signal.update {
				g.settle(signal.index, signal.result)
			}
		default:
			return
		}
	}
}

// handle publishes one progress report, or settles one result.
func (g *toolGroupRun) handle(signal toolSignal) {
	if signal.update {
		g.run.s.send(ToolProgress{Header: g.run.deltaHeader(), CallID: g.plans[signal.index].call.ID, Text: signal.text})
		return
	}
	g.settle(signal.index, signal.result)
}

// [CONTRACT] the texts of a call that the end of its Run cut are fixed: the model reads them, and a Record keeps them as they were written.
const (
	// stoppedCallText: a stop of the Run was asked for while the call ran.
	stoppedCallText = "This tool call was stopped on request before it finished. It may have taken effect in part."
	// deadlineCallText: a deadline of the Run passed while the call ran.
	deadlineCallText = "This tool call was stopped by a time limit before it finished. It may have taken effect in part."
	// canceledCallText: the caller's context ended while the call ran.
	canceledCallText = "This tool call was stopped before it finished. It may have taken effect in part."
	// notRunCallText: the Run ended before the call started.
	notRunCallText = "This tool call was not run: the Run ended before it started."
)

// canceledOutcome marks an outcome that arrived after the Run was canceled, and
// leaves any other as it is. A result that names no error of its own says what
// ended the call, which the Model reads before the Content.
func (r *run) canceledOutcome(result models.ToolResult) models.ToolResult {
	if r.ctx.Err() == nil {
		return result
	}
	result.Status = models.ToolResultStatusCanceled
	if result.SafeError == "" {
		result = withSafeError(result, r.cutCallText(result.Executed))
	}
	return result
}

// cutCallText tells the Model what ended a call of the Run, whose ctx ended.
func (r *run) cutCallText(executed bool) string {
	switch {
	case !executed:
		return notRunCallText
	case errors.Is(r.ctx.Err(), context.DeadlineExceeded):
		return deadlineCallText
	case r.stopAsked():
		return stoppedCallText
	}
	return canceledCallText
}
