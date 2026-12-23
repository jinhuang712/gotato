package rules

import (
	"slices"
	"strings"
)

// written is the text of a rule file in the parts that a change touches, each
// in lines with their endings.
type written struct {
	mark string
	// front goes up to the closing fence, which is the first line of rest.
	// Bare Markdown has no front, and all of it is rest.
	front, rest []string
	// end is how the lines of the file end.
	end string
}

// rewrite returns content, the file of the rule was, as the file of the rule
// now. It changes the fields and the body that differ, and no other byte: the
// byte order mark, the line endings, the comments and the order stay.
func rewrite(content string, was, now Rule) (string, error) {
	text, marked := strings.CutPrefix(content, utf8BOM)
	lines := strings.SplitAfter(text, "\n")
	fences, ok, err := findFrontMatter(lines)
	if err != nil {
		return "", err
	}
	w := written{rest: lines, end: lineEnding(lines[0])}
	if ok {
		w.front, w.rest = slices.Clone(lines[:fences.end]), lines[fences.end:]
	}
	if marked {
		w.mark = utf8BOM
	}
	if was.Body != now.Body {
		w.setBody(now.Body)
	}
	for _, field := range lineFields {
		if value := field.value(now); value != field.value(was) {
			w.setLine(field.key, value)
		}
	}
	if !slices.Equal(was.Paths, now.Paths) {
		w.setPaths(now.Paths)
	}
	return w.mark + strings.Join(w.front, "") + strings.Join(w.rest, ""), nil
}

// setBody puts body after the closing fence and the blank lines that follow it.
func (w *written) setBody(body string) {
	at := 0
	if w.front != nil {
		w.rest[0] = strings.TrimRight(w.rest[0], "\r\n") + w.end
		at = 1
	}
	for at < len(w.rest) && strings.TrimRight(w.rest[at], "\r\n") == "" {
		at++
	}
	w.rest = append(w.rest[:at:at], strings.ReplaceAll(body, "\n", w.end)+w.end)
}

// setLine puts value in the line of a field and keeps the comment after it. A
// field that is not there gets a line of its own, and one with no value goes.
func (w *written) setLine(key, value string) {
	i := w.fieldAt(key)
	switch {
	case i < 0:
		w.add(key + ": " + value)
	case value == "":
		w.front = slices.Delete(w.front, i, i+1)
	default:
		name, rest, _ := strings.Cut(w.front[i], ":")
		if old := stripInlineComment(strings.TrimSpace(rest)); old != "" {
			w.front[i] = name + ":" + strings.Replace(rest, old, value, 1)
			return
		}
		w.front[i] = name + ": " + value + strings.TrimRight(rest, "\r\n") + w.end
	}
}

// setPaths puts paths in the place of the items of the paths field.
func (w *written) setPaths(paths []string) {
	i := w.fieldAt(pathsKey)
	if i < 0 {
		w.add(pathsLines(paths)...)
		return
	}
	after := i + 1
	for j := after; j < len(w.front); j++ {
		line := strings.TrimSpace(w.front[j])
		if strings.HasPrefix(line, "-") {
			after = j + 1
		} else if line != "" && !strings.HasPrefix(line, "#") {
			break
		}
	}
	w.front = slices.Replace(w.front, i, after, w.ended(pathsLines(paths))...)
}

// fieldAt is the index of the line that a field begins at, or -1.
func (w *written) fieldAt(key string) int {
	return slices.IndexFunc(w.front, func(line string) bool {
		name, _, ok := strings.Cut(line, ":")
		return ok && strings.TrimSpace(name) == key
	})
}

// add puts lines at the end of the frontmatter, which it makes for bare
// Markdown.
func (w *written) add(lines ...string) {
	if w.front == nil {
		w.front = w.ended([]string{frontMatterFence})
		w.rest = append(w.ended([]string{frontMatterFence, ""}), w.rest...)
	}
	w.front = append(w.front, w.ended(lines)...)
}

// ended is lines with the ending of the file's lines.
func (w *written) ended(lines []string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = line + w.end
	}
	return out
}

func lineEnding(line string) string {
	if strings.HasSuffix(line, "\r\n") {
		return "\r\n"
	}
	return "\n"
}
