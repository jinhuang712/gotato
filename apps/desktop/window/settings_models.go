package window

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the Models page, in points.
const (
	// rowStart and rowEnd are the room before and after what a row of the
	// page's blocks holds, and rowGap the room between its parts.
	rowStart = 14
	rowEnd   = 10
	rowGap   = gapLoose + 2
	// blockInset is the room over and under the rows of a block.
	blockInset = 6
	// partGap is the room between the providers and the models, partHead the
	// height of the head of each, and partHeadGap the room under it.
	partGap     = 36
	partHead    = 32
	partHeadGap = 6
	// labelRow is the height of the row that names a list, as Popular, and
	// labelPad the room under its name.
	labelRow = 30
	labelPad = 6
	// fieldHeight is the height of a text field of the page.
	fieldHeight = 32
	// tagHeight is the height of a tag, as Default, and tagPad the room
	// left and right of its word.
	tagHeight = 18
	tagPad    = 6
)

// modelsView is the state of the Models page: the models of each connected
// provider, the key and the searches being typed, and the last call that
// failed. What the page shows of it is held in signals.
type modelsView struct {
	// held is the models of each connected provider, by its ID, loading the
	// providers whose models are being asked for, and again those of them to
	// ask for once more if that fails. open says the page shows, so that
	// models that come after it closed are not kept.
	held    *ui.Signal[map[string]contract.ProviderModels]
	loading map[string]bool
	again   map[string]bool
	open    bool
	// keyOpen is the provider whose key field shows, and keyDraft what is
	// typed in it.
	keyOpen  *ui.Signal[string]
	keyDraft *ui.Signal[string]
	// finding says the search of the catalog's providers shows, and find
	// holds what it looks for.
	finding *ui.Signal[bool]
	find    *ui.Signal[string]
	// searching says the search of the models shows, and search holds what
	// it looks for.
	searching *ui.Signal[bool]
	search    *ui.Signal[string]
	// unfolded are the providers of many models that show them all.
	unfolded *ui.Signal[map[string]bool]
	// menuOpen says the page's menu shows.
	menuOpen *ui.Signal[bool]
	// signIn is the sign-in with ChatGPT.
	signIn signInView
	// problem is what the last call of the page could not do, and problemAt
	// the provider it was about, or "" when it was about the page.
	problem   *ui.Signal[string]
	problemAt *ui.Signal[string]
}

// newModelsView returns the state of a Models page that holds no models.
func newModelsView() modelsView {
	return modelsView{
		held:    ui.NewSignalFunc(map[string]contract.ProviderModels{}, nil),
		loading: map[string]bool{}, again: map[string]bool{},
		keyOpen: ui.NewSignal(""), keyDraft: ui.NewSignal(""),
		finding: ui.NewSignal(false), find: ui.NewSignal(""),
		searching: ui.NewSignal(false), search: ui.NewSignal(""),
		unfolded: ui.NewSignalFunc(map[string]bool{}, nil),
		menuOpen: ui.NewSignal(false),
		signIn:   newSignInView(),
		problem:  ui.NewSignal(""), problemAt: ui.NewSignal(""),
	}
}

// fail shows what a call could not do, beside the provider it was about, or
// at the page's top when about is "".
func (m *modelsView) fail(about, problem string) {
	m.problemAt.Set(about)
	m.problem.Set(problem)
}

// leave forgets, as the page closes, the models it read and what was typed:
// they are asked for again as it opens.
func (m *modelsView) leave() {
	m.open = false
	m.held.Set(map[string]contract.ProviderModels{})
	m.keyOpen.Set("")
	m.keyDraft.Set("")
	m.finding.Set(false)
	m.find.Set("")
	m.searching.Set(false)
	m.search.Set("")
	m.fail("", "")
}

// hold keeps a provider's models, or lets them go with an empty provider.
func (m *modelsView) hold(id string, models contract.ProviderModels) {
	held := maps.Clone(m.held.Peek())
	if models.Provider.ID == "" {
		delete(held, id)
	} else {
		held[id] = models
	}
	m.held.Set(held)
}

// keyFile is the file the providers' keys are set in. A binding that calls
// it follows the Daemon's status.
func (a *App) keyFile() string { return filepath.Join(a.globalDir(), contract.KeyFile) }

// modelsFile is the file the default and the models offered are set in. A
// binding that calls it follows the Daemon's status.
func (a *App) modelsFile() string { return filepath.Join(a.globalDir(), contract.ModelsFile) }

// modelsPage builds the Models page: the providers, those connected and
// those to connect, over the models of the connected ones.
func (a *App) modelsPage() {
	m := &a.models
	m.open = true
	ui.OnCleanup(m.leave)
	a.followModels()
	// The sizes are asked for as the page opens, and again as suggestions are turned on or off.
	ui.Watch(func() bool { return a.prefs.Get().SuggestSize }, func(_, _ bool) { a.loadSizes() })
	ui.Column().Key("models").Children(func() {
		a.followSignIn()
		a.pageProblem()
		a.providersPart()
		a.modelsPart()
	})
}

// pageProblem builds what the last call of the page could not do, when it
// was about no provider.
func (a *App) pageProblem() {
	m := &a.models
	problems := func() string {
		if m.problemAt.Get() == "" && m.problem.Get() != "" {
			return m.problem.Get()
		}
		return a.sizes.problem.Get()
	}
	ui.Show(func() bool { return problems() != "" }, func() {
		ui.Text(problems).Style(s.FontSize(sizeCaption), s.TextColor(a.look.bad), s.MaxLines(2), s.Padding(0, rowEnd, gapLoose, rowStart))
	})
}

// modelsMenu builds the page's menu, at the end of its title: whether a size
// is suggested, the files the page writes, and a refresh of the catalog.
func (a *App) modelsMenu() {
	more := a.buttonMenu(a.models.menuOpen, ui.Placement{Align: s.End, Offset: menuPlaceGap}, func(m *letterMenu) {
		m.Item("Suggest sizes", ui.KeyS).Radio(a.prefs.Peek().SuggestSize).Note(a.suggestShort()).OnClick(func() {
			p := a.prefs.Peek()
			p.SuggestSize = !p.SuggestSize
			a.setPrefs(p)
		})
		m.Separator()
		if a.cfg.OpenPath != nil {
			m.Item("Open models.json", ui.KeyM).OnClick(func() { a.cfg.OpenPath(a.modelsFile()) })
			m.Item("Open key file", ui.KeyK).OnClick(func() { a.cfg.OpenPath(a.keyFile()) })
		}
		m.Item("Refresh catalog", ui.KeyR).Icon(iconReconnect).OnClick(a.refreshCatalog)
	})
	a.iconButtonIn(more.Key("models-menu"), iconMore, "More", controlHeight, iconSize).Style(s.NoShrink(true), s.Dynamic(func() s.Attr {
		if a.models.menuOpen.Get() {
			return moreShown
		}
		return s.Attr{}
	}))
}

// listedProviders are the providers the person connected or named in the
// models file, connected first. A binding that calls it follows the catalog.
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

// missing is what followModels follows: whether the Daemon answers, and the
// connected providers whose models the page does not hold, one ID a line.
type missing struct {
	up  bool
	ids string
}

// followModels asks for the models of each connected provider the page does
// not hold, as the page opens, as one connects, and once the Daemon answers
// again after models could not be read.
func (a *App) followModels() {
	m := &a.models
	ui.Watch(a.missingModels, func(v, before missing) {
		for id := range strings.SplitSeq(v.ids, "\n") {
			switch {
			case id == "":
			case !m.loading[id]:
				a.loadProvider(id)
			case v.up && !before.up:
				// [LIVENESS] a request sent while the Daemon was away may still fail, and nothing else asks again.
				m.again[id] = true
			}
		}
	})
}

// missingModels reads what followModels follows. A binding that calls it
// follows the catalog, the models held and the link to the Daemon.
func (a *App) missingModels() missing {
	held := a.models.held.Get()
	var ids []string
	for _, p := range a.listedProviders() {
		if _, ok := held[p.ID]; p.Connected && !ok {
			ids = append(ids, p.ID)
		}
	}
	return missing{up: a.link.Get() == linkUp, ids: strings.Join(ids, "\n")}
}

// loadProvider asks the Daemon for a provider's models.
func (a *App) loadProvider(id string) {
	if a.cfg.Backend == nil {
		return
	}
	m := &a.models
	m.loading[id] = true
	go func() {
		models, err := a.cfg.Backend.Provider(a.ctx, id)
		a.cfg.Post(func() {
			again := m.again[id]
			delete(m.loading, id)
			delete(m.again, id)
			switch {
			case !m.open:
			case err != nil && again:
				a.loadProvider(id)
			case err != nil:
				m.fail("", problemOf("The models could not be read", err))
			default:
				m.hold(id, models)
				if m.problem.Peek() != "" && m.problemAt.Peek() == "" {
					m.fail("", "")
				}
			}
		})
	}()
}

// change runs a change of the person's files on the Daemon, off the UI
// thread. When it is done the catalog is read again, the models of the
// provider about, when it is not "", let go so that they are read again,
// and each of after runs; when it failed, the page says what could not be
// done, beside about.
func (a *App) change(failed, about string, do func(ctx context.Context) error, after ...func()) {
	if a.cfg.Backend == nil {
		return
	}
	m := &a.models
	m.fail("", "")
	go func() {
		err := do(a.ctx)
		a.cfg.Post(func() {
			if err != nil {
				m.fail(about, problemOf(failed, err))
				return
			}
			if about != "" && m.open {
				m.hold(about, contract.ProviderModels{})
			}
			a.reload()
			for _, fn := range after {
				fn()
			}
		})
	}()
}

// problemOf is a failure in the person's words: what could not be done,
// and the Daemon's reason when it gave one.
func problemOf(failed string, err error) string {
	var e *client.Error
	if !errors.As(err, &e) || e.Message == "" {
		return sentence(failed)
	}
	return withReason(failed, e.Message)
}

// sentence is a text that ends as a sentence does.
func sentence(text string) string {
	if text == "" || strings.ContainsAny(text[len(text)-1:], ".!?") || strings.HasSuffix(text, "…") {
		return text
	}
	return text + "."
}

// withReason is what could not be done with the last part of the Daemon's
// message, which is its reason.
func withReason(failed, reason string) string {
	if i := strings.LastIndex(reason, ": "); i >= 0 {
		reason = reason[i+2:]
	}
	return sentence(failed + ": " + reason)
}

// refreshCatalog fetches the catalog again on the Daemon.
func (a *App) refreshCatalog() {
	workspace := a.workspace.Peek()
	a.change("The catalog could not be refreshed", "", func(ctx context.Context) error {
		_, err := a.cfg.Backend.RefreshCatalog(ctx, workspace)
		return err
	})
}

// field builds a text field of the page: filled, with no border.
func (a *App) field(key string, value *ui.Signal[string], placeholder string) *ui.TextInputElement {
	in := ui.TextInputBase(value).Placeholder(placeholder)
	in.Key(key).Style(s.FontSize(sizeUI), s.Height(fieldHeight), s.Padding(0, padControl+2, 0, padControl+2), s.Radius(radiusControl), s.Background(a.look.canvas), s.PlaceholderColor(a.look.muted), s.MinWidth(0))
	return in
}

// partHeadRow builds the head of a part of the page: its icon and its name,
// and what end builds at the other end.
func (a *App) partHeadRow(svg *ui.SVG, name string, end func()) {
	ui.Row().Style(s.Height(partHead), s.Padding(0, rowEnd, 0, rowStart), s.Gap(gapLoose), s.Align(s.Center)).Children(func() {
		ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(a.look.text2), s.NoShrink(true))
		ui.Text(name).Style(s.FontSize(sizeUI), s.FontWeight(s.Weight(weightMedium)), s.SingleLine(true), s.Grow(1))
		end()
	})
}

// partLabel builds the name of a list inside a part, as Popular.
func (a *App) partLabel(name string) {
	ui.Row().Style(s.Height(labelRow), s.Padding(0, 0, 0, rowStart), s.Align(s.End)).Children(func() {
		ui.Text(name).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.Padding(0, 0, labelPad, 0))
	})
}

// plainBlock builds a block whose rows no line parts.
func (a *App) plainBlock(key string, rows func()) ui.Element {
	return a.block().Key(key).Style(s.NoShrink(true), s.Padding(blockInset, 0, blockInset, 0)).Children(rows)
}

// providerMark builds the mark of a provider on a tile of the canvas, with a
// hairline around it: the logo of its ID in the color of the text, or the
// first letter of its name when it has no logo.
func (a *App) providerMark(id, name string, size float32) {
	ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(size*markRound), s.Background(a.look.canvas),
		s.Shadow(s.BoxShadow{Spread: hairline, Color: a.look.line2}), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if svg := providerLogo(id); svg != nil {
			ui.Icon(svg).Style(s.Width(size*markLogo), s.Height(size*markLogo), s.TextColor(a.look.text2), s.NoShrink(true))
			return
		}
		letter := "?"
		if name != "" {
			letter = strings.ToUpper(string([]rune(name)[0]))
		}
		ui.Text(letter).Style(s.FontSize(size*markLetter), s.FontWeight(s.Weight(weightMedium)), s.TextColor(a.look.text2), s.SingleLine(true))
	})
}

// The shape of a provider's mark, as shares of its size: how round its
// corners are, how tall its letter, and how wide its logo.
const (
	markRound  = 0.28
	markLetter = 0.46
	markLogo   = 0.58
)

// tag builds a short word on a ground of its own, as Default.
func (a *App) tag(text string, ground, ink s.Color) ui.Element {
	return ui.Box().Style(s.Height(tagHeight), s.Padding(0, tagPad, 0, tagPad), s.Radius(radiusControl-2), s.Background(ground), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(ink), s.FontFeatures("tnum"), s.SingleLine(true))
	})
}
