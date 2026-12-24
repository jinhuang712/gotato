package models

import (
	"context"
	"time"
)

// ModelRetry describes a call to the model that is about to be repeated.
type ModelRetry struct {
	// Attempt is the number of the attempt that failed, from 1.
	Attempt int
	// Wait is how long the model bridge waits before it calls the model again.
	Wait time.Duration
	// Error says why the attempt failed, without anything a client should
	// not see.
	Error string
}

type retryReporterKey struct{}

// WithModelRetryReporter returns a copy of ctx that hands every
// ReportModelRetry made with it to report. Whoever calls a Model gives one to
// hear its retries: a Session does, and a program that calls a Model without a
// Session may.
func WithModelRetryReporter(ctx context.Context, report func(ModelRetry)) context.Context {
	return context.WithValue(ctx, retryReporterKey{}, report)
}

// ReportModelRetry tells the caller of the Model that its call is being
// repeated, through the reporter in ctx (WithModelRetryReporter), and reports
// whether there is one. The model bridge that retries calls it before it waits.
//
// The caller takes the report to mean that the reply so far is void: the same
// request is sent again, and the new reply is the whole reply. So a Model that
// retries after it has sent output sends the request again only when this
// returns true, and a caller that hears nothing never gets a reply twice.
//
// Whoever hears the report counts what the void reply used. Nobody else can, so
// a Model that is told false adds it to the Usage of the reply that follows.
func ReportModelRetry(ctx context.Context, retry ModelRetry) bool {
	if report, ok := ctx.Value(retryReporterKey{}).(func(ModelRetry)); ok {
		report(retry)
		return true
	}
	return false
}
