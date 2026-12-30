package window

import (
	"image"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/syntax"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// approvedInks are the colors of code the owner chose, light and dark, each
// with the kinds of tokens it colors.
var approvedInks = []struct {
	light, dark string
	kinds       []syntax.TokenKind
}{
	{"#1a1a1b", "#ededed", []syntax.TokenKind{syntax.TokenText, syntax.TokenVariable, syntax.TokenStrong}},
	{"#77429c", "#c89df6", []syntax.TokenKind{syntax.TokenKeyword, syntax.TokenTag, syntax.TokenHeading}},
	{"#0a6164", "#89cfd1", []syntax.TokenKind{syntax.TokenType}},
	{"#2358a3", "#8bbaff", []syntax.TokenKind{syntax.TokenFunction, syntax.TokenLink}},
	{"#324d74", "#b0c8eb", []syntax.TokenKind{syntax.TokenProperty, syntax.TokenAttribute}},
	{"#944917", "#f1af78", []syntax.TokenKind{syntax.TokenConstant, syntax.TokenNumber}},
	{"#146747", "#8bccab", []syntax.TokenKind{syntax.TokenString, syntax.TokenRegexp, syntax.TokenEmphasis, syntax.TokenCode}},
	{"#91396b", "#eda7ca", []syntax.TokenKind{syntax.TokenEscape}},
	{"#60676b", "#abb0b7", []syntax.TokenKind{syntax.TokenComment}},
	{"#56367e", "#c4a9ea", []syntax.TokenKind{syntax.TokenOperator}},
	{"#525962", "#bdc3cb", []syntax.TokenKind{syntax.TokenPunctuation}},
	{"#86510f", "#e2b080", []syntax.TokenKind{syntax.TokenMeta}},
	{"#356831", "#9fcf94", []syntax.TokenKind{syntax.TokenInserted}},
	{"#a33943", "#f29498", []syntax.TokenKind{syntax.TokenDeleted, syntax.TokenInvalid}},
}

// inksByKind are the approved colors by the kind of token, in Light and in Dark.
func inksByKind() (light, dark map[syntax.TokenKind]s.Color) {
	light, dark = map[syntax.TokenKind]s.Color{}, map[syntax.TokenKind]s.Color{}
	for _, ink := range approvedInks {
		for _, kind := range ink.kinds {
			light[kind], dark[kind] = s.Hex(ink.light), s.Hex(ink.dark)
		}
	}
	return light, dark
}

// Every kind of token has its approved color in both appearances, a keyword
// alone is heavier, and a reply's code and an unfolded read's have the same.
func TestCodeHasTheApprovedColors(t *testing.T) {
	got, seen := codeColors(), map[syntax.TokenKind]bool{}
	for _, ink := range approvedInks {
		light := s.Hex(ink.light)
		want := s.LightDark(light, s.Hex(ink.dark))
		// [CONTRACT] The toolkit shows a pair past those it tells apart light in the dark too.
		if want == light {
			t.Fatalf("%s and %s are no pair: the toolkit has no room for more", ink.light, ink.dark)
		}
		for _, kind := range ink.kinds {
			if seen[kind] {
				t.Errorf("kind %d is approved twice", kind)
			}
			seen[kind] = true
			if look := got.Tokens[kind]; look.Color != want || look.Bold != (kind == syntax.TokenKeyword) || look.Italic {
				t.Errorf("kind %d is %+v, want %s and %s, bold only for a keyword", kind, look, ink.light, ink.dark)
			}
		}
	}
	if len(seen) != syntax.TokenKinds {
		t.Errorf("%d kinds have an approved color, the toolkit has %d", len(seen), syntax.TokenKinds)
	}
	if got.Text != colors.text {
		t.Error("code of no known kind is not in the color of the text")
	}
	if *markdownTheme().CodeColors != *got {
		t.Error("the code of a reply and of an unfolded read differ in color")
	}
}

// Every color of code is readable as small text on the canvas, where an
// unfolded read shows it, and on the ground of a reply's code block, also under
// the marks of the find field.
func TestTheColorsOfCodeAreReadable(t *testing.T) {
	light, dark := inksByKind()
	for name, l := range map[string]struct {
		*look
		inks map[syntax.TokenKind]s.Color
	}{"light": {lightColors, light}, "dark": {darkColors, dark}} {
		for on, ground := range map[string]s.Color{"the canvas": l.canvas, "a code block": l.fill.Over(l.canvas)} {
			for under, mark := range map[string]s.Color{"no mark": ground, "a match": l.found.Over(ground), "the current match": l.foundNow.Over(ground)} {
				for kind, ink := range l.inks {
					if got := contrast(ink, mark); got < readable {
						t.Errorf("%s: kind %d on %s under %s has a contrast of %.2f", name, kind, on, under, got)
					}
				}
			}
		}
	}
}

// markSeen is the least a mark parts the red of its ground from the blue for the
// eye to find it, and to find it amber.
const markSeen = 14

// A match of the find field shows in amber on every ground it is drawn on, and
// the current one stands out clearly from the others.
func TestTheMarksOfFindShow(t *testing.T) {
	warmth := func(c s.Color) int { return int(c.R) - int(c.B) }
	for name, l := range map[string]*look{"light": lightColors, "dark": darkColors} {
		for on, ground := range map[string]s.Color{"the canvas": l.canvas, "a code block": l.fill.Over(l.canvas), "a message": l.fill2.Over(l.canvas)} {
			match, now := warmth(l.found.Over(ground))-warmth(ground), warmth(l.foundNow.Over(ground))-warmth(ground)
			if match < markSeen || 2*now < 3*match {
				t.Errorf("%s: on %s a match is %d warmer than its ground and the current one %d", name, on, match, now)
			}
		}
	}
}

// The find field marks the code of a reply in the window's own colors.
func TestFindMarksTheCodeOfAReply(t *testing.T) {
	for name, l := range map[string]*look{"light": lightColors, "dark": darkColors} {
		tt := codeTester(t, "session.go", "go", codeSample, l == darkColors)
		tt.Key(ui.Cmd, ui.KeyF)
		settle(tt)
		tt.Type("ready")
		settle(tt)
		drawn, ground := inksIn(codeBoxes(t, tt, "go", codeSample)["reply"]), l.fill.Over(l.canvas)
		if !drawn[l.found.Over(ground)] || !drawn[l.foundNow.Over(ground)] {
			t.Errorf("%s: a match is drawn %v and the current one %v", name, drawn[l.found.Over(ground)], drawn[l.foundNow.Over(ground)])
		}
	}
}

// An unfolded read draws a keyword heavier than the same word in no bold.
func TestAReadDrawsAKeywordHeavier(t *testing.T) {
	ink := func(bold bool) (sum int) {
		look := codeColors()
		look.Tokens[syntax.TokenKeyword].Bold = bold
		tt := ui.NewTester(func() {
			ui.Spans(codeSpans([]string{"func"}, syntax.LanguageNamed("go"), look)).Style(s.Font("monospace"))
		}, 80, 40)
		settle(tt)
		for _, v := range tt.Image().Pix {
			sum += 255 - int(v)
		}
		return sum
	}
	if bold, plain := ink(true), ink(false); bold <= plain {
		t.Errorf("a keyword has %d of ink, and %d in no bold", bold, plain)
	}
}

// codeSample has a token of most kinds a program has, in few enough lines for
// an unfolded read to show it whole.
const codeSample = `// Ready says so.
func ready(s Session, limit int) bool {
	return s.Name != "draft\n" && s.Turns < 32 && true
}`

// codeTester draws a conversation that read code from file, unfolded, and
// answered with it in a fence of lang.
func codeTester(t *testing.T, file, lang, code string, dark bool) *ui.Tester {
	t.Helper()
	scripts := []testkit.Script{
		testkit.ToolCalls(call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: file})),
		testkit.Text("```" + lang + "\n" + code + "\n```\n"),
	}
	read := fact(contract.ToolRead, code, map[string]string{contract.MetaPath: "/Users/sam/dev/gotato/" + file})
	a, _ := conversationOf(sampleEventsOf(t, scripts, []models.Tool{read}), nil)
	setDetail(a, detailVerbose)
	return detailTester(t, a, ui.TesterOptions{Dark: dark})
}

// codeBoxes are the pixels of the code in an unfolded read and in a reply's
// fence of lang, as codeTester draws them.
func codeBoxes(t *testing.T, tt *ui.Tester, lang, code string) map[string]*image.RGBA {
	t.Helper()
	img, boxes := tt.Image(), map[string]*image.RGBA{}
	for path, label := range map[string]string{"read": code, "reply": strings.TrimSuffix("Code, "+lang, ", ")} {
		box, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no code of the %s in %q", path, tt.Texts())
		}
		part := img.SubImage(image.Rect(int(box.X)*snapScale, int(box.Y)*snapScale, int(box.X+box.W)*snapScale, int(box.Y+box.H)*snapScale))
		if boxes[path], ok = part.(*image.RGBA); !ok {
			t.Fatalf("the code of the %s is a %T", path, part)
		}
	}
	return boxes
}

// inksIn are the colors of the pixels of img.
func inksIn(img *image.RGBA) map[s.Color]bool {
	inks := map[s.Color]bool{}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			c := img.RGBAAt(x, y)
			inks[s.RGB(c.R, c.G, c.B)] = true
		}
	}
	return inks
}

// The code of an unfolded read and of a reply is drawn in the approved color
// of each of its tokens, in both appearances.
func TestCodeIsDrawnInTheApprovedColors(t *testing.T) {
	const file = "session.go"
	kinds, state := map[syntax.TokenKind]bool{}, uint64(0)
	for line := range strings.SplitSeq(codeSample, "\n") {
		var tokens []syntax.Token
		tokens, state = syntax.LanguageFor(file).Tokenizer.Tokenize(line, state, nil)
		for _, token := range tokens {
			kinds[token.Kind] = true
		}
	}
	if len(kinds) < 10 {
		t.Fatalf("the sample has only %d kinds of tokens", len(kinds))
	}
	inLight, inDark := inksByKind()
	for dark, approved := range map[bool]map[syntax.TokenKind]s.Color{false: inLight, true: inDark} {
		for path, img := range codeBoxes(t, codeTester(t, file, "go", codeSample, dark), "go", codeSample) {
			drawn := inksIn(img)
			for kind := range kinds {
				if !drawn[approved[kind]] {
					t.Errorf("dark %v: the %s draws no token of kind %d in its color", dark, path, kind)
				}
			}
		}
	}
}

// Code in a language the toolkit does not know, or that names none, has no hue.
func TestCodeOfNoKnownLanguageIsNeutral(t *testing.T) {
	for _, lang := range []string{"nosuch", ""} {
		for _, dark := range []bool{false, true} {
			for path, img := range codeBoxes(t, codeTester(t, "session.nosuch", lang, codeSample, dark), lang, codeSample) {
				for c := range inksIn(img) {
					// The grounds and the inks are themselves up to 2 off a pure gray.
					if hue := max(c.R, c.G, c.B) - min(c.R, c.G, c.B); hue > 2 {
						t.Errorf("fence %q, dark %v: the %s draws #%02x%02x%02x", lang, dark, path, c.R, c.G, c.B)
						break
					}
				}
			}
		}
	}
}
