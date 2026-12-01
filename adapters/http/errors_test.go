package http_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/runtime/host"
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
