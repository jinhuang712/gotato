package window

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// spaceChange is one change of a Workspace the fake Daemon was sent.
type spaceChange struct {
	id     string
	change contract.ChangeWorkspace
}

// fakeSpaces is the part of the fake Daemon that keeps named Workspaces, as
// the real one does: a change of the rules is refused as a conflict when it
// starts from another text than the file holds.
type fakeSpaces struct {
	mu       sync.Mutex
	list     []contract.WorkspaceInfo
	problems []string
	// skills are the skills a Catalog of a directory lists.
	skills  map[string][]contract.SkillInfo
	changes []spaceChange
	made    []contract.NewWorkspace
	removed []string
	reads   int
	// refuse is the reason the fake refuses every change and every new
	// Workspace with, when set; gate holds each change, each new Workspace and
	// each removal until it is closed or sent to.
	refuse string
	gate   chan struct{}
}

// wait waits at the gate, when there is one.
func (f *fakeSpaces) wait() {
	f.mu.Lock()
	gate := f.gate
	f.mu.Unlock()
	if gate != nil {
		<-gate
	}
}

// setTaxRules sets the text of the rules of the Workspace "taxes", as the Agent
// does in its file.
func (f *fakeSpaces) setTaxRules(text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.list {
		if f.list[i].ID == "taxes" {
			f.list[i].Rules = text
		}
	}
}

// taxRules is the text of the rules of the Workspace "taxes".
func (f *fakeSpaces) taxRules() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, w := range f.list {
		if w.ID == "taxes" {
			return w.Rules
		}
	}
	return ""
}

// sent are the changes the fake was sent.
func (f *fakeSpaces) sent() []spaceChange {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.changes)
}

func (d *fakeDaemon) Workspaces(context.Context) (contract.WorkspaceList, error) {
	f := &d.spaces
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	list := make([]contract.WorkspaceInfo, len(f.list))
	for i, w := range f.list {
		list[i] = placed(w)
	}
	return contract.WorkspaceList{Workspaces: list, Problems: f.problems}, nil
}

// placed is w with the place of each folder that names none: the fake has no
// links, so it is the path in full.
func placed(w contract.WorkspaceInfo) contract.WorkspaceInfo {
	w.Folders = slices.Clone(w.Folders)
	for i := range w.Folders {
		f := &w.Folders[i]
		if rest, home := strings.CutPrefix(f.Path, "~/"); home && f.Dir == "" {
			f.Dir = "/Users/sam/" + rest
		}
		f.Dir = cmp.Or(f.Dir, f.Path)
	}
	return w
}

func (d *fakeDaemon) NewWorkspace(_ context.Context, w contract.NewWorkspace) (contract.WorkspaceInfo, error) {
	f := &d.spaces
	f.wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.made = append(f.made, w)
	if f.refuse != "" {
		return contract.WorkspaceInfo{}, &client.Error{Code: "invalid_argument", Message: "workspaces: " + f.refuse}
	}
	info := contract.WorkspaceInfo{ID: strings.ToLower(w.Name), Name: w.Name, Dir: "/Users/sam/.config/gotato/workspaces/" + strings.ToLower(w.Name)}
	for _, p := range w.Folders {
		info.Folders = append(info.Folders, contract.WorkspaceFolder{Path: p})
	}
	f.list = append(f.list, info)
	return placed(info), nil
}

func (d *fakeDaemon) ChangeWorkspace(_ context.Context, id string, c contract.ChangeWorkspace) (contract.WorkspaceInfo, error) {
	f := &d.spaces
	f.set(func(f *fakeSpaces) { f.changes = append(f.changes, spaceChange{id, c}) })
	f.wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.list {
		if f.list[i].ID != id {
			continue
		}
		if f.refuse != "" {
			return contract.WorkspaceInfo{}, &client.Error{Code: "invalid_argument", Message: "workspaces: " + f.refuse}
		}
		w := &f.list[i]
		if c.Rules != nil && c.Rules.From != w.Rules {
			return contract.WorkspaceInfo{}, &client.Error{Code: "conflict", Message: "workspaces: the rules were changed meanwhile"}
		}
		if c.Name != nil {
			w.Name = *c.Name
		}
		if c.Folders != nil {
			before := w.Folders
			w.Folders = nil
			for _, p := range *c.Folders {
				at := slices.IndexFunc(before, func(f contract.WorkspaceFolder) bool { return f.Path == p })
				w.Folders = append(w.Folders, contract.WorkspaceFolder{Path: p, Missing: at >= 0 && before[at].Missing})
			}
		}
		if c.Rules != nil {
			w.Rules = c.Rules.Text
		}
		return placed(*w), nil
	}
	return contract.WorkspaceInfo{}, &client.Error{Code: "not_found", Message: "workspaces: no such Workspace"}
}

func (d *fakeDaemon) RemoveWorkspace(_ context.Context, id string) error {
	f := &d.spaces
	f.wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, id)
	if f.refuse != "" {
		return &client.Error{Code: "invalid_argument", Message: "workspaces: " + f.refuse}
	}
	f.list = slices.DeleteFunc(f.list, func(w contract.WorkspaceInfo) bool { return w.ID == id })
	return nil
}

// set changes the fake's state under its lock.
func (f *fakeSpaces) set(change func(f *fakeSpaces)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

// readCount is how many times the fake was asked for its list.
func (f *fakeSpaces) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

// madeList is the Workspaces the fake was asked to make.
func (f *fakeSpaces) madeList() []contract.NewWorkspace {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.made)
}

// removedList is the IDs of the Workspaces the fake was asked to remove.
func (f *fakeSpaces) removedList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.removed)
}
