package window

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// A kind of input has one name and one color wherever the window shows it: on
// the Cache card and page and on the Cost page.
func TestAKindOfInputLooksTheSameEverywhere(t *testing.T) {
	a := costApp()
	card := cacheKinds(models.Usage{InputTokens: 3, CacheReadTokens: 1, CacheWriteTokens: 1})
	for cache, cost := range map[int]int{kindRead: tokenHit, kindWrite: tokenWrite, kindFresh: tokenFresh} {
		if card[cache].Name != kindNames[cache] || kindNames[cache] != tokenNames[cost] {
			t.Errorf("one kind is %q on the card, %q on the Cache page and %q on the Cost page", card[cache].Name, kindNames[cache], tokenNames[cost])
		}
		if a.kindInk(cache) != a.tokenInk(cost) || a.kindInk(cache) != a.look.parts[cacheInks[cache]] {
			t.Errorf("%q has more than one color", kindNames[cache])
		}
	}
}

// Every line over the composer is as high as the others, with a button or
// with none.
func TestTheLinesOverTheComposerHaveOneHeight(t *testing.T) {
	k := newQueue(t, core.MessageSourceFollowUp)
	k.feed(core.MessageDropped{Header: k.head(), MessageID: "q1", Source: core.MessageSourceFollowUp, Why: "run_ended"})
	k.app.convs["s1"].problem.Set(notSent(&client.Error{Message: "the key was rejected"}))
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
	v := r.app.newTasksView(r.running())
	for running, want := range map[bool]string{true: "No output yet", false: "No output"} {
		v.a.tasks.Set([]contract.TaskInfo{{ID: "t1", Session: v.a.selected.Peek(), Command: "true", Running: running}})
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
