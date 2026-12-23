package storetest_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/runtime/store"
	"github.com/jinhuang712/gotato/runtime/store/storetest"
)

func TestMemoryDefinitions(t *testing.T) {
	storetest.RunDefinitions(t, func() (storetest.OpenDefinitions, func(), error) {
		shared := store.NewMemoryDefinitions()
		return func() store.Definitions { return shared }, nil, nil
	})
}

func TestFileDefinitions(t *testing.T) {
	storetest.RunDefinitions(t, func() (storetest.OpenDefinitions, func(), error) {
		dir := t.TempDir()
		return func() store.Definitions {
			d, err := store.NewFileDefinitions(dir)
			if err != nil {
				t.Fatal(err)
			}
			return d
		}, nil, nil
	})
}

// panicking is a store of definitions with a fault of its own.
type panicking struct{ *store.MemoryDefinitions }

func (panicking) SaveDefinition(context.Context, string, string, []byte) error { panic("no table") }

// A store that panics fails the check it panicked in, and the others still run.
func TestAPanicOfADefinitionsStoreIsAFailureOfItsCheck(t *testing.T) {
	problems := storetest.CheckDefinitions(t.Context(), func() (storetest.OpenDefinitions, func(), error) {
		return func() store.Definitions { return panicking{store.NewMemoryDefinitions()} }, nil, nil
	})
	if len(problems) < 2 || !strings.Contains(problems[0].Error(), "no table") {
		t.Fatalf("problems = %v, want each check that saves to report the panic", problems)
	}
}
