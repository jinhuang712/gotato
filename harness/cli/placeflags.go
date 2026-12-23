package cli

import (
	"flag"
	"fmt"
	"strings"
)

// placeFlags are the flags that say where a session goes on: its folder, its
// title, and the point up to which a copy holds the history. The marks say
// which were given, which an empty value does not tell.
type placeFlags struct {
	dir, before, title                 string
	at                                 uint64
	dirSet, atSet, beforeSet, titleSet bool
}

// notePlace marks the flags of f that were given.
func (p *placeFlags) notePlace(f *flag.FlagSet) {
	p.dirSet = flagVisited(f, "cd") || flagVisited(f, "C")
	p.atSet, p.beforeSet, p.titleSet = flagVisited(f, "at"), flagVisited(f, "before"), flagVisited(f, "title")
}

// check refuses a flag that was given with nothing in it, and two that name
// one point.
func (p placeFlags) check() error {
	for _, f := range []struct {
		given          bool
		value, problem string
	}{
		{p.dirSet, p.dir, "--cd requires a directory"},
		{p.beforeSet, p.before, "--before requires a message ID"},
		{p.titleSet, p.title, "--title must not be blank"},
	} {
		if f.given && strings.TrimSpace(f.value) == "" {
			return fmt.Errorf("%w: %s", ErrUsage, f.problem)
		}
	}
	if p.atSet && p.at == 0 {
		return fmt.Errorf("%w: --at must be positive", ErrUsage)
	}
	if p.beforeSet && p.atSet {
		return fmt.Errorf("%w: choose --before or --at, not both", ErrUsage)
	}
	return nil
}
