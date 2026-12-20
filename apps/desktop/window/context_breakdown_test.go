package window

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
)

func TestContextMeterAndCheckpoint(t *testing.T) {
	a := inspectionSample(t)
	tt := ui.NewTester(a.View, 1320, 778)
	settle(tt)
	if err := tt.Click("Conversation · 43100 tokens"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !strings.Contains(strings.Join(tt.Texts(), " "), "Assistant replies") {
		t.Fatal("meter opened the wrong row")
	}
	cv := a.conv()
	h := core.NewHeader("s1", "", 0)
	h.Number = cv.live.Peek().Head() + 1
	cv.drain(&feed{inbox: []core.Event{core.CompactionEnded{Header: h, Segments: []int{3, 4, 5}}}})
	settle(tt)
	if _, ok := tt.Find("60.6k"); ok {
		t.Fatal("current still shows the previous request's tail")
	}
}
