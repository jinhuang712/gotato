package window

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/testkit"
)

// revealTime is longer than a streamed reply takes to be revealed.
const revealTime = 5 * time.Second

// newChat returns a Chat on a real Session with an echo model, and the queue
// its goroutines post to in place of a window.
func newChat(t *testing.T) (*Chat, chan func()) {
	t.Helper()
	ctx := context.Background()
	session, err := gotato.NewSession(ctx, gotato.WithModel(testkit.EchoModel{}))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	t.Cleanup(func() { _ = session.Close(ctx) })
	posts := make(chan func(), 256)
	return New(session, func(fn func()) { posts <- fn }), posts
}

// settle runs what the Chat posted, as the window would on its own thread,
// until no reply is under way.
func settle(t *testing.T, chat *Chat, tt *ui.Tester, posts chan func()) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for chat.Busy() {
		select {
		case fn := <-posts:
			fn()
			tt.Frame()
		case <-timeout:
			t.Fatalf("the reply did not end; the window shows %q", tt.Texts())
		}
	}
	// A streamed reply is revealed over time, so the clock moves on until
	// all of it shows.
	tt.Advance(revealTime)
}

// shows reports whether any text on screen holds want.
func shows(tt *ui.Tester, want string) bool {
	return strings.Contains(strings.Join(tt.Texts(), "\n"), want)
}

// A prompt typed into the composer goes through a Session, and both the
// prompt and the model's reply show in the window, with no window on screen.
func TestAPromptTypedIntoTheComposerIsAnsweredInTheWindow(t *testing.T) {
	chat, posts := newChat(t)
	tt := ui.NewTester(chat.View, 820, 720)
	tt.Type("ping")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !shows(tt, "ping") {
		t.Fatalf("the prompt is not on screen: %q", tt.Texts())
	}
	settle(t, chat, tt, posts)
	if !shows(tt, "echo: ping") {
		t.Errorf("the reply is not on screen: %q", tt.Texts())
	}
	if chat.draft != "" {
		t.Errorf("the composer still holds %q after sending", chat.draft)
	}
}

// Enter with Shift breaks the line and sends nothing.
func TestShiftEnterBreaksTheLine(t *testing.T) {
	chat, _ := newChat(t)
	tt := ui.NewTester(chat.View, 820, 720)
	tt.Type("one")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("two")
	tt.Frame()
	if chat.Busy() || len(chat.messages) != 0 {
		t.Fatalf("Shift+Enter sent a message: %d messages", len(chat.messages))
	}
	if chat.draft != "one\ntwo" {
		t.Errorf("the composer holds %q, want two lines", chat.draft)
	}
}

// While an input method composes, Enter picks the candidate and sends
// nothing; the text is sent by the Enter after it is committed.
func TestEnterWhileComposingSendsNothing(t *testing.T) {
	chat, posts := newChat(t)
	tt := ui.NewTester(chat.View, 820, 720)
	tt.Compose("ni", 2)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if chat.Busy() || len(chat.messages) != 0 {
		t.Fatalf("Enter sent a message while composing: %d messages", len(chat.messages))
	}
	tt.Type("你")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	settle(t, chat, tt, posts)
	if !shows(tt, "echo: 你") {
		t.Errorf("the committed text was not sent: %q", tt.Texts())
	}
}
