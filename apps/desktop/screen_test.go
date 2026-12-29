package desktop_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// The screen test opens the real window on the screen of the machine, so it
// runs only when screenEnv is set, with the maintainer's leave, and never in
// the ordinary checks. It costs nothing: its model is the fake provider.
const (
	screenEnv = "GOTATO_SCREEN"
	// screenHomeEnv names a directory for TestScreenSeedsAHome to make a
	// home of.
	screenHomeEnv = "GOTATO_SCREEN_HOME"
)

// A person who wants to look at a long conversation in the window names a
// directory in screenHomeEnv: the test makes it a home that holds the
// conversation of 1,000 Messages, and leaves it without a configuration,
// so that the person's own takes its place. The path is short, as a
// socket's is. It opens no window.
func TestScreenSeedsAHome(t *testing.T) {
	home := os.Getenv(screenHomeEnv)
	if home == "" {
		t.Skip("set " + screenHomeEnv + " to a short path to seed a home there")
	}
	server := httptest.NewServer(wiretest.New(wiretest.WithWindow(screenWindowTokens)))
	defer server.Close()
	configureScreen(t, home, server.URL)
	d, _ := startDaemonIn(t, buildProgram(t), home, local.DirsOf(home).Run)
	session := seedConversation(t, d.client, home)
	report, err := d.client.Context(t.Context(), session)
	d.stop()
	if err != nil {
		t.Fatal(err)
	}
	var prompts, replies int
	for _, m := range report.Context.Messages {
		switch m.Role {
		case models.RoleUser:
			prompts++
		case models.RoleAssistant:
			replies++
		}
	}
	if prompts != screenPrompts || replies != screenPrompts {
		t.Errorf("seeded %d prompts and %d replies, want %d of each", prompts, replies, screenPrompts)
	}
	if err := os.RemoveAll(local.DirsOf(home).Global); err != nil {
		t.Fatal(err)
	}
}

// The time between two frames of the real window on a lit screen, while a reply
// streams into a conversation of 1,000 Messages and while that conversation
// scrolls from its end to its start.
func TestScreenFrameIntervals(t *testing.T) {
	if os.Getenv(screenEnv) == "" {
		t.Skip("set " + screenEnv + "=1 to open the real window on the screen")
	}
	model := &pacedModel{fake: wiretest.New(wiretest.WithWindow(screenWindowTokens))}
	server := httptest.NewServer(model)
	defer server.Close()
	bin := buildProgram(t, "-tags", "e2e")
	home := screenHome(t, server.URL)
	d, _ := startDaemonIn(t, bin, home, local.DirsOf(home).Run)
	session := seedConversation(t, d.client, home)

	w := openScreenWindow(t, bin, home)
	row := w.wait("the conversation in the list", func(n screenNode) bool { return n.can("press") && labeled(screenTitle)(n) })
	w.call("act", map[string]any{"id": row.ID, "action": "press"})
	w.wait("the last Message", labeled(screenMark(screenPrompts-1)))
	w.idle()

	streamed := passOf(t, "stream", w.stream(d.client, model, session))
	w.wait("the reply", labeled(screenMark(screenPrompts)))
	scrolled := passOf(t, "scroll", w.scroll())
	if _, ok := w.find(labeled(screenMark(0))); !ok {
		t.Errorf("the scroll did not reach the first Message; the window shows:\n%s", w.shown())
	}

	messages := 2 * (screenPrompts + 1)
	writeMeasures(t, "screen", slices.Concat(
		streamed.measures("stream_frames", "Frames while a reply streams", fmt.Sprintf(
			"the fake provider streams an echo of a %d-byte prompt into a conversation of %d user and assistant messages, with %s after each event",
			len(screenReply()), 2*screenPrompts, screenPace)),
		scrolled.measures("scroll_frames", "Frames while a long conversation scrolls", fmt.Sprintf(
			"a conversation of %d user and assistant messages scrolls from its end to its start, a wheel event of %d DIPs every %s",
			messages, screenWheelStep, screenWheelEvery)),
	))
}
