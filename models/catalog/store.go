package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// FileName is the name of the copy of the catalog a Store keeps in its
// directory.
const FileName = "catalog.json"

// userAgent is the User-Agent of a fetch: the program, nothing about the
// person.
const userAgent = "gotato-desktop"

// maxSourceBytes is the largest source a fetch reads.
const maxSourceBytes = 64 << 20

// dirMode is the permission of a directory the Store makes: the person's
// only.
const dirMode = 0o700

// fetchTimeout bounds one fetch of the source.
const fetchTimeout = time.Minute

// StoreConfig is what a Store is built from.
type StoreConfig struct {
	// Dir is where the fetched copy is kept. Empty keeps it in memory only.
	Dir string
	// Source is the URL a refresh fetches. Empty is SourceURL.
	Source string
	// Client sends the fetch. Nil is a client with a timeout of a minute.
	Client *http.Client
}

// Store is the catalog in use: the copy fetched last, which wins, else the
// embedded one. It holds every provider but the models of only the
// providers last asked for, and reads the catalog again when they change.
type Store struct {
	cfg StoreConfig

	mu      sync.Mutex
	loaded  bool
	current Catalog
	// kept are the IDs of the providers whose models current holds.
	kept    []string
	problem error
	// fetched is the catalog of a Refresh of a Store with no directory.
	fetched *Catalog
}

// NewStore returns the Store of cfg. It reads nothing yet.
func NewStore(cfg StoreConfig) *Store {
	if cfg.Source == "" {
		cfg.Source = SourceURL
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: fetchTimeout}
	}
	return &Store{cfg: cfg}
}

// Lean is the catalog in use with the models of only the providers keep
// accepts; nil keep accepts none. A kept copy that cannot be read gives the
// embedded catalog and the error that says why.
func (s *Store) Lean(keep func(id string, p Provider) bool) (Catalog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		s.current, s.problem = s.read(nil)
		s.loaded = true
	}
	var kept []string
	for _, id := range slices.Sorted(maps.Keys(s.current.Providers)) {
		if keep != nil && keep(id, s.current.Providers[id]) {
			kept = append(kept, id)
		}
	}
	if !slices.Equal(kept, s.kept) {
		s.current, s.problem = s.read(kept)
		s.kept = kept
	}
	return s.current, s.problem
}

// read reads the catalog in use with the models of the providers of ids:
// the kept copy, or the embedded catalog when there is none.
func (s *Store) read(ids []string) (Catalog, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	if s.fetched != nil {
		return *s.fetched, nil
	}
	if s.cfg.Dir == "" {
		return scanEmbedded(want), nil
	}
	path := filepath.Join(s.cfg.Dir, FileName)
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return scanEmbedded(want), nil
	}
	if err != nil {
		return scanEmbedded(want), fmt.Errorf("catalog: read %s: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	c, err := scan(file, want)
	if err != nil {
		return scanEmbedded(want), fmt.Errorf("catalog: read %s: %w", path, err)
	}
	// [DATA-LOSS] a copy kept before Gotato stated a fact of its own, such as which models bind reasoning, would be read without it.
	return withOwnFacts(c), nil
}

// Refresh fetches the source again, keeps it, and makes it the catalog in
// use. On a failure the catalog in use stays as it was.
func (s *Store) Refresh(ctx context.Context) (Catalog, error) {
	c, err := s.fetch(ctx)
	if err != nil {
		return Catalog{}, err
	}
	if err := s.keep(c); err != nil {
		return Catalog{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.Dir == "" {
		s.fetched = &c
	}
	s.loaded, s.kept = false, nil
	return c, nil
}

// fetch reads the source and trims it.
func (s *Store) fetch(ctx context.Context) (Catalog, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.Source, nil)
	if err != nil {
		return Catalog{}, fmt.Errorf("catalog: fetch: %w", err)
	}
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept", "application/json")
	response, err := s.cfg.Client.Do(request)
	if err != nil {
		return Catalog{}, fmt.Errorf("catalog: fetch: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return Catalog{}, fmt.Errorf("catalog: fetch: the source answered %s", response.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxSourceBytes))
	if err != nil {
		return Catalog{}, fmt.Errorf("catalog: fetch: %w", err)
	}
	c, err := FromModelsDev(raw)
	if err != nil {
		return Catalog{}, err
	}
	// [DATA-LOSS] an answer with no provider never replaces the catalog in use.
	if len(c.Providers) == 0 {
		return Catalog{}, errors.New("catalog: fetch: the source names no provider a wire fits")
	}
	return c, nil
}

// keep writes c to the directory, whole or not at all.
func (s *Store) keep(c Catalog) error {
	if s.cfg.Dir == "" {
		return nil
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("catalog: keep: %w", err)
	}
	if err := os.MkdirAll(s.cfg.Dir, dirMode); err != nil {
		return fmt.Errorf("catalog: keep: %w", err)
	}
	temp, err := os.CreateTemp(s.cfg.Dir, FileName+".*")
	if err != nil {
		return fmt.Errorf("catalog: keep: %w", err)
	}
	_, err = temp.Write(raw)
	err = errors.Join(err, temp.Close())
	if err == nil {
		err = os.Rename(temp.Name(), filepath.Join(s.cfg.Dir, FileName))
	}
	if err != nil {
		// [DATA-LOSS] a half-written copy never stays beside the kept one.
		_ = os.Remove(temp.Name())
		return fmt.Errorf("catalog: keep: %w", err)
	}
	return nil
}
