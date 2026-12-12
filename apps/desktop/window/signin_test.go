package window

import (
	"context"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// signInAddress is the address the fake Daemon has the person sign in at.
const signInAddress = "https://chat.example/authorize"

// declined is the Daemon's message of a sign-in the person declined.
const declined = "accounts: the ChatGPT sign-in was declined"

// signInDaemon is a modelsDaemon with nothing connected, whose sign-in
// stands as the test says. Its fields are read under the modelsDaemon's
// lock.
type signInDaemon struct {
	*modelsDaemon
	now     contract.SignIn
	started int
	asked   int
}

func (d *signInDaemon) SignIn(context.Context, string) (contract.SignIn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.started++
	d.now = contract.SignIn{State: contract.SignInPending, URL: signInAddress}
	return d.now, nil
}

func (d *signInDaemon) SignInState(context.Context, string) (contract.SignIn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked++
	return d.now, nil
}

// SetKey connects the provider.
func (d *signInDaemon) SetKey(ctx context.Context, provider, value string) error {
	d.locked(func() { d.connect(provider, "model-k") })
	return d.modelsDaemon.SetKey(ctx, provider, value)
}

// connect marks a provider connected with one model, which is the default.
// The caller holds the lock.
func (d *signInDaemon) connect(provider, model string) {
	m := contract.ModelInfo{ID: provider + "/" + model, Name: model}
	for i := range d.catalog.Providers {
		if d.catalog.Providers[i].ID == provider {
			d.catalog.Providers[i].Connected = true
		}
	}
	d.catalog.KeySet, d.catalog.DefaultModel = true, m.ID
	d.catalog.Models = []contract.ModelInfo{m}
	d.models[provider] = []contract.ShownModel{{ModelInfo: m, Shown: true}}
}

// end ends the sign-in as the browser would.
func (d *signInDaemon) end(state, message string) {
	d.locked(func() {
		d.now = contract.SignIn{State: state, Message: message}
		if state == contract.SignInConnected {
			d.connect(contract.ProviderChatGPT, "plan-model")
		}
	})
}

// asks is how often the window asked how the sign-in stands.
func (d *signInDaemon) asks() int {
	var n int
	d.locked(func() { n = d.asked })
	return n
}

// unconnectedDaemon is a signInDaemon with two providers of the catalog and
// the ChatGPT plan, none connected.
func unconnectedDaemon() *signInDaemon {
	return &signInDaemon{modelsDaemon: &modelsDaemon{
		fakeDaemon: &fakeDaemon{events: make(chan core.Event, 1)},
		catalog: contract.Catalog{Providers: []contract.ProviderInfo{
			{ID: "anthropic", Name: "Anthropic", KeyVariable: "ANTHROPIC_API_KEY"},
			{ID: contract.ProviderChatGPT, Name: "ChatGPT plan"},
			{ID: "mistral", Name: "Mistral", KeyVariable: "MISTRAL_API_KEY"},
		}},
		models: map[string][]contract.ShownModel{},
	}}
}

// newSignInRig starts a window on d and waits for the catalog.
func newSignInRig(t *testing.T, d *signInDaemon) *rig {
	t.Helper()
	r := &rig{t: t, daemon: d.fakeDaemon, posts: make(chan func(), 256)}
	r.app = New(Config{Backend: d, Post: func(fn func()) { r.posts <- fn }, Home: "/Users/sam"})
	t.Cleanup(r.app.Close)
	r.tt = ui.NewTesterWith(r.app.View, rigWidth, rigHeight, ui.TesterOptions{Dark: true})
	r.app.Start()
	r.until("the catalog loads", func() bool { return r.app.loaded.Peek() })
	r.tt.Frame()
	return r
}

// untilShows runs the window, its clock moving on past the next question
// about a sign-in, until it shows want.
func (r *rig) untilShows(want string) {
	r.t.Helper()
	r.until(want, func() bool {
		if r.shows(want) {
			return true
		}
		r.tt.Advance(signInPoll)
		return false
	})
}

// signInAgain is the label waitForBrowser takes for the sign-in again of a
// plan already connected, which its row's menu holds.
const signInAgain = "Sign in again"

// waitForBrowser clicks label, or the entry of the plan's menu for
// signInAgain, and waits until the sign-in it started waits for the browser.
func (r *rig) waitForBrowser(label string) {
	r.t.Helper()
	pending := func() bool { return r.app.models.signIn.state.Peek() == contract.SignInPending }
	if label == signInAgain {
		r.click("ChatGPT plan menu", func() bool { return true })
		r.tt.Key(0, ui.KeyS)
		r.tt.Frame()
		r.until("the sign-in again", pending)
	} else {
		r.click(label, pending)
	}
	r.tt.Frame()
	if !r.shows(lineWaiting) {
		r.t.Fatalf("a started sign-in shows %q", r.tt.Texts())
	}
}

// A window that starts with nothing connected opens on the Models page, which
// offers the popular providers alone, and not again once the person left it;
// the line over the composer then leads back there.
func TestAFirstStartLeadsToTheModelsPageOnce(t *testing.T) {
	r := newSignInRig(t, unconnectedDaemon())
	if r.shows("Mistral") {
		t.Fatalf("the first start shows %q", r.tt.Texts())
	}
	for _, want := range []string{"Sign in", "No API key needed", "Anthropic", "Add key", "Find another provider"} {
		if !r.shows(want) {
			t.Fatalf("the first start does not show %q: %q", want, r.tt.Texts())
		}
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	before := len(r.app.catalog.Peek().Providers)
	r.app.catalog.Set(contract.Catalog{})
	r.app.reload()
	r.until("the catalog loads again", func() bool { return len(r.app.catalog.Peek().Providers) == before })
	if r.app.settingsShown.Peek() || !r.shows(lineNoModel) {
		t.Fatalf("after leaving the page the window shows %q", r.tt.Texts())
	}
	r.click(lineNoModel, func() bool { return r.app.settingsShown.Peek() })
	if !r.shows("No API key needed") {
		t.Errorf("the line over the composer leads to %q", r.tt.Texts())
	}
}

// A window with a provider connected starts on the conversation, and says
// nothing about connecting one there or on the Models page.
func TestAStartWithAKeyStaysOnTheConversation(t *testing.T) {
	d := unconnectedDaemon()
	d.connect("anthropic", "model-k")
	r := newSignInRig(t, d)
	if r.app.settingsShown.Peek() || r.shows(lineNoModel) || r.shows(lineOnPlan) {
		t.Fatalf("a start with a key shows %q", r.tt.Texts())
	}
	r.app.openModels()
	r.until("the models load", func() bool { return len(r.app.models.held.Peek()) > 0 })
	if r.shows(lineConnected) || r.shows("Start a conversation") {
		t.Errorf("the Models page offers a first start: %q", r.tt.Texts())
	}
}

// A message sent with nothing connected comes back to the composer, under
// the line that says what to do and no error of the Daemon's.
func TestAMessageWithNothingConnectedComesBack(t *testing.T) {
	d := unconnectedDaemon()
	d.refuse = &client.Error{Code: contract.CodeNoKey, Message: "harness: no provider has a key"}
	r := newSignInRig(t, d)
	r.app.startNew()
	r.tt.Frame()
	r.say("hello", 0)
	r.until("the message comes back", func() bool { return r.app.draft.Peek() == "hello" })
	if !r.shows(lineNoModel) || r.shows("no provider has a key") {
		t.Errorf("the window shows %q", r.tt.Texts())
	}
}

// Sign in opens the Daemon's address in the browser and waits;
// a failure says why and can be tried again; a connected one welcomes the
// person, shows the plan's models and leads to a composer that takes the
// keyboard and names the plan.
func TestASignInFromTheClickToTheConversation(t *testing.T) {
	d := unconnectedDaemon()
	r := newSignInRig(t, d)
	r.waitForBrowser("Sign in")
	if got := r.tt.OpenedURLs(); len(got) != 1 || got[0] != signInAddress {
		t.Fatalf("the browser opened %q", got)
	}
	d.end(contract.SignInFailed, declined)
	r.untilShows("The ChatGPT sign-in was declined")
	r.waitForBrowser("Try again")
	if got := r.tt.OpenedURLs(); len(got) != 2 {
		t.Fatalf("trying again opened %q", got)
	}
	d.end(contract.SignInConnected, "")
	r.untilShows(lineWelcome)
	r.until("the plan's models load", func() bool { return r.app.catalog.Peek().KeySet && r.shows("plan-model") })
	r.click("Start a conversation", func() bool { return !r.app.settingsShown.Peek() })
	if !r.typing() || !r.shows(lineOnPlan) {
		t.Errorf("the composer has the focus: %v; the window shows %q", r.typing(), r.tt.Texts())
	}
}

// A browser that does not open ends the wait, and says so.
func TestASignInWhoseBrowserDoesNotOpen(t *testing.T) {
	r := newSignInRig(t, unconnectedDaemon())
	r.tt.FailOpenURL(errors.New("no browser"))
	r.click("Sign in", func() bool { return r.app.models.signIn.state.Peek() == contract.SignInFailed })
	if !r.shows("Your browser could not be opened.") || !r.shows("Try again") {
		t.Errorf("the window shows %q", r.tt.Texts())
	}
}

// The welcome leaves with the page, and neither a second sign-in nor one of
// a later window shows it.
func TestTheWelcomeShowsOnce(t *testing.T) {
	d := unconnectedDaemon()
	r := newSignInRig(t, d)
	r.waitForBrowser("Sign in")
	d.end(contract.SignInConnected, "")
	r.untilShows(lineWelcome)
	r.app.ToggleSettings()
	r.tt.Frame()
	r.app.ToggleSettings()
	r.until("the page is back", func() bool { return r.shows("Signed in") })
	if r.shows(lineWelcome) {
		t.Fatalf("the welcome came back with the page: %q", r.tt.Texts())
	}
	later := newSignInRig(t, d)
	later.app.openModels()
	later.until("the later window's page", func() bool { return later.shows("Signed in") })
	for _, window := range []*rig{r, later} {
		window.waitForBrowser(signInAgain)
		d.end(contract.SignInConnected, "")
		window.untilShows(lineSignedIn)
		if window.shows(lineWelcome) {
			t.Errorf("a second sign-in shows the welcome: %q", window.tt.Texts())
		}
	}
}

// The words Using ChatGPT plan stand by the model selector while the model
// picked is the plan's, and leave with it.
func TestThePlanIsNamedByTheSelector(t *testing.T) {
	d := unconnectedDaemon()
	d.connect("anthropic", "model-k")
	key := d.catalog.Models[0]
	d.connect(contract.ProviderChatGPT, "plan-model")
	d.catalog.Models = append(d.catalog.Models, key)
	r := newSignInRig(t, d)
	if !r.shows(lineOnPlan) {
		t.Errorf("on the plan's model the window shows %q", r.tt.Texts())
	}
	r.app.pickedModel.Set(key.ID)
	r.tt.Frame()
	if r.shows(lineOnPlan) {
		t.Errorf("on a key's model the window shows %q", r.tt.Texts())
	}
}

// The window asks how a sign-in stands only while it waits and the page
// shows: not with the page closed, again once it is back, and not after the
// sign-in ended or the window closed.
func TestTheSignInIsAskedAboutWhileThePageWaits(t *testing.T) {
	d := unconnectedDaemon()
	r := newSignInRig(t, d)
	r.waitForBrowser("Sign in")
	still := func(why string) {
		t.Helper()
		before := d.asks()
		for range 5 {
			r.tt.Advance(signInPoll)
		}
		if _, timed := r.tt.NextTimer(); timed || d.asks() != before {
			t.Errorf("%s the window still asks (%d, then %d)", why, before, d.asks())
		}
	}
	more := func() {
		t.Helper()
		want := d.asks() + 2
		r.until("two more questions", func() bool { r.tt.Advance(signInPoll); return d.asks() >= want })
	}
	more()
	r.until("the last answer", func() bool { _, timed := r.tt.NextTimer(); return timed })
	r.app.settingsPage.Set(pageAppearance)
	r.tt.Frame()
	if _, timed := r.tt.NextTimer(); timed {
		t.Error("on another page a question is still due")
	}
	still("on another page")
	r.app.settingsPage.Set(pageModels)
	r.tt.Frame()
	more()
	d.end(contract.SignInConnected, "")
	r.untilShows(lineWelcome)
	still("after the sign-in")
	r.until("the plan's models load", func() bool { return r.shows("plan-model") })
	r.waitForBrowser(signInAgain)
	r.app.Close()
	still("after the window closed")
}

// A key saved at a first start leads on to a conversation whose composer
// takes the keyboard.
func TestAKeySavedAtAFirstStartLeadsOn(t *testing.T) {
	r := newSignInRig(t, unconnectedDaemon())
	r.click("Add key", func() bool { return r.app.models.keyOpen.Peek() == "anthropic" })
	r.tt.Type("sk-made-up-42")
	r.click("Add", func() bool { return r.app.catalog.Peek().KeySet })
	r.until("the models load", func() bool { return r.shows("model-k") })
	if !r.shows(lineConnected) {
		t.Errorf("with the key saved the page shows %q", r.tt.Texts())
	}
	r.click("Start a conversation", func() bool { return !r.app.settingsShown.Peek() })
	if !r.typing() || r.shows(lineNoModel) {
		t.Errorf("the composer has the focus: %v; the window shows %q", r.typing(), r.tt.Texts())
	}
}

// The pictures of a first start: the page it opens on, the composer behind
// it, a sign-in that waits, one that failed, the welcome, and the composer
// on the plan.
func TestSnapshotFirstStart(t *testing.T) {
	shot := func(name string, connected bool, set func(a *App)) {
		d := unconnectedDaemon()
		if connected {
			d.connect(contract.ProviderChatGPT, "gpt-plan")
			d.catalog.Models[0].Name = "GPT"
		}
		a := sampleApp()
		a.sessions.Set(nil)
		a.catalog.Set(d.catalog)
		a.loaded.Set(true)
		a.openModels()
		if connected {
			a.models.hold(contract.ProviderChatGPT, contract.ProviderModels{Provider: a.chatGPT(), Models: d.models[contract.ProviderChatGPT], DefaultModel: d.catalog.DefaultModel})
			a.models.signIn.connecting.Set(true)
		}
		set(a)
		snap(t, "first-"+name, snapWidth, snapHeight, a.View)
	}
	v := func(a *App) *signInView { return &a.models.signIn }
	shot("start", false, func(*App) {})
	shot("composer", false, func(a *App) { a.settingsShown.Set(false) })
	shot("waiting", false, func(a *App) { v(a).state.Set(contract.SignInPending) })
	shot("failed", false, func(a *App) { a.signInFailed(withReason(signInFailed, declined)) })
	shot("welcome", true, func(a *App) {
		v(a).first.Set(true)
		v(a).state.Set(contract.SignInConnected)
	})
	shot("plan", true, func(a *App) { a.settingsShown.Set(false) })
}

// A failed sign-in says "sign-in" once: a reason that names it stands alone,
// and any other follows "The sign-in failed".
func TestAFailedSignInSaysSignInOnce(t *testing.T) {
	for in, want := range map[string]string{
		withReason(signInFailed, declined):        "The ChatGPT sign-in was declined",
		withReason(signInFailed, "access_denied"): "The sign-in failed: access_denied",
		"Your browser could not be opened.":       "Your browser could not be opened.",
		signInFailed:                              signInFailed,
	} {
		if got := saidOnce(in); got != want {
			t.Errorf("saidOnce(%q) = %q, want %q", in, got, want)
		}
	}
}
