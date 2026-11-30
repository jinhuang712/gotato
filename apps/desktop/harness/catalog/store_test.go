package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// Refresh fetches the source with a plain GET, keeps it, and makes it the
// catalog in use, here and in a Store opened later on the same directory; a
// failed fetch changes nothing.
func TestRefreshReplacesTheCatalog(t *testing.T) {
	raw := source(t)
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("User-Agent") != userAgent || r.Header.Get("Authorization") != "" {
			t.Errorf("fetch = %s %v", r.Method, r.Header)
		}
		if fail.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	dir := t.TempDir()
	s := NewStore(StoreConfig{Dir: dir, Source: server.URL})
	before, err := s.Catalog()
	if err != nil || len(before.Providers) < 100 {
		t.Fatalf("before a refresh: %d providers (%v), want the embedded ones", len(before.Providers), err)
	}
	if _, err := s.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	for _, store := range []*Store{s, NewStore(StoreConfig{Dir: dir})} {
		if got, err := store.Catalog(); err != nil || len(got.Providers) != 5 {
			t.Errorf("after a refresh: %d providers (%v), want the source's 5", len(got.Providers), err)
		}
	}
	fail.Store(true)
	if _, err := s.Refresh(context.Background()); err == nil {
		t.Error("a failed fetch is no error")
	}
	if got, _ := s.Catalog(); len(got.Providers) != 5 {
		t.Errorf("a failed fetch left %d providers", len(got.Providers))
	}
}

// A kept copy that does not parse gives the embedded catalog and a problem.
func TestABrokenKeptCopyIsAProblem(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := NewStore(StoreConfig{Dir: dir}).Catalog()
	if err == nil || len(c.Providers) < 100 {
		t.Errorf("a broken copy = %d providers, %v", len(c.Providers), err)
	}
}
