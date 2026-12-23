package rules

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/harness/internal/frontmatter"
)

// Format renders r as a deterministic Markdown rule file with frontmatter.
func Format(r Rule) (string, error) {
	r.Priority = cmp.Or(r.Priority, PriorityNormal)
	if err := validate(r); err != nil {
		return "", err
	}
	doc := frontmatter.New()
	if description := strings.TrimSpace(r.Description); description != "" {
		doc.Set(descriptionKey, frontmatter.Quote(description))
	}
	doc.Set(requiredKey, strconv.FormatBool(r.Required))
	doc.Set(priorityKey, string(r.Priority))
	doc.Set(enabledKey, strconv.FormatBool(r.Enabled))
	if len(r.Paths) > 0 {
		doc.SetList(pathsKey, r.Paths)
	}
	doc.SetBody(strings.TrimRight(strings.ReplaceAll(r.Body, "\r\n", "\n"), "\n"))
	return doc.Text(), nil
}

func validate(r Rule) error {
	if r.Slug != "" {
		if err := ValidateSlug(r.Slug); err != nil {
			return err
		}
	}
	if !r.Priority.Valid() {
		return invalid("unsupported priority %q (want high, normal, or low)", r.Priority)
	}
	if err := ValidateGlobs(r.Paths); err != nil {
		return invalid("paths: %v", err)
	}
	return nil
}

// rewrite returns content, the file of the rule was, as the file of the rule
// now. It changes the fields and the body that differ, and no other byte: the
// byte order mark, the line endings, the comments and the order stay.
func rewrite(content string, was, now Rule) (string, error) {
	doc, err := frontmatter.Parse(content)
	if err != nil {
		return "", invalid("%v", err)
	}
	if was.Body != now.Body {
		doc.SetBody(now.Body)
	}
	switch {
	case was.Description == now.Description:
	case now.Description == "":
		doc.Remove(descriptionKey)
	default:
		doc.Set(descriptionKey, frontmatter.Quote(now.Description))
	}
	if was.Required != now.Required {
		doc.Set(requiredKey, strconv.FormatBool(now.Required))
	}
	if was.Priority != now.Priority {
		doc.Set(priorityKey, string(now.Priority))
	}
	if was.Enabled != now.Enabled {
		doc.Set(enabledKey, strconv.FormatBool(now.Enabled))
	}
	switch {
	case slices.Equal(was.Paths, now.Paths):
	case len(now.Paths) == 0:
		doc.Remove(pathsKey)
	default:
		doc.SetList(pathsKey, now.Paths)
	}
	return doc.Text(), nil
}

// keepWritten is the file old changed to hold the rule of formatted, or
// formatted itself when that cannot be done.
func keepWritten(old, formatted string) string {
	was, err := Parse(old)
	if err != nil {
		return formatted
	}
	now, err := Parse(formatted)
	if err != nil {
		return formatted
	}
	content, err := rewrite(old, was, now)
	if err != nil {
		return formatted
	}
	// [DATA-LOSS] an edit that does not read back as asked, such as a body that begins with a fence, is written whole.
	if got, err := Parse(content); err != nil || got.Hash != now.Hash {
		return formatted
	}
	return content
}

// withEnabled is the file old with the rule in it on or off, and old itself when
// it is so already.
func withEnabled(old string, enabled bool) (string, error) {
	was, err := Parse(old)
	if err != nil {
		return "", err
	}
	now := was
	now.Enabled = enabled
	content, err := rewrite(old, was, now)
	if err != nil {
		return "", err
	}
	// [DATA-LOSS] an edit that does not read back as asked never replaces the person's file.
	if got, err := Parse(content); err != nil || got.Enabled != now.Enabled {
		return "", invalid("cannot set enabled to %t", enabled)
	}
	return content, nil
}
