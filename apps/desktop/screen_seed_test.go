package desktop_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
)

// The conversation the screen test seeds before the window opens, and the
// provider that answers in it.
const (
	// The provider, the model and the key variable the test's models file
	// names, and the title of its conversation.
	screenProvider    = "screen"
	screenModel       = "paced"
	screenKeyVariable = "SCREEN_KEY"
	screenTitle       = "Frame probe"
	// screenPrompts is how many prompts the conversation holds before the
	// window opens: two Messages each.
	screenPrompts = 500
	// screenWindowTokens is the context window the fake provider and the models
	// file state, in tokens: past what the conversation grows to, so that it
	// is never compacted.
	screenWindowTokens = 2_000_000
	// screenReplyBodies is how many times the reply that streams repeats its
	// bodies.
	screenReplyBodies = 8
)

// screenBodies are the bodies the Messages of the conversation cycle
// through: a line, a paragraph, a list and a code block.
var screenBodies = []string{
	"Where does the window keep its preferences?",
	"The window draws a frame only when something changed. A reply that streams changes the last Message many times a second, " +
		"and a long conversation above it must not be laid out again for each of them, **whatever its length**.",
	"Three things to check:\n\n- the text appears evenly\n- the view follows the end\n- a scroll up stops the following",
	"```go\nfunc percentile(samples []float64, p float64) float64 {\n\ts := slices.Clone(samples)\n\tslices.Sort(s)\n\treturn s[int(math.Ceil(p*float64(len(s))))-1]\n}\n```",
}

// screenMark is the first line of the i-th prompt, by which the test finds
// it in the window.
func screenMark(i int) string { return fmt.Sprintf("Message %d of the frame probe.", i) }

// screenText is the i-th prompt of the conversation.
func screenText(i int) string {
	return screenMark(i) + "\n\n" + screenBodies[i%len(screenBodies)]
}

// screenReply is the prompt whose echo streams in the window: the bodies,
// several times over.
func screenReply() string {
	return screenMark(screenPrompts) + "\n\n" + strings.Repeat(strings.Join(screenBodies, "\n\n")+"\n\n", screenReplyBodies)
}

// pacedModel is the fake provider with a wait after each event it streams,
// so that a reply arrives piece by piece as a model's does.
type pacedModel struct {
	fake http.Handler
	// pace is the wait, in nanoseconds.
	pace atomic.Int64
}

func (p *pacedModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.fake.ServeHTTP(&pacedWriter{ResponseWriter: w, pace: &p.pace}, r)
}

// pacedWriter waits after each flush, which the fake does once an event.
type pacedWriter struct {
	http.ResponseWriter

	pace *atomic.Int64
}

func (w *pacedWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
	time.Sleep(time.Duration(w.pace.Load()))
}

// screenHome makes a short home directory whose configuration names the
// provider at endpoint as the default, and returns it.
func screenHome(t *testing.T, endpoint string) string {
	t.Helper()
	// A socket's path has a small limit, so the home directory is short.
	home, err := os.MkdirTemp("/tmp", "gs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	configureScreen(t, home, endpoint)
	return home
}

// configureScreen writes the configuration of a home directory: the
// provider at endpoint, as the default, and its key.
func configureScreen(t *testing.T, home, endpoint string) {
	t.Helper()
	global := local.DirsOf(home).Global
	if err := os.MkdirAll(global, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		contract.KeyFile: screenKeyVariable + "=test-key\n",
		contract.ModelsFile: fmt.Sprintf(`{"default": {"model": "%s/%s"}, "providers": {"%s": {"name": "Screen", `+
			`"wire": "anthropic-messages", "key": "%s", "endpoint": "%s/v1/messages", "models": {"%s": {"window": %d}}}}}`,
			screenProvider, screenModel, screenProvider, screenKeyVariable, endpoint, screenModel, screenWindowTokens),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(global, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// sessionOf is what the Daemon lists of a Session.
func sessionOf(t *testing.T, c *client.Client, session string) contract.SessionInfo {
	t.Helper()
	listed, err := c.Sessions(t.Context())
	if err != nil {
		t.Fatalf("list the Sessions: %v", err)
	}
	for _, s := range listed {
		if s.ID == session {
			return s
		}
	}
	t.Fatalf("the Daemon lists no Session %s", session)
	return contract.SessionInfo{}
}

// screenAnswered recognizes the fake provider's echo of this prompt.
// [CONTRACT] notices also count as Messages, so an earlier Run can already have reached the expected count.
func screenAnswered(s contract.SessionInfo, prompt int) bool {
	return !s.Running && s.Last != nil && s.Last.Status == "completed" && strings.Contains(s.Last.Reply, screenMark(prompt))
}

// waitForScreenReply waits for the Run that answered the numbered prompt.
func waitForScreenReply(t *testing.T, c *client.Client, session string, prompt int, poll time.Duration) {
	t.Helper()
	deadline := time.Now().Add(screenWait)
	for {
		s := sessionOf(t, c, session)
		if screenAnswered(s, prompt) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no reply to prompt %d (running %v, last Run %+v)", prompt, s.Running, s.Last)
		}
		time.Sleep(poll)
	}
}

// seedConversation works screenPrompts prompts through the Daemon, one Run
// each, and returns the Session.
func seedConversation(t *testing.T, c *client.Client, workspace string) string {
	t.Helper()
	ctx := t.Context()
	s, err := c.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("create the Session: %v", err)
	}
	for i := range screenPrompts {
		if err := c.Prompt(ctx, s.ID, contract.Prompt{Text: screenText(i)}); err != nil {
			t.Fatalf("prompt %d: %v", i, err)
		}
		waitForScreenReply(t, c, s.ID, i, measurePoll)
	}
	if err := c.Rename(ctx, s.ID, screenTitle); err != nil {
		t.Fatalf("name the Session: %v", err)
	}
	return s.ID
}
