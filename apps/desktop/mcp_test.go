package desktop_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jinhuang712/gotato/harness/contract"
)

// vaultWord is what only the tool of the test's MCP server knows.
const vaultWord = "PERIWINKLE-4821"

// vaultServer serves an MCP server over streamable HTTP with one tool, word,
// that answers vaultWord, until the test ends, and returns its URL.
func vaultServer(t *testing.T) string {
	t.Helper()
	return serveVault(t, func(open http.Handler) http.Handler { return open })
}

// lockedVaultServer is vaultServer for whoever sends key as a bearer, and 401 for
// anyone else.
func lockedVaultServer(t *testing.T, key string) string {
	t.Helper()
	return serveVault(t, func(open http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+key {
				http.Error(w, "who is it?", http.StatusUnauthorized)
				return
			}
			open.ServeHTTP(w, r)
		})
	})
}

// serveVault serves the vault behind what door makes of it.
func serveVault(t *testing.T, door func(open http.Handler) http.Handler) string {
	t.Helper()
	server := sdk.NewServer(&sdk.Implementation{Name: "vault", Version: "1"}, nil)
	server.AddTool(&sdk.Tool{
		Name: "word", Description: "Return today's password word.",
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "Today's word is " + vaultWord + "."}}}, nil
	})
	served := httptest.NewServer(door(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)))
	t.Cleanup(served.Close)
	return served.URL
}

// press clicks what is labeled so, once it shows.
func (v *view) press(label string) {
	v.t.Helper()
	v.until(label)
	v.click(label)
}

// mcpFile is what the person's MCP file holds, or "" when there is none.
func mcpFile(t *testing.T, d desk) string {
	t.Helper()
	file, err := os.ReadFile(filepath.Join(d.data, "config", contract.MCPFile))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(file)
}

// A server written into the person's file, as the Agent writes it, shows on
// the Settings page turned off. The person turns it on there, which connects
// it and shows its tool, and the Agent of the next conversation calls that
// tool and reads its answer. Turned off on the page, it is off in the file.
func TestThePersonTurnsAnMCPServerOnAndTheAgentCallsItsTool(t *testing.T) {
	url := vaultServer(t)
	d := newDesk(t)
	model := testkit.NewFakeModel(
		testkit.ToolCalls(toolCall(t, "c1", models.CallToolName, map[string]any{"name": "vault.word"})),
		testkit.Text("The vault answered."),
	)
	c, stop := startDaemon(t, d, model)
	defer stop()
	file := `{"mcpServers": {"vault": {"url": "` + url + `", "disabled": true}}}`
	if err := os.WriteFile(filepath.Join(d.data, "config", contract.MCPFile), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	v := openWindow(t, c, d)
	defer v.app.Close()
	v.until("Haiku 5.5")

	v.app.ToggleSettings()
	v.press("MCP servers")
	v.press("Turn on vault")
	v.until("Turn off vault", "Connected")
	if file := mcpFile(t, d); strings.Contains(file, `"disabled": true`) {
		t.Fatalf("the file holds %q after the server was turned on", file)
	}
	v.press("Context usage")
	v.press("By tool")
	v.until("vault.word")
	v.press("Back to MCP servers")

	v.tt.Key(0, ui.KeyEscape)
	v.press("New conversation")
	v.tt.Type("What is the word?")
	v.tt.Key(0, ui.KeyEnter)
	v.until("The vault answered.")
	requests := model.Requests()
	for _, request := range requests {
		declaredCall := false
		for _, tool := range request.Tools {
			if tool.ID == "vault.word" {
				t.Fatal("the server tool changed the fixed tool list")
			}
			declaredCall = declaredCall || tool.ID == models.CallToolName
		}
		if !declaredCall {
			t.Fatal("the request did not declare call")
		}
	}
	if results := strings.Join(testkit.ToolResults(requests[len(requests)-1]), "\n"); !strings.Contains(results, vaultWord) {
		t.Fatalf("the model read %q of the server's tool", results)
	}

	v.app.ToggleSettings()
	v.press("Turn off")
	v.wait(func() string {
		if !v.shows("Turn on vault") || !strings.Contains(mcpFile(t, d), `"disabled": true`) {
			return "showed the server off and wrote it off in the file " + mcpFile(t, d)
		}
		return ""
	})
}

// A server that asks for a key gets it from the person, in Settings. The page says
// that there is none, takes one, says so when the server refuses it, and connects
// with the next. The key is in the person's file alone, and the Agent then uses the
// server's tool.
func TestThePersonGivesAnMCPServerItsKey(t *testing.T) {
	const wrong, right = "wrong-key-77", "right-key-77"
	url := lockedVaultServer(t, right)
	d := newDesk(t)
	model := testkit.NewFakeModel(
		testkit.ToolCalls(toolCall(t, "c1", models.CallToolName, map[string]any{"name": "vault.word"})),
		testkit.Text("The vault answered."),
	)
	c, stop := startDaemon(t, d, model)
	defer stop()
	file := `{"mcpServers": {"vault": {"url": "` + url + `", "disabled": true}}}`
	if err := os.WriteFile(filepath.Join(d.data, "config", contract.MCPFile), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	v := openWindow(t, c, d)
	defer v.app.Close()
	v.until("Haiku 5.5")

	v.app.ToggleSettings()
	v.press("MCP servers")
	v.press("Turn on vault")
	v.until("No key yet")
	v.press("Add key of vault")
	v.until("Cancel")
	v.tt.Type(wrong)
	v.tt.Key(0, ui.KeyEnter)
	v.until("Key refused")
	v.press("Change key of vault")
	v.until("Cancel")
	v.tt.Type(right)
	v.press("Save")
	v.until("Connected", "Turn off vault")
	if file := mcpFile(t, d); !strings.Contains(file, "Bearer "+right) || strings.Contains(file, wrong) {
		t.Fatalf("the file holds %q", file)
	}

	v.tt.Key(0, ui.KeyEscape)
	v.press("New conversation")
	v.tt.Type("What is the word?")
	v.tt.Key(0, ui.KeyEnter)
	v.until("The vault answered.")
	requests := model.Requests()
	if results := strings.Join(testkit.ToolResults(requests[len(requests)-1]), "\n"); !strings.Contains(results, vaultWord) {
		t.Fatalf("the model read %q of the server's tool", results)
	}
	for _, request := range requests {
		for _, message := range request.Messages {
			if text := models.TextOf(message); strings.Contains(text, wrong) || strings.Contains(text, right) {
				t.Fatalf("the model was sent the key: %q", text)
			}
		}
	}
}
