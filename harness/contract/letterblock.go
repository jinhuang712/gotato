package contract

import (
	"html"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// A letter is text with tagged blocks in it. This file writes a block and reads
// it back, so one place knows how what a block carries is escaped.

// BlockAttr is one attribute of a block, its value escaped.
type BlockAttr struct{ name, value string }

// Attr is the attribute of a block that holds a text.
func Attr(name, value string) BlockAttr {
	return BlockAttr{name: name, value: strings.ReplaceAll(Inline(value), `"`, "&quot;")}
}

// listSeparator stands between the values of a ListAttr.
const listSeparator = ","

// ListAttr is the attribute of a block that holds several texts.
func ListAttr(name string, values []string) BlockAttr {
	escaped := make([]string, len(values))
	for i, value := range values {
		escaped[i] = strings.ReplaceAll(Attr(name, value).value, listSeparator, "&#44;")
	}
	return BlockAttr{name: name, value: strings.Join(escaped, listSeparator)}
}

// Block writes body between the tags of a block, on the line of the tags when
// it is one line. Only the attributes are escaped: body is text the model reads
// as it is, and a path or a name in it goes through Inline first.
func Block(tag, body string, attrs ...BlockAttr) string {
	if strings.Contains(body, "\n") {
		return LineBlock(tag, body, attrs...)
	}
	return openTag(tag, attrs) + body + closeTag(tag)
}

// LineBlock is Block with the tags on lines of their own always.
func LineBlock(tag, body string, attrs ...BlockAttr) string {
	return openTag(tag, attrs) + "\n" + body + "\n" + closeTag(tag)
}

func openTag(tag string, attrs []BlockAttr) string {
	var b strings.Builder
	b.WriteString("<" + tag)
	for _, attr := range attrs {
		b.WriteString(" " + attr.name + `="` + attr.value + `"`)
	}
	b.WriteString(">")
	return b.String()
}

func closeTag(tag string) string { return "</" + tag + ">" }

// Inline is a name or a path as it stands on a line of a letter. A line break
// or another control character becomes a space, and the angle brackets become
// entities, as does an ampersand that would read as one with what follows it.
//
// [SECURITY] a name or a path comes from a repository or from the Agent, so it can neither end a block nor start a line of the text the model obeys.
func Inline(text string) string {
	var b strings.Builder
	for i, r := range text {
		switch {
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '&' && startsEntity(text[i:]):
			b.WriteString("&amp;")
		case breaksLine(r):
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// OneLine is text with every line break and control character a space, for words
// that are shown to the model as they are, but on one line.
func OneLine(text string) string {
	return strings.Map(func(r rune) rune {
		if breaksLine(r) {
			return ' '
		}
		return r
	}, text)
}

func breaksLine(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}

// startsEntity reports whether text, which begins with an ampersand, begins
// with a character entity.
func startsEntity(text string) bool {
	if next := strings.IndexByte(text[1:], '&'); next >= 0 {
		text = text[:next+1]
	}
	return html.UnescapeString(text) != text
}

// ReadInline is the name or the path that Inline wrote.
func ReadInline(text string) string { return html.UnescapeString(text) }

// The tags of the blocks that give a rule.
const (
	// InstructionsTag is that of a whole file of instructions.
	InstructionsTag = "instructions"
	// RuleTag is that of one rule.
	RuleTag = "rule"
)

// The attributes of the blocks that give a rule.
const (
	// RuleSlugAttr is the name of a rule.
	RuleSlugAttr = "id"
	// RuleLayerAttr says where a rule or a file of instructions holds.
	RuleLayerAttr = "layer"
	// RulePathAttr is the file.
	RulePathAttr = "path"
	// RulePathsAttr lists the globs of the files a rule holds for.
	RulePathsAttr = "paths"
)

// RuleBlock is a block of a letter that gives a rule or a file of instructions.
type RuleBlock struct {
	Tag, Body string

	attrs map[string]string
}

// Attr is the text of an attribute that Attr wrote, or empty.
func (b RuleBlock) Attr(name string) string { return ReadInline(b.attrs[name]) }

// ListAttr are the texts of an attribute that ListAttr wrote, or none.
func (b RuleBlock) ListAttr(name string) []string {
	value := b.attrs[name]
	if value == "" {
		return nil
	}
	list := strings.Split(value, listSeparator)
	for i, item := range list {
		list[i] = ReadInline(item)
	}
	return list
}

var (
	// ruleBlockOpen is the line a rule block starts with. One whose body is one
	// line ends on it too.
	ruleBlockOpen = regexp.MustCompile(`^<(` + InstructionsTag + `|` + RuleTag + `)((?: [a-z]+="[^"]*")+)>(.*)$`)
	blockAttr     = regexp.MustCompile(` ([a-z]+)="([^"]*)"`)
)

// ReadRuleBlocks returns the rule blocks of a letter in their order, and the
// lines that stand outside them.
func ReadRuleBlocks(text string) (blocks []RuleBlock, rest []string) {
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		block, after, ok := readRuleBlock(lines[i], lines[i+1:])
		if !ok {
			rest = append(rest, lines[i])
			continue
		}
		blocks = append(blocks, block)
		i += after
	}
	return blocks, rest
}

// readRuleBlock reads the block that begins at the line first, and returns how
// many of the lines after it are its own.
func readRuleBlock(first string, lines []string) (block RuleBlock, after int, ok bool) {
	m := ruleBlockOpen.FindStringSubmatch(first)
	if m == nil {
		return RuleBlock{}, 0, false
	}
	block = RuleBlock{Tag: m[1], attrs: map[string]string{}}
	for _, attr := range blockAttr.FindAllStringSubmatch(m[2], -1) {
		block.attrs[attr[1]] = attr[2]
	}
	end := closeTag(block.Tag)
	if body, whole := strings.CutSuffix(m[3], end); whole {
		block.Body = body
		return block, 0, true
	}
	n := slices.Index(lines, end)
	if m[3] != "" || n < 0 {
		return RuleBlock{}, 0, false
	}
	block.Body = strings.Join(lines[:n], "\n")
	return block, n + 1, true
}
