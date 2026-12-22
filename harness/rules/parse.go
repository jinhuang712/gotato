package rules

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	frontMatterFence = "---"
	// utf8BOM is the byte order mark that some editors write first in a file.
	utf8BOM    = "\uFEFF"
	enabledKey = "enabled"
)

// Parse parses a Gotato atomic rule Markdown document with optional strict
// YAML frontmatter. Bare Markdown without frontmatter receives default values:
// Required=true, Priority=PriorityNormal, Enabled=true, Paths=nil. A leading
// byte order mark is no part of the document, and blank lines may come before
// the frontmatter. Bytes and Revision are those of content as it is.
func Parse(content string) (Rule, error) {
	normalized := strings.ReplaceAll(strings.TrimPrefix(content, utf8BOM), "\r\n", "\n")
	r := Rule{
		Required: true,
		Priority: PriorityNormal,
		Enabled:  true,
		Bytes:    int64(len(content)),
		Revision: RawRevision([]byte(content)),
	}
	body, err := splitAndParseFrontMatter(normalized, &r)
	if err != nil {
		return Rule{}, err
	}
	r.Body = strings.TrimRight(body, "\n")
	r.Hash = r.ContentHash()
	return r, nil
}

func splitAndParseFrontMatter(normalized string, r *Rule) (string, error) {
	lines := strings.Split(normalized, "\n")
	fences, ok, err := findFrontMatter(lines)
	if err != nil {
		return "", err
	}
	if !ok {
		return strings.TrimLeft(normalized, "\n"), nil
	}
	if err := parseFrontMatter(lines[:fences.end], fences.start+1, r); err != nil {
		return "", err
	}
	return strings.TrimLeft(strings.Join(lines[fences.end+1:], "\n"), "\n"), nil
}

// frontMatter is where the two fences of a document's frontmatter are, as
// indexes of its lines.
type frontMatter struct{ start, end int }

// findFrontMatter returns the frontmatter of a document with no byte order
// mark, split in lines with or without their endings. ok is false for bare
// Markdown, whose first line that is not blank is no fence.
func findFrontMatter(lines []string) (fences frontMatter, ok bool, err error) {
	start := slices.IndexFunc(lines, func(line string) bool { return strings.TrimSpace(line) != "" })
	if start < 0 || !isFence(lines[start]) {
		return frontMatter{}, false, nil
	}
	length := slices.IndexFunc(lines[start+1:], isFence)
	// [CONTRACT] frontmatter that is never closed is an error, so no rule loses its fields and is always on.
	if length < 0 {
		return frontMatter{}, false, fmt.Errorf("%w: unclosed frontmatter", ErrInvalid)
	}
	return frontMatter{start: start, end: start + 1 + length}, true, nil
}

func isFence(line string) bool { return strings.TrimSpace(line) == frontMatterFence }

// parseFrontMatter parses the supported frontmatter subset strictly so unknown
// fields, malformed lists, or invalid path globs fail rather than silently
// degrading a scoped rule into an unconditional one. lines are those of the
// document up to the closing fence, and the fields begin at start.
func parseFrontMatter(lines []string, start int, r *Rule) error {
	seen := map[string]bool{}
	for i := start; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val, err := splitFrontMatterLine(trimmed, i+1)
		if err != nil {
			return err
		}
		if seen[key] {
			return fmt.Errorf("%w: duplicate frontmatter key %q", ErrInvalid, key)
		}
		seen[key] = true
		next, err := applyFrontMatterField(key, val, lines, i, r)
		if err != nil {
			return err
		}
		i = next
	}
	return nil
}

func splitFrontMatterLine(trimmed string, lineNo int) (key, val string, err error) {
	if strings.HasPrefix(trimmed, "-") {
		return "", "", fmt.Errorf("%w: unexpected list item outside paths at frontmatter line %d", ErrInvalid, lineNo)
	}
	rawKey, rawVal, ok := strings.Cut(trimmed, ":")
	if !ok {
		return "", "", fmt.Errorf("%w: expected key: value at frontmatter line %d", ErrInvalid, lineNo)
	}
	return strings.TrimSpace(rawKey), stripInlineComment(strings.TrimSpace(rawVal)), nil
}

func applyFrontMatterField(key, val string, lines []string, idx int, r *Rule) (int, error) {
	switch key {
	case "description":
		return idx, setDescription(val, r)
	case "required":
		return idx, setBoolField("required", val, &r.Required)
	case enabledKey:
		return idx, setBoolField(enabledKey, val, &r.Enabled)
	case "priority":
		return idx, setPriority(val, r)
	case "paths":
		paths, next, err := parsePathsField(val, lines, idx)
		if err != nil {
			return idx, err
		}
		r.Paths = paths
		return next, nil
	default:
		return idx, fmt.Errorf("%w: unknown frontmatter key %q", ErrInvalid, key)
	}
}

func setDescription(val string, r *Rule) error {
	s, err := parseScalarString(val)
	if err != nil {
		return fmt.Errorf("%w: description: %v", ErrInvalid, err)
	}
	r.Description = s
	return nil
}

func setBoolField(name, val string, dst *bool) error {
	b, err := parseBool(val)
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrInvalid, name, err)
	}
	*dst = b
	return nil
}

func setPriority(val string, r *Rule) error {
	s, err := parseScalarString(val)
	if err != nil {
		return fmt.Errorf("%w: priority: %v", ErrInvalid, err)
	}
	p := Priority(strings.ToLower(strings.TrimSpace(s)))
	if !ValidatePriority(p) {
		return fmt.Errorf("%w: priority %q must be high, normal, or low", ErrInvalid, s)
	}
	r.Priority = p
	return nil
}

type quoteState struct {
	quote   byte
	escaped bool
}

func (q *quoteState) step(ch byte) {
	if q.escaped {
		q.escaped = false
		return
	}
	if q.quote == '"' && ch == '\\' {
		q.escaped = true
		return
	}
	if q.quote != 0 {
		if ch == q.quote {
			q.quote = 0
		}
		return
	}
	if ch == '"' || ch == '\'' {
		q.quote = ch
	}
}

func parseScalarString(val string) (string, error) {
	if val == "" {
		return "", nil
	}
	if strings.HasPrefix(val, `"`) {
		s, err := strconv.Unquote(val)
		if err != nil {
			return "", fmt.Errorf("invalid double-quoted string %s", val)
		}
		return s, nil
	}
	if strings.HasPrefix(val, `'`) {
		if len(val) < 2 || !strings.HasSuffix(val, `'`) {
			return "", fmt.Errorf("unterminated single-quoted string %s", val)
		}
		return strings.ReplaceAll(val[1:len(val)-1], "''", "'"), nil
	}
	return val, nil
}

func parseBool(val string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("expected true or false, got %q", val)
	}
}

// stripInlineComment removes a trailing unquoted " # ..." comment from a scalar value.
func stripInlineComment(val string) string {
	var qs quoteState
	for i := 0; i < len(val); i++ {
		ch := val[i]
		if qs.quote == 0 && ch == '#' && (i == 0 || val[i-1] == ' ' || val[i-1] == '\t') {
			return strings.TrimSpace(val[:i])
		}
		qs.step(ch)
	}
	return val
}
