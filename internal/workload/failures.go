package workload

import (
	"cmp"
	"errors"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// Kind is what failed.
type Kind string

// The kinds of failure: what did not go as the task expected.
const (
	KindSetup    Kind = "setup"     // the driver could not prepare or read back the Session
	KindRun      Kind = "run"       // a Run did not complete
	KindToolCall Kind = "tool_call" // a tool call returned a failed result
	KindCheck    Kind = "check"     // the answers missed the task's goal
)

// Cause is who a failure is attributed to.
type Cause string

const (
	// CauseModel means the model got a tool call wrong, or its answers missed the
	// task's goal.
	CauseModel Cause = "model"
	// CauseProvider means a model call failed after the model bridge's retries, or its
	// reply could not be read.
	CauseProvider Cause = "provider"
	// CauseTool means the tool ran and failed.
	CauseTool Cause = "tool"
	// CauseStore means the store could not load or save the Session, or did not
	// hold it.
	CauseStore Cause = "store"
	// CauseLimit means a Run reached a limit or its deadline.
	CauseLimit Cause = "limit"
	// CauseExtension means an Extension failed or refused a tool call.
	CauseExtension Cause = "extension"
	// CauseCanceled means the caller canceled.
	CauseCanceled Cause = "canceled"
	// CauseGotato means Gotato broke its own rules, or refused a call of the
	// driver that a Runner should take. The goal is none.
	CauseGotato Cause = "gotato"
	// CauseUnattributed means a failure with no code, or with one that causeOf
	// does not list. The goal is none, since it may be Gotato's.
	CauseUnattributed Cause = "unattributed"
)

// ours reports whether a failure of this cause counts against Gotato: Gotato or
// the store caused it, or nobody can say who did.
func (c Cause) ours() bool {
	return c == CauseGotato || c == CauseStore || c == CauseUnattributed
}

// failureGroup is what the failures counted together have in common.
type failureGroup struct {
	Kind  Kind             `json:"kind"`
	Cause Cause            `json:"cause"`
	Code  models.ErrorCode `json:"code,omitempty"`
}

// Failure is one group of failures of the same kind, cause and code.
type Failure struct {
	failureGroup

	Count int `json:"count"`
	// Example is the message of the first failure in the group.
	Example string `json:"example"`
}

// failure is one thing that went wrong in a play.
type failure struct {
	failureGroup

	message string
}

func newFailure(kind Kind, cause Cause, message string) failure {
	return failure{Kind: kind, Cause: cause, message: message}
}

// setupFailure attributes an error of the driver's own calls. One with no code
// is the store's, which alone is behind them.
func setupFailure(err error) failure {
	f := newFailure(KindSetup, CauseStore, err.Error())
	if f.Code = codeOf(err); f.Code != "" {
		f.Cause = causeOf(f.Code)
	}
	return f
}

// codeOf is the code err states, or none.
func codeOf(err error) models.ErrorCode {
	if typed, ok := errors.AsType[*models.RuntimeError](err); ok {
		return typed.Code
	}
	return ""
}

// runFailure attributes a Run that did not complete, and returns nil for one
// that did.
func runFailure(result host.RunResponse, err error) *failure {
	f := newFailure(KindRun, CauseUnattributed, string(result.Result.Status))
	switch reported := result.Result.Error; {
	case reported != nil:
		f.Code, f.message = reported.Code, reported.Message
	case err != nil:
		f.Code, f.message = codeOf(err), err.Error()
	case result.Result.Status == core.RunStatusCompleted:
		return nil
	}
	f.Cause = causeOf(f.Code)
	return &f
}

// causeOf attributes an error code.
func causeOf(code models.ErrorCode) Cause {
	switch code {
	case models.CodeModelFailure, models.CodeContextOverflow, models.CodeModelProtocolFailure:
		return CauseProvider
	case models.CodeToolExecutionFailure:
		return CauseTool
	case models.CodeToolResolutionFailure, models.CodeToolArgumentFailure:
		return CauseModel
	case models.CodeExtensionFailure:
		return CauseExtension
	case models.CodeLimitExceeded, models.CodeDeadlineExceeded:
		return CauseLimit
	case models.CodeCanceled:
		return CauseCanceled
	case models.CodeStoreFailure, models.CodeConflict, models.CodeNotFound:
		return CauseStore
	case models.CodeInternalInvariant, models.CodeInvalidArgument, models.CodeInvalidState, models.CodeNotSupported,
		models.CodeBusy, models.CodeSessionClosed, models.CodeSessionClosing,
		host.CodeNotWriter, host.CodeDraining, host.CodeOverloaded, host.CodeCannotResume, host.CodeAlreadyExists:
		return CauseGotato
	}
	return CauseUnattributed
}

// toolFailure attributes a tool call that did not succeed, and returns nil for
// one that did. A Tool that ran and failed is the cause, but for a broken rule
// of Gotato; a call that never ran was refused, for the reason its code gives,
// which is the model's call itself when there is none. text is what the model read of the failure, empty when it is not known.
func toolFailure(call core.ToolEnded, text string) *failure {
	f := newFailure(KindToolCall, causeOf(call.Code), cmp.Or(text, call.ToolID+": "+string(call.Status)))
	f.Code = call.Code
	switch call.Status {
	case models.ToolResultStatusOK:
		return nil
	case models.ToolResultStatusBlocked:
		f.Cause = CauseExtension
	case models.ToolResultStatusCanceled:
		f.Cause = CauseCanceled
	case models.ToolResultStatusFailed:
		switch {
		case call.Code == models.CodeInternalInvariant:
			f.Cause = CauseGotato
		case call.Executed:
			f.Cause = CauseTool
		case call.Code == "":
			f.Cause = CauseModel
		}
	}
	return &f
}

// grouped counts failures by kind, cause and code: by kind, and within a kind
// in the order first seen.
func grouped(failures []failure) []Failure {
	groups := []Failure{}
	for _, f := range failures {
		at := slices.IndexFunc(groups, func(group Failure) bool { return group.failureGroup == f.failureGroup })
		if at < 0 {
			at = len(groups)
			groups = append(groups, Failure{failureGroup: f.failureGroup, Example: f.message})
		}
		groups[at].Count++
	}
	slices.SortStableFunc(groups, func(a, b Failure) int { return cmp.Compare(a.Kind, b.Kind) })
	return groups
}
