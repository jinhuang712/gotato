package rules

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestStoreCRUDRevisionAndSymlinkProtection(t *testing.T) {
	root := t.TempDir()
	store := NewStore()
	missing := ""

	saved, err := store.Save(SaveRequest{
		Layer: LayerGlobal, RootDir: root, Slug: "ask-before-push",
		Rule:             Rule{Description: "Ask before push", Required: true, Priority: PriorityHigh, Enabled: true, Body: "Always ask first."},
		ExpectedRevision: &missing,
	})
	if err != nil {
		t.Fatalf("Save create: %v", err)
	}
	if saved.Key != RuleKey(LayerGlobal, root, "ask-before-push") {
		t.Fatalf("key = %q", saved.Key)
	}
	// Non-clobbering create rejects duplicate.
	if _, err := store.Save(SaveRequest{
		Layer: LayerGlobal, RootDir: root, Slug: "ask-before-push",
		Rule: Rule{Required: true, Priority: PriorityHigh, Enabled: true, Body: "Dup"}, ExpectedRevision: &missing,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate create err = %v, want ErrConflict", err)
	}

	// Toggle enabled with matching revision.
	rev := saved.Revision
	toggled, err := store.SetEnabled(LayerGlobal, root, "ask-before-push", false, &rev)
	if err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if toggled.Enabled {
		t.Fatal("expected rule to be disabled")
	}
	// Stale revision returns conflict.
	if _, err := store.SetEnabled(LayerGlobal, root, "ask-before-push", true, &rev); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale SetEnabled err = %v, want ErrConflict", err)
	}

	// Delete with current revision.
	curRev := toggled.Revision
	if err := store.Delete(LayerGlobal, root, "ask-before-push", &curRev); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, _, err := store.Get(LayerGlobal, root, "ask-before-push"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after delete err = %v, want ErrNotFound", err)
	}
}

func TestScanDirAndStoreRejectSymlinkEscapes(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(secret, []byte("secret rule\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rulesDir := filepath.Join(ws, ".gotato", "rules")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(rulesDir, "escape.md")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	found, problems := ScanDir(LayerWorkspace, ws)
	if len(found) != 0 {
		t.Fatalf("found symlinked rule: %+v", found)
	}
	if len(problems) == 0 || !strings.Contains(problems[0], "symlink") {
		t.Fatalf("expected symlink problem, got %v", problems)
	}
	store := NewStore()
	if _, err := store.Save(SaveRequest{
		Layer: LayerWorkspace, RootDir: ws, Slug: "escape",
		Rule: Rule{Required: true, Priority: PriorityNormal, Enabled: true, Body: "overwrite"},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Save over symlink err = %v, want ErrInvalid", err)
	}

	// Symlinked .gotato/rules directory must also be rejected.
	ws2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws2, ".gotato"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(ws2, ".gotato", "rules")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := store.Save(SaveRequest{
		Layer: LayerWorkspace, RootDir: ws2, Slug: "ok",
		Rule: Rule{Required: true, Priority: PriorityNormal, Enabled: true, Body: "x"},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Save into symlinked dir err = %v, want ErrInvalid", err)
	}

	// Symlinked .rules.lock must also be rejected without following the symlink.
	ws3 := t.TempDir()
	ws3Rules := filepath.Join(ws3, ".gotato", "rules")
	if err := os.MkdirAll(ws3Rules, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideLock := filepath.Join(outside, "pwned.lock")
	if err := os.Symlink(outsideLock, filepath.Join(ws3Rules, lockFileName)); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := store.Save(SaveRequest{
		Layer: LayerWorkspace, RootDir: ws3, Slug: "ok",
		Rule: Rule{Required: true, Priority: PriorityNormal, Enabled: true, Body: "x"},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Save with symlinked lock err = %v, want ErrInvalid", err)
	}
	if _, err := os.Stat(outsideLock); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("symlinked lock created outside target: err=%v", err)
	}
}

func TestStoreSetEnabledChecksSizeLimitAndDeletedConflict(t *testing.T) {
	root := t.TempDir()
	store := NewStore()
	rulesDir := filepath.Join(root, GlobalSubdir)
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	nearMax := strings.Repeat("a", maxRuleFileBytes-5)
	if err := os.WriteFile(filepath.Join(rulesDir, "huge.md"), []byte(nearMax), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetEnabled(LayerGlobal, root, "huge", false, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("SetEnabled over size limit err = %v, want ErrInvalid", err)
	}

	// Checked SetEnabled or Delete against a missing rule returns ErrConflict, not ErrNotFound.
	stale := "deadbeef"
	if _, err := store.SetEnabled(LayerGlobal, root, "gone", false, &stale); !errors.Is(err, ErrConflict) {
		t.Fatalf("checked SetEnabled missing err = %v, want ErrConflict", err)
	}
	if err := store.Delete(LayerGlobal, root, "gone", &stale); !errors.Is(err, ErrConflict) {
		t.Fatalf("checked Delete missing err = %v, want ErrConflict", err)
	}
}

func TestStoreConcurrentCreatesSerializeWithSingleWinner(t *testing.T) {
	root := t.TempDir()
	store := NewStore()
	const workers = 8
	var wg sync.WaitGroup
	wins := make(chan int, workers)
	conflicts := make(chan int, workers)
	for range workers {
		wg.Go(func() {
			missing := ""
			_, err := store.Save(SaveRequest{
				Layer: LayerGlobal, RootDir: root, Slug: "race-rule",
				Rule: Rule{Required: true, Priority: PriorityNormal, Enabled: true, Body: "once"}, ExpectedRevision: &missing,
			})
			switch {
			case err == nil:
				wins <- 1
			case errors.Is(err, ErrConflict):
				conflicts <- 1
			default:
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
	wg.Wait()
	if len(wins) != 1 || len(conflicts) != workers-1 {
		t.Fatalf("wins=%d conflicts=%d, want 1 and %d", len(wins), len(conflicts), workers-1)
	}
}
