package contract

import "strings"

// The words of a letter of the kind LetterWorkspaceContext that say where a
// Session works. The harness writes them, and a Client reads the place from
// them.
const (
	workspaceTag      = "workspace"
	workspaceDeltaTag = "workspace_delta"

	unboundLead       = "Unbound conversation"
	unboundText       = unboundLead + " (no project folder or named Workspace assigned yet)."
	workspaceNameLead = "Workspace: "
	commandsStartIn   = "Commands start in "
	afterCommandsDir  = ", so name files by absolute paths."
)

// UnboundPlace is the block of a Session that works in no folder of the
// person's. more is what else is said of it, and may be empty.
func UnboundPlace(more string) string {
	if more != "" {
		more = "\n" + more
	}
	return LineBlock(workspaceTag, unboundText+more)
}

// FolderPlace is the block of a Session that works in the folder dir.
func FolderPlace(dir string) string { return LineBlock(workspaceTag, Inline(dir)) }

// NamedPlace is the block of a Session that works in the Workspace name, whose
// settings dir holds: work says where its work is, and settings what is kept in
// dir.
func NamedPlace(name, dir, work, settings string) string {
	return LineBlock(workspaceTag, workspaceNameLead+Inline(name)+"\n"+work+"\n"+
		commandsStartIn+Inline(dir)+afterCommandsDir+" "+settings)
}

// WorkspaceDelta is the text of a letter that gives parts of the workspace
// context anew, and not the whole.
func WorkspaceDelta(parts []string) string {
	return LineBlock(workspaceDeltaTag, strings.Join(parts, "\n\n"))
}

// IsWorkspaceDelta reports whether text, that of a letter of the kind
// LetterWorkspaceContext, gives parts of the workspace context only.
func IsWorkspaceDelta(text string) bool {
	return strings.HasPrefix(text, openTag(workspaceDeltaTag, nil))
}

// IsFullWorkspaceContext reports whether text, that of a letter of the kind
// LetterWorkspaceContext, gives all of the workspace context.
func IsFullWorkspaceContext(text string) bool {
	return strings.Contains(text, openTag(workspaceTag, nil)) && !IsWorkspaceDelta(text)
}

// PlaceIn returns the folder and the name of the Workspace that text, a letter
// of the kind LetterWorkspaceContext, names first. Both are empty for a Session
// that works in no folder, and ok is false when the text names no place.
func PlaceIn(text string) (folder, name string, ok bool) {
	text = strings.TrimPrefix(text, openTag(workspaceDeltaTag, nil)+"\n")
	text, ok = strings.CutPrefix(text, openTag(workspaceTag, nil)+"\n")
	if !ok {
		return "", "", false
	}
	text, _, _ = strings.Cut(text, "\n"+closeTag(workspaceTag))
	first, rest, _ := strings.Cut(text, "\n")
	name, named := strings.CutPrefix(first, workspaceNameLead)
	switch {
	case named:
		_, dir, _ := strings.Cut(rest, commandsStartIn)
		dir, _, _ = strings.Cut(dir, afterCommandsDir)
		return ReadInline(dir), ReadInline(name), true
	case strings.HasPrefix(first, unboundLead):
		return "", "", true
	}
	return ReadInline(first), "", true
}
