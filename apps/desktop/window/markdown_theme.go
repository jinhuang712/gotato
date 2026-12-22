package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
)

// noBorder is a border that draws nothing. It is not the zero color, which
// the Markdown theme reads as "use the default border".
var noBorder = s.RGBA(1, 1, 1, 0)

// markdownTheme is the look of a reply's Markdown. Its colors are pairs,
// which follow the window's appearance as they paint; the size of its text
// is set by each reply, as the person chose it.
func (a *App) markdownTheme() *markdown.Theme {
	t := markdown.DefaultTheme(lightTheme)
	t.LineHeight = lineHeight
	t.Text, t.Muted, t.Link, t.Strong = a.look.text, a.look.muted, a.look.text, a.look.text
	t.CodeFont, t.Code, t.CodeBackground = "monospace", a.look.text, a.look.fill
	t.CodeBlockBackground, t.CodeBlockBorder, t.CodeBlockRadius = a.look.fill, noBorder, radiusBlock
	t.Rule, t.QuoteBar, t.QuoteText = a.look.line, a.look.line2, a.look.text2
	t.TableBorder, t.TableHeader = a.look.line, a.look.fill
	t.CodeColors = a.codeColors()
	return t
}

// codeColors colors code in one ink: a keyword is heavier, a string and a
// number lighter, a comment lightest. No hue tells one kind from another.
func (a *App) codeColors() *markdown.CodeColors {
	t := &markdown.CodeColors{Text: a.look.text}
	for kind := range t.Tokens {
		t.Tokens[kind] = markdown.TokenStyle{Color: a.look.text}
	}
	t.Tokens[syntax.TokenKeyword] = markdown.TokenStyle{Color: a.look.text, Bold: true}
	for _, kind := range []syntax.TokenKind{syntax.TokenString, syntax.TokenNumber, syntax.TokenConstant, syntax.TokenEscape, syntax.TokenRegexp} {
		t.Tokens[kind] = markdown.TokenStyle{Color: a.look.text2}
	}
	for _, kind := range []syntax.TokenKind{syntax.TokenComment, syntax.TokenPunctuation, syntax.TokenMeta} {
		t.Tokens[kind] = markdown.TokenStyle{Color: a.look.muted}
	}
	t.Tokens[syntax.TokenInserted] = markdown.TokenStyle{Color: a.look.ok}
	t.Tokens[syntax.TokenDeleted] = markdown.TokenStyle{Color: a.look.bad}
	return t
}
