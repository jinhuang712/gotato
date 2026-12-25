// Package wording is the text the harness writes for a model to read: words in
// tagged blocks, with the facts they tell kept beside them. The model reads the
// words, and the harness and a Client read the facts, so nothing reads a fact
// back out of the words.
package wording

import (
	"slices"
	"strings"
	"unicode"

	"github.com/jinhuang712/gotato/models"
)

// Text is what a model reads, in pieces: the text Parts of a notice. A piece may
// hold a Fact beside its words. A Text is not changed once it is made.
type Text []models.ContentPart

// Plain is words that tell no Fact.
func Plain(words string) Text {
	if words == "" {
		return nil
	}
	return Text{{Kind: models.ContentKindText, Text: words}}
}

// Join is texts one after another, with sep between two. An empty one counts as
// one, as in strings.Join.
func Join(sep string, texts ...Text) Text {
	var joined Text
	for i, text := range texts {
		if i > 0 {
			joined = joined.with(Plain(sep))
		}
		joined = joined.with(text)
	}
	return joined
}

// with is t with more after it. Two pieces that hold no Fact become one. It
// may write to t, which belongs to the caller.
func (t Text) with(more Text) Text {
	for _, piece := range more {
		if last := len(t) - 1; last >= 0 && t[last].Metadata == nil && piece.Metadata == nil {
			t[last].Text += piece.Text
			continue
		}
		t = append(t, piece)
	}
	return t
}

// String is the words alone, as the model reads them.
func (t Text) String() string {
	var b strings.Builder
	for _, piece := range t {
		b.WriteString(piece.Text)
	}
	return b.String()
}

// Attr is one attribute of a block, its value escaped.
type Attr struct{ name, value string }

// NewAttr is the attribute name of a block, which holds value.
func NewAttr(name, value string) Attr {
	return Attr{name: name, value: strings.ReplaceAll(Inline(value), `"`, "&quot;")}
}

// Block writes body between the tags of a block, on the line of the tags when
// it is one line. Only the attributes are escaped: body is text the model reads
// as it is, and a path or a name in it goes through Inline first.
func Block(tag string, body Text, attrs ...Attr) Text {
	if slices.ContainsFunc(body, func(piece models.ContentPart) bool { return strings.Contains(piece.Text, "\n") }) {
		return LineBlock(tag, body, attrs...)
	}
	return Join("", Plain(openTag(tag, attrs)), body, Plain(closeTag(tag)))
}

// LineBlock is Block with the tags on lines of their own always.
func LineBlock(tag string, body Text, attrs ...Attr) Text {
	return Join("\n", Plain(openTag(tag, attrs)), body, Plain(closeTag(tag)))
}

func openTag(tag string, attrs []Attr) string {
	var b strings.Builder
	b.WriteString("<" + tag)
	for _, attr := range attrs {
		b.WriteString(" " + attr.name + `="` + attr.value + `"`)
	}
	b.WriteString(">")
	return b.String()
}

func closeTag(tag string) string { return "</" + tag + ">" }

var angleBrackets = strings.NewReplacer("<", "&lt;", ">", "&gt;")

// Inline is a name or a path as it stands on a line of a text: on one line, and
// with entities for the angle brackets.
//
// [SECURITY] a name or a path comes from a repository or from the Agent, so it can neither end a block nor start a line of the text the model obeys.
func Inline(name string) string { return angleBrackets.Replace(OneLine(name)) }

// OneLine is words with every line break and control character a space, for
// words that are shown to the model as they are, but on one line.
func OneLine(words string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, words)
}
