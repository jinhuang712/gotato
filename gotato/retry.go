package gotato

import (
	"context"

	"github.com/jinhuang712/gotato/core"
)

// ModelRetry describes a call to the model that is about to be repeated.
type ModelRetry = core.ModelRetry

// withRetryReporter returns a copy of ctx whose ReportModelRetry calls report.
func withRetryReporter(ctx context.Context, report func(core.ModelRetry)) context.Context {
	return core.WithModelRetryReporter(ctx, report)
}

// ReportModelRetry tells the Session that is calling the Model with ctx that
// the call is being repeated, so it stores a ModelRetried Event. It does
// nothing, and returns false, when ctx did not come from a Session.
func ReportModelRetry(ctx context.Context, retry core.ModelRetry) bool {
	return core.ReportModelRetry(ctx, retry)
}
