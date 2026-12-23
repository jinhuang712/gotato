package cli

import (
	"flag"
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

// note marks the flags of f that were given.
func (p *placeFlags) note(f *flag.FlagSet) {
	p.dirSet, p.titleSet = given(f, "cd"), given(f, "title")
	p.atSet, p.beforeSet = given(f, "at"), given(f, "before")
}

// check refuses a flag that was given with nothing in it, and two that name
// one point.
func (p *placeFlags) check() error {
	for _, f := range []struct {
		given          bool
		value, problem string
	}{
		{p.dirSet, p.dir, "--cd requires a directory"},
		{p.beforeSet, p.before, "--before requires a message ID"},
		{p.titleSet, p.title, "--title must not be blank"},
	} {
		if f.given && strings.TrimSpace(f.value) == "" {
			return usagef("%s", f.problem)
		}
	}
	if p.atSet && p.at == 0 {
		return usagef("--at must be positive")
	}
	if p.beforeSet && p.atSet {
		return usagef("choose --before or --at, not both")
	}
	return nil
}
