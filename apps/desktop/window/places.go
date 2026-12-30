package window

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// places are what the window calls the folders that conversations work in: the
// named Workspaces, and the person's home folder.
type places struct {
	spaces []contract.WorkspaceInfo
	home   string
	marks  workspaceMarks
}

// places are the places as the Daemon listed the Workspaces last. A binding that
// calls it follows the list.
func (s *spaceState) places() places { return places{s.list.Get().Workspaces, s.a.cfg.Home, s.marks} }

// noFolder is how the window calls the place of a conversation that works in
// no folder of the person.
const noFolder = "No folder"

// byDir finds the named Workspace whose directory is dir.
func (p places) byDir(dir string) (contract.WorkspaceInfo, bool) {
	i := slices.IndexFunc(p.spaces, func(w contract.WorkspaceInfo) bool { return dir != "" && w.Dir == dir })
	if i < 0 {
		return contract.WorkspaceInfo{}, false
	}
	return p.spaces[i], true
}

// name is the name of the named Workspace whose directory is dir, or else of the
// folder.
func (p places) name(dir string) string {
	if w, ok := p.byDir(dir); ok {
		return w.Name
	}
	return p.folder(dir)
}

// folder is the last name of a folder's path, "Home" for the person's home
// folder, and noFolder for none.
func (p places) folder(dir string) string {
	switch dir {
	case "":
		return noFolder
	case p.home:
		return "Home"
	}
	return filepath.Base(dir)
}

// icon is the icon of a named Workspace when dir is the directory of one, of a
// folder, or of none when dir is "".
func (p places) icon(dir string) symbol {
	if dir == "" {
		return mono(iconNoFolder)
	}
	if w, ok := p.byDir(dir); ok {
		return p.marks.forID(w.ID)
	}
	return mono(iconFolder)
}

// placeName is how a place is called among others: its name, and the name of the
// folder that holds it when another folder among them has the same name.
type placeName struct{ name, near string }

// names labels the groups together, using unfiled for the group without a folder.
// A named Workspace is known by its name alone.
func (p places) names(dirs []string, unfiled string) map[string]placeName {
	name := func(dir string) string {
		if dir == "" {
			return unfiled
		}
		return p.name(dir)
	}
	count := map[string]int{}
	for _, dir := range dirs {
		if _, named := p.byDir(dir); !named {
			count[name(dir)]++
		}
	}
	names := make(map[string]placeName, len(dirs))
	for _, dir := range dirs {
		n := placeName{name: name(dir)}
		if _, named := p.byDir(dir); !named && count[n.name] > 1 && dir != p.home && dir != "" {
			n.near = p.folder(filepath.Dir(dir))
		}
		names[dir] = n
	}
	return names
}

// spacesByName orders two Workspaces by their names, without regard to case.
func spacesByName(a, b contract.WorkspaceInfo) int {
	return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
}
