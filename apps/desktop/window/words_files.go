package window

import (
	"slices"
	"strings"
)

// filesOf names the files that globs match: by their kind when each glob
// is one ending in any folder, such as "**/*.go", and by the globs otherwise.
// It is "" for no glob.
func filesOf(globs []string) string {
	var names []string
	for _, glob := range globs {
		name := fileKinds[strings.TrimPrefix(strings.TrimPrefix(glob, "**/"), "*")]
		if name == "" {
			return "files matching " + strings.Join(globs, ", ")
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return strings.Join(names, " and ") + " files"
}

// fileKinds are the kinds of the files a rule is often for, by their ending.
var fileKinds = map[string]string{
	".go": "Go", ".py": "Python", ".rs": "Rust", ".rb": "Ruby", ".java": "Java", ".kt": "Kotlin", ".swift": "Swift", ".php": "PHP", ".cs": "C#",
	".c": "C", ".cc": "C++", ".cpp": "C++", ".js": "JavaScript", ".jsx": "JavaScript", ".ts": "TypeScript", ".tsx": "TypeScript",
	".html": "HTML", ".css": "CSS", ".sql": "SQL", ".sh": "shell", ".md": "Markdown", ".json": "JSON", ".yaml": "YAML", ".yml": "YAML", ".toml": "TOML",
	".csv": "CSV", ".pdf": "PDF",
}
