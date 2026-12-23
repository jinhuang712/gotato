package rules

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/harness/internal/frontmatter"
)

// The fields of the frontmatter.
const (
	descriptionKey = "description"
	requiredKey    = "required"
	priorityKey    = "priority"
	enabledKey     = "enabled"
	pathsKey       = "paths"
)

// Parse parses the Markdown text of a rule. Its frontmatter is optional and
// strict: an unknown field, a value of the wrong kind or an invalid glob is an
// error, since a rule for some files that loses its paths would hold for all. A
// rule with no frontmatter gets the defaults: Required=true,
// Priority=PriorityNormal, Enabled=true, Paths=nil. Bytes and Revision are those
// of content as it is.
func Parse(content string) (Rule, error) {
	r := Rule{
		Required: true,
		Priority: PriorityNormal,
		Enabled:  true,
		Bytes:    int64(len(content)),
		Revision: RawRevision([]byte(content)),
	}
	doc, err := frontmatter.Parse(content)
	if err != nil {
		return Rule{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	for _, field := range doc.Fields() {
		read, known := fieldReaders[field.Name]
		if !known {
			return Rule{}, fmt.Errorf("%w: unknown field %q at frontmatter line %d", ErrInvalid, field.Name, field.Line)
		}
		if err := read(&r, field); err != nil {
			return Rule{}, fmt.Errorf("%w: %s: %w", ErrInvalid, field.Name, err)
		}
	}
	r.Body = strings.Trim(strings.ReplaceAll(doc.Body(), "\r\n", "\n"), "\n")
	r.Hash = r.ContentHash()
	return r, nil
}

// fieldReaders read each field into a rule.
var fieldReaders = map[string]func(r *Rule, field frontmatter.Field) error{
	descriptionKey: func(r *Rule, field frontmatter.Field) (err error) {
		r.Description, err = field.Text()
		return err
	},
	requiredKey: func(r *Rule, field frontmatter.Field) error { return readBool(field, &r.Required) },
	enabledKey:  func(r *Rule, field frontmatter.Field) error { return readBool(field, &r.Enabled) },
	priorityKey: func(r *Rule, field frontmatter.Field) error {
		text, err := field.Text()
		if err != nil {
			return err
		}
		r.Priority = Priority(strings.ToLower(strings.TrimSpace(text)))
		if !ValidatePriority(r.Priority) {
			return fmt.Errorf("priority %q must be high, normal, or low", text)
		}
		return nil
	},
	pathsKey: func(r *Rule, field frontmatter.Field) (err error) {
		// [CONTRACT] a list that is empty by mistake never degrades into a rule that always holds.
		if r.Paths, err = field.List(); err != nil {
			return err
		}
		return ValidateGlobs(r.Paths)
	},
}

func readBool(field frontmatter.Field, into *bool) error {
	text, err := field.Text()
	if err != nil {
		return err
	}
	switch strings.ToLower(text) {
	case "true":
		*into = true
	case "false":
		*into = false
	default:
		return errors.New("expected true or false, got " + text)
	}
	return nil
}
