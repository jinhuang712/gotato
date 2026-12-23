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

// install appends extension to the chain of each Extension interface it
// implements, and reports whether it implements any.
func (s *extensionSet) install(extension any) bool {
	installed := false
	if typed, ok := extension.(ContextTransformer); ok {
		s.transformers = append(s.transformers, typed)
		installed = true
	}
	if typed, ok := extension.(MessageConverter); ok {
		s.converters = append(s.converters, typed)
		installed = true
	}
	if typed, ok := extension.(PreToolUse); ok {
		s.pre = append(s.pre, typed)
		installed = true
	}
	if typed, ok := extension.(PostToolUse); ok {
		s.post = append(s.post, typed)
		installed = true
	}
	if typed, ok := extension.(TurnStopper); ok {
		s.stoppers = append(s.stoppers, typed)
		installed = true
	}
	if typed, ok := extension.(TurnPreparer); ok {
		s.preparers = append(s.preparers, typed)
		installed = true
	}
	return installed
}

// prepareTurn runs every TurnPreparer in installation order before a model
// call, and reports whether any of them rewrote the Transcript, also one that
// failed after it had. A failure that is already a RuntimeError keeps its code,
// so a preparer can end the Run with CodeLimitExceeded or CodeContextOverflow.
func (s *extensionSet) prepareTurn(ctx context.Context, pending PendingTurn) (bool, *models.RuntimeError) {
	changed := false
	for _, preparer := range s.preparers {
		prepared, _, failure := runStage(ctx, s, "TurnPreparer", preparer, func() (TurnPrepared, error) {
			return preparer.PrepareTurn(ctx, pending)
		})
		if failure != nil {
			return changed, preparerFailure(ctx, failure)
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
	// A preparer that failed while the Run was being stopped reports the stop,
	// not a failure of its own.
	if stopped := contextFailure(ctx, "TurnPreparer"); stopped != nil {
		return stopped
	}
	return err
}

// runStage runs one Extension at stage and returns what it answered. Its
// failure ends the stage, unless the Extension is advisory: then the Session
// stores an ExtensionFailed Event, skipped is true, and the Run goes on without
// it.
func runStage[R any](ctx context.Context, s *extensionSet, stage string, extension any, call func() (R, error)) (result R, skipped bool, failure *models.RuntimeError) {
	result, failure = guard(ctx, stage, call)
	if failure == nil || !isAdvisory(extension) {
		return result, false, failure
	}
	s.report(stage, failure)
	return result, true, nil
}

// isAdvisory reports whether an Extension says that its failure does not stop
// the Run. Blocking is the default.
func isAdvisory(extension any) bool {
	typed, ok := extension.(AdvisoryExtension)
	if !ok {
		return false
	}
	advisory, err := hostValue("extension", typed.Advisory)
	// [FAILURE-CLASS] an Extension whose Advisory panics is blocking, the default, so its failure is not swallowed.
	return err == nil && advisory
}

// guard runs one stage of host code, converting a panic into an ordinary error
// so a misbehaving Extension cannot take down the Session goroutine.
// [LIVENESS] a panicking Extension would end the Session goroutine; its text stays on the Cause, not the Message a client reads.
func guard[R any](ctx context.Context, stage string, call func() (R, error)) (R, *models.RuntimeError) {
	result, err := askHost("extension", call)
	if err == nil {
		return result, nil
	}
	// A stage that hands on the end of its ctx was stopped with the Run.
	if stopped := stoppedBy(ctx, stage, err); stopped != nil {
		return result, stopped
	}
	// The extension's own text, or what it panicked with, stays on the
	// Cause: Message reaches HTTP clients, and a foreign error may carry
	// what they must not read.
	return result, runtimeError(models.CodeExtensionFailure, stage, PublicText(err, "extension failed"), err)
}

// transformContext applies the transformers and then the converters. Neither
// output is committed: this is the value handed to the Model for one Turn.
func (s *extensionSet) transformContext(ctx context.Context, snapshot ContextSnapshot) ([]models.Message, *models.RuntimeError) {
	messages, err := s.runTransformers(ctx, snapshot)
	if err != nil {
		return nil, err
	}
	return s.runConverters(ctx, messages)
}

// runTransformers applies the ContextTransformers in installation order to
// the Messages of snapshot.
func (s *extensionSet) runTransformers(ctx context.Context, snapshot ContextSnapshot) ([]models.Message, *models.RuntimeError) {
	messages := snapshot.Messages
	for _, transformer := range s.transformers {
		view := snapshot
		view.Messages = cloneMessages(messages)
		produced, skipped, failure := runStage(ctx, s, "ContextTransformer", transformer, func() ([]models.Message, error) {
			return transformer.Transform(ctx, view)
		})
		if failure != nil {
			return nil, failure
		}
		if !skipped {
			messages = produced
		}
	}
	return messages, nil
}

// runConverters applies the MessageConverters in installation order to
// messages.
func (s *extensionSet) runConverters(ctx context.Context, messages []models.Message) ([]models.Message, *models.RuntimeError) {
	for _, converter := range s.converters {
		input := cloneMessages(messages)
		produced, skipped, failure := runStage(ctx, s, "MessageConverter", converter, func() ([]models.Message, error) {
			return converter.Convert(ctx, input)
		})
		if failure != nil {
			return nil, failure
		}
		if !skipped {
			messages = produced
		}
	}
	return messages, nil
}

// beforeTool runs the Pre chain in installation order. The first block or
// blocking failure ends the chain.
func (s *extensionSet) beforeTool(ctx context.Context, use models.ToolUse) (PreToolDecision, *models.RuntimeError) {
	for _, component := range s.pre {
		view := use
		view.Arguments = slices.Clone(use.Arguments)
		decision, skipped, failure := runStage(ctx, s, "PreToolUse", component, func() (PreToolDecision, error) {
			return component.Before(ctx, view)
		})
		if failure != nil {
			return PreToolDecision{}, failure
		}
		if decision.Block && !skipped {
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
func (s *extensionSet) afterTool(ctx context.Context, result models.ToolResult) (models.ToolResult, *models.RuntimeError) {
	owned := result.Clone()
	for _, component := range slices.Backward(s.post) {
		input := result.Clone()
		produced, skipped, failure := runStage(ctx, s, "PostToolUse", component, func() (models.ToolResult, error) {
			return component.After(ctx, input)
		})
		if failure != nil {
			return result, failure
		}
		if !skipped {
			result = ownResult(produced, owned)
		}
	}
	return result, nil
}

// stopTurn asks every stopper whether the Run ends after this Turn.
func (s *extensionSet) stopTurn(ctx context.Context, snapshot TurnSnapshot) (StopDecision, *models.RuntimeError) {
	for _, stopper := range s.stoppers {
		decision, skipped, failure := runStage(ctx, s, "TurnStopper", stopper, func() (StopDecision, error) {
			return stopper.Stop(ctx, snapshot)
		})
		if failure != nil {
			return StopDecision{}, failure
		}
		if decision.Stop && !skipped {
			return decision, nil
		}
	}
	return StopDecision{}, nil
}
