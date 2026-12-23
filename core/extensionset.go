package core

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/jinhuang712/gotato/models"
)

// checkExtensionMethods fails when the value has a method named like a hook
// but the value does not satisfy that hook's interface, such as a Before with
// the wrong signature. Without the check the value installs for the other
// stages it does satisfy, and a safety hook fails open on a spelling mistake.
//
// Each name is a constant at its call: the linker then keeps only methods of
// that name for reflection. A name from a variable makes it keep every
// exported method of every reachable type, about 1.6 MB of binary.
func checkExtensionMethods(extension any) *models.RuntimeError {
	value := reflect.TypeOf(extension)
	mismatch := func(name string, has bool, iface reflect.Type) *models.RuntimeError {
		if !has || value.Implements(iface) {
			return nil
		}
		return runtimeError(models.CodeInvalidArgument, "WithExtension",
			fmt.Sprintf("%s has a method %s that does not match %s, so the hook would not run", value, name, iface.Name()), nil)
	}
	_, transform := value.MethodByName("Transform")
	_, convert := value.MethodByName("Convert")
	_, before := value.MethodByName("Before")
	_, after := value.MethodByName("After")
	_, stop := value.MethodByName("Stop")
	_, prepare := value.MethodByName("PrepareTurn")
	_, advisory := value.MethodByName("Advisory")
	for _, err := range []*models.RuntimeError{
		mismatch("Transform", transform, reflect.TypeFor[ContextTransformer]()),
		mismatch("Convert", convert, reflect.TypeFor[MessageConverter]()),
		mismatch("Before", before, reflect.TypeFor[PreToolUse]()),
		mismatch("After", after, reflect.TypeFor[PostToolUse]()),
		mismatch("Stop", stop, reflect.TypeFor[TurnStopper]()),
		mismatch("PrepareTurn", prepare, reflect.TypeFor[TurnPreparer]()),
		mismatch("Advisory", advisory, reflect.TypeFor[AdvisoryExtension]()),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

type extensionSet struct {
	transformers []ContextTransformer
	converters   []MessageConverter
	pre          []PreToolUse
	post         []PostToolUse
	stoppers     []TurnStopper
	preparers    []TurnPreparer
	// report tells the Session that an advisory extension failed, so it
	// stores an ExtensionFailed Event. It is set by NewSession.
	report func(stage string, err *models.RuntimeError)
}

func (s extensionSet) empty() bool {
	return len(s.transformers) == 0 && len(s.converters) == 0 && len(s.pre) == 0 &&
		len(s.post) == 0 && len(s.stoppers) == 0 && len(s.preparers) == 0
}

// prepareTurn runs every TurnPreparer in installation order before a model
// call, and reports whether any of them rewrote the Transcript. A failure that
// is already a RuntimeError keeps its code, so a preparer can end the Run with
// CodeLimitExceeded or CodeContextOverflow.
func (s extensionSet) prepareTurn(ctx context.Context, pending PendingTurn) (bool, *models.RuntimeError) {
	changed := false
	for _, preparer := range s.preparers {
		current := preparer
		var prepared TurnPrepared
		err := guard(ctx, "TurnPreparer", func() error {
			var failure error
			prepared, failure = current.PrepareTurn(ctx, pending)
			return failure
		})
		if err != nil {
			if s.advisory(current, err) {
				continue
			}
			return changed, preparerFailure(ctx, err)
		}
		changed = changed || prepared.Changed
	}
	return changed, nil
}

// preparerFailure is the failure that ends the Run when a blocking
// TurnPreparer failed with err.
func preparerFailure(ctx context.Context, err *models.RuntimeError) *models.RuntimeError {
	if stopped := stoppedBy(ctx, "TurnPreparer", err); stopped != nil {
		return stopped
	}
	if own, ok := errors.AsType[*models.RuntimeError](err.Cause); ok {
		return own
	}
	// A preparer that failed while the Run was being stopped reports
	// the stop, not a failure of its own.
	if stopped := contextFailure(ctx, "TurnPreparer"); stopped != nil {
		return stopped
	}
	return err
}

// advisory reports whether a failure from this Extension is advisory, and
// reports it as an ExtensionFailed Event when it is. Blocking is the default.
func (s extensionSet) advisory(extension any, failure *models.RuntimeError) bool {
	typed, ok := extension.(AdvisoryExtension)
	if !ok {
		return false
	}
	// [FAILURE-CLASS] an Extension whose Advisory panics is blocking, the default, so its failure is not swallowed.
	advisory := false
	if callHost("extension", func() error { advisory = typed.Advisory(); return nil }) != nil || !advisory {
		return false
	}
	if s.report != nil && failure != nil {
		s.report(failure.Operation, failure)
	}
	return true
}

// guard runs one Extension stage, converting a panic into an ordinary error so
// a misbehaving Extension cannot take down the Session goroutine.
// [LIVENESS] a panicking Extension would end the Session goroutine; its text stays on the Cause, not the Message a client reads.
func guard(ctx context.Context, stage string, call func() error) *models.RuntimeError {
	if failure := callHost("extension", call); failure != nil {
		// A stage that hands on the end of its ctx was stopped with the Run.
		if stopped := stoppedBy(ctx, stage, failure); stopped != nil {
			return stopped
		}
		// The extension's own text, or what it panicked with, stays on the
		// Cause: Message reaches HTTP clients, and a foreign error may carry
		// what they must not read.
		return runtimeError(models.CodeExtensionFailure, stage, PublicText(failure, "extension failed"), failure)
	}
	return nil
}

// transformContext applies the transformers and then the converters. Neither
// output is committed: this is the value handed to the Model for one Turn.
func (s extensionSet) transformContext(ctx context.Context, snapshot ContextSnapshot) ([]models.Message, *models.RuntimeError) {
	messages, err := s.runTransformers(ctx, snapshot)
	if err != nil {
		return nil, err
	}
	return s.runConverters(ctx, messages)
}

// runTransformers applies the ContextTransformers in installation order to
// the Messages of snapshot.
func (s extensionSet) runTransformers(ctx context.Context, snapshot ContextSnapshot) ([]models.Message, *models.RuntimeError) {
	messages := snapshot.Messages
	for _, transformer := range s.transformers {
		var produced []models.Message
		current := transformer
		view := snapshot
		view.Messages = cloneMessages(messages)
		if err := guard(ctx, "ContextTransformer", func() error {
			result, failure := current.Transform(ctx, view)
			produced = result
			return failure
		}); err != nil {
			if s.advisory(current, err) {
				continue
			}
			return nil, err
		}
		messages = produced
	}
	return messages, nil
}

// runConverters applies the MessageConverters in installation order to
// messages.
func (s extensionSet) runConverters(ctx context.Context, messages []models.Message) ([]models.Message, *models.RuntimeError) {
	for _, converter := range s.converters {
		var produced []models.Message
		current := converter
		input := cloneMessages(messages)
		if err := guard(ctx, "MessageConverter", func() error {
			result, failure := current.Convert(ctx, input)
			produced = result
			return failure
		}); err != nil {
			if s.advisory(current, err) {
				continue
			}
			return nil, err
		}
		messages = produced
	}
	return messages, nil
}

// beforeTool runs the Pre chain in installation order. The first block or
// blocking failure ends the chain.
func (s extensionSet) beforeTool(ctx context.Context, use models.ToolUse) (PreToolDecision, *models.RuntimeError) {
	for _, component := range s.pre {
		var decision PreToolDecision
		current := component
		view := use
		view.Arguments = slices.Clone(use.Arguments)
		if err := guard(ctx, "PreToolUse", func() error {
			result, failure := current.Before(ctx, view)
			decision = result
			return failure
		}); err != nil {
			if s.advisory(current, err) {
				continue
			}
			return PreToolDecision{}, err
		}
		if decision.Block {
			return decision, nil
		}
	}
	return PreToolDecision{}, nil
}

// blockedResult is the Result of the call callID that a Pre decision blocked:
// the decision's own Result, when it gives one, marked blocked.
func blockedResult(callID models.ToolCallID, decision PreToolDecision) models.ToolResult {
	result := models.ToolResult{CallID: callID, Status: models.ToolResultStatusBlocked, SafeError: decision.Reason, Executed: false}
	if decision.Result != nil {
		replacement := ownResult(decision.Result.Clone(), models.ToolResult{CallID: callID})
		replacement.Status = models.ToolResultStatusBlocked
		if replacement.SafeError == "" {
			replacement.SafeError = decision.Reason
		}
		result = replacement
	}
	return result
}

// afterTool runs the Post chain in reverse installation order over every
// outcome, then restores the fields Core owns (ownResult).
func (s extensionSet) afterTool(ctx context.Context, result models.ToolResult) (models.ToolResult, *models.RuntimeError) {
	owned := result.Clone()
	for _, current := range slices.Backward(s.post) {
		var produced models.ToolResult

		input := result.Clone()
		if err := guard(ctx, "PostToolUse", func() error {
			out, failure := current.After(ctx, input)
			produced = out
			return failure
		}); err != nil {
			if s.advisory(current, err) {
				continue
			}
			return result, err
		}
		result = ownResult(produced, owned)
	}
	return result, nil
}

// stopTurn asks every stopper whether the Run ends after this Turn.
func (s extensionSet) stopTurn(ctx context.Context, snapshot TurnSnapshot) (StopDecision, *models.RuntimeError) {
	for _, stopper := range s.stoppers {
		var decision StopDecision
		current := stopper
		if err := guard(ctx, "TurnStopper", func() error {
			result, failure := current.Stop(ctx, snapshot)
			decision = result
			return failure
		}); err != nil {
			if s.advisory(current, err) {
				continue
			}
			return StopDecision{}, err
		}
		if decision.Stop {
			return decision, nil
		}
	}
	return StopDecision{}, nil
}
