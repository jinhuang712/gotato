package local_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// A folder that a Workspace binds by a link is the folder itself: its rules are
// given for its files by either path, and are listed once beside those of a
// conversation in the folder.
func TestTheRulesOfAFolderBoundByALink(t *testing.T) {
	t.Parallel()
	target, link := t.TempDir(), filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(target, ".gotato", "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(target, ".gotato", "rules", "notes.md"), "---\npaths: [\"*.txt\"]\n---\nKeep notes short.\n")
	write(t, filepath.Join(target, "note.txt"), "A note.\n")
	for name, path := range map[string]string{"by the link": link, "by its real path": target} {
		t.Run(name, func(t *testing.T) {
			model := testkit.NewFakeModel(
				testkit.ToolCalls(call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: filepath.Join(path, "note.txt")})),
				testkit.Text("read"),
			)
			cfg, _ := desk(t, model)
			s := start(t, cfg)
			defer s.close()
			info, err := s.client.NewWorkspace(t.Context(), contract.NewWorkspace{Name: "Linked", Folders: []string{link}})
			if err != nil {
				t.Fatal(err)
			}
			session, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: info.Dir})
			if err != nil {
				t.Fatal(err)
			}
			s.run(session.ID, "read the note", model, 2)
			if n := countNoticesContaining(model.Requests()[1], "<system:rules_activated>", "Keep notes short."); n != 1 {
				t.Errorf("the rule reached the model %d times, want once", n)
			}
			if _, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: target}); err != nil {
				t.Fatal(err)
			}
			list, err := s.client.RulesEverywhere(t.Context())
			if err != nil || len(list.Rules) != 1 || list.Rules[0].Source != info.Folders[0].Dir {
				t.Errorf("the rules of everywhere = %+v, %v, want the one rule once", list.Rules, err)
			}
		})
	}
}
