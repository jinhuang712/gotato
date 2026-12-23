package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/models/catalog"
)

// The command writes what the package reads: the trimmed catalog, gzipped, in
// the catalog's own form.
func TestTheSnapshotWrittenIsRead(t *testing.T) {
	dir := t.TempDir()
	from, out := filepath.Join(dir, "api.json"), filepath.Join(dir, catalog.SnapshotFile)
	source := `{"acme": {"name": "Acme", "env": ["ACME_KEY"], "npm": "@ai-sdk/openai-compatible", "api": "https://acme.test/v1",
	  "models": {"m": {"name": "M", "tool_call": true, "limit": {"context": 1000}}}}}`
	if err := os.WriteFile(from, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(from, out); err != nil {
		t.Fatal(err)
	}
	packed, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	c, err := catalog.Parse(raw)
	if err != nil || c.Providers["acme"].Models["m"].Window != 1000 {
		t.Errorf("the snapshot = %+v, %v", c, err)
	}
}
