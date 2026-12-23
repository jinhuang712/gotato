package window

import (
	"context"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the providers' rows, in points.
const (
	// providerRowHeight is the least height of a provider's row, providerPad
	// the room over and under what it holds, and providerMarkSize the size of
	// its mark.
	providerRowHeight = 48
	providerPad       = 6
	providerMarkSize  = 28
	// noteIcon is the size of the icon before a note that says what went
	// wrong, and noteGap the room after it.
	noteIcon = 12
	noteGap  = 4
	// askRowHeight is the height of the rows that end the providers.
	askRowHeight = 40
	// foundMost is how many of the catalog's providers a search shows at most.
	foundMost = 8
)

// popularIDs are the providers the page offers while they are not
// connected, in order: a plan to sign in to, the makers of the models most
// used, and a provider of many makers' models behind one key. One the
// catalog lacks is left out.
var popularIDs = []string{contract.ProviderChatGPT, "anthropic", "openai", "google", "openrouter"}

// providerNotes are the words beside the name of a provider to connect.
var providerNotes = map[string]string{
	contract.ProviderChatGPT: "No API key needed",
	"openrouter":             "Every model with one key",
}

// modelsDraft is what Ask the agent writes in a new conversation's composer,
// naming the models file and keeping API keys in Settings or the key file.
func modelsDraft(file string) string {
	return "Help me connect a provider or model in " + file + " (I will enter any API key in Settings or the key file, not here): "
}

// providerID is the key of a provider's row.
func providerID(p contract.ProviderInfo) string { return p.ID }

// providersPart builds the providers: those connected or named in the models
// file, then the popular ones to connect, a search of the catalog, and the
// way to ask the Agent for the rest.
func (m *modelsView) providersPart() {
	a := m.a
	ui.Column().Key("providers").Style(s.Gap(partHeadGap)).Children(func() {
		a.partHeadRow(iconKey, "Providers", func() {})
		ui.Show(func() bool { return len(m.listedProviders()) > 0 }, func() {
			a.plainBlock("listed", func() { ui.For(m.listedProviders, providerID, m.providerRow) })
		})
		ui.Show(func() bool { return len(m.popularProviders()) > 0 }, func() { a.partLabel("Popular") })
		a.plainBlock("to-connect", func() {
			ui.For(m.popularProviders, providerID, m.providerRow)
			m.findRow()
			a.askButton("ask", iconCompose, "Something else? Ask the agent", m.askTheAgent)
		})
	})
}

// popularProviders are the providers of popularIDs that the catalog has and
// the person has neither connected nor named. A binding that calls it
// follows the catalog.
func (m *modelsView) popularProviders() []contract.ProviderInfo {
	providers := m.a.catalog.Get().Providers
	var out []contract.ProviderInfo
	for _, id := range popularIDs {
		i := slices.IndexFunc(providers, func(p contract.ProviderInfo) bool { return p.ID == id })
		if i >= 0 && !providers[i].Connected && !providers[i].Added {
			out = append(out, providers[i])
		}
	}
	return out
}

// foundProviders are the catalog's providers, at most foundMost, that the
// page lists nowhere else and whose name or ID holds the search; none while
// nothing is typed. A binding that calls it follows the catalog and the
// search.
func (m *modelsView) foundProviders() []contract.ProviderInfo {
	query := strings.ToLower(strings.TrimSpace(m.find.Get()))
	if query == "" {
		return nil
	}
	var out []contract.ProviderInfo
	for _, p := range m.a.catalog.Get().Providers {
		if p.Connected || p.Added || slices.Contains(popularIDs, p.ID) {
			continue
		}
		if strings.Contains(strings.ToLower(p.Name+" "+p.ID), query) {
			out = append(out, p)
		}
		if len(out) == foundMost {
			break
		}
	}
	return out
}

// providerRow builds one provider: its mark, its name and a note, and at its
// end its menu once connected, else what connects it. Its key field opens
// under it.
func (m *modelsView) providerRow(p contract.ProviderInfo) {
	ui.Column().Key("provider-" + p.ID).Children(func() {
		ui.Row().Style(s.MinHeight(providerRowHeight), s.Padding(providerPad, rowEnd, providerPad, rowStart), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
			m.a.providerMark(p.ID, p.Name, providerMarkSize)
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
				ui.Text(p.Name).Style(s.FontSize(sizeUI), s.SingleLine(true), s.NoShrink(true))
				m.providerNote(p)
			})
			ui.Show(func() bool { return m.keyOpen.Get() != p.ID }, func() { m.providerEnd(p) })
		})
		ui.Show(func() bool { return m.keyOpen.Get() == p.ID }, func() { m.keyField(p) })
	})
}

// providerNote builds the words beside a provider's name, in red with an
// icon before them when they say what went wrong.
func (m *modelsView) providerNote(p contract.ProviderInfo) {
	a := m.a
	words := func() string { w, _ := m.noteOf(p); return w }
	bad := func() bool { _, b := m.noteOf(p); return b }
	ui.Row().Style(s.Gap(noteGap), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		ui.Show(bad, func() {
			ui.Icon(iconAlert).Style(s.Width(noteIcon), s.Height(noteIcon), s.NoShrink(true), s.TextColor(a.look.bad))
		})
		ui.Text(words).Style(s.FontSize(sizeCaption), s.MaxLines(2), s.MinWidth(0), s.TextColor(a.look.muted), s.When(bad, s.TextColor(a.look.bad)))
	})
}

// noteOf is what a provider's row says beside its name, and whether it says
// what went wrong: the page's last problem with it, how its sign-in stands,
// how it connects, or why to pick it. A binding that calls it follows them.
func (m *modelsView) noteOf(p contract.ProviderInfo) (string, bool) {
	if m.problemAt.Get() == p.ID && m.problem.Get() != "" {
		return m.problem.Get(), true
	}
	if p.ID == contract.ProviderChatGPT {
		switch m.signIn.state.Get() {
		case signInStarting, contract.SignInPending:
			return lineWaiting, false
		case contract.SignInFailed:
			return m.signIn.failed.Get(), true
		}
	}
	switch {
	case p.Connected && p.ID == contract.ProviderChatGPT:
		return "Signed in", false
	case p.Connected:
		return "API key", false
	case p.Added:
		return "No key yet", false
	}
	return providerNotes[p.ID], false
}

// providerEnd builds the end of a provider's row: its menu once it is
// connected, the sign-in of the ChatGPT plan, or Add key.
func (m *modelsView) providerEnd(p contract.ProviderInfo) {
	switch {
	case p.Connected:
		m.providerMenu(p)
	case p.ID == contract.ProviderChatGPT:
		m.a.connectButton("sign-in", m.signInLabel).OnClick(m.startSignIn)
	default:
		m.a.connectButton("add-key-"+p.ID, func() string { return "Add key" }).OnClick(func() { m.openKey(p.ID) })
	}
}

// signInLabel is the word of the sign-in's button: Sign in, or another try
// of one that waits or failed. A binding that calls it follows the sign-in.
func (m *modelsView) signInLabel() string {
	switch m.signIn.state.Get() {
	case contract.SignInPending:
		return "Start again"
	case contract.SignInFailed:
		return "Try again"
	}
	return "Sign in"
}

// providerMenu builds the menu of a connected provider: a sign-in again for
// the ChatGPT plan, and for one of a key, a change of it and its removal.
func (m *modelsView) providerMenu(p contract.ProviderInfo) {
	a := m.a
	open := ui.NewSignal(false)
	more := a.popups.buttonMenu(open, ui.Placement{Align: s.End, Offset: menuPlaceGap}, func(menu *letterMenu) {
		if p.ID == contract.ProviderChatGPT {
			menu.Item("Sign in again", ui.KeyS).OnClick(m.startSignIn)
			return
		}
		menu.Item("Change key", ui.KeyC).Icon(iconKey).OnClick(func() { m.openKey(p.ID) })
		menu.Item("Remove key", ui.KeyR).Danger(menuTrash).OnClick(func() {
			m.changeFiles("The key could not be removed", p.ID, func(daemon Backend, ctx context.Context) error { return daemon.RemoveKey(ctx, p.ID) })
		})
	})
	a.iconButtonIn(more.Key("menu-"+p.ID), iconMore, p.Name+" menu", controlHeight, iconSize).Style(s.NoShrink(true), s.Dynamic(func() s.Attr {
		if open.Get() {
			return moreShown
		}
		return s.Attr{}
	}))
}

// openKey opens the key field of a provider, empty.
func (m *modelsView) openKey(id string) {
	m.keyDraft.Set("")
	m.keyOpen.Set(id)
	m.fail("", "")
}

// keyField builds the masked field a provider's key is typed into, under its
// name, with Add, or Save for a key that replaces one, and Cancel. Saving
// hands the key to the Daemon and empties the field; the key is never shown
// again.
func (m *modelsView) keyField(p contract.ProviderInfo) {
	a := m.a
	closeKey := func() {
		m.keyDraft.Set("")
		m.keyOpen.Set("")
	}
	save := func() {
		value := strings.TrimSpace(m.keyDraft.Peek())
		closeKey()
		if value == "" {
			return
		}
		m.changeFiles("The key could not be saved", p.ID, func(daemon Backend, ctx context.Context) error { return daemon.SetKey(ctx, p.ID, value) })
	}
	verb := "Add"
	if p.Connected {
		verb = "Save"
	}
	ui.Row().Key("key").Style(s.Padding(0, rowEnd, gapLoose, rowStart+providerMarkSize+rowGap), s.Gap(gapLoose), s.Align(s.Center)).Children(func() {
		field := a.field("key-field", m.keyDraft, "Paste the "+p.Name+" key").Password(true)
		field.OnSubmit(save)
		field.AutoFocus().Style(s.Grow(1)).Label("Key")
		a.solid(a.textButton("key-save", verb, nil, nil)).Style(s.NoShrink(true)).OnClick(save)
		a.textButton("key-cancel", "Cancel", nil, nil).Style(s.NoShrink(true)).OnClick(closeKey)
	})
}

// findRow builds Find another provider, which opens a search of the
// catalog's providers, each found one listed under it as a popular one is.
func (m *modelsView) findRow() {
	a := m.a
	ui.Show(m.finding, func() {
		ui.Row().Key("find").Style(s.Height(askRowHeight), s.Padding(0, rowEnd, 0, rowStart), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
			a.askIcon(iconSearch)
			a.field("find-field", m.find, "Search the providers").AutoFocus().Style(s.Grow(1)).Label("Search the providers")
			a.textButton("find-cancel", "Cancel", nil, nil).Style(s.NoShrink(true)).OnClick(func() {
				m.finding.Set(false)
				m.find.Set("")
			})
		})
		ui.For(m.foundProviders, providerID, m.providerRow)
	}, func() {
		a.askButton("find-open", iconSearch, "Find another provider", func() { m.finding.Set(true) })
	})
}

// askTheAgent opens a new conversation whose composer asks the Agent to
// connect a provider or model in the models file.
func (m *modelsView) askTheAgent() {
	m.a.askAgent(modelsDraft(m.modelsFile()))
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
