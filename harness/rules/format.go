package rules

import (
	"fmt"
	"strconv"
	"strings"
)

// withEnabled returns a document that Parse accepts with its enabled field set,
// and every other byte as it is: the byte order mark, the line endings, the
// comments, the order of the keys and the body.
func withEnabled(content string, enabled bool) (string, error) {
	text, marked := strings.CutPrefix(content, utf8BOM)
	lines := strings.SplitAfter(text, "\n")
	fences, ok, err := findFrontMatter(lines)
	if err != nil {
		return "", err
	}
	field := enabledKey + ": " + strconv.FormatBool(enabled)
	if ok {
		setEnabledLine(lines, fences, field, enabled)
	} else {
		end := lineEnding(lines[0])
		lines[0] = frontMatterFence + end + field + end + frontMatterFence + end + end + lines[0]
	}
	if marked {
		lines[0] = utf8BOM + lines[0]
	}
	return strings.Join(lines, ""), nil
}

// setEnabledLine writes the value into the enabled line of the frontmatter, or
// field as a line of its own before the closing fence when there is none.
func setEnabledLine(lines []string, fences frontMatter, field string, enabled bool) {
	for i := fences.start + 1; i < fences.end; i++ {
		key, rest, _ := strings.Cut(lines[i], ":")
		if strings.TrimSpace(key) != enabledKey {
			continue
		}
		old := stripInlineComment(strings.TrimSpace(rest))
		lines[i] = key + ":" + strings.Replace(rest, old, strconv.FormatBool(enabled), 1)
		return
	}
	lines[fences.end] = field + lineEnding(lines[fences.start]) + lines[fences.end]
}

func lineEnding(line string) string {
	if strings.HasSuffix(line, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

// Format renders r as a deterministic Markdown rule file with YAML frontmatter.
func Format(r Rule) (string, error) {
	if err := validateForFormat(&r); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("---\n")
	if desc := strings.TrimSpace(r.Description); desc != "" {
		b.WriteString("description: " + strconv.Quote(desc) + "\n")
	}
	b.WriteString("required: " + strconv.FormatBool(r.Required) + "\n")
	b.WriteString("priority: " + string(r.Priority) + "\n")
	b.WriteString("enabled: " + strconv.FormatBool(r.Enabled) + "\n")
	if len(r.Paths) > 0 {
		b.WriteString("paths:\n")
		for _, pat := range r.Paths {
			b.WriteString("  - " + strconv.Quote(pat) + "\n")
		}
	}
	b.WriteString("---\n")
	if body := strings.TrimRight(strings.ReplaceAll(r.Body, "\r\n", "\n"), "\n"); body != "" {
		b.WriteString(body + "\n")
	}
	return b.String(), nil
}

func validateForFormat(r *Rule) error {
	if r.Slug != "" {
		if err := ValidSlug(r.Slug); err != nil {
			return err
		}
	}
	if r.Priority == "" {
		r.Priority = PriorityNormal
	}
	if !ValidatePriority(r.Priority) {
		return fmt.Errorf("%w: priority %q must be high, normal, or low", ErrInvalid, r.Priority)
	}
	if strings.ContainsAny(r.Description, "\r\n") {
		return fmt.Errorf("%w: description must be a single line", ErrInvalid)
	}
	_, err := validatePathGlobs(r.Paths)
	return err
}
