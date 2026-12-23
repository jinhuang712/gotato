package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// runTool is one worker: it executes the planned Tool call at index and reports its
// progress and then exactly one result on signals. Once the call's ctx ends,
// by the Run's end or its ToolCallDeadline, it waits only the grace of
// Limits.endedCallGrace for what the Tool returns.
func (r *run) runTool(index int, plan toolPlan, signals chan<- toolSignal) {
	limits := r.s.def.limits
	toolCtx, toolCancel := boundedContext(r.ctx, limits.ToolCallDeadline)
	defer toolCancel()
	progress := newToolProgress(func(text string) {
		select {
		case signals <- toolSignal{index: index, update: true, text: text}:
		case <-toolCtx.Done():
		}
	})
	done := make(chan toolExecution, 1)
	// [LIMITATION] Go cannot stop a goroutine: a Tool that ignores ctx runs on until Execute returns, as after an Abort.
	go func() {
		result, err := executeToolSafely(toolCtx, plan.tool, plan.use, progress)
		done <- toolExecution{result: result, err: err, late: toolCtx.Err() != nil}
	}()
	executed := awaitTool(toolCtx, done, limits.endedCallGrace())
	signals <- toolSignal{index: index, result: r.toolCallResult(plan, executed)}
}

// toolExecution is what a Tool's Execute returned. late is true when the
// call's ctx had ended by then.
type toolExecution struct {
	result models.ToolResult
	err    error
	late   bool
}

// awaitTool waits for the execution of a Tool on done, at most grace past the
// end of toolCtx. A Tool that has not returned by then is late with nothing.
func awaitTool(toolCtx context.Context, done <-chan toolExecution, grace time.Duration) toolExecution {
	select {
	case executed := <-done:
		return executed
	case <-toolCtx.Done():
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case executed := <-done:
		return executed
	// [LIVENESS] a Tool that ignores its ctx must not hold the Run past the grace.
	case <-timer.C:
		return toolExecution{late: true}
	}
}

// toolCallResult is the result of the call of plan, which executed: a call
// whose ctx ended first, a failed call, or the Tool's own result.
func (r *run) toolCallResult(plan toolPlan, executed toolExecution) models.ToolResult {
	switch {
	case executed.late:
		return r.lateResult(plan, executed.result)
	case executed.err != nil:
		return models.ToolResult{CallID: plan.call.ID, Status: models.ToolResultStatusFailed, SafeError: toolErrorText(executed.err), Code: toolErrorCode(executed.err), Executed: true}
	}
	result := ownResult(executed.result, models.ToolResult{CallID: plan.call.ID, Executed: true})
	if result.Status == "" {
		result.Status = models.ToolResultStatusOK
	}
	return result
}

// lateResult is the result of a call whose ctx ended before its Tool
// returned: canceled with the Run, or past its ToolCallDeadline. Of what the
// Tool returned it keeps the Content and the Metadata.
func (r *run) lateResult(plan toolPlan, returned models.ToolResult) models.ToolResult {
	result := models.ToolResult{CallID: plan.call.ID, Content: returned.Content, Metadata: returned.Metadata, Executed: true}
	if r.ctx.Err() != nil {
		return r.canceledOutcome(result)
	}
	result.Status, result.Code = models.ToolResultStatusFailed, models.CodeDeadlineExceeded
	return withSafeError(result, fmt.Sprintf("%s: the tool did not finish within ToolCallDeadline (%s); its outcome is unknown", models.CodeDeadlineExceeded, r.s.def.limits.ToolCallDeadline))
}

// withSafeError sets the SafeError of result to why, and puts why on a line
// before the Content when there is any: a provider is sent the SafeError only
// of a result with no text. It goes first because a spilled result keeps its
// start.
func withSafeError(result models.ToolResult, why string) models.ToolResult {
	result.SafeError = why
	if len(result.Content) > 0 {
		line := models.ContentPart{Kind: models.ContentKindText, Text: why + "\n"}
		result.Content = append([]models.ContentPart{line}, result.Content...)
	}
	return result
}

// A Tool's progress reports are bounded per call: past either cap they are
// dropped, and the call goes on.
const (
	maxToolProgressBytes   = 1 << 20
	maxToolProgressUpdates = 1000
)

// newToolProgress wraps send in the bounds on a Tool's progress reports. A
// Tool may report from any goroutine, so the counters that bound the reports
// are guarded.
func newToolProgress(send func(text string)) func(text string) {
	var mu sync.Mutex
	var bytes uint64
	var updates uint32
	return func(text string) {
		mu.Lock()
		if updates >= maxToolProgressUpdates || bytes+uint64(len(text)) > maxToolProgressBytes {
			mu.Unlock()
			return
		}
		updates++
		bytes += uint64(len(text))
		mu.Unlock()
		send(text)
	}
}

// executeToolSafely runs a Tool and turns a panic into a failure of the call.
// The result and the error of a Tool that returned are its own, also when the
// error wraps the panic of another Session.
// [LIVENESS] a panicking Tool would end the process instead of failing its call.
func executeToolSafely(ctx context.Context, tool models.Tool, use models.ToolUse, progress models.ToolProgressFunc) (result models.ToolResult, err error) {
	panicked := callHost("tool", func() error { result, err = tool.Execute(ctx, use, progress); return nil })
	if panicked == nil {
		return result, err
	}
	// As for an Extension, the Message is fixed and a client may read it. What
	// the Tool panicked with, and the stack, stay on the Cause for logs, as
	// text: with the panicError itself as the Cause, PublicText would find its
	// Public text and leave the code out of the Result.
	return models.ToolResult{}, runtimeError(models.CodeToolExecutionFailure, "Tool", PublicText(panicked, "tool panic"), errors.New(panicked.Error()))
}

// toolErrorCode is the Code of a failed Tool Result for an error a Tool
// returned: the Code of a RuntimeError it carries, otherwise
// CodeToolExecutionFailure, the code its text starts with.
func toolErrorCode(err error) models.ErrorCode {
	if re, _ := errors.AsType[*models.RuntimeError](err); re != nil && re.Code != "" {
		return re.Code
	}
	return models.CodeToolExecutionFailure
}

// toolErrorText is the text of an error a Tool returned, for its failed
// Result. The text goes into the Transcript, to every subscriber and to the
// Model, and a foreign error may carry a host, a query or a secret, so only
// what the error chooses to make public is kept: its PublicError text, or a
// RuntimeError, whose Message is written to be read. Any other error is
// "tool failed" with its code.
// [SECURITY] a Tool error can carry a host, a query or a secret, and this text goes to the Model and every subscriber.
func toolErrorText(err error) string {
	fallback := string(models.CodeToolExecutionFailure) + ": tool failed"
	if re, _ := errors.AsType[*models.RuntimeError](err); re != nil {
		// Its Message is text its maker wrote to be read; a foreign error
		// it wraps stays on the Cause, which Error does not print.
		fallback = re.Error()
	}
	return PublicText(err, fallback)
}
