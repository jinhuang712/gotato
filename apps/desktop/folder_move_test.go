package desktop_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/internal/testkit"

	"github.com/jinhuang712/gotato/harness/contract"
)

// moves picks another place for the open conversation in the panel under its
// title, which names the folder from.
func (d *day) moves(from, to string) {
	d.t.Helper()
	texts := d.tt.Texts()
	at := slices.IndexFunc(texts, func(s string) bool { return strings.HasSuffix(s, "/"+from) })
	if at < 0 {
		d.t.Fatalf("the header does not name %q: %q", from, texts)
	}
	d.click(texts[at])
	d.pump("the folder "+to+" to be offered", func() bool { return d.tt.HasExactText(to) })
	d.click(to)
}

// A person moves a conversation to another folder from under its title, and
// then to none. Each next command runs where the window says, and the model is
// told the rules of that place.
func TestAPersonMovesAConversation(t *testing.T) {
	d, _ := newDay(t)
	d.write("AGENTS.md", "Sign as alpha.")
	beta := filepath.Join(t.TempDir(), "beta")
	if err := os.MkdirAll(beta, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(beta, "AGENTS.md"), []byte("Sign as beta."), 0o600); err != nil {
		t.Fatal(err)
	}
	// The panel offers the folders that conversations work in.
	if _, err := d.client.NewSession(t.Context(), contract.NewSession{Workspace: beta}); err != nil {
		t.Fatal(err)
	}
	d.app.ToggleSidebar()

	turn := func(say, touch, done, rule string, shows ...string) {
		t.Helper()
		d.say(say, 0, ui.KeyEnter)
		call := d.asked()
		call.wantHolds(t, rule)
		call.runs(t, touch, "touch "+touch)
		d.asked().reply <- testkit.Text(done)
		d.until(append(shows, done)...)
		d.over()
	}
	turn("Start here", "first", "Started.", "Sign as alpha.")
	d.file("first")

	d.moves(filepath.Base(d.workspace), "beta")
	turn("Go on there", "second", "Moved.", "Sign as beta.", "Now working in beta", "Rules changed")
	d.moves("beta", "No folder")
	turn("Now think alone", "third", "Alone.", "Now think alone", "Now working without a folder")

	for file, dir := range map[string]string{"second": beta, "third": filepath.Join(d.data, "workspace")} {
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			t.Errorf("the command did not run where the window said: %v", err)
		}
	}
}
