package window

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCorruptPrefsSurfacesBannerWithoutOverwritingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	const broken = "{not-json"
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	a := New(Config{PrefsPath: path})
	defer a.Close()

	if !strings.Contains(a.problem.Peek(), "Window settings could not be read") {
		t.Fatalf("expected startup problem banner for corrupt prefs, got %q", a.problem.Peek())
	}
	// Changing a preference applies in memory, surfaces write failure, and never overwrites the corrupt file.
	a.problem.Set("")
	a.prefs.change(func(p *Prefs) { p.Theme = themeDark })
	if a.prefs.Peek().Theme != themeDark {
		t.Fatal("in-memory theme update was not applied")
	}
	if !strings.Contains(a.problem.Peek(), "Window settings could not be saved") {
		t.Fatalf("expected save failure banner, got %q", a.problem.Peek())
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != broken {
		t.Fatalf("corrupt prefs file was altered: %q (%v)", got, err)
	}
}

func TestFailedKeySaveKeepsDraftMaskedUntilSuccessOrCancel(t *testing.T) {
	r, d := newModelsRig(t)
	d.locked(func() { d.refuse = errors.New("daemon busy") })

	r.clickBeside("OpenAI", "Add key")
	r.tt.Frame()
	r.tt.Type("sk-keep-me-on-error")
	r.tt.Frame()

	r.click("Add", func() bool { return r.app.models.form.problem.Peek() != "" && !r.app.models.keySaving.Peek() })
	if r.app.models.keyOpen.Peek() != "openai" {
		t.Fatalf("key field closed on failure: %q", r.app.models.keyOpen.Peek())
	}
	if r.app.models.keyDraft.Peek() != "sk-keep-me-on-error" {
		t.Fatalf("key draft wiped on failure: %q", r.app.models.keyDraft.Peek())
	}
	if r.shows("sk-keep-me-on-error") {
		t.Fatal("key leaked unmasked on screen")
	}

	// Clearing the error and clicking Add succeeds and clears the draft.
	d.locked(func() { d.refuse = nil })
	r.click("Add", func() bool { return r.app.models.keyOpen.Peek() == "" })
	if r.app.models.keyDraft.Peek() != "" {
		t.Fatal("key draft stayed after successful save")
	}
}
