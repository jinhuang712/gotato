package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/runtime/store"
)

// A save that a crash cut off leaves a temporary file, which goes at a later
// open, as the FileStore's own do. A young one may be a live save's.
func TestFileDefinitionsSweepsOldTempFilesAtOpen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first, err := store.NewFileDefinitions(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.SaveDefinition(t.Context(), "agent", "a", []byte("doc")); err != nil {
		t.Fatal(err)
	}
	old, young := filepath.Join(dir, "agent", ".tmp-old"), filepath.Join(dir, "agent", ".tmp-young")
	touchFile(t, old, 48*time.Hour)
	touchFile(t, young, time.Minute)
	second, err := store.NewFileDefinitions(dir)
	if err != nil {
		t.Fatal(err)
	}
	if exists(old) {
		t.Error("an old temporary file survived the sweep")
	}
	if !exists(young) {
		t.Error("a young temporary file was removed")
	}
	if doc, err := second.LoadDefinition(t.Context(), "agent", "a"); err != nil || string(doc) != "doc" {
		t.Errorf("the definition after the sweep = %q, %v", doc, err)
	}
}
