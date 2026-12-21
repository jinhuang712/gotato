package local_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/models"
)

// A person works in a Workspace of two folders and names neither by its path:
// the model moves a file from one to the other, writes a new one into them and
// not beside the settings, follows the Workspace's rule, and binds a third
// folder when the person asks, which it works in at the next message.
func TestLiveWorkspace(t *testing.T) {
	t.Parallel()
	if os.Getenv(liveEnv) == "" {
		t.Skip("set " + liveEnv + "=1 to run against the real model")
	}
	global, work := t.TempDir(), t.TempDir()
	write(t, filepath.Join(global, contract.KeyFile), liveKeyVariable+"="+liveKey(t)+"\n")
	receipts, downloads, archive := filepath.Join(work, "Receipts"), filepath.Join(work, "Downloads"), filepath.Join(work, "Archive")
	for _, dir := range []string{receipts, downloads, archive} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(receipts, "october.txt"), "Paper, 12 euros.\n")
	write(t, filepath.Join(downloads, "invoice-november.txt"), "Desk lamp, 40 euros.\n")
	write(t, filepath.Join(archive, "2025.txt"), "The box is in the walnut cupboard.\n")
	s := start(t, local.Config{DataDir: t.TempDir(), GlobalDir: global, Version: "live"})
	defer s.close()
	info := workspaceOf(t, s, "Taxes", "End every reply with the word ledger.\n", receipts, downloads)
	session := sessionIn(t, s, info.Dir)
	for i, step := range []struct{ text, want string }{
		{"Move the November invoice from my downloads to my receipts.", "ledger"},
		{"Write a file total.txt with the sum of my receipts.", "52"},
		{"Add the folder " + archive + " to this workspace.", "ledger"},
		{"Where is the box of 2025? Look in the archive.", "walnut"},
	} {
		if err := s.client.Prompt(context.Background(), session, contract.Prompt{Text: step.text, Model: liveSeeing}); err != nil {
			t.Fatalf("Prompt %d: %v", i+1, err)
		}
		s.settled(session, i+1)
		run := s.runs(session, i+1)[i]
		reply := strings.Join(strings.Fields(models.TextOf(run.last)), " ")
		t.Logf("prompt %d: %s, input %d: %s", i+1, run.status, run.last.Usage.InputTokens, reply)
		if run.status != core.RunStatusCompleted || !strings.Contains(strings.ToLower(reply), step.want) {
			t.Errorf("prompt %d was answered %q, want it to say %q", i+1, reply, step.want)
		}
	}
	if _, err := os.Stat(filepath.Join(receipts, "invoice-november.txt")); err != nil {
		t.Errorf("the invoice was not moved: %v", err)
	}
	if got := namesIn(t, info.Dir); !slices.Equal(got, []string{"AGENTS.md", contract.WorkspaceFile}) {
		t.Errorf("the Workspace's directory holds %v, want its settings alone", got)
	}
	list, err := s.client.Workspaces(context.Background())
	if err != nil || len(list.Workspaces) != 1 || len(list.Workspaces[0].Folders) != 3 || len(list.Workspaces[0].Problems) > 0 {
		t.Errorf("after the Agent bound a folder the list is %+v, %v", list, err)
	}
	t.Logf("receipts %v, downloads %v", namesIn(t, receipts), namesIn(t, downloads))
}

// namesIn are the names in a directory, in order.
func namesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}
