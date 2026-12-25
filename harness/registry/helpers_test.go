package registry

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// layout is a Global directory and a workspace, both empty, for one test.
type layout struct {
	global    string
	workspace string
}

func newLayout(t *testing.T) layout {
	t.Helper()
	root := t.TempDir()
	l := layout{global: filepath.Join(root, "global"), workspace: filepath.Join(root, "work")}
	for _, dir := range []string{l.global, l.workspace} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

func (l layout) registry() *Registry { return New(Config{GlobalDir: l.global}) }

// writeFile writes content at path, creating its directories.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// touch moves a file's modification time forward by step, so a change is
// seen however coarse the file system's clock is.
func touch(t *testing.T, path string, step int) {
	t.Helper()
	at := time.Date(2030, 1, 1, 0, 0, step, 0, time.UTC)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func skillFile(name, description, body string) string {
	front := "---\n"
	if name != "" {
		front += "name: " + name + "\n"
	}
	if description != "" {
		front += "description: " + description + "\n"
	}
	return front + "---\n" + body
}

func current(t *testing.T, r *Registry, workspace string) *Snapshot {
	t.Helper()
	snap, err := r.Current(workspace)
	if err != nil {
		t.Fatalf("Current: %v", err)
	}
	return snap
}

func skillNamed(snap *Snapshot, name string) (Skill, bool) {
	i := slices.IndexFunc(snap.Skills, func(s Skill) bool { return s.Name == name })
	if i < 0 {
		return Skill{}, false
	}
	return snap.Skills[i], true
}

func bodyOf(snap *Snapshot, name string) (string, error) {
	skill, ok := skillNamed(snap, name)
	if !ok {
		return "", errors.New("no skill named " + name)
	}
	return skill.Body, nil
}

// toldFiles are the texts of the files of instructions that the model is given.
func toldFiles(snap *Snapshot) []string {
	var texts []string
	for fact, text := range wording.Facts(models.Message{Notice: &models.NoticeInfo{}, Parts: snap.WorkspaceContext}) {
		if fact.Rule != nil && fact.Rule.Slug == "" {
			texts = append(texts, text)
		}
	}
	return texts
}

// pinnedBy is the Snapshot a Session's Run holds, or nil.
func (r *Registry) pinnedBy(session models.SessionID) *Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.pins[session]; p != nil {
		return p.snap
	}
	return nil
}
