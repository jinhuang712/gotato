package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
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
// embedded one.
type Store struct {
	cfg StoreConfig

	mu      sync.Mutex
	loaded  bool
	current Catalog
	problem error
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

// Catalog is the catalog in use. A kept copy that cannot be read gives the
// embedded catalog and the error that says why.
func (s *Store) Catalog() (Catalog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		s.current, s.problem = s.load()
		s.loaded = true
	}
	return s.current, s.problem
}

// load reads the kept copy, or the embedded catalog when there is none.
func (s *Store) load() (Catalog, error) {
	if s.cfg.Dir == "" {
		return Embedded(), nil
	}
	path := filepath.Join(s.cfg.Dir, FileName)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Embedded(), nil
	}
	if err != nil {
		return Embedded(), fmt.Errorf("catalog: read %s: %w", path, err)
	}
	c, err := Parse(raw)
	if err != nil {
		return Embedded(), fmt.Errorf("catalog: read %s: %w", path, err)
	}
	return c, nil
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
	s.current, s.problem, s.loaded = c, nil, true
	s.mu.Unlock()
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
