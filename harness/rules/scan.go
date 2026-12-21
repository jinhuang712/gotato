package rules

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ScanDir reads every valid atomic rule file in layer's rules directory under
// rootDir. Missing directories yield empty results and no problems. Symlinked
// directories or files, unreadable files, and malformed frontmatter are
// recorded in problems.
func ScanDir(layer Layer, rootDir string) (found []Rule, problems []string) {
	if !ValidateLayer(layer) || strings.TrimSpace(rootDir) == "" {
		return nil, nil
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", rootDir, err)}
	}
	dir, ok, err := inspectRulesDir(layer, absRoot)
	if err != nil {
		return nil, []string{err.Error()}
	}
	if !ok {
		return nil, nil
	}
	return readRulesFromDir(layer, absRoot, dir)
}

func readRulesFromDir(layer Layer, absRoot, dir string) (found []Rule, problems []string) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	// [DATA-LOSS] an unreadable rules directory is reported so missing rules are visible.
	if err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", dir, err)}
	}
	for _, entry := range entries {
		r, keep, prob := scanRuleEntry(layer, absRoot, dir, entry.Name())
		if prob != "" {
			problems = append(problems, prob)
			continue
		}
		if keep {
			found = append(found, r)
		}
	}
	Sort(found)
	return found, problems
}

func scanRuleEntry(layer Layer, absRoot, dir, name string) (Rule, bool, string) {
	if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".md") {
		return Rule{}, false, ""
	}
	path := filepath.Join(dir, name)
	slug := strings.TrimSuffix(name, ".md")
	if err := ValidSlug(slug); err != nil {
		return Rule{}, false, fmt.Sprintf("%s: %v", path, err)
	}
	r, ok, err := loadRuleFile(layer, absRoot, path, slug)
	if err != nil {
		return Rule{}, false, fmt.Sprintf("%s: %v", path, err)
	}
	return r, ok, ""
}

func loadRuleFile(layer Layer, absRoot, path, slug string) (Rule, bool, error) {
	// [SECURITY] reject symlinked rule files so a repository cannot point rules outside its directory.
	info, err := os.Lstat(path)
	if err != nil {
		return Rule{}, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return Rule{}, false, fmt.Errorf("symlinked rule files are not allowed")
	}
	if !info.Mode().IsRegular() {
		return Rule{}, false, nil
	}
	if info.Size() > maxRuleFileBytes {
		return Rule{}, false, fmt.Errorf("exceeds %d byte rule limit", maxRuleFileBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Rule{}, false, err
	}
	parsed, err := Parse(string(data))
	if err != nil {
		return Rule{}, false, err
	}
	return attachRuleMeta(parsed, layer, absRoot, path, slug), true, nil
}

func attachRuleMeta(r Rule, layer Layer, absRoot, path, slug string) Rule {
	r.Slug = slug
	r.Layer = layer
	r.Source = absRoot
	r.Path = path
	r.Key = RuleKey(layer, absRoot, slug)
	r.Hash = r.ContentHash()
	return r
}
