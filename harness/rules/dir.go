package rules

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/problem"
)

// Dir is the rules directory of one layer in one folder. The directory need not
// be there: it then holds no rule, and Save makes it.
type Dir struct {
	layer  Layer
	source string
}

// DirOf is the rules directory of layer in the folder source, which is the
// configuration directory for LayerGlobal.
func DirOf(layer Layer, source string) (Dir, error) {
	if !layer.Valid() {
		return Dir{}, invalid("unsupported layer %q", layer)
	}
	if strings.TrimSpace(source) == "" {
		return Dir{}, invalid("empty root directory")
	}
	source, err := filepath.Abs(source)
	if err != nil {
		return Dir{}, invalid("%v", err)
	}
	return Dir{layer: layer, source: source}, nil
}

// DirFor is the rules directory a scope of the contract names: that of the
// configuration directory globalDir, or that of the folder workspace.
func DirFor(scope, globalDir, workspace string) (Dir, error) {
	switch scope {
	case contract.RuleScopeGlobal:
		if strings.TrimSpace(globalDir) == "" {
			return Dir{}, invalid("no global configuration directory is configured")
		}
		return DirOf(LayerGlobal, globalDir)
	case contract.RuleScopeWorkspace:
		if strings.TrimSpace(workspace) == "" {
			return Dir{}, invalid(`workspace-scoped rule requires a bound folder or named Workspace; use scope "global" for unbound conversations`)
		}
		return DirOf(LayerWorkspace, workspace)
	}
	return Dir{}, invalid("unsupported scope %q (want global or workspace)", scope)
}

// Source is the folder the rules belong to.
func (d Dir) Source() string { return d.source }

// parts are the names of the directories from the source to the rules.
func (d Dir) parts() []string {
	if d.layer == LayerGlobal {
		return []string{contract.RulesDir}
	}
	return []string{contract.FolderSettingsDir, contract.RulesDir}
}

func (d Dir) path() string { return filepath.Join(append([]string{d.source}, d.parts()...)...) }

// Files reads the rule files as they are. A file or a directory that cannot be
// read is named in problems, and so is one that is a link.
func (d Dir) Files() (files []File, problems []contract.Problem) {
	dir, err := d.open()
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	// [DATA-LOSS] an unreadable rules directory is named, so the person sees why its rules are missing.
	if err != nil {
		return nil, []contract.Problem{problem.Of(d.path(), err)}
	}
	defer dir.close()
	names, err := dir.names()
	if err != nil {
		return nil, []contract.Problem{problem.Of(d.path(), err)}
	}
	for _, slug := range names {
		kept, err := dir.read(slug)
		file := d.file(slug, kept.content)
		if err != nil {
			problems = append(problems, file.Problem(err))
			continue
		}
		files = append(files, file)
	}
	return files, problems
}

// Scan reads the rules, in the order of Compare. One that cannot be read is
// named in problems.
func (d Dir) Scan() (found []Rule, problems []contract.Problem) {
	files, problems := d.Files()
	for _, file := range files {
		r, err := file.Rule()
		// [DATA-LOSS] a rule that cannot be read is named, so the person sees why it does not hold.
		if err != nil {
			problems = append(problems, file.Problem(err))
			continue
		}
		found = append(found, r)
	}
	Sort(found)
	return found, problems
}

// Get reads one rule.
func (d Dir) Get(slug string) (Rule, error) {
	if err := ValidateSlug(slug); err != nil {
		return Rule{}, err
	}
	dir, err := d.open()
	if err != nil {
		return Rule{}, err
	}
	defer dir.close()
	kept, err := dir.read(slug)
	if err != nil {
		return Rule{}, at(d.file(slug, "").Path, err)
	}
	return d.file(slug, kept.content).Rule()
}

func (d Dir) file(slug, content string) File {
	return File{Layer: d.layer, Source: d.source, Slug: slug, Path: filepath.Join(d.path(), slug+ruleExt), Content: content}
}

// Save writes the rule slug. What r does not change of a file that is there stays
// as the person wrote it.
func (d Dir) Save(slug string, want Revision, r Rule) (Rule, error) {
	r.Slug = slug
	formatted, err := Format(r)
	if err != nil {
		return Rule{}, err
	}
	dir, err := d.make()
	if err != nil {
		return Rule{}, err
	}
	defer dir.close()
	return dir.change(slug, want, func(old *string) (string, error) {
		if old == nil {
			return formatted, nil
		}
		return keepWritten(*old, formatted), nil
	})
}

// SetEnabled turns a rule on or off. It changes no other byte of the file, and
// writes none when the rule is in that state already.
func (d Dir) SetEnabled(slug string, want Revision, enabled bool) (Rule, error) {
	dir, err := d.openFor(want)
	if err != nil {
		return Rule{}, err
	}
	defer dir.close()
	return dir.change(slug, want, func(old *string) (string, error) {
		if old == nil {
			return "", ErrNotFound
		}
		return withEnabled(*old, enabled)
	})
}

// Delete removes the rule slug, also one that cannot be read as a rule.
func (d Dir) Delete(slug string, want Revision) error {
	dir, err := d.openFor(want)
	if err != nil {
		return err
	}
	defer dir.close()
	return dir.remove(slug, want)
}

// openFor opens the directory for a change of a rule that is there.
func (d Dir) openFor(want Revision) (*openDir, error) {
	dir, err := d.open()
	if errors.Is(err, ErrNotFound) {
		if changed := want.check(nil); changed != nil {
			return nil, changed
		}
	}
	return dir, err
}
