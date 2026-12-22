package desktop_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// allText is all that a request says to its model.
func allText(request models.ModelRequest) string {
	var texts []string
	for _, m := range request.Messages {
		texts = append(texts, models.TextOf(m))
	}
	return strings.Join(texts, "\n")
}

// openCardOf opens the page of a card of the Overview by its title, since rows
// can cover the rest of the card.
func (v *view) openCardOf(card string) {
	v.t.Helper()
	v.until(card)
	box, ok := v.tt.Find(card)
	if !ok {
		v.t.Fatalf("no %s in %q", card, v.tt.Texts())
	}
	v.tt.ClickAt(ui.Point{X: box.X + 14, Y: box.Y + 14})
}

// The page of the MCP servers says what a server took of the conversation. The
// person turns it off there, and the next request of this conversation tells
// the model that the tool went. The file stays as it is, and a new
// conversation has the tool.
func TestAServerIsTurnedOffForOneConversation(t *testing.T) {
	d := newDesk(t)
	model := testkit.NewFakeModel(
		testkit.ToolCalls(toolCall(t, "c1", models.CallToolName, map[string]any{"name": "vault.word"})), testkit.Text("The vault answered."),
		testkit.Text("No vault now."), testkit.Text("A vault here."),
	)
	c, stop := startDaemon(t, d, model)
	defer stop()
	file := `{"mcpServers": {"vault": {"url": "` + vaultServer(t) + `"}}}`
	if err := os.WriteFile(filepath.Join(d.data, "config", contract.MCPFile), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	v := openWindow(t, c, d)
	defer v.app.Close()
	v.until("Haiku 5.5")
	ask := func(text, reply string) string {
		t.Helper()
		v.tt.Type(text)
		v.tt.Key(0, ui.KeyEnter)
		v.until(reply)
		atRest(t, c)
		request, _ := model.LastRequest()
		return allText(request)
	}
	if got := ask("What is the word?", "The vault answered."); !strings.Contains(got, vaultWord) {
		t.Fatalf("the model read %q", got)
	}

	v.app.ToggleOverview()
	v.tt.Frame()
	v.until("1/1 connected")
	v.openCardOf("MCP servers card")
	v.until("vault", "Connected · 1 of 1 tool", "Remote", "Manage in Settings")
	v.press("Tools")
	v.until("word", "Return today's password word.")
	v.press("Servers")
	v.press("vault in this conversation")
	v.until("Off")
	v.tt.Key(0, ui.KeyEscape)
	v.until("0/1 connected")

	if got := ask("And the word now?", "No vault now."); !strings.Contains(got, "no longer: vault.word") {
		t.Errorf("the model is not told that the tool went: %q", got)
	}
	if got := mcpFile(t, d); got != file {
		t.Errorf("the switch of a conversation changed the file to %q", got)
	}
	v.press("New conversation")
	if got := ask("Is there a vault?", "A vault here."); !strings.Contains(got, "vault.word") || strings.Contains(got, "no longer: ") {
		t.Errorf("a new conversation is told %q", got)
	}
}
