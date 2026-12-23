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
	// there is no sign-in to show. failed is why one failed.
	state  *ui.Signal[string]
	failed *ui.Signal[signInFailure]
	// asked counts the answers that said the sign-in still waits: each one
	// sets the next question.
	asked *ui.Signal[int]
	// last is the last sign-in, which the next one ends, and attempt the
	// Daemon for the questions about it.
	last    asking
	attempt *daemon
}

// signInFailure is why a sign-in failed.
type signInFailure struct {
	// noBrowser says the person's browser could not be opened.
	noBrowser bool
	// reason is the Daemon's own, and "" when it gave none.
	reason string
}

// words says the failure with "sign-in" in it once: a reason that names the
// sign-in already stands alone, with a capital.
func (f signInFailure) words() string {
	if f.noBrowser {
		return "Your browser could not be opened."
	}
	if heart := heartOf(f.reason); strings.Contains(heart, "sign-in") {
		return sentence(capitalized(heart))
	}
	return withReason(signInFailed, f.reason)
}

// newSignInView returns a signInView with no sign-in.
func newSignInView() signInView {
	return signInView{
		state: ui.NewSignal(""), failed: ui.NewSignal(signInFailure{}), asked: ui.NewSignal(0),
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
func (m *modelsView) unconnected() bool { return m.a.catalog.heard() && !m.a.catalog.Get().KeySet }

// connectLine builds the line over the composer that leads to the Models
// page while the Daemon answers and no provider is connected.
func (m *modelsView) connectLine() {
	a := m.a
	ui.Show(func() bool { return m.unconnected() && a.link.Get() == linkUp }, func() {
		ui.ButtonBase().Key("connect").OnClick(func() { a.openSettings(pageModels) }).
			Style(s.Padding(noticePadY, blockPad), s.Radius(radiusBlock), s.TextColor(a.look.text2), s.Background(a.look.fill), s.Hover(s.Background(a.look.fill2))).
			Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose), s.Align(s.Start)).Children(func() {
					ui.Icon(iconKey).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start))
					ui.Text(lineNoModel).Style(s.FontSize(sizeCaption), s.Grow(1), s.MinWidth(0))
				})
			})
	})
}

// planLabel builds the words by the model selector while the model is one
// of the person's ChatGPT plan.
func (m *modelsView) planLabel() {
	ui.Show(m.a.picker.onPlan, func() { m.a.label(lineOnPlan).Style(s.MinWidth(0), s.Padding(0, gapTight, 0, 0), footerSlide) })
}

// startSignIn starts a sign-in with ChatGPT.
func (m *modelsView) startSignIn() {
	a := m.a
	v := &m.signIn
	v.state.Set(signInStarting)
	window := ui.Current()
	v.attempt = v.last.next(a.daemon)
	ask(v.attempt, func(daemon Backend, ctx context.Context) (contract.SignIn, error) {
		return daemon.SignIn(ctx, contract.ProviderChatGPT)
	}, func(started contract.SignIn, err error) {
		if err != nil {
			m.signInFailed(signInFailure{reason: daemonReason(err)})
			return
		}
		v.state.Set(contract.SignInPending)
		m.openSignIn(window, started.URL)
	})
}

// openSignIn opens the address of the sign-in in the person's browser.
func (m *modelsView) openSignIn(window *ui.Context, url string) {
	attempt := m.signIn.attempt
	window.OpenURLThen(url, func(err error) {
		if err != nil && attempt.ctx.Err() == nil {
			m.signInFailed(signInFailure{noBrowser: true})
		}
	})
}

// signInFailed shows a sign-in that failed, with why.
func (m *modelsView) signInFailed(why signInFailure) {
	m.signIn.failed.Set(why)
	m.signIn.state.Set(contract.SignInFailed)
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
	fetch(m.signIn.attempt, func(daemon Backend, ctx context.Context) (contract.SignIn, error) {
		return daemon.SignInState(ctx, contract.ProviderChatGPT)
	}, m.signInAnswered)
}

// signInAnswered takes the Daemon's answer about the sign-in.
func (m *modelsView) signInAnswered(now contract.SignIn, err error) {
	v := &m.signIn
	_, refused := errors.AsType[*client.Error](err)
	switch {
	case refused:
		m.signInFailed(signInFailure{reason: daemonReason(err)})
	case err != nil || now.State == contract.SignInPending:
		// A Daemon that does not answer is asked again, as one that waits is.
		bump(v.asked)
	case now.State == contract.SignInConnected:
		v.state.Set(contract.SignInConnected)
		m.planConnected()
	default:
		m.signInFailed(signInFailure{reason: now.Message})
	}
}

// planConnected lists the plan with the connected providers once the
// sign-in connected it, and reads the catalog again, whose change brings
// its models.
func (m *modelsView) planConnected() {
	plan := ui.Untrack(m.a.catalog.chatGPT)
	plan.Connected = true
	m.a.catalog.learn(func(c contract.Catalog) contract.Catalog {
		c.Providers = withProvider(c.Providers, plan)
		return c
	})
	m.a.catalog.reload()
}

// withProvider is providers with info in place of the provider of its ID,
// or added after them.
func withProvider(providers []contract.ProviderInfo, info contract.ProviderInfo) []contract.ProviderInfo {
	out := slices.Clone(providers)
	for i := range out {
		if out[i].ID == info.ID {
			out[i] = info
			return out
		}
	}
	return append(out, info)
}
