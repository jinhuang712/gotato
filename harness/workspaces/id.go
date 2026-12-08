package workspaces

import (
	"strings"
	"unicode"
)

const (
	// maxIDRunes bounds the directory name made from a name, so with its
	// number it stays far under the 255 bytes a file system allows.
	maxIDRunes = 40
	// fallbackID names a Workspace whose name has no letter or digit.
	fallbackID = "workspace"
)

// reservedNames are the names Windows keeps for devices, in lower case.
var reservedNames = map[string]bool{
	"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true,
}

// idOf is a name as a directory name a person can read: the letters, marks
// and digits of any script stay, and each run of anything else becomes one
// "-". It is never empty, never starts with a dot, is at most maxIDRunes
// long, and is no name Windows keeps.
func idOf(name string) string {
	var b strings.Builder
	runes, dash := 0, true
	for _, r := range name {
		if runes == maxIDRunes {
			break
		}
		switch {
		case unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			runes, dash = runes+1, false
		case !dash:
			b.WriteByte('-')
			runes, dash = runes+1, true
		}
	}
	id := strings.TrimRight(b.String(), "-")
	if id == "" {
		return fallbackID
	}
	if reservedNames[strings.ToLower(id)] {
		return id + "-" + fallbackID
	}
	return id
}

// validID reports whether id is one directory name that can stand for a
// Workspace: no path, no separator, no dot at its start.
func validID(id string) bool {
	// [SECURITY] an ID is one name under the Workspaces directory, so "..", a slash or an absolute path reaches no other place.
	return id != "" && !strings.HasPrefix(id, ".") && !strings.ContainsAny(id, "/\\:\x00")
}
