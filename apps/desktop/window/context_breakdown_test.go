package window

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
)

func TestContextMeterAndCheckpoint(t *testing.T) {
	a := inspectionSample(t)
	tt := ui.NewTester(a.View, 1320, 778)
	settle(tt)
	if err := tt.Click("Conversation · 40400 tokens"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !strings.Contains(strings.Join(tt.Texts(), " "), "Assistant replies") {
		t.Fatal("meter opened the wrong row")
	}
	var got int
	for _, text := range tt.Texts() {
		if text == "Notices" {
			got++
		}
	}
	if got != 1 {
		t.Fatalf("Notices appears %d times after opening Conversation", got)
	}
	cv := a.convs.current()
	h := core.NewHeader("s1", "", 0)
	h.Number = cv.live.Peek().Head() + 1
	cv.drain(&feed{inbox: []core.Event{core.CompactionEnded{Header: h, Segments: []int{3, 4, 5}}}})
	settle(tt)
	if _, ok := tt.Find("60.6k"); ok {
		t.Fatal("current still shows the previous request's tail")
	}
}

func TestNoticesStandAlone(t *testing.T) {
	a := inspectionSample(t)
	tt := ui.NewTester(a.View, 1320, 778)
	settle(tt)
	notices, ok := tt.Find("Notices")
	instructions, above := tt.Find("Instructions")
	if !ok || !above || notices.Y <= instructions.Y {
		t.Fatalf("missing or misplaced Notices in %q", tt.Texts())
	}
	if _, ok := tt.Find("60.6k"); !ok {
		t.Fatal("current tail must still include notices")
	}
	var report contextReport
	if err := json.Unmarshal([]byte(a.contextJSON(a.convs.current())), &report); err != nil {
		t.Fatal(err)
	}
	if c := report.Context; c.NoticeTokens != 2700 || c.HistoryTokens != 40400 || c.TotalTokens != 76800 {
		t.Fatalf("report disagrees with request: %+v", c)
	}
	a.ToggleContext()
	settle(tt)
	if _, ok := tt.Find("Notices"); !ok {
		t.Fatalf("missing Notices on large card: %q", tt.Texts())
	}
}
