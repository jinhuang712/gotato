package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

const markEnd = "\r\x1b[2A"

var ansiCodes = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

func inkOf(g [5][5]cell) []string {
	rows := make([]string, len(g))
	for y, row := range &g {
		for _, c := range row {
			if c.rgb != "" {
				rows[y] += "#"
			} else {
				rows[y] += "."
			}
		}
	}
	return rows
}

func TestMarkFrames(t *testing.T) {
	// Head at (1,4) with its trail on the left edge: (4,1) is dark.
	if got, want := strings.Join(inkOf(markFrame(8)), "/"), ".###./#..../#.###/#...#/.###."; got != want {
		t.Fatalf("ink %s, want %s", got, want)
	}
	for n := range markPath {
		g := markFrame(n)
		for k, s := range markTrail {
			p := markPath[(n-k+len(markPath))%len(markPath)]
			if c := g[p[1]][p[0]]; c != s {
				t.Fatalf("frame %d trail %d at %v: %+v", n, k, p, c)
			}
		}
		if g[markPath[n][1]][markPath[n][0]] != markTrail[0] {
			t.Fatalf("frame %d head is not Go blue", n)
		}
		lit := n >= 1 && n <= 4
		if (g[1][4].rgb != "") != lit {
			t.Fatalf("frame %d: (4,1) on=%v", n, (g[1][4].rgb != ""))
		}
		blue := 0
		for _, row := range g {
			for _, c := range row {
				if c.rgb != "" && c != markGray {
					blue++
				}
			}
		}
		if blue != len(markTrail) || g[2][2] != markGray || g[2][3] != markGray {
			t.Fatalf("frame %d: %d tinted cells or tinted center", n, blue)
		}
	}
	if markFrame(len(markPath)) != markFrame(0) {
		t.Fatal("the head does not cycle")
	}
}

func TestMarkClearOverwritesOnlyTheMark(t *testing.T) {
	// Some terminals support cursor motion but not Erase Character.
	row := strings.Repeat(" ", markWidth) + "\r"
	want := "\r" + strings.Join([]string{row, row, row}, "\x1b[B") + "\x1b[2A"
	if markClear != want {
		t.Fatalf("terminal clear = %q, want %q", markClear, want)
	}
}

func TestMarkRendersFiveByThreeHalfBlocks(t *testing.T) {
	for _, m := range []*progress{{truecolor: true}, {}} {
		s := m.frame(0)
		if !strings.HasPrefix(s, "\r") || !strings.HasSuffix(s, markEnd) || strings.Contains(s, "?25") {
			t.Fatalf("frame does not return to its first row in place: %q", s)
		}
		rows := strings.Split(strings.TrimSuffix(s, markEnd), "\n")
		if len(rows) != 3 {
			t.Fatalf("%d rows", len(rows))
		}
		for _, row := range rows {
			if visible := strings.Trim(ansiCodes.ReplaceAllString(row, ""), "\r"); utf8.RuneCountInString(visible) != 5 {
				t.Fatalf("row %q is not five columns", visible)
			}
			if !strings.HasSuffix(row, "\x1b[0m") {
				t.Fatalf("row leaks color: %q", row)
			}
		}
		head, other := "38;2;0;173;216", "38;5;"
		if !m.truecolor {
			head, other = "38;5;38", ";2;"
		}
		if !strings.Contains(s, head) || strings.Contains(s, other) {
			t.Fatalf("truecolor=%v frame %q", m.truecolor, s)
		}
	}
}

func TestMarkOnlyForColorTextTerminals(t *testing.T) {
	env := func(pairs ...string) func(string) string {
		return func(key string) string {
			for i := 0; i < len(pairs); i += 2 {
				if pairs[i] == key {
					return pairs[i+1]
				}
			}
			return ""
		}
	}
	text := options{format: "text"}
	if m := (invocation{}).markFor(&text, env("TERM", "xterm-256color")); m == nil || m.truecolor {
		t.Fatalf("256-color terminal: %+v", m)
	}
	if m := (invocation{}).markFor(&text, env("TERM", "xterm-256color", "COLORTERM", "truecolor")); m == nil || !m.truecolor {
		t.Fatalf("truecolor terminal: %+v", m)
	}
	asked, err := parseOptions([]string{"--json", "ping"})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		inv invocation
		o   options
		env func(string) string
	}{
		"jsonl":       {o: options{format: "jsonl"}, env: env("TERM", "xterm")},
		"--json":      {o: asked, env: env("TERM", "xterm")},
		"json":        {o: options{format: "json"}, env: env("TERM", "xterm")},
		"json-errors": {inv: invocation{jsonErrors: true}, o: text, env: env("TERM", "xterm")},
		"NO_COLOR":    {o: text, env: env("TERM", "xterm", "NO_COLOR", "1")},
		"dumb":        {o: text, env: env("TERM", "dumb")},
		"no TERM":     {o: text, env: env()},
	} {
		if m := c.inv.markFor(&c.o, c.env); m != nil {
			t.Errorf("%s shows the mark", name)
		}
	}
}

func TestRedirectedOutputIsNoTerminal(t *testing.T) {
	closeFile := func(f *os.File) {
		t.Cleanup(func() {
			if err := f.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	closeFile(devNull)
	file, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	closeFile(file)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	closeFile(r)
	closeFile(w)
	for _, out := range []io.Writer{&bytes.Buffer{}, devNull, file, w} {
		if terminal(out) {
			t.Errorf("%T counts as a terminal", out)
		}
	}
	if m := (invocation{out: file, notes: devNull}).progressFor(&options{format: "text"}); m != nil {
		t.Fatal("redirected streams show the mark")
	}
}

// stderr and stdout share the terminal. A tick before admission or after
// the last event must not print over the answer.
func TestMarkClearsBeforeEachAnswer(t *testing.T) {
	var term bytes.Buffer
	m := &progress{w: &term, truecolor: true}
	p := &printer{render: (&options{format: "text"}).renderer(&term), runs: 2, ended: make(chan core.RunEnded, 2), mark: m}
	for i, answer := range []string{"first", "second"} {
		term.Reset()
		id := p.expect()
		run := models.RunID(answer)
		p.drawMark()
		p.apply(core.RunStarted{RunID: run, RequestID: id, Number: uint64(2*i + 1)})
		p.drawMark()
		p.apply(core.TextDelta{RunID: run, Text: answer})
		p.drawMark()
		p.apply(core.RunEnded{RunID: run, Status: core.RunStatusCompleted, Number: uint64(2*i + 2)})
		p.drawMark()
		m.clear()
		if want := m.frame(0) + m.frame(1) + markClear + answer + "\n"; term.String() != want {
			t.Fatalf("answer %d not after a clear: %q", i, term.String())
		}
	}
}
