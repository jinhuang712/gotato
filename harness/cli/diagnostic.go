package cli

import (
	"errors"

	"github.com/jinhuang712/gotato/harness/client"
)

func diagnostic(err error, hint string) map[string]any {
	code := exitCode(err)
	payload := map[string]any{
		"error":     err.Error(),
		"kind":      diagnosticKind(code),
		"exit_code": code,
		"help":      hint,
	}
	if usage, ok := errors.AsType[*outputUsageError](err); ok && len(usage.suggest) > 0 {
		payload["suggest_argv"] = usage.suggest
	}
	if ce, ok := errors.AsType[*client.Error](err); ok {
		payload["code"] = ce.Code
		payload["not_run"] = ce.NotRun
		payload["retryable"] = ce.Retryable
		if ce.Epoch != "" {
			payload["record_epoch"] = ce.Epoch
		}
	}
	return payload
}

func diagnosticKind(code int) string {
	switch code {
	case exitUsage:
		return "usage"
	case exitTimeout:
		return "timeout"
	case exitInterrupted:
		return "interrupted"
	default:
		return "failure"
	}
}
