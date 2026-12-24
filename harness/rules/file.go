package rules

import (
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/problem"
)

// File is a rule as it is kept: where it comes from, and its Markdown text. It
// is read by Rule, whether it is a file or a row in the store of a service.
type File struct {
	Layer Layer
	// Source is the folder or the store the rule belongs to.
	Source string
	// Slug is its name in there.
	Slug    string
	Path    string
	Content string
}

// Rule parses the text of f, and says where the rule is from.
func (f File) Rule() (Rule, error) {
	if !f.Layer.Valid() {
		return Rule{}, invalid("unsupported layer %q", f.Layer)
	}
	if err := ValidateSlug(f.Slug); err != nil {
		return Rule{}, err
	}
	r, err := Parse(f.Content)
	if err != nil {
		return Rule{}, err
	}
	r.Slug, r.Layer, r.Source, r.Path = f.Slug, f.Layer, f.Source, f.Path
	r.Key = contract.RuleKey(string(f.Layer), f.Source, f.Slug)
	r.Hash = r.ContentHash()
	return r, nil
}

// Problem says why f is no rule, for the person whose file it is.
func (f File) Problem(err error) contract.Problem { return problem.Of(f.Path, err) }
