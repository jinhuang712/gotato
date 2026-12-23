package window

import (
	"cmp"
	"strings"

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
	// held is the models of each connected provider, by its ID, while the page
	// shows, and unread why the last of them could not be read.
	held   *ui.Signal[map[string]*mirror[contract.ProviderModels]]
	unread *ui.Signal[string]
	// keyOpen is the provider whose key field shows, and keyDraft what is
	// typed in it.
	keyOpen  *ui.Signal[string]
	keyDraft *ui.Signal[string]
	// providerSearch looks through the catalog's providers, and modelSearch
	// through the models.
	providerSearch, modelSearch listSearch
	// unfolded are the providers of many models that show them all.
	unfolded *ui.Signal[map[string]bool]
	// menuOpen says the page's menu shows.
	menuOpen *ui.Signal[bool]
	// signIn is the sign-in with ChatGPT.
	signIn signInView
	// form is the showing of the page, or the one to come, and problemAt the
	// provider that its refusal is about, or "" when that is about the page.
	form      *form
	problemAt *ui.Signal[string]
}

// listSearch is a search of one list of the page: whether its field shows, and
// what it looks for.
type listSearch struct {
	open *ui.Signal[bool]
	text *ui.Signal[string]
}

func newListSearch() listSearch {
	return listSearch{open: ui.NewSignal(false), text: ui.NewSignal("")}
}

// show shows the field.
func (l listSearch) show() { l.open.Set(true) }

// close hides the field and forgets what it looked for.
func (l listSearch) close() {
	l.open.Set(false)
	l.text.Set("")
}

// query is what the search looks for, with no regard to case. A binding that
// calls it follows the field.
func (l listSearch) query() string { return strings.ToLower(strings.TrimSpace(l.text.Get())) }

// finds reports whether a name or an ID holds what the search looks for.
func (l listSearch) finds(name, id string) bool {
	return strings.Contains(strings.ToLower(name+" "+id), l.query())
}

// newModelsView returns the state of a's Models page, which holds no models.
func newModelsView(a *App) *modelsView {
	m := &modelsView{
		a:    a,
		held: ui.NewSignalFunc(map[string]*mirror[contract.ProviderModels]{}, nil), unread: ui.NewSignal(""),
		keyOpen: ui.NewSignal(""), keyDraft: ui.NewSignal(""),
		providerSearch: newListSearch(), modelSearch: newListSearch(),
		unfolded:  ui.NewSignalFunc(map[string]bool{}, nil),
		menuOpen:  ui.NewSignal(false),
		signIn:    newSignInView(),
		problemAt: ui.NewSignal(""),
	}
	m.nextForm()
	return m
}

// nextForm starts the form of the next showing of the page, and ends the one
// before it.
func (m *modelsView) nextForm() {
	var f *form
	f = m.a.formWhile(func() bool { return m.form == f })
	m.form = f
	m.problemAt.Set("")
}

// leave forgets, as the page closes, the models it read and what was typed:
// they are asked for again as it opens.
func (m *modelsView) leave() {
	for _, models := range m.held.Peek() {
		models.leave()
	}
	m.held.Set(map[string]*mirror[contract.ProviderModels]{})
	m.keyOpen.Set("")
	m.keyDraft.Set("")
	m.providerSearch.close()
	m.modelSearch.close()
	m.nextForm()
}

// modelsPage builds the Models page: the providers, those connected and
// those to connect, over the models of the connected ones.
func (m *modelsView) modelsPage() {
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
		if m.problemAt.Get() == "" && m.form.problem.Get() != "" {
			return m.form.problem.Get()
		}
		return cmp.Or(m.unread.Get(), m.a.sizes.problem.Get())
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
			suggest := !a.prefs.Peek().SuggestSize
			a.prefs.change(func(p *Prefs) { p.SuggestSize = suggest })
		})
		menu.Separator()
		if a.opener.open != nil {
			menu.Item("Open models.json", ui.KeyM).OnClick(func() { a.opener.open(m.modelsFile()) })
			menu.Item("Open key file", ui.KeyK).OnClick(func() { a.opener.open(m.keyFile()) })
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
