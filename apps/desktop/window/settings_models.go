package window

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/client"
	"github.com/jinhuang712/gotato/apps/desktop/contract"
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
// last call that failed.
type modelsView struct {
	// selected is the provider open, and adding says Add a provider is
	// open in its place.
	selected string
	adding   bool
	// detail is the open provider's models, and loading the provider whose
	// models are being asked for.
	detail  contract.ProviderModels
	loading string
	// keyOpen says the key field shows, and keyDraft holds what is typed.
	keyOpen  bool
	keyDraft string
	// search narrows the models, and list shows them.
	search string
	list   ui.ListState
	// find narrows the catalog's providers to add, and found shows them.
	find  string
	found ui.ListState
	own   ownProvider
	// problem is what the last call of the page could not do.
	problem string
}

// forget lets the open provider's models and their rows go while the page
// does not show: the provider stays chosen, and its models are asked for
// again as the page opens.
func (m *modelsView) forget() {
	if len(m.detail.Models) == 0 {
		return
	}
	m.detail, m.list = contract.ProviderModels{}, ui.ListState{}
}

// keyFile is the file the providers' keys are set in.
func (a *App) keyFile() string { return filepath.Join(a.globalDir(), contract.KeyFile) }

// modelsFile is the file the default and the models offered are set in.
func (a *App) modelsFile() string { return filepath.Join(a.globalDir(), contract.ModelsFile) }

// modelsPage builds the Models page: the person's providers on the left,
// the open one's key and models on the right, and the files under them.
func (a *App) modelsPage(c *ui.Context) {
	a.settleSelection()
	ui.Row(c.Key("models")).Grow(1).MinHeight(0).Gap(providerGap).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Width(providerColumn).Shrink(0).Gap(1).Children(func() { a.providerList(c) })
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			if a.models.adding {
				a.addProviderView(c)
				return
			}
			a.providerView(c)
		})
	})
	a.modelsFoot(c)
}

// listedProviders are the providers on the left: the connected ones, then
// those the person added with no key.
func (a *App) listedProviders() []contract.ProviderInfo {
	var connected, added []contract.ProviderInfo
	for _, p := range a.catalog.Providers {
		switch {
		case p.Connected:
			connected = append(connected, p)
		case p.Added:
			added = append(added, p)
		}
	}
	return append(connected, added...)
}

// settleSelection opens the first provider when none is, or Add a provider
// when the person has none, and asks for the open provider's models.
func (a *App) settleSelection() {
	m := &a.models
	if m.adding {
		return
	}
	listed := a.listedProviders()
	if !a.lists(m.selected) {
		if len(listed) == 0 {
			m.adding = a.loaded
			return
		}
		m.selected = listed[0].ID
	}
	if m.detail.Provider.ID != m.selected && m.loading != m.selected {
		a.loadProvider(m.selected)
	}
}

// lists reports whether the left column lists the provider of id.
func (a *App) lists(id string) bool {
	for _, p := range a.listedProviders() {
		if p.ID == id {
			return true
		}
	}
	return false
}

// providerList builds the left column: one row per provider, then Add a
// provider.
func (a *App) providerList(c *ui.Context) {
	for _, p := range a.listedProviders() {
		a.providerRow(c, p)
	}
	add := a.navRow(c, "add-provider")
	if a.models.adding {
		a.current(add)
	} else {
		add.TextColor(a.look.muted)
	}
	add.Children(func() { ui.Text(c, "Add a provider").SingleLine().FillWidth() })
	if add.Clicked() {
		a.models.adding, a.models.problem = true, ""
	}
}

// providerRow builds one provider of the left column, with a mark when it
// is connected.
func (a *App) providerRow(c *ui.Context, p contract.ProviderInfo) {
	row := a.navRow(c, "provider-"+p.ID)
	if !a.models.adding && p.ID == a.models.selected {
		a.current(row)
	}
	row.Children(func() {
		ui.Text(c, p.Name).SingleLine().Grow(1).MinWidth(0)
		if p.Connected {
			ui.Box(c).Size(markSize, markSize).Shrink(0).Radius(markSize / 2).Background(a.look.text2)
		}
	})
	if row.Clicked() {
		a.selectProvider(p.ID)
	}
}

// navRow builds a row of the left column, filled under the pointer.
func (a *App) navRow(c *ui.Context, key string) ui.Element {
	row := ui.ButtonBase(c.Key(key)).Height(rowHeight).PaddingX(rowPad).Radius(radiusControl).FontSize(sizeUI).
		TextColor(a.look.text2).Gap(gapLoose)
	if row.Hovered() {
		row.Background(a.look.fill)
	}
	return row
}

// current gives the row that is open its ground.
func (a *App) current(row ui.Element) {
	row.Background(a.look.fill2).TextColor(a.look.text)
}

// selectProvider opens a provider and forgets what was typed for another.
func (a *App) selectProvider(id string) {
	m := &a.models
	if !m.adding && m.selected == id {
		return
	}
	*m = modelsView{selected: id, detail: m.detail}
	a.loadProvider(id)
}

// loadProvider asks the Daemon for a provider's models.
func (a *App) loadProvider(id string) {
	if a.cfg.Backend == nil {
		return
	}
	a.models.loading = id
	go func() {
		detail, err := a.cfg.Backend.Provider(a.ctx, id)
		a.cfg.Post(func() {
			if a.models.loading == id {
				a.models.loading = ""
			}
			if err != nil {
				a.models.problem = problemOf("The provider could not be read", err)
				return
			}
			if id == a.models.selected {
				a.models.detail = detail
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
	a.models.problem = ""
	go func() {
		err := do(a.ctx)
		a.cfg.Post(func() {
			if err != nil {
				a.models.problem = problemOf(failed, err)
				return
			}
			a.reload()
			if !a.models.adding {
				a.loadProvider(a.models.selected)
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
	reason := e.Message
	if i := strings.LastIndex(reason, ": "); i >= 0 {
		reason = reason[i+2:]
	}
	return failed + ": " + reason
}

// field builds a text field of the page: filled, with no border.
func (a *App) field(c *ui.Context, key string, value *string, placeholder string) ui.Element {
	return ui.TextInputBase(c.Key(key), value).FontSize(sizeUI).Height(fieldHeight).PaddingX(padControl + 2).
		Radius(radiusControl).Background(a.look.fill).PlaceholderColor(a.look.muted).Placeholder(placeholder).MinWidth(0)
}

// modelsFoot builds the actions under the page, and what failed last.
func (a *App) modelsFoot(c *ui.Context) {
	ui.Column(c.Key("models-foot")).Shrink(0).Gap(gapTight).Padding(gapLoose*2, 0, 0, 0).Children(func() {
		ui.Row(c).Gap(gapTight).Margin(0, 0, 0, -padControl).Children(func() {
			for _, act := range append(append(a.openAction("Open models.json", a.modelsFile()),
				a.openAction("Open the key file", a.keyFile())...), rowAction{"Refresh the catalog", a.refreshCatalog}) {
				if a.textButton(c, "foot/"+act.label, act.label, nil, nil).Clicked() {
					act.do()
				}
			}
		})
		if a.models.problem != "" {
			ui.Text(c, a.models.problem).FontSize(sizeCaption).TextColor(a.look.bad).MaxLines(2)
		}
	})
}

// refreshCatalog fetches the catalog again on the Daemon.
func (a *App) refreshCatalog() {
	workspace := a.workspace
	a.change("The catalog could not be refreshed", func(ctx context.Context) error {
		_, err := a.cfg.Backend.RefreshCatalog(ctx, workspace)
		return err
	})
}
