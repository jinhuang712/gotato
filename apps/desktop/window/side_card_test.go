package window

import (
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// lastRun is a last Run that ended the time given before fixedNow.
func lastRun(status string, ago time.Duration) *contract.LastRun {
	return &contract.LastRun{Status: status, EndedAt: fixedNow.Add(-ago), Reply: "**All** done:\n\n- see `a.go`"}
}

// tracking is the Prefs of a person whose window kept track for a year.
func tracking() Prefs { return Prefs{SeenSince: fixedNow.Add(-365 * day)} }

// The state of a card follows how its Session's last Run ended and whether
// the person looked at the result.
func TestCardState(t *testing.T) {
	seen := tracking()
	seen.Seen = map[string]time.Time{"s": fixedNow.Add(-time.Hour)}
	for _, c := range []struct {
		name    string
		session contract.SessionInfo
		prefs   Prefs
		want    cardState
	}{
		{"a Run goes", contract.SessionInfo{ID: "s", Running: true}, tracking(), cardRunning},
		{"no Run yet", contract.SessionInfo{ID: "s"}, tracking(), cardIdle},
		{"completed", contract.SessionInfo{ID: "s", Last: lastRun("completed", time.Hour)}, tracking(), cardDone},
		{"failed", contract.SessionInfo{ID: "s", Last: lastRun("failed", time.Hour)}, tracking(), cardFailed},
		{"out of time", contract.SessionInfo{ID: "s", Last: lastRun("deadline_exceeded", time.Hour)}, tracking(), cardFailed},
		{"stopped by the person", contract.SessionInfo{ID: "s", Last: lastRun("canceled", time.Hour)}, tracking(), cardIdle},
		{"completed and looked at", contract.SessionInfo{ID: "s", Last: lastRun("completed", time.Hour)}, seen, cardIdle},
		{"failed and looked at", contract.SessionInfo{ID: "s", Last: lastRun("failed", time.Hour)}, seen, cardIdle},
		{"a later result", contract.SessionInfo{ID: "s", Last: lastRun("completed", time.Minute)}, seen, cardDone},
	} {
		if got := stateOf(c.session, c.prefs, fixedNow); got != c.want {
			t.Errorf("%s: the state is %d, want %d", c.name, got, c.want)
		}
	}
}

// cardSays writes the lines of a card in one string.
func cardSays(f cardFacts) string {
	var out []string
	for _, l := range f.lines {
		if l.kind != lineNone {
			out = append(out, strings.TrimSpace(l.text+" "+l.end))
		}
	}
	return strings.Join(out, " | ")
}

// Each size says what it is made to say in each state, and a line with
// nothing to say is left out.
func TestCardLines(t *testing.T) {
	live := liveFacts{doing: "Reading a.go", text: "On it.", progress: progressNow{step: timeline.Step{Label: "Check"}, done: 3, of: 5}}
	done := contract.SessionInfo{Last: lastRun("completed", 0)}
	failed := contract.SessionInfo{Last: &contract.LastRun{Status: "failed", Error: contract.CauseInterrupted, Reply: "half"}}
	for _, c := range []struct {
		name string
		card cardSource
		want map[string]string
	}{
		{"running", cardSource{state: cardRunning, live: live}, map[string]string{
			sizeFull: "Reading a.go | 3 of 5 · Check | On it.", sizeCompact: "Reading a.go 3/5", sizeMinimal: ""}},
		{"running, nothing known", cardSource{state: cardRunning}, map[string]string{sizeFull: "", sizeCompact: "", sizeMinimal: ""}},
		{"running, with no steps", cardSource{state: cardRunning, live: liveFacts{doing: "Working"}}, map[string]string{sizeFull: "Working", sizeCompact: "Working"}},
		{"done", cardSource{session: done, state: cardDone}, map[string]string{
			sizeFull: "Done | All done: - see a.go", sizeCompact: "All done: - see a.go", sizeMinimal: ""}},
		{"failed", cardSource{session: failed, state: cardFailed}, map[string]string{
			sizeFull: "Failed | Interrupted.", sizeCompact: "Interrupted.", sizeMinimal: ""}},
		{"idle", cardSource{session: done}, map[string]string{sizeFull: "All done: - see a.go", sizeCompact: "", sizeMinimal: ""}},
		{"idle, no Run", cardSource{}, map[string]string{sizeFull: "", sizeCompact: ""}},
		{"with its place", cardSource{session: done, state: cardDone, place: "Home"}, map[string]string{
			sizeFull: "Home | Done | All done: - see a.go", sizeCompact: "Home | All done: - see a.go", sizeMinimal: ""}},
		{"running with its place", cardSource{state: cardRunning, live: live, place: "Home"}, map[string]string{
			sizeFull: "Home | Reading a.go | 3 of 5 · Check | On it."}},
		{"idle, a task runs", cardSource{session: done, tasks: 1}, map[string]string{
			sizeFull: "1 task running | All done: - see a.go", sizeCompact: "1 task running", sizeMinimal: ""}},
		{"done, tasks run", cardSource{session: done, state: cardDone, tasks: 2}, map[string]string{
			sizeFull: "Done | 2 tasks running | All done: - see a.go", sizeCompact: "All done: - see a.go"}},
		{"running, a task runs", cardSource{state: cardRunning, live: live, place: "Home", tasks: 1}, map[string]string{
			sizeFull: "Home | Reading a.go | 3 of 5 · Check | 1 task running | On it.", sizeCompact: "Home | Reading a.go 3/5"}},
	} {
		for size, want := range c.want {
			if got := cardSays(c.card.facts(size)); got != want {
				t.Errorf("%s, %s: the card says %q, want %q", c.name, size, got, want)
			}
		}
	}
}

// A card whose conversation has a background task running is not quiet: it
// keeps the size of the cards that say something.
func TestACardWithATaskIsNotQuiet(t *testing.T) {
	fold := cardFold{quiet: sizeMinimal, busy: sizeFull}
	if got := (cardSource{}).sizeIn(fold); got != sizeMinimal {
		t.Errorf("an idle card is drawn at %s", got)
	}
	if got := (cardSource{tasks: 1}).sizeIn(fold); got != sizeFull {
		t.Errorf("an idle card with a task running is drawn at %s", got)
	}
}

// A failure is said in words, also one the window has no words for.
func TestCardFailureHasNoCode(t *testing.T) {
	for code, want := range map[string]string{
		"model_failure": "The model could not answer.", "interrupted": "Interrupted.", "internal_invariant": "Something went wrong.", "": "Something went wrong.",
	} {
		if got := failureText(contract.LastRun{Status: "failed", Error: code}); got != want {
			t.Errorf("%q is said as %q, want %q", code, got, want)
		}
	}
	if got := failureText(contract.LastRun{Status: "deadline_exceeded", Error: "deadline_exceeded"}); got != "Ran out of time." {
		t.Errorf("a Run out of time is said as %q", got)
	}
}

// A card joins the lines of a text with a space where the words are Latin, and
// with none beside Chinese characters or full-width punctuation.
func TestCardTextHasNoSpaceBesideWideText(t *testing.T) {
	for in, want := range map[string]string{
		"two\nLatin   words": "two Latin words",
		"五月的发票分好了，\n正在核对金额。":       "五月的发票分好了，正在核对金额。",
		"修好了：\nthe token。\n加了一个测试": "修好了：the token。加了一个测试",
		"ok\n你好\nok":    "ok你好ok",
		"done.\n🙂 next": "done. 🙂 next",
	} {
		if got := oneLine(in); got != want {
			t.Errorf("oneLine(%q) = %q, want %q", in, got, want)
		}
	}
}

// A long text is cut between two characters.
func TestCardTextIsCutWhole(t *testing.T) {
	got := oneLine("a" + strings.Repeat("发", cardTextMost))
	if strings.ContainsRune(got, '�') || len(got) > cardTextMost || !strings.HasSuffix(got, "发") {
		t.Errorf("the text is cut to %d bytes ending in %q", len(got), got[len(got)-3:])
	}
}

// The sizes are offered from the most to the least, and a person who chose
// none has the full one.
func TestCardSizeChoice(t *testing.T) {
	if got := viewSize.value(Prefs{}); got != sizeFull {
		t.Errorf("the size of a person who chose none is %q", got)
	}
	r, path := sideRig(t)
	r.view("Full", "Minimal")
	if got := loadPrefs(path).SideSize; got != sizeMinimal {
		t.Errorf("the file keeps the size %q", got)
	}
	r.view("Compact")
	if got := loadPrefs(path).SideSize; got != sizeCompact {
		t.Errorf("the file keeps the size %q", got)
	}
}
