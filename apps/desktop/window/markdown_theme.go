package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
)

// noBorder is a border that draws nothing. It is not the zero color, which
// the Markdown theme reads as "use the default border".
var noBorder = s.RGBA(1, 1, 1, 0)

// referenceInk is the color of a file and of an address that a message names, with
// its icon, and referenceInkOver that of the one under the pointer.
var (
	referenceInk     = s.LightDark(s.Hex("#406584"), s.Hex("#9ebcd8"))
	referenceInkOver = s.LightDark(s.Hex("#24435d"), s.Hex("#cfe0f0"))
)

// markdownTheme is the look of a reply's Markdown. Its colors are pairs,
// which follow the window's appearance as they paint; the size of its text
// is set by each reply, as the person chose it.
func markdownTheme() *markdown.Theme {
	t := markdown.DefaultTheme(lightTheme)
	t.LineHeight = lineHeight
	t.Text, t.Muted, t.Link, t.Strong = colors.text, colors.muted, referenceInk, colors.text
	t.CodeFont, t.Code, t.CodeBackground = "monospace", colors.text, colors.fill
	t.CodeBlockBackground, t.CodeBlockBorder, t.CodeBlockRadius = colors.fill, noBorder, radiusBlock
	t.Rule, t.QuoteBar, t.QuoteText = colors.line, colors.line2, colors.text2
	t.TableBorder, t.TableHeader = colors.line, colors.fill
	t.CodeColors = codeColors()
	return t
}

// codeInks are the colors of code that are not the color of the text, each
// with the kinds of tokens it colors.
//
// [CONTRACT] They are made once: the toolkit tells a fixed number of pairs apart.
var codeInks = []struct {
	color s.Color
	kinds []syntax.TokenKind
}{
	{s.LightDark(s.Hex("#77429c"), s.Hex("#c89df6")), []syntax.TokenKind{syntax.TokenKeyword, syntax.TokenTag, syntax.TokenHeading}},
	{s.LightDark(s.Hex("#0a6164"), s.Hex("#89cfd1")), []syntax.TokenKind{syntax.TokenType}},
	{s.LightDark(s.Hex("#2358a3"), s.Hex("#8bbaff")), []syntax.TokenKind{syntax.TokenFunction, syntax.TokenLink}},
	{s.LightDark(s.Hex("#324d74"), s.Hex("#b0c8eb")), []syntax.TokenKind{syntax.TokenProperty, syntax.TokenAttribute}},
	{s.LightDark(s.Hex("#944917"), s.Hex("#f1af78")), []syntax.TokenKind{syntax.TokenConstant, syntax.TokenNumber}},
	{s.LightDark(s.Hex("#146747"), s.Hex("#8bccab")), []syntax.TokenKind{syntax.TokenString, syntax.TokenRegexp, syntax.TokenEmphasis, syntax.TokenCode}},
	{s.LightDark(s.Hex("#91396b"), s.Hex("#eda7ca")), []syntax.TokenKind{syntax.TokenEscape}},
	{s.LightDark(s.Hex("#60676b"), s.Hex("#abb0b7")), []syntax.TokenKind{syntax.TokenComment}},
	{s.LightDark(s.Hex("#56367e"), s.Hex("#c4a9ea")), []syntax.TokenKind{syntax.TokenOperator}},
	{s.LightDark(s.Hex("#525962"), s.Hex("#bdc3cb")), []syntax.TokenKind{syntax.TokenPunctuation}},
	{s.LightDark(s.Hex("#86510f"), s.Hex("#e2b080")), []syntax.TokenKind{syntax.TokenMeta}},
	{s.LightDark(s.Hex("#356831"), s.Hex("#9fcf94")), []syntax.TokenKind{syntax.TokenInserted}},
	{s.LightDark(s.Hex("#a33943"), s.Hex("#f29498")), []syntax.TokenKind{syntax.TokenDeleted, syntax.TokenInvalid}},
}

// codeColors colors code by the kind of its tokens, in a reply and in an
// unfolded read alike. A keyword is heavier too, and what codeInks does not
// name, as a variable, is in the color of the text.
func codeColors() *markdown.CodeColors {
	t := &markdown.CodeColors{Text: colors.text}
	for kind := range t.Tokens {
		t.Tokens[kind].Color = colors.text
	}
	for _, ink := range codeInks {
		for _, kind := range ink.kinds {
			t.Tokens[kind].Color = ink.color
		}
	}
	t.Tokens[syntax.TokenKeyword].Bold = true
	return t
}
