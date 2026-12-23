package cli

import (
	"errors"
	"flag"
	"io"
	"strings"
	"testing"
)

func TestTheFlagsOfAPlace(t *testing.T) {
	for _, c := range []struct {
		name, args, problem string
	}{
		{"none", "", ""},
		{"all that go together", "--cd /tmp --title Copy --before m1", ""},
		{"a folder of no name", "--cd=", "--cd requires a directory"},
		{"the short folder of no name", "-C=", "--cd requires a directory"},
		{"a message of no ID", "--before=", "--before requires a message ID"},
		{"a blank title", "--title=", "--title must not be blank"},
		{"a point before the first", "--at 0", "--at must be positive"},
		{"two points", "--at 3 --before m1", "choose --before or --at, not both"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var p placeFlags
			f := flag.NewFlagSet("place", flag.ContinueOnError)
			f.SetOutput(io.Discard)
			f.StringVar(&p.dir, "cd", "", "")
			f.StringVar(&p.dir, "C", "", "")
			f.StringVar(&p.before, "before", "", "")
			f.StringVar(&p.title, "title", "", "")
			f.Uint64Var(&p.at, "at", 0, "")
			if err := f.Parse(strings.Fields(c.args)); err != nil {
				t.Fatal(err)
			}
			p.notePlace(f)
			err := p.check()
			if c.problem == "" && err != nil {
				t.Fatalf("refused: %v", err)
			}
			if c.problem != "" && (!errors.Is(err, ErrUsage) || !strings.Contains(err.Error(), c.problem)) {
				t.Fatalf("got %v, want a usage error with %q", err, c.problem)
			}
		})
	}
}
