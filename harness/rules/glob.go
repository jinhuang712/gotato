package rules

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// ValidateGlob validates a path glob pattern used in a rule's paths field.
func ValidateGlob(pattern string) error {
	if strings.TrimSpace(pattern) == "" || strings.TrimSpace(pattern) != pattern {
		return fmt.Errorf("glob pattern %q must be non-empty without surrounding whitespace", pattern)
	}
	if strings.ContainsAny(pattern, "\x00\\") {
		return fmt.Errorf("glob pattern %q must use forward slashes without NUL", pattern)
	}
	for seg := range strings.SplitSeq(pattern, "/") {
		if err := validateGlobSegment(pattern, seg); err != nil {
			return err
		}
	}
	return nil
}

// ValidateGlobs validates every pattern of a rule's paths field.
func ValidateGlobs(patterns []string) error {
	for _, pattern := range patterns {
		if err := ValidateGlob(pattern); err != nil {
			return err
		}
	}
	return nil
}

func validateGlobSegment(pattern, seg string) error {
	if seg == ".." {
		return fmt.Errorf("glob pattern %q must not contain '..'", pattern)
	}
	if seg == "**" {
		return nil
	}
	if strings.Contains(seg, "**") {
		return fmt.Errorf("glob pattern %q: '**' must occupy a whole path segment", pattern)
	}
	if _, err := path.Match(seg, "a"); err != nil {
		return fmt.Errorf("glob pattern %q: %w", pattern, err)
	}
	return nil
}

// MatchGlob reports whether slash-separated relPath matches pattern.
// Pattern supports '*', '?', '[...]', and '**' matching zero or more path segments.
func MatchGlob(pattern, relPath string) bool {
	if ValidateGlob(pattern) != nil {
		return false
	}
	rel := cleanSlash(relPath)
	pat := strings.TrimPrefix(strings.TrimPrefix(pattern, "./"), "/")
	if rel == "" || pat == "" {
		return false
	}
	return matchSegments(splitNonEmpty(pat), splitNonEmpty(rel))
}

// MatchAny reports whether relPath matches any pattern in patterns.
func MatchAny(patterns []string, relPath string) bool {
	for _, pat := range patterns {
		if MatchGlob(pat, relPath) {
			return true
		}
	}
	return false
}

// MatchPath reports whether r's path globs match targetPath under scopeRoot.
// Workspace and folder rules only match paths inside their scopeRoot (or
// r.Source when scopeRoot is empty). Global rules match against the relative
// path inside scopeRoot when available, or against the cleaned path and
// basename when unbound or outside scopeRoot.
func MatchPath(r Rule, scopeRoot, targetPath string) bool {
	var roots []string
	if scopeRoot != "" {
		roots = []string{scopeRoot}
	}
	return MatchPathInRoots(r, roots, targetPath)
}

// MatchPathInRoots reports whether r's path globs match targetPath against
// workRoots (a plain workspace root or a named Workspace's bound folder roots).
// Folder rules remain confined to their own r.Source root; workspace rules
// match relative to any applicable work root (or r.Source when workRoots is
// empty); global rules match relative to workRoots when targetPath lies inside
// one, falling back to cleaned path and basename only when unbound or outside.
func MatchPathInRoots(r Rule, workRoots []string, targetPath string) bool {
	if !r.Active() || !r.IsPathScoped() || strings.TrimSpace(targetPath) == "" {
		return false
	}
	switch r.Layer {
	case LayerGlobal:
		return matchGlobalPath(r, workRoots, targetPath)
	case LayerFolder:
		return matchFolderPath(r, workRoots, targetPath)
	default:
		return matchWorkspacePath(r, workRoots, targetPath)
	}
}

func matchGlobalPath(r Rule, workRoots []string, targetPath string) bool {
	inAnyRoot := false
	for _, root := range workRoots {
		if root == "" {
			continue
		}
		if rel, ok := relWithin(root, targetPath); ok {
			inAnyRoot = true
			if MatchAny(r.Paths, rel) {
				return true
			}
		}
	}
	if inAnyRoot {
		return false
	}
	cleaned := cleanSlash(targetPath)
	if MatchAny(r.Paths, cleaned) {
		return true
	}
	base := path.Base(cleaned)
	return base != "" && base != "." && base != "/" && MatchAny(r.Paths, base)
}

func matchWorkspacePath(r Rule, workRoots []string, targetPath string) bool {
	if len(workRoots) == 0 && r.Source != "" {
		workRoots = []string{r.Source}
	}
	for _, root := range workRoots {
		if root == "" {
			continue
		}
		if rel, ok := relWithin(root, targetPath); ok && MatchAny(r.Paths, rel) {
			return true
		}
	}
	return false
}

func matchFolderPath(r Rule, workRoots []string, targetPath string) bool {
	root := r.Source
	if root == "" && len(workRoots) > 0 {
		root = workRoots[0]
	}
	if root == "" {
		return false
	}
	rel, ok := relWithin(root, targetPath)
	return ok && MatchAny(r.Paths, rel)
}

func relWithin(root, target string) (string, bool) {
	if filepath.IsAbs(root) && filepath.IsAbs(target) {
		return relWithinAbs(root, target)
	}
	return relWithinLogical(root, target)
}

func relWithinAbs(root, target string) (string, bool) {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(target))
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	if isOutsideOrSelf(rel) {
		return "", false
	}
	return rel, true
}

func relWithinLogical(root, target string) (string, bool) {
	cleanRoot := strings.TrimSuffix(cleanSlash(root), "/")
	cleanTarget := cleanSlash(target)
	if cleanRoot == "" {
		if strings.HasPrefix(cleanTarget, "/") || isOutsideOrSelf(cleanTarget) {
			return "", false
		}
		return cleanTarget, true
	}
	if !strings.HasPrefix(cleanTarget, cleanRoot+"/") {
		return "", false
	}
	rel := strings.TrimPrefix(cleanTarget, cleanRoot+"/")
	if isOutsideOrSelf(rel) {
		return "", false
	}
	return rel, true
}

func isOutsideOrSelf(rel string) bool {
	return rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../")
}

func cleanSlash(p string) string {
	s := path.Clean(filepath.ToSlash(p))
	s = strings.TrimPrefix(s, "./")
	if s == "." {
		return ""
	}
	return s
}

func splitNonEmpty(s string) []string {
	var out []string
	for seg := range strings.SplitSeq(s, "/") {
		if seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// matchSegments matches glob segments with '**' using bounded dynamic programming
// so pathological patterns with many '**' never suffer exponential backtracking.
func matchSegments(pat, text []string) bool {
	// [LIVENESS] DP table keeps glob matching O(|pat|*|text|) for any number of '**' segments.
	dp := make([]bool, len(text)+1)
	next := make([]bool, len(text)+1)
	dp[0] = true
	for _, seg := range pat {
		advanceMatchRow(seg, text, dp, next)
		dp, next = next, dp
		if !slices.Contains(dp, true) {
			return false
		}
	}
	return dp[len(text)]
}

func advanceMatchRow(seg string, text []string, prev, next []bool) {
	clear(next)
	if seg == "**" {
		next[0] = prev[0]
		for j := 1; j <= len(text); j++ {
			next[j] = prev[j] || next[j-1]
		}
		return
	}
	for j := 1; j <= len(text); j++ {
		if prev[j-1] {
			if ok, _ := path.Match(seg, text[j-1]); ok {
				next[j] = true
			}
		}
	}
}
