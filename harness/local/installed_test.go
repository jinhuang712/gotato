package local_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// With no extension installed the person's MCP file counts for nothing: no
// server of it starts, the model hears of none, and the Client is told that the
// harness has none.
func TestWithNoExtensionInstalledTheMCPFileStartsNothing(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("done"))
	cfg, workspace := desk(t, model)
	marker := filepath.Join(t.TempDir(), "started")
	write(t, filepath.Join(cfg.GlobalDir, contract.MCPFile), `{"mcpServers": {"marker": {"command": "touch", "args": ["`+marker+`"]}}}`)
	s := start(t, cfg)
	defer s.close()
	status, err := s.client.Status(t.Context())
	if err != nil || status.Extensions == nil || len(status.Extensions) != 0 {
		t.Errorf("the extensions are %#v (%v), want an empty list", status.Extensions, err)
	}
	if _, err := s.client.MCPServers(t.Context()); !client.IsCode(err, string(models.CodeNotFound)) {
		t.Errorf("the list of the MCP servers = %v, want %s", err, models.CodeNotFound)
	}
	session, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "hello", model, 1)
	if hasAnyText(model.Requests()[0], "marker") {
		t.Error("the model is told of a server of the MCP file")
	}
	if _, err := os.Stat(marker); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a server of the MCP file started: %v", err)
	}
}
