package rules

import (
	"errors"
	"strings"

	"github.com/jinhuang712/gotato/harness/internal/frontmatter"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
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
		Revision: rawRevision([]byte(content)),
	}
	doc, err := frontmatter.Parse(content)
	if err != nil {
		return Rule{}, invalid("%v", err)
	}
	for _, field := range doc.Fields() {
		read, known := fieldReaders[field.Name]
		if !known {
			return Rule{}, invalid("unknown field %q at frontmatter line %d", field.Name, field.Line)
		}
		if err := read(&r, field); err != nil {
			return Rule{}, invalid("%s: %s", field.Name, detailOf(err))
		}
	}
	r.Body = strings.Trim(strings.ReplaceAll(doc.Body(), "\r\n", "\n"), "\n")
	r.Hash = r.ContentHash()
	return r, nil
}

// detailOf is what err says, without the words that every error of a rule begins
// with.
func detailOf(err error) string {
	if detail, ok := refusal.Detail(err, ErrInvalid); ok {
		return detail
	}
	return err.Error()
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
		if text == "" {
			return errors.New("expected high, normal, or low")
		}
		r.Priority, err = ParsePriority(text)
		return err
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
