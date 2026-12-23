package rules

import (
	"fmt"
	"strconv"
	"strings"
)

// The fields of the frontmatter.
const (
	descriptionKey = "description"
	requiredKey    = "required"
	priorityKey    = "priority"
	enabledKey     = "enabled"
	pathsKey       = "paths"
)

// lineFields are the fields that stand on one line, in the order Format writes
// them, each with its value as text. An empty value leaves the line out.
var lineFields = []struct {
	key   string
	value func(r Rule) string
}{
	{descriptionKey, func(r Rule) string {
		if desc := strings.TrimSpace(r.Description); desc != "" {
			return strconv.Quote(desc)
		}
		return ""
	}},
	{requiredKey, func(r Rule) string { return strconv.FormatBool(r.Required) }},
	{priorityKey, func(r Rule) string { return string(r.Priority) }},
	{enabledKey, func(r Rule) string { return strconv.FormatBool(r.Enabled) }},
}

// Format renders r as a deterministic Markdown rule file with YAML frontmatter.
func Format(r Rule) (string, error) {
	if err := validateForFormat(&r); err != nil {
		return "", err
	}
	lines := []string{frontMatterFence}
	for _, field := range lineFields {
		if value := field.value(r); value != "" {
			lines = append(lines, field.key+": "+value)
		}
	}
	lines = append(append(lines, pathsLines(r.Paths)...), frontMatterFence)
	if body := strings.TrimRight(strings.ReplaceAll(r.Body, "\r\n", "\n"), "\n"); body != "" {
		lines = append(lines, body)
	}
	return strings.Join(lines, "\n") + "\n", nil
}

// pathsLines are the lines of the paths field, or none when paths is empty.
func pathsLines(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	lines := []string{pathsKey + ":"}
	for _, pat := range paths {
		lines = append(lines, "  - "+strconv.Quote(pat))
	}
	return lines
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
