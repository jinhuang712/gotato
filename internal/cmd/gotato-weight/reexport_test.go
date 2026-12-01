package main

import "testing"

// A re-export counts only in the package that declares the name; a name that
// is set to another name, or a function that does more than return the call,
// counts where it stands.
func TestAReexportCountsOnlyWhereItIsDeclared(t *testing.T) {
	src := parse(t, "gotato", "types.go", `package gotato
import "example.com/mod/core"
type Message = core.Message
type Renamed = core.Message
type Own struct{}
const RoleUser = core.RoleUser
const Other = core.RoleUser
const Typed core.Role = core.RoleUser
func TextOf(m Message) string { return core.TextOf(m) }
func NewFuncTool[In any](name string) error { return core.NewFuncTool[In](name) }
func Wrap(m Message) string { return core.TextOf(m) }
func Two(m Message) string { _ = m; return core.Two(m) }`)
	var w weight
	count(src, &index{}, &w)
	if got := w.kinds[kindType]; got != 2 {
		t.Errorf("types = %d, want 2 (Renamed, Own)", got)
	}
	if got := w.kinds[kindValue]; got != 2 {
		t.Errorf("values = %d, want 2 (Other, Typed)", got)
	}
	if got := w.kinds[kindCall]; got != 2 {
		t.Errorf("calls = %d, want 2 (Wrap, Two)", got)
	}
}
