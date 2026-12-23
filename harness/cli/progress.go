package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

// progress animates the pixel G on stderr while a text prompt runs. A nil
// progress draws nothing.
type progress struct {
	w         io.Writer
	truecolor bool
	next      int
}

// Each terminal cell can show two squares, using the foreground for the
// top half and the background for the bottom. The empty color is transparent.
type cell struct{ rgb, indexed string }

const (
	markTick  = 125 * time.Millisecond
	markWidth = 5
	markRows  = (markWidth + 1) / 2
)

var (
	// markUp takes the cursor from the last row of the mark to the first.
	markUp = fmt.Sprintf("\r\x1b[%dA", markRows-1)
	// markClear writes blanks over the rows of the mark and nothing else.
	markClear = "\r" + strings.Join(slices.Repeat([]string{strings.Repeat(" ", markWidth) + "\r"}, markRows), "\x1b[B") + strings.TrimPrefix(markUp, "\r")

	markGray = cell{"2;138;138;138", "5;245"}
	// Go blue and the three steps of its trail. The indexed palette keeps
	// even the faintest step distinct from the gray track.
	markTrail = [...]cell{
		{"2;0;173;216", "5;38"},
		{"2;62;157;181", "5;74"},
		{"2;97;149;161", "5;73"},
		{"2;121;142;147", "5;67"},
	}
	// markPath is the ring in the order the light runs along it, as column and
	// row.
	markPath = [...][2]int{{4, 2}, {4, 1}, {3, 0}, {2, 0}, {1, 0}, {0, 1}, {0, 2}, {0, 3}, {1, 4}, {2, 4}, {3, 4}, {4, 3}}
	// markGap is the square of the ring that is dark but for the light, which
	// opens the G, and markBar the bar in the middle of it.
	markGap = [2]int{4, 1}
	markBar = [...][2]int{{2, 2}, {3, 2}}
)

func (inv invocation) progressFor(o *options) *progress {
	if !terminal(inv.out) || !terminal(inv.notes) {
		return nil
	}
	return inv.markFor(o, os.Getenv)
}

func (inv invocation) markFor(o *options, getenv func(string) string) *progress {
	// [CONTRACT] Machine-readable output, NO_COLOR and dumb terminals stay byte-identical without the mark.
	if inv.jsonErrors || o.format != formatText || getenv("NO_COLOR") != "" {
		return nil
	}
	if term := getenv("TERM"); term == "" || term == "dumb" {
		return nil
	}
	colorterm := getenv("COLORTERM")
	return &progress{w: inv.notes, truecolor: colorterm == "truecolor" || colorterm == "24bit"}
}

// drawMark shares the printer lock with the watch. A tick racing the end
// of a Run can neither cover its answer nor start the mark again.
func (p *printer) drawMark() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current != "" {
		_, _ = io.WriteString(p.mark.w, p.mark.frame(p.mark.next))
		p.mark.next++
	}
}

func (m *progress) clear() {
	if m != nil && m.next != 0 {
		_, _ = io.WriteString(m.w, markClear)
		m.next = 0
	}
}

func markFrame(n int) (g [markWidth][markWidth]cell) {
	for _, p := range markBar {
		g[p[1]][p[0]] = markGray
	}
	for _, p := range markPath {
		if p != markGap {
			g[p[1]][p[0]] = markGray
		}
	}
	head := n % len(markPath)
	for k, s := range markTrail {
		p := markPath[(head-k+len(markPath))%len(markPath)]
		g[p[1]][p[0]] = s
	}
	return g
}

// frame draws three rows of half blocks from the cursor's line and returns the
// cursor to the start of the first row, so the next frame or the clear covers it.
func (m *progress) frame(n int) string {
	g := markFrame(n)
	var b strings.Builder
	b.WriteString("\r")
	for row := range markRows {
		if row > 0 {
			b.WriteString("\n\r")
		}
		for x := range markWidth {
			top, bottom := g[2*row][x], cell{}
			if 2*row+1 < len(g) {
				bottom = g[2*row+1][x]
			}
			b.WriteString(m.halves(top, bottom))
		}
		b.WriteString("\x1b[0m")
	}
	b.WriteString(markUp)
	return b.String()
}

func (m *progress) halves(top, bottom cell) string {
	color := func(c cell) string {
		if m.truecolor {
			return c.rgb
		}
		return c.indexed
	}
	switch {
	case top.rgb != "" && bottom.rgb != "":
		return "\x1b[38;" + color(top) + ";48;" + color(bottom) + "m▀"
	case top.rgb != "":
		return "\x1b[38;" + color(top) + ";49m▀"
	case bottom.rgb != "":
		return "\x1b[38;" + color(bottom) + ";49m▄"
	default:
		return "\x1b[0m "
	}
}
