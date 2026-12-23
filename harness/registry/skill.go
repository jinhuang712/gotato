package registry

import (
	"errors"
	"fmt"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/frontmatter"
)

// check is why the model could not be told of a skill, or nil.
func (d SkillDoc) check() error {
	switch {
	case d.Name == "":
		return errors.New("the skill has no name, so it is left out")
	case d.Description == "":
		return errors.New("the skill has no description, so it is left out")
	}
	return nil
}

// parseSkill reads the text of a SKILL.md. Its frontmatter holds the name, which
// is that of its directory dir when it is left out, and the description. Other
// fields are those of other programs and are ignored.
func parseSkill(dir, content string) (SkillDoc, error) {
	doc, err := frontmatter.Parse(content)
	if err != nil {
		return SkillDoc{}, err
	}
	d := SkillDoc{Body: doc.Body(), Bytes: int64(len(content))}
	for _, field := range doc.Fields() {
		var into *string
		switch field.Name {
		case "name":
			into = &d.Name
		case "description":
			into = &d.Description
		default:
			continue
		}
		text, err := field.Text()
		if err != nil {
			return SkillDoc{}, fmt.Errorf("%s: %w", field.Name, err)
		}
		*into = contract.OneLine(text)
	}
	if d.Name == "" {
		d.Name = dir
	}
	return d, nil
}
