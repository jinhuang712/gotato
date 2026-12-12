package window

import (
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
	lineNoModel   = "No API key or ChatGPT plan yet. Connect one under Settings → Models."
	lineWaiting   = "Waiting for your browser. Finish the sign-in there."
	lineWelcome   = "You are signed in. Models of your ChatGPT plan are ready to use."
	lineSignedIn  = "You are signed in with ChatGPT."
	lineConnected = "A model is connected."
	lineOnPlan    = "Using ChatGPT plan"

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
	// dropped, and first says the person never signed in before.
	attempt int
	first   *ui.Signal[bool]
	// connecting says the page was open while nothing was connected: once
	// something is, the page offers the way to a conversation.
	connecting *ui.Signal[bool]
}

// newSignInView returns a signInView with no sign-in.
func newSignInView() signInView {
	return signInView{
		state: ui.NewSignal(""), failed: ui.NewSignal(""), asked: ui.NewSignal(0),
		first: ui.NewSignal(false), connecting: ui.NewSignal(false),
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
	v.connecting.Set(false)
	if !v.waiting() {
		v.state.Set("")
	}
}

// unconnected reports whether the catalog arrived and no provider is
// connected. A binding that calls it follows the catalog.
func (a *App) unconnected() bool { return a.loaded.Get() && !a.catalog.Get().KeySet }

// openModels shows the Models page of Settings.
func (a *App) openModels() {
	a.settingsPage.Set(pageModels)
	a.settingsShown.Set(true)
}

// connectLine builds the line over the composer that leads to the Models
// page while the Daemon answers and no provider is connected.
func (a *App) connectLine() {
	ui.Show(func() bool { return a.unconnected() && a.link.Get() == linkUp }, func() {
		ui.ButtonBase().Key("connect").OnClick(a.openModels).
			Style(s.Padding(gapLoose, blockPad), s.Radius(radiusControl), s.TextColor(a.look.text2), s.Background(a.look.fill), s.Hover(s.Background(a.look.fill2))).
			Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose), s.Align(s.Start)).Children(func() {
					ui.Icon(iconKey).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start), s.Margin(noticeIconTop, 0, 0, 0))
					ui.Text(lineNoModel).Style(s.FontSize(sizeCaption), s.Grow(1), s.MinWidth(0))
				})
			})
	})
}

// onPlan reports whether the model of the next Run is one of the person's
// ChatGPT plan, and the plan is connected.
func (a *App) onPlan() bool {
	return providerIn(a.model()) == contract.ProviderChatGPT && a.chatGPT().Connected
}

// chatGPT is the catalog's entry of the ChatGPT plan. A binding that calls
// it follows the catalog.
func (a *App) chatGPT() contract.ProviderInfo {
	providers := a.catalog.Get().Providers
	i := slices.IndexFunc(providers, func(p contract.ProviderInfo) bool { return p.ID == contract.ProviderChatGPT })
	if i < 0 {
		return contract.ProviderInfo{ID: contract.ProviderChatGPT}
	}
	return providers[i]
}

// planLabel builds the words by the model selector while the model is one
// of the person's ChatGPT plan.
func (a *App) planLabel() {
	ui.Show(a.onPlan, func() { a.label(lineOnPlan).Style(s.MinWidth(0), s.Padding(0, gapTight, 0, 0), footerSlide) })
}

// connectRow builds the line over the providers once a sign-in connected the
// ChatGPT plan, or a provider connected while the page was open with none:
// what connected, and then the way to a conversation. How a sign-in stands
// before that is said in the ChatGPT plan's row.
func (a *App) connectRow() {
	v := &a.models.signIn
	a.followSignIn()
	ui.Watch(a.unconnected, func(none, _ bool) {
		if none {
			v.connecting.Set(true)
		}
	})
	ui.OnCleanup(v.leave)
	begins := func() bool { return v.connecting.Get() && a.catalog.Get().KeySet }
	ui.Show(func() bool { return v.state.Get() == contract.SignInConnected || begins() }, func() {
		ui.Row().Key("connect-row").Style(s.MinHeight(settingRowHeight), s.NoShrink(true), s.Gap(gapLoose), s.Padding(0, rowEnd, 0, rowStart), s.Margin(0, 0, gapLoose, 0)).Children(func() {
			ui.Text(a.connectWords).Style(s.FontSize(sizeUI), s.Grow(1), s.MinWidth(0), s.MaxLines(2), s.TextColor(a.look.text2))
			ui.Show(begins, func() {
				a.solid(a.textButton("begin", "Start a conversation", nil, nil)).Style(s.NoShrink(true)).OnClick(a.startNew)
			})
		})
	})
}

// connectWords is the line of the connectRow.
func (a *App) connectWords() string {
	v := &a.models.signIn
	switch {
	case v.state.Get() != contract.SignInConnected:
		return lineConnected
	case v.first.Get():
		return lineWelcome
	}
	return lineSignedIn
}

// signIn starts a sign-in with ChatGPT. The plan holds no models before the
// first sign-in and keeps them after it, which tells the first one.
func (a *App) signIn() {
	if a.cfg.Backend == nil {
		return
	}
	v := &a.models.signIn
	v.attempt++
	attempt := v.attempt
	v.state.Set(signInStarting)
	window := ui.Current()
	go func() {
		before, readErr := a.cfg.Backend.Provider(a.ctx, contract.ProviderChatGPT)
		started, err := a.cfg.Backend.SignIn(a.ctx, contract.ProviderChatGPT)
		a.cfg.Post(func() {
			switch {
			case attempt != v.attempt:
			case err != nil:
				a.signInFailed(problemOf(signInFailed, err))
			default:
				v.first.Set(readErr == nil && len(before.Models) == 0)
				v.state.Set(contract.SignInPending)
				a.openSignIn(window, started.URL)
			}
		})
	}()
}

// openSignIn opens the address of the sign-in in the person's browser.
func (a *App) openSignIn(window *ui.Context, url string) {
	attempt := a.models.signIn.attempt
	window.OpenURLThen(url, func(err error) {
		if err != nil && attempt == a.models.signIn.attempt {
			a.signInFailed("Your browser could not be opened.")
		}
	})
}

// signInFailed shows a sign-in that failed, with why.
func (a *App) signInFailed(why string) {
	a.models.signIn.failed.Set(saidOnce(why))
	a.models.signIn.state.Set(contract.SignInFailed)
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
// page shows.
func (a *App) followSignIn() {
	v := &a.models.signIn
	ui.Effect(func() {
		v.asked.Get()
		if v.state.Get() == contract.SignInPending {
			ui.OnCleanup(ui.Current().After(signInPoll, a.askSignIn))
		}
	})
}

// askSignIn asks the Daemon once how the sign-in stands.
func (a *App) askSignIn() {
	// [LIVENESS] a window that closed does not go on asking a Daemon its calls no longer reach.
	if a.ctx.Err() != nil {
		return
	}
	attempt := a.models.signIn.attempt
	go func() {
		now, err := a.cfg.Backend.SignInState(a.ctx, contract.ProviderChatGPT)
		a.cfg.Post(func() {
			if attempt == a.models.signIn.attempt {
				a.signInAnswered(now, err)
			}
		})
	}()
}

// signInAnswered takes the Daemon's answer about the sign-in.
func (a *App) signInAnswered(now contract.SignIn, err error) {
	v := &a.models.signIn
	var refused *client.Error
	switch {
	case errors.As(err, &refused):
		a.signInFailed(problemOf(signInFailed, err))
	case err != nil || now.State == contract.SignInPending:
		// A Daemon that does not answer is asked again, as one that waits is.
		v.asked.Set(v.asked.Peek() + 1)
	case now.State == contract.SignInConnected:
		v.state.Set(contract.SignInConnected)
		a.planConnected()
	default:
		a.signInFailed(withReason(signInFailed, now.Message))
	}
}

// planConnected lists the plan with the connected providers once the
// sign-in connected it, and reads the catalog again, whose change brings
// its models.
func (a *App) planConnected() {
	plan := ui.Untrack(a.chatGPT)
	plan.Connected = true
	a.catalog.Update(func(c contract.Catalog) contract.Catalog {
		c.Providers = withProvider(c.Providers, plan)
		return c
	})
	a.models.hold(contract.ProviderChatGPT, contract.ProviderModels{})
	a.reload()
}
