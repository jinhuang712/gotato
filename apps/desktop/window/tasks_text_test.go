package window

import (
	"slices"
	"strings"
	"testing"
)

// plainRows are the lines of an output that comes in pieces.
func plainRows(keep int, pieces ...string) []string {
	p := plainOutput{keep: keep}
	for _, piece := range pieces {
		p.write(piece)
	}
	var out []string
	for _, row := range p.shown() {
		out = append(out, row.text)
	}
	return out
}

// An output shows with no control sequence, wherever a piece of it ends, and a
// line that was drawn again shows only its last state.
func TestPlainOutput(t *testing.T) {
	for _, c := range []struct {
		name, in string
		want     []string
	}{
		{"lines", "one\n\ntwo", []string{"one", "", "two"}},
		{"colors", "\x1b[1;31mred\x1b[0m plain\n", []string{"red plain"}},
		{"cursor moves", "a\x1b[2A\x1b[10;5Hb\x1b[?25l\n", []string{"ab"}},
		{"a title ended by a bell", "\x1b]0;my title\x07ok\n", []string{"ok"}},
		{"a link ended by ESC \\", "\x1b]8;;http://x\x1b\\text\x1b]8;;\x1b\\\n", []string{"text"}},
		{"a character set", "\x1b(Bok\x1b=\n", []string{"ok"}},
		{"a sequence that never ends", "\x1b]0;lost\nnext\n", []string{"", "next"}},
		{"Windows line ends", "one\r\ntwo\r\n", []string{"one", "two"}},
		{"a progress line", " 10%\r 50%\r100%", []string{"100%"}},
		{"a progress line at rest", " 10%\r 50%\r", []string{" 50%"}},
		{"a line erased", "old\r\x1b[Knew\x1b[2K\rlast\n", []string{"last"}},
		{"an erased rest", "kept\x1b[K\n", []string{"kept"}},
		{"a backspace", "ab\bc\n", []string{"ac"}},
		{"tabs", "a\tb\n", []string{"a       b"}},
		{"a tab after wide characters", "名字\tb\n", []string{"名字    b"}},
		{"a tab in a line drawn again", "50%\r\tb\n", []string{"        b"}},
		{"other controls", "a\x00\x07b\n", []string{"ab"}},
	} {
		if got := plainRows(1<<10, c.in); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if got := plainRows(1<<10, strings.Split(c.in, "")...); !slices.Equal(got, c.want) {
			t.Errorf("%s, one by one: %q, want %q", c.name, got, c.want)
		}
	}
}

// The first lines are dropped past what is kept, each other line keeps its
// number, and a line without end is broken.
func TestPlainOutputIsBounded(t *testing.T) {
	p := plainOutput{keep: 20}
	for range 10 {
		p.write("1234567\n")
	}
	if rows := p.shown(); len(rows) != 2 || rows[0].no != 8 || !p.cut {
		t.Errorf("kept %+v, cut %v", rows, p.cut)
	}
	if got := plainRows(1<<20, strings.Repeat("x", 2*outputLine+1)); len(got) != 3 || len(got[2]) != 1 {
		t.Errorf("a line of %d is %d lines", 2*outputLine+1, len(got))
	}
}

// The latest message is the last line that is not blank.
func TestLatestLine(t *testing.T) {
	for want, rows := range map[string][]string{"": {"", "  "}, "done": {"one", "  done ", "", " "}} {
		var in []outputRow
		for _, text := range rows {
			in = append(in, outputRow{text: text})
		}
		if got := latestLine(in); got != want {
			t.Errorf("latestLine(%q) = %q, want %q", rows, got, want)
		}
	}
}
