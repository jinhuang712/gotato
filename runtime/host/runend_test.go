package host

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

const foreignSecret = "dsn=postgres://user:hunter2@db"

type publicTextError struct{}

func (publicTextError) Error() string  { return "private " + foreignSecret }
func (publicTextError) Public() string { return "the store is unavailable" }

// A failure the host did not write keeps its text on the Cause; Message is
// fixed, or the text of a PublicError.
func TestForeignErrorKeepsPrivateTextOffMessage(t *testing.T) {
	t.Parallel()
	raw := errors.New(foreignSecret)
	e := foreignError(models.CodeStoreFailure, "fixed", raw)
	if e.Message != "fixed" || e.Cause != raw || !e.Retryable {
		t.Fatalf("foreignError = %+v", e)
	}
	if got := foreignError(models.CodeStoreFailure, "fixed", fmt.Errorf("wrap: %w", publicTextError{})).Message; got != "the store is unavailable" {
		t.Fatalf("PublicError text = %q", got)
	}
	out := canceledRunResult("s", "a", fmt.Errorf("%s: %w", foreignSecret, context.Canceled))
	if out.Result.Error.Code != models.CodeCanceled || strings.Contains(out.Result.Error.Message, "hunter2") {
		t.Fatalf("canceledRunResult = %+v", out.Result.Error)
	}
	if got := toolSetsTimeout(raw).Error(); strings.Contains(got, "hunter2") {
		t.Fatalf("toolSetsTimeout = %q", got)
	}
}
