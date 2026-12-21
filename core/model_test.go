package core

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// errModel fails every call with err, or waits for its ctx when err is nil.
type errModel struct{ err error }

func (m errModel) Stream(ctx context.Context, _ models.ModelRequest) (models.ModelStream, error) {
	if m.err != nil {
		return nil, m.err
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// Config states nothing: no window, no retention, no sampling.
func (m errModel) Config() models.ModelConfig { return models.ModelConfig{} }

func runWithModel(t *testing.T, model models.Model, limits Limits) (RunResult, error) {
	t.Helper()
	session, err := NewSession(context.Background(), WithModel(model), WithLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	return session.Prompt(context.Background(), models.UserMessage("go"))
}

// A Model that returns a deadline error of its own (an HTTP client timeout)
// while no context of the call ended has failed: it is a retryable
// model_failure, not the caller's deadline.
func TestProviderTimeoutIsAModelFailure(t *testing.T) {
	t.Parallel()
	result, err := runWithModel(t, errModel{err: fmt.Errorf("call: %w", context.DeadlineExceeded)}, Limits{})
	if !models.IsCode(err, models.CodeModelFailure) || !models.Retryable(err) {
		t.Fatalf("err = %v, want a retryable model_failure", err)
	}
	if result.Status != RunStatusFailed {
		t.Fatalf("status = %q, want failed", result.Status)
	}
}

// The ModelCallDeadline ends a call as deadline_exceeded, says which limit
// did, and a negative value turns it off.
func TestModelCallDeadlineNamesItsLimitAndNegativeDisablesIt(t *testing.T) {
	t.Parallel()
	result, err := runWithModel(t, errModel{}, Limits{ModelCallDeadline: 50 * time.Millisecond})
	if !models.IsCode(err, models.CodeDeadlineExceeded) || result.Status != RunStatusDeadlineExceeded {
		t.Fatalf("status %q, err %v", result.Status, err)
	}
	if got := result.Error.Details["limit"]; got != "50ms" {
		t.Fatalf("Details[limit] = %q", got)
	}

	session, err := NewSession(context.Background(), WithModel(errModel{}), WithLimits(Limits{ModelCallDeadline: -1}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	if session.def.limits.ModelCallDeadline >= 0 {
		t.Fatalf("a negative deadline was replaced by %v", session.def.limits.ModelCallDeadline)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	started := time.Now()
	result, _ = session.Prompt(ctx, models.UserMessage("go"))
	if result.Status != RunStatusDeadlineExceeded || time.Since(started) < 100*time.Millisecond {
		t.Fatalf("status %q after %v: only the caller's ctx should end the call", result.Status, time.Since(started))
	}
	if _, has := result.Error.Details["limit"]; has {
		t.Fatalf("the caller's deadline is reported as the limit: %v", result.Error.Details)
	}
}
