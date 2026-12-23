package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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
	// a is the App the page belongs to.
	a *App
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

// newModelsView returns the state of a's Models page, which holds no models.
func newModelsView(a *App) modelsView {
	return modelsView{
		a:       a,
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

// modelsPage builds the Models page: the providers, those connected and
// those to connect, over the models of the connected ones.
func (m *modelsView) modelsPage() {
	m.open = true
	ui.OnCleanup(m.leave)
	m.followModels()
	// The sizes are asked for as the page opens, and again as suggestions are turned on or off.
	ui.Watch(func() bool { return m.a.prefs.Get().SuggestSize }, func(_, _ bool) { m.a.sizes.load() })
	ui.Column().Key("models").Children(func() {
		m.followSignIn()
		m.pageProblem()
		m.providersPart()
		m.modelsPart()
	})
}

// pageProblem builds what the last call of the page could not do, when it
// was about no provider.
func (m *modelsView) pageProblem() {
	problems := func() string {
		if m.problemAt.Get() == "" && m.problem.Get() != "" {
			return m.problem.Get()
		}
		return m.a.sizes.problem.Get()
	}
	ui.Show(func() bool { return problems() != "" }, func() {
		ui.Text(problems).Style(s.FontSize(sizeCaption), s.TextColor(m.a.look.bad), s.MaxLines(2), s.Padding(0, rowEnd, gapLoose, rowStart))
	})
}

// modelsMenu builds the page's menu, at the end of its title: whether a size
// is suggested, the files the page writes, and a refresh of the catalog.
func (m *modelsView) modelsMenu() {
	a := m.a
	more := a.popups.buttonMenu(m.menuOpen, ui.Placement{Align: s.End, Offset: menuPlaceGap}, func(menu *letterMenu) {
		menu.Item("Suggest sizes", ui.KeyS).Radio(a.prefs.Peek().SuggestSize).Note(a.sizes.suggestShort()).OnClick(func() {
			p := a.prefs.Peek()
			p.SuggestSize = !p.SuggestSize
			a.prefs.keep(p)
		})
		menu.Separator()
		if a.cfg.OpenPath != nil {
			menu.Item("Open models.json", ui.KeyM).OnClick(func() { a.cfg.OpenPath(m.modelsFile()) })
			menu.Item("Open key file", ui.KeyK).OnClick(func() { a.cfg.OpenPath(m.keyFile()) })
		}
		menu.Item("Refresh catalog", ui.KeyR).Icon(iconReconnect).OnClick(m.refreshCatalog)
	})
	a.iconButtonIn(more.Key("models-menu"), iconMore, "More", controlHeight, iconSize).Style(s.NoShrink(true), s.Dynamic(func() s.Attr {
		if m.menuOpen.Get() {
			return moreShown
		}
		return s.Attr{}
	}))
}
