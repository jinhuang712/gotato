package rules

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type scanScope struct {
	root    *os.Root
	layer   Layer
	absRoot string
	dir     string
}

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
	root, dir, ok, err := openExistingRulesRoot(layer, absRoot)
	if err != nil {
		return nil, []string{err.Error()}
	}
	if !ok {
		return nil, nil
	}
	defer func() { _ = root.Close() }()
	return readRulesFromRoot(scanScope{root: root, layer: layer, absRoot: absRoot, dir: dir})
}

func readRulesFromRoot(sc scanScope) (found []Rule, problems []string) {
	entries, err := fs.ReadDir(sc.root.FS(), ".")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	// [DATA-LOSS] an unreadable rules directory is reported so missing rules are visible.
	if err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", sc.dir, err)}
	}
	for _, entry := range entries {
		r, keep, prob := scanRuleEntry(sc, entry.Name())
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

func scanRuleEntry(sc scanScope, name string) (Rule, bool, string) {
	if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".md") {
		return Rule{}, false, ""
	}
	path := filepath.Join(sc.dir, name)
	slug := strings.TrimSuffix(name, ".md")
	if err := ValidSlug(slug); err != nil {
		return Rule{}, false, fmt.Sprintf("%s: %v", path, err)
	}
	r, ok, err := loadRuleFile(sc, name, path, slug)
	if err != nil {
		return Rule{}, false, fmt.Sprintf("%s: %v", path, err)
	}
	return r, ok, ""
}

func loadRuleFile(sc scanScope, name, path, slug string) (Rule, bool, error) {
	// [SECURITY] reject symlinked rule files and read relative to the confined os.Root with O_NOFOLLOW.
	info, err := sc.root.Lstat(name)
	if err != nil {
		return Rule{}, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return Rule{}, false, errors.New("symlinked rule files are not allowed")
	}
	if !info.Mode().IsRegular() {
		return Rule{}, false, nil
	}
	data, err := readRegularRuleFile(sc.root, name, path)
	if err != nil {
		return Rule{}, false, err
	}
	parsed, err := Parse(string(data))
	if err != nil {
		return Rule{}, false, err
	}
	return attachRuleMeta(parsed, sc.layer, sc.absRoot, path, slug), true, nil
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
