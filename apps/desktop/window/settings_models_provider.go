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
	// providerRowHeight is the least height of a provider's row, and providerPad
	// the room over and under what it holds.
	providerRowHeight = 48
	providerPad       = 6
	// noteIcon is the size of the icon before a note that says what went
	// wrong, and noteGap the room after it.
	noteIcon = 12
	noteGap  = 4
	// foundMost is how many of the catalog's providers a search shows at most.
	foundMost = 8
)

// popular are the providers the page offers while they are not connected, in
// order, each with the words beside its name: a plan to sign in to, the makers
// of the models most used, and a provider of many makers' models behind one
// key. One the catalog lacks is left out.
var popular = []struct{ id, note string }{
	{id: contract.ProviderChatGPT, note: "No API key needed"},
	{id: "anthropic"},
	{id: "openai"},
	{id: "google"},
	{id: "openrouter", note: "Every model with one key"},
}

// popularNote is the words beside a popular provider that is not connected, and
// whether it is one.
func popularNote(id string) (string, bool) {
	for _, p := range popular {
		if p.id == id {
			return p.note, true
		}
	}
	return "", false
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
	ui.Column().Key("providers").Style(s.Gap(partHeadGap)).Children(func() {
		partHeadRow(mono(iconKey), "Providers", func() {})
		ui.Show(func() bool { return len(m.listedProviders()) > 0 }, func() {
			plainBlock("listed", func() { ui.For(m.listedProviders, providerID, m.providerRow) })
		})
		ui.Show(func() bool { return len(m.popularProviders()) > 0 }, func() { partLabel("Popular") })
		plainBlock("to-connect", func() {
			ui.For(m.popularProviders, providerID, m.providerRow)
			m.findRow()
			providerAction("ask", iconCompose, "Something else? Ask the agent", m.askTheAgent)
		})
	})
}

// popularProviders are the providers of popular that the catalog has and
// the person has neither connected nor named. A binding that calls it
// follows the catalog.
func (m *modelsView) popularProviders() []contract.ProviderInfo {
	providers := m.a.catalog.Get().Providers
	var out []contract.ProviderInfo
	for _, offered := range popular {
		i := slices.IndexFunc(providers, func(p contract.ProviderInfo) bool { return p.ID == offered.id })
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
	if m.providerSearch.query() == "" {
		return nil
	}
	var out []contract.ProviderInfo
	for _, p := range m.a.catalog.Get().Providers {
		if _, listed := popularNote(p.ID); listed || p.Connected || p.Added {
			continue
		}
		if m.providerSearch.finds(p.Name, p.ID) {
			out = append(out, p)
		}
		if len(out) == foundMost {
			break
		}
	}
	return out
}

// providerRow builds one provider: its mark, its name and a note, and at its
// end its menu once connected, else what connects it. A note that does not fit
// beside the name stands under it, and a name longer than the row is cut. Its
// key field opens under it.
func (m *modelsView) providerRow(p contract.ProviderInfo) {
	ui.Column().Key("provider-" + p.ID).Children(func() {
		ui.Row().Style(s.MinHeight(providerRowHeight), s.Padding(providerPad, rowEnd, providerPad, rowStart), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
			providerMark(p.ID, p.Name, providerMarkSize)
			ui.Row().Style(s.Wrap(true), s.Grow(1), s.MinWidth(0), s.Gap(rowGap), s.GapY(noteGap), s.Align(s.Center)).Children(func() {
				ui.Text(p.Name).Tooltip(p.Name).Style(s.FontSize(sizeUI), s.SingleLine(true), s.MaxWidth(s.Fill))
				// A note of no words would still take a line under a long name.
				ui.Show(func() bool { w, _ := m.noteOf(p); return w != "" }, func() { m.providerNote(p) })
			})
			ui.Show(func() bool { return m.keyOpen.Get() != p.ID }, func() { m.providerEnd(p) })
		})
		ui.Show(func() bool { return m.keyOpen.Get() == p.ID }, func() { m.keyField(p) })
	})
}

// providerNote builds the words beside a provider's name, in red with an
// icon before them when they say what went wrong. The tooltip says that in
// full, since two lines of a narrow row may not.
func (m *modelsView) providerNote(p contract.ProviderInfo) {
	words := func() string { w, _ := m.noteOf(p); return w }
	bad := func() bool { _, b := m.noteOf(p); return b }
	wrong := func() string {
		if bad() {
			return words()
		}
		return ""
	}
	ui.Row().Tooltip(wrong).Style(s.Gap(noteGap), s.Align(s.Center), s.MinWidth(0), s.MaxWidth(s.Fill)).Children(func() {
		ui.Show(bad, func() {
			ui.Icon(iconAlert).Style(s.Width(noteIcon), s.Height(noteIcon), s.NoShrink(true), s.TextColor(colors.bad))
		})
		ui.Text(words).Style(s.FontSize(sizeCaption), s.MaxLines(2), s.MinWidth(0), s.TextColor(colors.muted), s.When(bad, s.TextColor(colors.bad)))
	})
}

// noteOf is what a provider's row says beside its name, and whether it says
// what went wrong: the page's last problem with it, how its sign-in stands,
// how it connects, or why to pick it. A binding that calls it follows them.
func (m *modelsView) noteOf(p contract.ProviderInfo) (string, bool) {
	if m.problemAt.Get() == p.ID && m.form.problem.Get() != "" {
		return m.form.problem.Get(), true
	}
	if p.ID == contract.ProviderChatGPT {
		switch m.signIn.state.Get() {
		case signInStarting, contract.SignInPending:
			return lineWaiting, false
		case contract.SignInFailed:
			return m.signIn.failed.Get().words(), true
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
	note, _ := popularNote(p.ID)
	return note, false
}

// providerEnd builds the end of a provider's row: its menu once it is
// connected, the sign-in of the ChatGPT plan, or Add key.
func (m *modelsView) providerEnd(p contract.ProviderInfo) {
	switch {
	case p.Connected:
		m.providerMenu(p)
	case p.ID == contract.ProviderChatGPT:
		connectButton("sign-in", m.signInLabel).OnClick(m.startSignIn)
	default:
		connectButton("add-key-"+p.ID, func() string { return "Add key" }).OnClick(func() { m.openKey(p.ID) })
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
		menu.Item("Remove key", ui.KeyR).Danger(iconTrash).OnClick(func() {
			m.changeFiles("The key could not be removed", p.ID, func(daemon Backend, ctx context.Context) error { return daemon.RemoveKey(ctx, p.ID) })
		})
	})
	moreButton(more.Key("menu-"+p.ID), p.Name+" menu", open).Style(s.NoShrink(true))
}

// openKey opens the key field of a provider, empty.
func (m *modelsView) openKey(id string) {
	m.keyGen++
	m.keySaving.Set(false)
	m.keyDraft.Set("")
	m.keyOpen.Set(id)
	m.form.asks()
}

// closeKey closes the open key field and discards any unsaved key draft.
func (m *modelsView) closeKey() {
	m.keyGen++
	m.keySaving.Set(false)
	m.keyDraft.Set("")
	m.keyOpen.Set("")
}

// saveKey submits the trimmed key draft for provider id, keeping the draft on
// failure and ignoring stale completions after cancel or provider switch.
func (m *modelsView) saveKey(id string) {
	if m.keySaving.Peek() {
		return
	}
	value := strings.TrimSpace(m.keyDraft.Peek())
	if value == "" {
		m.closeKey()
		return
	}
	m.keyGen++
	gen := m.keyGen
	m.keySaving.Set(true)
	done := m.told("The key could not be saved", id, func() {
		if m.keyGen == gen && m.keyOpen.Peek() == id && strings.TrimSpace(m.keyDraft.Peek()) == value {
			m.closeKey()
		}
	})
	m.a.catalog.change(change[contract.Catalog]{
		send: func(daemon Backend, ctx context.Context) error { return daemon.SetKey(ctx, id, value) },
	}, func(err error) {
		if m.keyGen == gen {
			m.keySaving.Set(false)
		}
		done(err)
	})
}

// keyField builds the masked field a provider's key is typed into, under its
// name, with Add, or Save for a key that replaces one, and Cancel. Saving
// keeps the masked draft until the Daemon accepts it so a failed save does not
// force re-pasting; success or cancel clears the draft immediately.
func (m *modelsView) keyField(p contract.ProviderInfo) {
	save := func() { m.saveKey(p.ID) }
	verb := "Add"
	if p.Connected {
		verb = "Save"
	}
	ui.Row().Key("key").Style(s.Padding(0, rowEnd, gapLoose, rowStart+providerMarkSize+rowGap), s.Gap(gapLoose), s.Align(s.Center)).Children(func() {
		key := field("key-field", m.keyDraft, "Paste the "+p.Name+" key").Password(true).ReadOnly(m.keySaving.Get)
		key.OnSubmit(save)
		key.AutoFocus().Style(s.Grow(1)).Label("Key")
		solid(textButton("key-save", verb, nil, nil)).Disabled(m.keySaving.Get).Style(s.NoShrink(true), s.Disabled(s.Opacity(alphaMuted))).OnClick(save)
		textButton("key-cancel", "Cancel", nil, nil).Style(s.NoShrink(true)).OnClick(m.closeKey)
	})
}

// findRow builds Find another provider, which opens a search of the
// catalog's providers, each found one listed under it as a popular one is.
func (m *modelsView) findRow() {
	ui.Show(m.providerSearch.open, func() {
		ui.Row().Key("find").Style(s.Height(actionRowHeight), s.Padding(0, rowEnd, 0, rowStart), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
			rowIcon(iconSearch)
			field("find-field", m.providerSearch.text, "Search the providers").AutoFocus().Style(s.Grow(1)).Label("Search the providers")
			textButton("find-cancel", "Cancel", nil, nil).Style(s.NoShrink(true)).OnClick(m.providerSearch.close)
		})
		ui.For(m.foundProviders, providerID, m.providerRow)
	}, func() {
		providerAction("find-open", iconSearch, "Find another provider", m.providerSearch.show)
	})
}

// askTheAgent opens a new conversation whose composer asks the Agent to
// connect a provider or model in the models file.
func (m *modelsView) askTheAgent() {
	m.a.askAgent(modelsDraft(m.modelsFile()))
}
