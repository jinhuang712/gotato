package wireplay

import (
	"errors"
	"net/http"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models/wire"
)

// An *Error is a PublicError, so the runtime shows its public text and keeps
// the transport cause hidden; TestErrorIsPublicAndKeepsTheTransportCauseHidden
// of models/wire checks that text.
var _ core.PublicError = (*wire.Error)(nil)

// refusalOf is the message of a request the provider refused as malformed, or
// empty when err is another failure or none.
func refusalOf(err error) string {
	if refused, ok := errors.AsType[*wire.Error](err); ok && refused.StatusCode == http.StatusBadRequest {
		return refused.Message
	}
	return ""
}
