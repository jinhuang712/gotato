package window

import (
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// A kind of input has one name and one color wherever the window shows it: on
// the Cache card and page and on the Cost page.
func TestAKindOfInputLooksTheSameEverywhere(t *testing.T) {
	a := costApp()
	cachePage, costPage := &cacheView{kit: a.kit}, &costView{kit: a.kit}
	card := cacheKinds(models.Usage{InputTokens: 3, CacheReadTokens: 1, CacheWriteTokens: 1})
	for cache, cost := range map[int]int{kindRead: tokenHit, kindWrite: tokenWrite, kindFresh: tokenFresh} {
		if card[cache].Name != kindNames[cache] || kindNames[cache] != tokenNames[cost] {
			t.Errorf("one kind is %q on the card, %q on the Cache page and %q on the Cost page", card[cache].Name, kindNames[cache], tokenNames[cost])
		}
		if cachePage.kindInk(cache) != costPage.tokenInk(cost) || cachePage.kindInk(cache) != a.look.parts[cacheInks[cache]] {
			t.Errorf("%q has more than one color", kindNames[cache])
		}
	}
}

// Every line over the composer is as high as the others, with a button or
// with none.
func TestTheLinesOverTheComposerHaveOneHeight(t *testing.T) {
	k := newQueue(t, core.MessageSourceFollowUp)
	k.feed(core.MessageDropped{Header: k.head(), MessageID: "q1", Source: core.MessageSourceFollowUp, Why: "run_ended"})
	k.app.convs.byID["s1"].problem.Set(notSent(&client.Error{Message: "the key was rejected"}))
	k.rest()
	banner, dropped := k.mustBoxOver("The message was not sent: the key was rejected."), k.mustBoxOver("A queued message was not sent: the task ended first.")
	if diff := banner - dropped; diff < -1 || diff > 1 {
		t.Errorf("the banner is %v high and the dropped message %v", banner, dropped)
	}
}

// mustBoxOver is how high the ground under a line over the composer is, read
// from the pixels left of its text.
func (r *rig) mustBoxOver(text string) float32 {
	r.t.Helper()
	box, ok := r.tt.Find(text)
	if !ok {
		r.t.Fatalf("no %q in %q", text, r.tt.Texts())
	}
	img := r.tt.Image()
	x, y := int(box.X-gapLoose/2), int(box.Y+box.H/2)
	ground := img.RGBAAt(x, y)
	top, end := y, y
	for img.RGBAAt(x, top-1) == ground {
		top--
	}
	for img.RGBAAt(x, end+1) == ground {
		end++
	}
	return float32(end - top + 1)
}

// A task that ended with no output has none, and one that runs has none yet.
func TestATaskWithNoOutputSaysSo(t *testing.T) {
	r := newRig(t)
	v := newTasksView(r.app.kit, r.app.daemon, &r.app.taskCard, r.running())
	for running, want := range map[bool]string{true: "No output yet", false: "No output"} {
		r.app.tasks.hear([]contract.TaskInfo{{ID: "t1", Session: r.app.convs.selected.Peek(), Command: "true", Running: running}})
		if got := v.noneYet("t1"); got != want {
			t.Errorf("running %v: %q, want %q", running, got, want)
		}
	}
}

// A problem ends as a sentence does, once.
func TestSentence(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "It failed": "It failed.", "It failed.": "It failed.", "Why?": "Why?", "Trying again…": "Trying again…", "Rejected (HTTP 401)": "Rejected (HTTP 401).",
	} {
		if got := sentence(in); got != want {
			t.Errorf("sentence(%q) = %q, want %q", in, got, want)
		}
	}
}

// The name of a limit stands under its tick, and gives way to the end of the
// bar, to the other limit and to the room that is left.
func TestTheLimitsStandUnderTheirTicks(t *testing.T) {
	soft, hard := limitTick{wide: 50, share: 0.5}, limitTick{wide: 50, share: 0.8}
	for _, c := range []struct {
		why   string
		ticks []limitTick
		want  []float32
	}{
		{"room for both", []limitTick{soft, hard}, []float32{475, 775}},
		{"a limit at the end", []limitTick{{wide: 50, share: 1}}, []float32{950}},
		{"two limits side by side", []limitTick{{wide: 50, share: 0.79}, hard}, []float32{709, 775}},
		{"a limit under what is left", []limitTick{{wide: 50, share: 0.05}, {wide: 50, share: 0.1}}, []float32{100, 166}},
	} {
		if got := tickSpots(c.ticks, 100, 1000); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.why, got, c.want)
		}
	}
}

// What was stopped has one mark, a plan and a task alike, and what a tool gave
// back one icon on the Context and the Cost page.
func TestOneMarkForOneThing(t *testing.T) {
	if mark, _, _ := (&progressView{kit: costApp().kit}).planLook(planStopped); taskIcons[taskStopped] != mark {
		t.Error("a stopped plan and a stopped task have two marks")
	}
	if contentMarks[contentResults] != breakdownMarks[partResults] {
		t.Error("the tool results have two icons")
	}
}

// A page fades toward an end with more past it, and stays clear at an end that
// is in view.
func TestAPageFadesWhereItGoesOn(t *testing.T) {
	var place *ui.ScrollState
	tt := ui.NewTester(func() {
		place = ui.NewScrollState()
		pagePane(ui.ScrollView().Style(s.Background(s.Hex("#000000"))), place).Children(func() { ui.Box().Style(s.Height(600), s.NoShrink(true)) })
	}, 100, 200)
	settle(tt)
	over, under := tt.Image().RGBAAt(50, 1), tt.Image().RGBAAt(50, 198)
	if over.R > 40 || under.R < 150 {
		t.Errorf("at the top the ends are %v and %v", over, under)
	}
	place.ScrollTo(0, 400)
	settle(tt)
	over, under = tt.Image().RGBAAt(50, 1), tt.Image().RGBAAt(50, 198)
	if over.R < 150 || under.R > 40 {
		t.Errorf("at the foot the ends are %v and %v", over, under)
	}
}

// With files of one kind the page of the files says their number once over the
// list, and with more it counts each kind.
func TestFilesOfOneKindAreCountedOnce(t *testing.T) {
	one := []tally{{iconAlert, s.Color{}, 6, "read"}}
	for _, kinds := range [][]tally{one, append(one, tally{iconAlert, s.Color{}, 2, "changed"})} {
		tt := ui.NewTester(func() { costApp().inspectionCounts("8 files", "", kinds, func() {}) }, 400, 200)
		settle(tt)
		if _, shown := tt.Find("Read"); shown != (len(kinds) > 1) {
			t.Errorf("with %d kinds the counts show %v", len(kinds), shown)
		}
	}
}

// A request has one name on the page of the usage and on that of the cost.
func TestARequestHasOneNameOnEveryPage(t *testing.T) {
	for _, origin := range []timeline.RequestOrigin{
		{ToolID: "read", ToolResults: 1, Subject: "/work/window/chat.go"},
		{ToolID: contract.ToolBash, ToolResults: 1, Subject: "go test -race ./window"},
		{ToolID: "web_search", ToolResults: 3, Subject: "macOS text input"},
	} {
		turn := timeline.TurnUsage{Number: 2, Origin: origin}
		usage, _ := usageIdentity(turn, "")
		if cost := costNameOf(nil, costRequest{turn: turn}).title; usage != cost {
			t.Errorf("the request is %q in the usage and %q in the cost", usage, cost)
		}
	}
}
