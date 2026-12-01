package wireplay

import (
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models/wire"
)

// An *Error is a PublicError, so the runtime shows its public text and keeps
// the transport cause hidden; TestErrorIsPublicAndKeepsTheTransportCauseHidden
// of models/wire checks that text.
var _ gotato.PublicError = (*wire.Error)(nil)
