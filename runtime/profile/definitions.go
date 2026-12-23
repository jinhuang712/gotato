package profile

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// definitions are the definitions of one kind a Registry holds, by name.
type definitions[T any] struct {
	// label is how an error names the kind, and kind the one a store keeps it
	// under.
	label, kind string
	// decode reads the document stored under name.
	decode func(name string, doc []byte) (T, error)

	mu      sync.RWMutex
	sources map[string]source[T]
}

// source is where a registered name comes from: a value, or a store.
type source[T any] struct {
	value *T
	defs  store.Definitions
}

// put registers name, in the place of what it named before.
func (d *definitions[T]) put(name string, from source[T]) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sources == nil {
		d.sources = map[string]source[T]{}
	}
	d.sources[name] = from
}

// putStored registers name as a definition read from defs.
func (d *definitions[T]) putStored(name string, defs store.Definitions) error {
	name = strings.TrimSpace(name)
	if err := store.CheckDefinitionKey(d.kind, name); err != nil {
		return invalidf("name %q: %v", name, err)
	}
	if defs == nil {
		return invalidf("%q is registered with a nil store", name)
	}
	d.put(name, source[T]{defs: defs})
	return nil
}

// lookup returns the definition registered as name: the value, or the document
// its store holds now.
func (d *definitions[T]) lookup(ctx context.Context, name string) (T, error) {
	d.mu.RLock()
	from, ok := d.sources[name]
	d.mu.RUnlock()
	var none T
	switch {
	case !ok:
		return none, fmt.Errorf("%w: %s %q", ErrNotRegistered, d.label, name)
	case from.value != nil:
		return *from.value, nil
	}
	doc, err := from.defs.LoadDefinition(ctx, d.kind, name)
	switch {
	case errors.Is(err, record.ErrNotFound):
		return none, fmt.Errorf("%w: %s %q has no document in its store", ErrNotRegistered, d.label, name)
	case err != nil:
		return none, fmt.Errorf("profile: load %s %q: %w", d.label, name, err)
	}
	return d.decode(name, doc)
}

// names lists the registered names, sorted. With none it is an empty list, which
// a JSON answer writes as [] and not null.
func (d *definitions[T]) names() []string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	names := slices.AppendSeq(make([]string, 0, len(d.sources)), maps.Keys(d.sources))
	slices.Sort(names)
	return names
}
