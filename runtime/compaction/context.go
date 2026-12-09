package compaction

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// sessionHeader is the Header of an Event about the Session itself.
func sessionHeader(s SegmentStore) core.Header {
	return core.NewHeader(models.SessionID(s.ID()), "", 0)
}
