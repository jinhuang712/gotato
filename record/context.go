package record

import (
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
)

// sessionHeader is the Header of an Event about the Session itself.
func sessionHeader(s SegmentStore) gotato.Header {
	return gotato.NewHeader(models.SessionID(s.ID()), "", 0)
}
