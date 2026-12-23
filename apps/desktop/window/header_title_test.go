package window

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// longTitle is a title too long for the header of a narrow window.
const longTitle = "Find why the composer's caret builds the whole view, and make the waiting Run repaint slowly with the timer"

// headerNarrow is the width of a window whose header cuts a long title.
const headerNarrow = 720

func TestSnapshotLongHeaderTitle(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.convs.sessions.Update(func(list []contract.SessionInfo) []contract.SessionInfo {
		list = slices.Clone(list)
		list[0].Title = longTitle
		return list
	})
	snap(t, "header-long-title", headerNarrow, snapHeight, a.View)
}
