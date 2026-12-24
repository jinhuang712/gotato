package testkit

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// guardTags is the closed list of what a guard protects ("Tag every guard" in
// AGENTS.md).
var guardTags = map[string]bool{
	"SECURITY": true, "DATA-LOSS": true, "OWNERSHIP": true, "LIVENESS": true, "CONCURRENCY": true, "FAILURE-CLASS": true,
	"CONTRACT": true, "EXTENSION": true, "WORKAROUND": true, "LIMITATION": true, "IMPORTANT": true,
}

// guardComment is a comment line that starts with a tag, and the reason after it.
var guardComment = regexp.MustCompile(`// \[([A-Z][A-Z-]*)\](.*)$`)

// RequireTaggedGuards fails the test when the comment of a guard in the Go files
// under dirs that are no tests has a tag that is not of the closed list, or does not give its
// reason in the one line of the tag.
func RequireTaggedGuards(t reporter, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			source, err := os.ReadFile(path)
			for _, problem := range guardProblems(string(source)) {
				t.Errorf("%s: %s", path, problem)
			}
			return err
		})
		if err != nil {
			t.Fatalf("read the source: %v", err)
		}
	}
}

// guardProblems says what is wrong with the guards' comments in source.
func guardProblems(source string) []string {
	var problems []string
	lines := strings.Split(source, "\n")
	for i, line := range lines {
		guard := guardComment.FindStringSubmatch(line)
		if guard == nil {
			continue
		}
		tag, reason := guard[1], strings.TrimSpace(guard[2])
		if !guardTags[tag] {
			problems = append(problems, fmt.Sprintf("line %d: [%s] is no tag of a guard", i+1, tag))
		}
		if reason == "" {
			problems = append(problems, fmt.Sprintf("line %d: [%s] gives no reason", i+1, tag))
		}
		if i+1 < len(lines) && continuesComment(line, lines[i+1]) {
			problems = append(problems, fmt.Sprintf("line %d: the reason of [%s] goes on in the next line", i+1, tag))
		}
	}
	return problems
}

// continuesComment reports whether next goes on with the comment that is the
// whole of line, and is no guard of its own.
func continuesComment(line, next string) bool {
	line, next = strings.TrimSpace(line), strings.TrimSpace(next)
	return strings.HasPrefix(line, "//") && strings.HasPrefix(next, "// ") && !guardComment.MatchString(next)
}
