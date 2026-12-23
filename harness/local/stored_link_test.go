package local_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// storeUnder makes a Session whose Record says it works in workspace, as it is
// written, and returns its ID.
func storeUnder(t *testing.T, cfg local.Config, workspace string) string {
	t.Helper()
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.local.Runner().SetMetadata(t.Context(), session.ID, map[string]string{contract.SessionWorkspace: workspace}); err != nil {
		t.Fatal(err)
	}
	return session.ID
}

// A Session that was stored with the path of a link works in the folder itself
// for everyone who asks, so it stands with those made later through the link or
// beside it.
func TestASessionStoredUnderALinkIsWithThoseOfItsFolder(t *testing.T) {
	t.Parallel()
	cfg, dir := desk(t, testkit.NewFakeModel())
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	stored := storeUnder(t, cfg, link)
	s := start(t, cfg)
	defer s.close()
	folders := map[string]string{}
	for asked, from := range map[string]string{link: "one opened through the link", dir: "one opened in the folder"} {
		made, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: asked})
		if err != nil {
			t.Fatal(err)
		}
		folders[from] = made.Workspace
	}
	read, err := s.client.Session(t.Context(), stored)
	if err != nil {
		t.Fatal(err)
	}
	folders["the stored one, read alone"] = read.Workspace
	if folders["the stored one, for its tools"], err = s.local.Workspace(models.SessionID(stored)); err != nil {
		t.Fatal(err)
	}
	copied, err := s.client.Fork(t.Context(), stored, contract.Fork{})
	if err != nil {
		t.Fatal(err)
	}
	folders["a copy of the stored one"] = copied.Workspace
	list, err := s.client.Sessions(t.Context())
	if err != nil || len(list) != 4 {
		t.Fatalf("Sessions = %d, %v, want 4", len(list), err)
	}
	for _, session := range list {
		folders["listed "+session.ID] = session.Workspace
	}
	for which, folder := range folders {
		if folder != dir {
			t.Errorf("%s works in %q, want %q", which, folder, dir)
		}
	}
}
