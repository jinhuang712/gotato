package http_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

// A new ErrorCode must be given a status on purpose: this fails until the
// table maps it.
func TestEveryErrorCodeHasAnExplicitStatus(t *testing.T) {
	all := append(models.ErrorCodes(), host.ErrorCodes()...)
	for _, code := range all {
		if _, ok := httpapi.StatusByCode[code]; !ok {
			t.Errorf("error code %q has no HTTP status", code)
		}
	}
	for code := range httpapi.StatusByCode {
		var listed bool
		for _, known := range all {
			listed = listed || known == code
		}
		if !listed {
			t.Errorf("the status table names %q, which neither models.ErrorCodes nor host.ErrorCodes lists", code)
		}
	}
}

func TestStatusForTranslatesTheCode(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{host.ErrDraining, http.StatusServiceUnavailable},
		{host.ErrOverloaded, http.StatusServiceUnavailable},
		{host.ErrBusy, http.StatusConflict},
		{host.ErrSessionExists, http.StatusConflict},
		{record.ErrNotFound, http.StatusNotFound},
		{fmt.Errorf("opening: %w", record.ErrNotFound), http.StatusNotFound},
		{models.ErrorOf(models.CodeStoreFailure, "x"), http.StatusServiceUnavailable},
		{models.ErrorOf(models.CodeInvalidState, "x"), http.StatusConflict},
	} {
		if got := httpapi.StatusFor(tc.err); got != tc.want {
			t.Errorf("StatusFor(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}

// An answer says what a RuntimeError says and what stands behind it, not its
// code or what it came through, and gives a code of a service its own status.
func TestAnAnswerSaysWhatItsReaderCanUse(t *testing.T) {
	const own models.ErrorCode = "no_seat"
	unknown := fmt.Errorf("%w: %q", host.ErrUnknownAgent, "ghost")
	for name, tc := range map[string]struct {
		err     error
		status  int
		message string
	}{
		"a refusal that went through two layers": {fmt.Errorf("shop: open: %w", fmt.Errorf("db: %w", unknown)), http.StatusBadRequest, `unknown agent: "ghost"`},
		"a code of the service":                  {models.ErrorOf(own, "every seat is taken"), http.StatusTooManyRequests, "every seat is taken"},
		"an error with no code":                  {fmt.Errorf("open /home/sam: %w", context.Canceled), http.StatusRequestTimeout, "Request Timeout"},
	} {
		answer := httptest.NewRecorder()
		httpapi.WriteError(answer, tc.err, map[models.ErrorCode]int{own: http.StatusTooManyRequests})
		var body struct{ Message string }
		if err := json.Unmarshal(answer.Body.Bytes(), &body); err != nil || answer.Code != tc.status || body.Message != tc.message {
			t.Errorf("%s = %d %q (%v), want %d %q", name, answer.Code, body.Message, err, tc.status, tc.message)
		}
	}
}
