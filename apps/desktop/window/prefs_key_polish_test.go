package window

import (
	"context"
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

	if !strings.Contains(a.windowProblem.Peek(), "Window settings could not be read") {
		t.Fatalf("expected startup problem banner for corrupt prefs, got %q", a.windowProblem.Peek())
	}
	// Changing a preference applies in memory, never overwrites the corrupt file,
	// and does not repeatedly nag once the startup warning is dismissed.
	a.windowProblem.Set("")
	a.prefs.change(func(p *Prefs) { p.Theme = themeDark })
	if a.prefs.Peek().Theme != themeDark {
		t.Fatal("in-memory theme update was not applied")
	}
	if got := a.windowProblem.Peek(); got != "" {
		t.Fatalf("corrupt prefs nagged on subsequent update: %q", got)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != broken {
		t.Fatalf("corrupt prefs file was altered: %q (%v)", got, err)
	}
}

func TestHealthyPrefsWriteFailureSurfacesBanner(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "window.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := New(Config{PrefsPath: path})
	defer a.Close()

	if a.windowProblem.Peek() != "" {
		t.Fatalf("unexpected startup problem: %q", a.windowProblem.Peek())
	}
	// Replace healthy prefs file with a directory so subsequent saves fail.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	a.prefs.change(func(p *Prefs) { p.Theme = themeDark })
	if !strings.Contains(a.windowProblem.Peek(), "Window settings could not be saved") {
		t.Fatalf("expected save failure banner, got %q", a.windowProblem.Peek())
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

type blockingSetKeyDaemon struct {
	*modelsDaemon
	started chan string
	release chan struct{}
}

func (b *blockingSetKeyDaemon) SetKey(ctx context.Context, provider, key string) error {
	b.started <- provider
	select {
	case <-b.release:
		return b.modelsDaemon.SetKey(ctx, provider, key)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestLateKeySaveAcrossProvidersDoesNotClobberNewDraft(t *testing.T) {
	r, d := newModelsRig(t)
	bd := &blockingSetKeyDaemon{modelsDaemon: d, started: make(chan string, 1), release: make(chan struct{})}
	r.app.daemon.backend = bd

	// Start saving a key for OpenAI.
	r.clickBeside("OpenAI", "Add key")
	r.tt.Frame()
	r.tt.Type("sk-openai-slow")
	r.tt.Frame()
	if err := r.tt.Click("Add"); err != nil {
		t.Fatalf("click Add: %v", err)
	}
	r.tt.Frame()
	if got := <-bd.started; got != "openai" {
		t.Fatalf("expected openai SetKey start, got %q", got)
	}
	if !r.app.models.keySaving.Peek() {
		t.Fatal("expected keySaving true while SetKey is in flight")
	}

	// User cancels OpenAI and opens OpenRouter to enter a different key.
	if err := r.tt.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel: %v", err)
	}
	r.tt.Frame()
	r.clickBeside("OpenRouter", "Add key")
	r.tt.Frame()
	r.tt.Type("sk-or-new-draft")
	r.tt.Frame()

	// Now the slow OpenAI save succeeds and reloads the catalog.
	wordsBefore := r.app.catalog.words.Peek()
	close(bd.release)
	r.until("slow OpenAI save completes", func() bool { return r.app.catalog.words.Peek() > wordsBefore })
	r.tt.Frame()

	if got := r.app.models.keyOpen.Peek(); got != "openrouter" {
		t.Fatalf("late OpenAI save closed OpenRouter key field: keyOpen=%q", got)
	}
	if got := r.app.models.keyDraft.Peek(); got != "sk-or-new-draft" {
		t.Fatalf("late OpenAI save wiped OpenRouter draft: keyDraft=%q", got)
	}
}
