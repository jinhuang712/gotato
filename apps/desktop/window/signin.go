package window

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// The words of a first start and of the sign-in with ChatGPT.
const (
	lineNoModel = "No API key or ChatGPT plan yet. Connect one under Settings → Models."
	lineWaiting = "Waiting for your browser. Finish the sign-in there."
	lineOnPlan  = "Using ChatGPT plan"

	signInFailed = "The sign-in failed"
)

// signInPoll is how long the Models page waits before it asks again how a
// sign-in stands.
const signInPoll = time.Second

// signInStarting is the state of a sign-in the Daemon has not answered yet.
const signInStarting = "starting"

// signInView is the sign-in with ChatGPT as the Models page shows it.
type signInView struct {
	// state is signInStarting or one of the contract's states, and "" when
	// there is no sign-in to show. failed says why one failed.
	state  *ui.Signal[string]
	failed *ui.Signal[string]
	// asked counts the answers that said the sign-in still waits: each one
	// sets the next question.
	asked *ui.Signal[int]
	// attempt numbers the sign-ins, so that the answer of an older one is
	// dropped.
	attempt int
}

// newSignInView returns a signInView with no sign-in.
func newSignInView() signInView {
	return signInView{
		state: ui.NewSignal(""), failed: ui.NewSignal(""), asked: ui.NewSignal(0),
	}
}

// waiting reports whether the sign-in has not ended.
func (v *signInView) waiting() bool {
	state := v.state.Get()
	return state == signInStarting || state == contract.SignInPending
}

// leave forgets how a sign-in ended as the page closes. One that waits for
// the browser is kept, and asked about again when the page opens.
func (v *signInView) leave() {
	if !v.waiting() {
		v.state.Set("")
	}
}

// unconnected reports whether the catalog arrived and no provider is
// connected. A binding that calls it follows the catalog.
func (m *modelsView) unconnected() bool { return m.a.loaded.Get() && !m.a.catalog.Get().KeySet }

// openModels shows the Models page of Settings.
func (a *App) openModels() {
	a.settingsPage.Set(pageModels)
	a.settingsShown.Set(true)
}

// connectLine builds the line over the composer that leads to the Models
// page while the Daemon answers and no provider is connected.
func (m *modelsView) connectLine() {
	a := m.a
	ui.Show(func() bool { return m.unconnected() && a.link.Get() == linkUp }, func() {
		ui.ButtonBase().Key("connect").OnClick(a.openModels).
			Style(s.Padding(noticePadY, blockPad), s.Radius(radiusBlock), s.TextColor(a.look.text2), s.Background(a.look.fill), s.Hover(s.Background(a.look.fill2))).
			Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose), s.Align(s.Start)).Children(func() {
					ui.Icon(iconKey).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start))
					ui.Text(lineNoModel).Style(s.FontSize(sizeCaption), s.Grow(1), s.MinWidth(0))
				})
			})
	})
}

// onPlan reports whether the model of the next Run is one of the person's
// ChatGPT plan, and the plan is connected.
func (m *modelsView) onPlan() bool {
	return providerIn(m.a.picker.model()) == contract.ProviderChatGPT && m.chatGPT().Connected
}

// chatGPT is the catalog's entry of the ChatGPT plan. A binding that calls
// it follows the catalog.
func (m *modelsView) chatGPT() contract.ProviderInfo {
	providers := m.a.catalog.Get().Providers
	i := slices.IndexFunc(providers, func(p contract.ProviderInfo) bool { return p.ID == contract.ProviderChatGPT })
	if i < 0 {
		return contract.ProviderInfo{ID: contract.ProviderChatGPT}
	}
	return providers[i]
}

// planLabel builds the words by the model selector while the model is one
// of the person's ChatGPT plan.
func (m *modelsView) planLabel() {
	ui.Show(m.onPlan, func() { m.a.label(lineOnPlan).Style(s.MinWidth(0), s.Padding(0, gapTight, 0, 0), footerSlide) })
}

// startSignIn starts a sign-in with ChatGPT.
func (m *modelsView) startSignIn() {
	a := m.a
	if a.daemon.Backend == nil {
		return
	}
	v := &m.signIn
	v.attempt++
	attempt := v.attempt
	v.state.Set(signInStarting)
	window := ui.Current()
	ask(a.daemon, func(ctx context.Context) (contract.SignIn, error) {
		return a.daemon.SignIn(ctx, contract.ProviderChatGPT)
	}, func(started contract.SignIn, err error) {
		switch {
		case attempt != v.attempt:
		case err != nil:
			m.signInFailed(problemOf(signInFailed, err))
		default:
			v.state.Set(contract.SignInPending)
			m.openSignIn(window, started.URL)
		}
	})
}

// openSignIn opens the address of the sign-in in the person's browser.
func (m *modelsView) openSignIn(window *ui.Context, url string) {
	attempt := m.signIn.attempt
	window.OpenURLThen(url, func(err error) {
		if err != nil && attempt == m.signIn.attempt {
			m.signInFailed("Your browser could not be opened.")
		}
	})
}

// signInFailed shows a sign-in that failed, with why.
func (m *modelsView) signInFailed(why string) {
	m.signIn.failed.Set(saidOnce(why))
	m.signIn.state.Set(contract.SignInFailed)
}

// saidOnce is a failed sign-in's text with "sign-in" in it once: a reason that
// names the sign-in already stands alone, with a capital.
func saidOnce(text string) string {
	reason, ok := strings.CutPrefix(text, signInFailed+": ")
	if !ok || !strings.Contains(reason, "sign-in") {
		return text
	}
	return capitalized(reason)
}

// followSignIn asks the Daemon how a sign-in stands, signInPoll after it
// started and after each answer, while it waits for the browser and the
// page shows, and forgets how one ended as the page closes. The plan's row
// says how it stands; nothing over the providers says it again.
func (m *modelsView) followSignIn() {
	v := &m.signIn
	ui.OnCleanup(v.leave)
	ui.Effect(func() {
		v.asked.Get()
		if v.state.Get() == contract.SignInPending {
			ui.OnCleanup(ui.Current().After(signInPoll, m.askSignIn))
		}
	})
}

// askSignIn asks the Daemon once how the sign-in stands.
func (m *modelsView) askSignIn() {
	a := m.a
	// [LIVENESS] a window that closed does not go on asking a Daemon its calls no longer reach.
	if a.daemon.ctx.Err() != nil {
		return
	}
	attempt := m.signIn.attempt
	ask(a.daemon, func(ctx context.Context) (contract.SignIn, error) {
		return a.daemon.SignInState(ctx, contract.ProviderChatGPT)
	}, func(now contract.SignIn, err error) {
		if attempt == m.signIn.attempt {
			m.signInAnswered(now, err)
		}
	})
}

// signInAnswered takes the Daemon's answer about the sign-in.
func (m *modelsView) signInAnswered(now contract.SignIn, err error) {
	v := &m.signIn
	var refused *client.Error
	switch {
	case errors.As(err, &refused):
		m.signInFailed(problemOf(signInFailed, err))
	case err != nil || now.State == contract.SignInPending:
		// A Daemon that does not answer is asked again, as one that waits is.
		v.asked.Set(v.asked.Peek() + 1)
	case now.State == contract.SignInConnected:
		v.state.Set(contract.SignInConnected)
		m.planConnected()
	default:
		m.signInFailed(withReason(signInFailed, now.Message))
	}
}

// planConnected lists the plan with the connected providers once the
// sign-in connected it, and reads the catalog again, whose change brings
// its models.
func (m *modelsView) planConnected() {
	plan := ui.Untrack(m.chatGPT)
	plan.Connected = true
	m.a.catalog.Update(func(c contract.Catalog) contract.Catalog {
		c.Providers = withProvider(c.Providers, plan)
		return c
	})
	m.hold(contract.ProviderChatGPT, contract.ProviderModels{})
	m.a.reload()
}
