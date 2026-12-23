package rules

import (
	"cmp"
	"fmt"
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
		if err := ValidSlug(r.Slug); err != nil {
			return err
		}
	}
	if !ValidatePriority(r.Priority) {
		return fmt.Errorf("%w: priority %q must be high, normal, or low", ErrInvalid, r.Priority)
	}
	if err := ValidateGlobs(r.Paths); err != nil {
		return fmt.Errorf("%w: paths: %w", ErrInvalid, err)
	}
	return nil
}

// rewrite returns content, the file of the rule was, as the file of the rule
// now. It changes the fields and the body that differ, and no other byte: the
// byte order mark, the line endings, the comments and the order stay.
func rewrite(content string, was, now Rule) (string, error) {
	doc, err := frontmatter.Parse(content)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalid, err)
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
