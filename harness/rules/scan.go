package rules

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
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
	if !ValidateLayer(f.Layer) {
		return Rule{}, fmt.Errorf("%w: unsupported layer %q", ErrInvalid, f.Layer)
	}
	if err := ValidSlug(f.Slug); err != nil {
		return Rule{}, err
	}
	r, err := Parse(f.Content)
	if err != nil {
		return Rule{}, err
	}
	r.Slug, r.Layer, r.Source, r.Path = f.Slug, f.Layer, f.Source, f.Path
	r.Key = RuleKey(f.Layer, f.Source, f.Slug)
	r.Hash = r.ContentHash()
	return r, nil
}

// ScanDir reads every valid atomic rule file in layer's rules directory under
// rootDir. Missing directories yield empty results and no problems. Symlinked
// directories or files, unreadable files, and malformed frontmatter are
// recorded in problems.
func ScanDir(layer Layer, rootDir string) (found []Rule, problems []string) {
	files, problems := ReadDir(layer, rootDir)
	for _, file := range files {
		r, err := file.Rule()
		// [DATA-LOSS] a rule that cannot be read is named, so the person sees why it does not hold.
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", file.Path, err))
			continue
		}
		found = append(found, r)
	}
	Sort(found)
	return found, problems
}

// ReadDir reads the rule files of layer's rules directory under rootDir as they
// are. A directory that is not there holds none.
func ReadDir(layer Layer, rootDir string) (files []File, problems []string) {
	if strings.TrimSpace(rootDir) == "" {
		return nil, nil
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", rootDir, err)}
	}
	root, dir, ok, err := openExistingRulesRoot(layer, absRoot)
	if err != nil {
		return nil, []string{err.Error()}
	}
	if !ok {
		return nil, nil
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), ".")
	// [DATA-LOSS] an unreadable rules directory is reported so missing rules are visible.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, []string{fmt.Sprintf("%s: %v", dir, err)}
	}
	for _, name := range ruleNames(entries) {
		path := filepath.Join(dir, name)
		data, err := readRegularRuleFile(root, name, path)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", path, err))
			continue
		}
		files = append(files, File{Layer: layer, Source: absRoot, Slug: strings.TrimSuffix(name, ruleExt), Path: path, Content: string(data)})
	}
	return files, problems
}

// ruleExt ends the name of a rule file.
const ruleExt = ".md"

// ruleNames are the names of the rule files among entries. A hidden one is that
// of an editor or of a write on its way.
func ruleNames(entries []fs.DirEntry) []string {
	var names []string
	for _, entry := range entries {
		if name := entry.Name(); strings.HasSuffix(name, ruleExt) && !strings.HasPrefix(name, ".") && !entry.IsDir() {
			names = append(names, name)
		}
	}
	return names
}
