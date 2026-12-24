package desktop_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/accounts"
	"github.com/jinhuang712/gotato/harness/accounts/chatgpttest"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// firstWindow opens a window on a real Daemon of a person who has set no key,
// whose models file names the providers of named alone, and whose sign-in
// with ChatGPT reaches chat.
func firstWindow(t *testing.T, chat accounts.ChatGPTConfig, named ...contract.NewProvider) *view {
	t.Helper()
	for _, p := range catalog.Embedded().Providers {
		for _, name := range p.Env {
			t.Setenv(name, "")
		}
	}
	d := newDesk(t)
	c, stop := serveDaemon(t, d, local.Config{DataDir: d.data, GlobalDir: filepath.Join(d.data, "config"), Version: "test", ChatGPT: chat})
	t.Cleanup(stop)
	for _, p := range named {
		if _, err := c.AddProvider(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	v := openWindow(t, c, d)
	t.Cleanup(v.app.Close)
	v.until("Sign in", "Anthropic")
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

// A person with no key set opens the window, which shows the Models page,
// with a provider of their own named in the models file and no key for it.
// They add its key there, go on to a conversation and get a reply, with no
// file edited and no command typed.
func TestAFirstStartFromNoKeyToAReply(t *testing.T) {
	fake := wiretest.New()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	v := firstWindow(t, accounts.ChatGPTConfig{}, contract.NewProvider{Name: "Fake provider", Wire: "openai-chat-completions",
		Endpoint: server.URL + "/v1/chat/completions", KeyVariable: "GOTATO_TEST_FIRST_KEY", Models: []string{"small-model"}})
	v.until("Fake provider", "No key yet")
	// The provider of one's own is listed first, so its Add key is the first.
	v.click("Add key")
	v.tt.Type("made-up-key")
	v.click("Add")
	v.until("small-model")
	v.click("Settings")
	v.until("Send", "small-model")
	v.tt.Type("say hello")
	v.tt.Key(0, ui.KeyEnter)
	v.until("fake: say hello")
	if got := fake.Requests()[0].Header.Get("Authorization"); got != "Bearer made-up-key" {
		t.Errorf("the provider got the key %q", got)
	}
}

// A person with no key signs in with ChatGPT from the window: the browser
// opens the Daemon's address, the plan's row says Signed in once the browser
// is done, as it does after a second sign-in, and a conversation on the plan
// gets its reply.
func TestAFirstStartFromTheSignInToAReply(t *testing.T) {
	fake := chatgpttest.New(t)
	v := firstWindow(t, accounts.ChatGPTConfig{Issuer: fake.Issuer(), API: fake.API(), Timeout: testkit.HangLimit})
	// approve waits for the browser to open the sign-in started after seen
	// addresses opened, and lets it through.
	approve := func(seen int) {
		t.Helper()
		v.until("Waiting for your browser.")
		v.wait(func() string {
			if len(v.tt.OpenedURLs()) == seen {
				return "opened the browser"
			}
			return ""
		})
		opened := v.tt.OpenedURLs()
		if status := fake.Approve(opened[len(opened)-1], nil); status != http.StatusOK {
			t.Fatalf("the browser's way back answered %d", status)
		}
	}
	v.click("Sign in")
	approve(0)
	v.until("Signed in")
	v.click("ChatGPT plan menu")
	v.tt.Key(0, ui.KeyS)
	v.tt.Frame()
	approve(1)
	v.untilGone("Waiting for your browser.")
	v.until("Signed in")
	v.click("Settings")
	v.until("Using ChatGPT plan")
	v.tt.Type("ping")
	v.tt.Key(0, ui.KeyEnter)
	v.until("pong")
}
