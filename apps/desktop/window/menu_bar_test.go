package window

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// Build the same items as the app without installing a system menu.
func barRig(t *testing.T) (*rig, map[string]*mygo.MenuItem) {
	t.Helper()
	items := make(map[string]*mygo.MenuItem)
	r := newRigView(t, sampleList, nil, func(a *App) {
		a.View()
		for _, section := range a.MenuBar() {
			for _, item := range section.Submenu {
				if item.Click != nil {
					items[item.Label] = item
				}
			}
		}
	})
	return r, items
}

func (r *rig) pickBar(item *mygo.MenuItem) {
	r.t.Helper()
	if item == nil || !item.IsEnabled() {
		r.t.Fatalf("missing or disabled menu command: %v", item)
	}
	item.Click(item, nil)
	settle(r.tt)
}

func TestMenuBarSession(t *testing.T) {
	r, bar := barRig(t)
	for _, name := range []string{"Rename Title", "Fork Session", "Stop Run", "Compact Context Now", "Find in Conversation", "Jump to Bottom"} {
		if bar[name] == nil || bar[name].IsEnabled() {
			t.Fatalf("expected disabled %q before opening a Session", name)
		}
	}
	r.sampled()
	r.pickBar(bar["Rename Title"])
	if !r.app.rename.on(renameTarget{id: "s1", inHeader: true}) {
		t.Fatal("header did not enter rename mode")
	}
	r.tt.Key(0, ui.KeyEscape)
	r.pickBar(bar["Compact Context Now"])
	r.until("compact", func() bool { return r.daemon.count(func() int { return r.daemon.compacts }) == 1 })
	r.pickBar(bar["Fork Session"])
	r.until("fork", func() bool { return r.app.convs.selected.Peek() == "s1-fork" })
}

func TestMenuBarRunning(t *testing.T) {
	r, bar := barRig(t)
	r.running()
	if bar["Fork Session"].IsEnabled() || bar["Compact Context Now"].IsEnabled() {
		t.Fatal("idle commands enabled while running")
	}
	r.pickBar(bar["Stop Run"])
	r.until("stop", func() bool { return r.daemon.count(func() int { return r.daemon.aborts }) == 1 })
}

func TestMenuBarJump(t *testing.T) {
	r, bar := barRig(t)
	k := &talk{rig: r}
	k.app.open("s1")
	k.feed(core.SessionCreated{Header: k.head()})
	cv := k.app.convs.current()
	k.until("history", cv.read.Peek)
	k.asks("Explain the changes")
	k.says("The answer", 40)
	if cv.view.list.AtEnd() || bar["Expand All Tool Calls"].IsEnabled() {
		t.Fatal("expected a long reply without tools")
	}
	r.pickBar(bar["Jump to Bottom"])
	k.rest()
	if !cv.view.list.AtEnd() {
		t.Fatal("jump did not reach the end")
	}
}

func TestMenuBarNativeShortcuts(t *testing.T) {
	a := sampleApp()
	t.Cleanup(a.Close)
	var menu *mygo.Menu
	tt := ui.NewTester(func() {
		a.View()
		menu = mygo.NewMenu(a.MenuBar())
	}, rigWidth, rigHeight)
	tt.Frame()
	shortcuts := map[string]string{}
	var copyRole, pasteRole, closeRole bool
	for _, section := range menu.Items() {
		for _, item := range section.Submenu {
			copyRole = copyRole || item.Role == mygo.RoleCopy
			pasteRole = pasteRole || item.Role == mygo.RolePaste
			closeRole = closeRole || item.Role == mygo.RoleClose
			if item.Click != nil && item.Accelerator != "" {
				shortcuts[item.Accelerator] = item.Label
			}
		}
	}
	if !copyRole || !pasteRole || !closeRole {
		t.Fatalf("native menu roles missing: copy=%v paste=%v close=%v", copyRole, pasteRole, closeRole)
	}
	for chord, want := range map[string]string{
		"CmdOrCtrl+F": "Find in Conversation", "CmdOrCtrl+Shift+F": "Search",
		"CmdOrCtrl+Down": "Jump to Bottom", "CmdOrCtrl+.": "Stop Run", "CmdOrCtrl+/": "Keyboard Shortcuts",
	} {
		if got := shortcuts[chord]; got != want {
			t.Errorf("%s runs %q, want %q", chord, got, want)
		}
	}
}

func TestMenuBarDoesNotRetargetAClick(t *testing.T) {
	r, bar := barRig(t)
	r.sampled()
	rename := bar["Rename Title"]
	rename.Click(rename, nil)
	r.app.convs.byID["s2"] = newConversation("s2", func() {})
	r.app.convs.selected.Set("s2")
	settle(r.tt)
	if target := r.app.rename.target.Peek(); target.id != "" {
		t.Fatalf("rename followed a delayed click to %q", target.id)
	}
}

func TestMenuBarQuoteWhileComposing(t *testing.T) {
	r, bar := barRig(t)
	r.tt.SetClipboard("new")
	r.tt.Type("前后")
	r.app.draft.field.SetTextSelection(1, 2)
	quote := bar["Paste as Quoted Context"]
	quote.Click(quote, nil)
	r.tt.Compose("zhong", 5)
	settle(r.tt)
	if quote.IsEnabled() || !r.app.draft.field.Composing() || r.app.draft.Peek() != "前" {
		t.Fatalf("quote enabled=%v composing=%v draft=%q", quote.IsEnabled(), r.app.draft.field.Composing(), r.app.draft.Peek())
	}
	r.tt.Type("中")
	settle(r.tt)
	if !quote.IsEnabled() || r.app.draft.Peek() != "前中" {
		t.Fatalf("after confirming input: enabled=%v draft=%q", quote.IsEnabled(), r.app.draft.Peek())
	}
}

func TestMenuBarQuoteReplacesSelection(t *testing.T) {
	r, bar := barRig(t)
	r.tt.Type("保留\n选中后文")
	r.app.draft.field.SetTextSelection(3, 5)
	r.tt.SetClipboard("原文")
	r.pickBar(bar["Paste as Quoted Context"])
	if got := r.app.draft.Peek(); got != "保留\n> 原文\n\n后文" {
		t.Fatalf("replacing the selection gave %q", got)
	}
}

func TestMenuBarQuoteAndFind(t *testing.T) {
	r, bar := barRig(t)
	r.tt.Type("保留")
	r.tt.SetClipboard("one\ntwo")
	r.pickBar(bar["Paste as Quoted Context"])
	if got := r.app.draft.Peek(); got != "保留\n> one\n> two\n\n" {
		t.Fatalf("quoted draft %q", got)
	}
	r.tt.Key(ui.Cmd, ui.KeyZ)
	if got := r.app.draft.Peek(); got != "保留" {
		t.Fatalf("undo gave %q", got)
	}
	r.sampled()
	r.pickBar(bar["Find in Conversation"])
	if !r.app.find.open.Peek() {
		t.Fatal("find field did not open")
	}
	r.tt.Key(0, ui.KeyEscape)
	r.pickBar(bar["Copy Conversation as Markdown"])
	if !strings.HasPrefix(r.tt.Clipboard(), "> Split chat.go") {
		t.Fatalf("clipboard %q", r.tt.Clipboard())
	}
}

func TestMenuBarHelpAndExport(t *testing.T) {
	r, bar := barRig(t)
	saved := make(chan string, 1)
	r.app.cfg.SaveFile = func(_ string, data []byte) { saved <- string(data) }
	var opened string
	r.app.opener.open = func(path string) { opened = path }
	r.app.status.hear(contract.Status{DataDir: "/data"})
	r.sampled()
	r.pickBar(bar["Export Conversation as Markdown…"])
	r.until("saved", func() bool { return len(saved) > 0 })
	if !strings.HasPrefix(<-saved, "> Split chat.go") {
		t.Fatal("wrong conversation exported")
	}
	r.pickBar(bar["Open Daemon Logs"])
	if opened != "/data/logs" {
		t.Fatalf("opened %q", opened)
	}
	shows := 0
	r.app.cfg.ShowWindow = func() { shows++ }
	r.pickBar(bar["Open Daemon Logs"])
	if shows != 0 {
		t.Fatalf("background action Open Daemon Logs called ShowWindow %d times", shows)
	}
	for _, name := range []string{"Find in Conversation", "Zoom In", "Actual Size", "New Conversation", "Settings…", "Search", "Keyboard Shortcuts"} {
		before := shows
		r.pickBar(bar[name])
		if shows == before {
			t.Fatalf("interactive menu item %q did not call ShowWindow", name)
		}
	}
	r.pickBar(bar["Keyboard Shortcuts"])
	if r.app.panes.shown() != paneSettings || r.app.panes.now.Peek().page != pageKeymap || bar["Fork Session"].IsEnabled() {
		t.Fatal("expected Keymap with session commands disabled")
	}
}

func TestMenuBarToolFolds(t *testing.T) {
	r, bar := barRig(t)
	cv := r.sampled()
	cv.open.Add("other")
	for _, level := range []string{detailBrief, detailDefault, detailVerbose} {
		p := r.app.prefs.Peek()
		p.Detail = level
		r.app.prefs.Set(p)
		settle(r.tt)
		for _, name := range []string{"Expand All Tool Calls", "Collapse All Tool Calls"} {
			r.pickBar(bar[name])
			expand := name == "Expand All Tool Calls"
			if !cv.open.Has("other") || r.shows("ok  \tgotato/apps/desktop/window") != expand {
				t.Fatalf("detail %v after %s: %q", level, name, r.tt.Texts())
			}
			for _, it := range cv.state().Items() {
				if it.Kind == timeline.ItemTool && (cv.open.Has(it.ID) != (level == detailVerbose)) != expand {
					t.Fatalf("%s missed %q at detail %v", name, it.ID, level)
				}
			}
		}
	}
}
