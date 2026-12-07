package window

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the Models page, in points.
const (
	// providerColumn is the width of the list of providers, and
	// providerGap the room between it and the provider's facts.
	providerColumn = 150
	providerGap    = 18
	// markSize is the size of the mark of a connected provider.
	markSize = 5
	// modelRowHeight is the height of one row of the models.
	modelRowHeight = 40
	// fieldHeight is the height of a text field of the page.
	fieldHeight = 32
)

// modelsView is the state of the Models page: which provider is open and
// what the Daemon said of it, the key being typed, the searches, and the
// last call that failed. What the page shows of it is held in signals.
type modelsView struct {
	// selected is the provider open, and adding says Add a provider is
	// open in its place.
	selected *ui.Signal[string]
	adding   *ui.Signal[bool]
	// detail is the open provider's models, and loading the provider whose
	// models are being asked for.
	detail  *ui.Signal[contract.ProviderModels]
	loading string
	// keyOpen says the key field shows, and keyDraft holds what is typed.
	keyOpen  *ui.Signal[bool]
	keyDraft *ui.Signal[string]
	// search narrows the models, and list shows them once the page made it.
	search *ui.Signal[string]
	list   *ui.ListElement[contract.ShownModel, string]
	// find narrows the catalog's providers to add.
	find *ui.Signal[string]
	own  ownProvider
	// signIn is the sign-in with ChatGPT.
	signIn signInView
	// problem is what the last call of the page could not do.
	problem *ui.Signal[string]
}

// newModelsView returns the state of a Models page with no provider open.
func newModelsView() modelsView {
	return modelsView{
		selected: ui.NewSignal(""), adding: ui.NewSignal(false),
		detail:  ui.NewSignalFunc(contract.ProviderModels{}, nil),
		keyOpen: ui.NewSignal(false), keyDraft: ui.NewSignal(""),
		search: ui.NewSignal(""), find: ui.NewSignal(""),
		own:     newOwnProvider(),
		signIn:  newSignInView(),
		problem: ui.NewSignal(""),
	}
}

// reset opens the provider of id and forgets what was typed for another,
// the searches and the last problem. The models shown stay until those of
// id arrive.
func (m *modelsView) reset(id string) {
	m.selected.Set(id)
	m.adding.Set(false)
	m.loading = ""
	m.keyOpen.Set(false)
	m.keyDraft.Set("")
	m.search.Set("")
	m.find.Set("")
	m.own.clear()
	m.problem.Set("")
}

// forget lets the open provider's models and their rows go while the page
// does not show: the provider stays chosen, and its models are asked for
// again as the page opens.
func (m *modelsView) forget() {
	if len(m.detail.Peek().Models) == 0 {
		return
	}
	m.detail.Set(contract.ProviderModels{})
}

// keyFile is the file the providers' keys are set in. A binding that calls
// it follows the Daemon's status.
func (a *App) keyFile() string { return filepath.Join(a.globalDir(), contract.KeyFile) }

// modelsFile is the file the default and the models offered are set in. A
// binding that calls it follows the Daemon's status.
func (a *App) modelsFile() string { return filepath.Join(a.globalDir(), contract.ModelsFile) }

// modelsPage builds the Models page: how to connect while nothing is, the
// person's providers on the left, the open one's key and models on the
// right, and the files under them.
func (a *App) modelsPage() {
	a.settleSelection()
	a.connectRow()
	ui.Row().Key("models").Style(s.Grow(1), s.MinHeight(0), s.Gap(providerGap), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(s.Width(providerColumn), s.NoShrink(true), s.Gap(1)).Children(func() { a.providerList() })
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			ui.Show(a.models.adding, a.addProviderView, a.providerView)
		})
	})
	a.modelsFoot()
}

// listedProviders are the providers on the left: the connected ones, then
// those the person added with no key. A binding that calls it follows the
// catalog.
func (a *App) listedProviders() []contract.ProviderInfo {
	var connected, added []contract.ProviderInfo
	for _, p := range a.catalog.Get().Providers {
		switch {
		case p.Connected:
			connected = append(connected, p)
		case p.Added:
			added = append(added, p)
		}
	}
	return append(connected, added...)
}

// settling is what settleSelection follows: whether Add a provider is open,
// whether the catalog arrived, whether the Daemon answers, the first provider
// listed and whether the open one is listed, and which provider's models the
// page holds.
type settling struct {
	adding, loaded, up, listed bool
	first, selected, held      string
}

// settleSelection opens the first provider when none is, or Add a provider
// when the person has none, and asks for the open provider's models, each
// time what it follows changes while the page shows. Models that could not
// be read are asked for again once the Daemon answers again.
func (a *App) settleSelection() { ui.Watch(a.settlingNow, a.settle) }

// settlingNow reads what settleSelection follows.
func (a *App) settlingNow() settling {
	m := &a.models
	v := settling{adding: m.adding.Get(), loaded: a.loaded.Get(), up: a.link.Get() == linkUp, selected: m.selected.Get(), held: m.detail.Get().Provider.ID}
	listed := a.listedProviders()
	if len(listed) > 0 {
		v.first = listed[0].ID
	}
	v.listed = slices.ContainsFunc(listed, func(p contract.ProviderInfo) bool { return p.ID == v.selected })
	return v
}

// settle acts on what settleSelection follows: it opens Add a provider when
// the person has none, the first provider when the open one is not listed,
// and asks for the models of the open provider when the page holds another's.
func (a *App) settle(v, _ settling) {
	m := &a.models
	switch {
	case v.adding:
		return
	case !v.listed && v.first == "":
		m.adding.Set(v.loaded)
		return
	case !v.listed:
		v.selected = v.first
		m.selected.Set(v.first)
	}
	if v.held != v.selected && m.loading != v.selected {
		a.loadProvider(v.selected)
	}
}

// providerList builds the left column: one row per provider, then Add a
// provider.
func (a *App) providerList() {
	ui.For(a.listedProviders, func(p contract.ProviderInfo) string { return p.ID }, a.providerRow)
	add := a.navRow("add-provider", a.models.adding.Get, a.look.muted)
	add.Children(func() { ui.Text("Add a provider").Style(s.SingleLine(true), s.Width(s.Fill)) })
	add.OnClick(func() {
		a.models.adding.Set(true)
		a.models.problem.Set("")
	})
}

// providerRow builds one provider of the left column, with a mark when it
// is connected.
func (a *App) providerRow(p contract.ProviderInfo) {
	row := a.navRow("provider-"+p.ID, func() bool { return !a.models.adding.Get() && a.models.selected.Get() == p.ID }, a.look.text2)
	row.Children(func() {
		ui.Text(p.Name).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		if p.Connected {
			ui.Box().Style(s.Width(markSize), s.Height(markSize), s.NoShrink(true), s.Radius(markSize/2), s.Background(a.look.text2))
		}
	})
	row.OnClick(func() {
		a.selectProvider(p.ID)
	})
}

// navCurrent is the look of the row of a list of pages or providers that is
// open: a ground, and text in the color of text.
var navCurrent = s.Of(s.Background(colors.fill2), s.TextColor(colors.text))

// navRow builds a row of a list of pages or providers: in the look of
// navCurrent while current says it is open, else in idle text, filled under
// the pointer.
func (a *App) navRow(key string, current func() bool, idle s.Color) ui.Element {
	still := s.Of(s.TextColor(idle), s.Hover(s.Background(a.look.fill)))
	return ui.ButtonBase().Key(key).Style(s.Height(rowHeight), s.Padding(0, rowPad, 0, rowPad), s.Radius(radiusControl), s.FontSize(sizeUI), s.Gap(gapLoose),
		s.Dynamic(func() s.Attr {
			if current() {
				return navCurrent
			}
			return still
		}))
}

// selectProvider opens a provider and forgets what was typed for another.
func (a *App) selectProvider(id string) {
	m := &a.models
	if !m.adding.Peek() && m.selected.Peek() == id {
		return
	}
	m.reset(id)
	a.loadProvider(id)
}

// loadProvider asks the Daemon for a provider's models.
func (a *App) loadProvider(id string) {
	if a.cfg.Backend == nil {
		return
	}
	m := &a.models
	m.loading = id
	go func() {
		detail, err := a.cfg.Backend.Provider(a.ctx, id)
		a.cfg.Post(func() {
			if m.loading == id {
				m.loading = ""
			}
			if err != nil {
				m.problem.Set(problemOf("The provider could not be read", err))
				return
			}
			if id == m.selected.Peek() {
				m.detail.Set(detail)
				m.problem.Set("")
			}
		})
	}()
}

// change runs a change of the person's files on the Daemon, off the UI
// thread. When it is done the open provider and the catalog are read
// again; when it failed, the page says what could not be done.
func (a *App) change(failed string, do func(ctx context.Context) error) {
	if a.cfg.Backend == nil {
		return
	}
	m := &a.models
	m.problem.Set("")
	go func() {
		err := do(a.ctx)
		a.cfg.Post(func() {
			if err != nil {
				m.problem.Set(problemOf(failed, err))
				return
			}
			a.reload()
			if !m.adding.Peek() {
				a.loadProvider(m.selected.Peek())
			}
		})
	}()
}

// problemOf is a failure in the person's words: what could not be done,
// and the Daemon's reason when it gave one.
func problemOf(failed string, err error) string {
	var e *client.Error
	if !errors.As(err, &e) || e.Message == "" {
		return failed
	}
	return withReason(failed, e.Message)
}

// withReason is what could not be done with the last part of the Daemon's
// message, which is its reason.
func withReason(failed, reason string) string {
	if i := strings.LastIndex(reason, ": "); i >= 0 {
		reason = reason[i+2:]
	}
	return failed + ": " + reason
}

// field builds a text field of the page: filled, with no border.
func (a *App) field(key string, value *ui.Signal[string], placeholder string) *ui.TextInputElement {
	in := ui.TextInputBase(value).Placeholder(placeholder)
	in.Key(key).Style(s.FontSize(sizeUI), s.Height(fieldHeight), s.Padding(0, padControl+2, 0, padControl+2), s.Radius(radiusControl), s.Background(a.look.fill), s.PlaceholderColor(a.look.muted), s.MinWidth(0))
	return in
}

// modelsFoot builds the actions under the page, and what failed last.
func (a *App) modelsFoot() {
	ui.Column().Key("models-foot").Style(s.NoShrink(true), s.Gap(gapTight), s.Padding(gapLoose*2, 0, 0, 0)).Children(func() {
		ui.Row().Style(s.Gap(gapTight), s.Margin(0, 0, 0, -padControl)).Children(func() {
			ui.Dynamic(a.footActions)
		})
		ui.Show(func() bool { return a.models.problem.Get() != "" }, func() {
			ui.Text(a.models.problem).Style(s.FontSize(sizeCaption), s.TextColor(a.look.bad), s.MaxLines(2))
		})
	})
}

// footActions builds the actions under the page: open the files, and
// refresh the catalog. The files' paths follow the Daemon's status.
func (a *App) footActions() {
	for _, act := range append(append(a.openAction("Open models.json", a.modelsFile()),
		a.openAction("Open the key file", a.keyFile())...), rowAction{"Refresh the catalog", a.refreshCatalog}) {
		a.textButton("foot/"+act.label, act.label, nil, nil).OnClick(func() {
			act.do()
		})
	}
}

// refreshCatalog fetches the catalog again on the Daemon.
func (a *App) refreshCatalog() {
	workspace := a.workspace.Peek()
	a.change("The catalog could not be refreshed", func(ctx context.Context) error {
		_, err := a.cfg.Backend.RefreshCatalog(ctx, workspace)
		return err
	})
}
