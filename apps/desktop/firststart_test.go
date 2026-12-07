package desktop_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/accounts"
	"github.com/jinhuang712/gotato/harness/accounts/chatgpttest"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// firstWindow opens a window on a real Daemon of a person who has set no key
// and has no file of their own yet, whose sign-in with ChatGPT reaches chat.
func firstWindow(t *testing.T, chat accounts.ChatGPTConfig) *view {
	t.Helper()
	for _, p := range catalog.Embedded().Providers {
		for _, name := range p.Env {
			t.Setenv(name, "")
		}
	}
	d := newDesk(t)
	c, stop := serveDaemon(t, d, local.Config{DataDir: d.data, GlobalDir: filepath.Join(d.data, "config"), Version: "test", ChatGPT: chat})
	t.Cleanup(stop)
	v := openWindow(t, c, d)
	t.Cleanup(v.app.Close)
	v.until("Continue with ChatGPT", "Anthropic")
	return v
}

// click clicks a text of the window and draws what it changed.
func (v *view) click(label string) {
	v.t.Helper()
	if err := v.tt.Click(label); err != nil {
		v.t.Fatalf("click %q: %v; the window shows %q", label, err, v.tt.Texts())
	}
	v.tt.Frame()
}

// fill clicks the text field of a name and types into it.
func (v *view) fill(name, text string) {
	v.t.Helper()
	field, ok := v.tt.AccessByRole(ui.RoleTextField, name)
	if !ok {
		v.t.Fatalf("the window has no field %q", name)
	}
	v.tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	v.tt.Type(text)
	v.tt.Frame()
}

// A person with no key set opens the window, which shows the Models page.
// They add a provider and its key there, go on to a conversation and get a
// reply, with no file edited and no command typed.
func TestAFirstStartFromNoKeyToAReply(t *testing.T) {
	fake := wiretest.New()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	v := firstWindow(t, accounts.ChatGPTConfig{})
	v.fill("Name", "Fake provider")
	v.fill("Endpoint", server.URL+"/v1/chat/completions")
	v.fill("Key variable", "GOTATO_TEST_FIRST_KEY")
	v.fill("Models", "small-model")
	v.click("Add the provider")
	v.until("Add key")
	v.click("Add key")
	v.tt.Type("made-up-key")
	v.click("Save")
	v.until("A model is connected.", "Start a conversation")
	v.click("Start a conversation")
	v.until("What needs doing?", "small-model")
	v.tt.Type("say hello")
	v.tt.Key(0, ui.KeyEnter)
	v.until("fake: say hello")
	if got := fake.Requests()[0].Header.Get("Authorization"); got != "Bearer made-up-key" {
		t.Errorf("the provider got the key %q", got)
	}
}

// A person with no key signs in with ChatGPT from the window: the browser
// opens the Daemon's address, the window welcomes them once the browser is
// done, and a conversation on the plan gets its reply. A second sign-in
// shows no welcome.
func TestAFirstStartFromTheSignInToAReply(t *testing.T) {
	const welcome = "You are signed in. Models of your ChatGPT plan are ready to use."
	fake := chatgpttest.New(t)
	v := firstWindow(t, accounts.ChatGPTConfig{Issuer: fake.Issuer(), API: fake.API(), Timeout: e2eWait})
	approve := func() {
		t.Helper()
		v.until("Start again")
		opened := v.tt.OpenedURLs()
		if status := fake.Approve(opened[len(opened)-1], nil); status != http.StatusOK {
			t.Fatalf("the browser's way back answered %d", status)
		}
	}
	v.click("Continue with ChatGPT")
	approve()
	v.until(welcome, "Signed in", "Start a conversation")
	v.click("Sign in again")
	approve()
	v.until("You are signed in with ChatGPT.")
	if v.shows(welcome) {
		t.Errorf("a second sign-in shows the welcome: %q", v.tt.Texts())
	}
	v.click("Start a conversation")
	v.until("Using ChatGPT plan")
	v.tt.Type("ping")
	v.tt.Key(0, ui.KeyEnter)
	v.until("pong")
}
