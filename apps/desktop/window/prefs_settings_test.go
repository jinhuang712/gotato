package window

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCommandAndOpenWindowPreserveEachOthersChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	a := New(Config{PrefsPath: path})
	defer a.Close()
	a.prefs.change(func(p *Prefs) {
		p.Folded = []string{"/example"}
		p.Detail = "brief"
	})
	if err := Configure(path, map[string]string{"theme": "dark", "keymap.search": "", "cards.mcp": "composer.small", "side_group": "date"}); err != nil {
		t.Fatal(err)
	}
	values, err := Settings(path)
	if err != nil || values["detail"] != "brief" {
		t.Fatalf("read window's settings: %v, %v", values, err)
	}
	a.prefs.change(func(p *Prefs) {
		p.TextSize = "large"
		card := p.card(cardContext)
		card.Size = cardSmall
		putCard(p, card)
	})
	got := loadPrefs(path)
	key, ok := got.Keymap["search"]
	if !ok || key != "" || got.Theme != "dark" || got.Detail != "brief" || got.TextSize != "large" || got.SideGroup != "date" ||
		got.card(cardContext).Size != cardSmall || got.card(cardMCP).Place != placeComposer || len(got.Folded) != 1 {
		t.Fatalf("lost preferences: %+v", got)
	}
}

func TestConfigRefusesToReplaceUnreadablePreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	const broken = "{"
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Configure(path, map[string]string{"theme": "dark"}); err == nil {
		t.Fatal("overwrote broken file")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != broken {
		t.Fatalf("%q %v", got, err)
	}
}
