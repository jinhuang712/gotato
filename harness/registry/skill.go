package registry

import (
	"errors"
	"fmt"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/frontmatter"
)

// errNoDescription is why a skill is left out that the model would know by its
// name alone.
var errNoDescription = errors.New("the skill has no description, so it is left out")

// parseSkill reads the text of a SKILL.md: the name in its frontmatter, which
// may be empty, its description on one line, and the text after them. Other
// fields are those of other programs and are ignored.
func parseSkill(content string) (name, description, body string, err error) {
	doc, err := frontmatter.Parse(content)
	if err != nil {
		return "", "", "", err
	}
	for _, field := range doc.Fields() {
		var into *string
		switch field.Name {
		case "name":
			into = &name
		case "description":
			into = &description
		default:
			continue
		}
		text, err := field.Text()
		if err != nil {
			return "", "", "", fmt.Errorf("%s: %w", field.Name, err)
		}
		*into = contract.OneLine(text)
	}
	if description == "" {
		return "", "", "", errNoDescription
	}
	return name, description, doc.Body(), nil
}
