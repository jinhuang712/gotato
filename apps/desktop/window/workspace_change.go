package window

import (
	"context"
	"slices"

	"github.com/jinhuang712/gotato/harness/contract"
)

// change makes a change of a Workspace asked for in a part of its page. It
// shows at once, and the next change is made from what shows. The list takes
// the Workspace the Daemon answers with, and part says that failed could not be
// done.
func (s *spaceState) change(id string, to contract.ChangeWorkspace, part *form, failed string) {
	part.asks()
	var changed contract.WorkspaceInfo
	s.list.change(change[contract.WorkspaceList]{key: id, show: func(list contract.WorkspaceList) contract.WorkspaceList {
		return withChange(list, id, to)
	}, send: func(daemon Backend, ctx context.Context) (err error) {
		changed, err = daemon.ChangeWorkspace(ctx, id, to)
		return err
	}}, func(err error) {
		if err != nil {
			part.refused(failed, err)
			return
		}
		s.replace(changed)
	})
}

// withChange is list with the name and the folders of a Workspace as a change
// leaves them. Whether a folder it adds is there is for the Daemon to say.
func withChange(list contract.WorkspaceList, id string, to contract.ChangeWorkspace) contract.WorkspaceList {
	list.Workspaces = slices.Clone(list.Workspaces)
	i := slices.IndexFunc(list.Workspaces, func(w contract.WorkspaceInfo) bool { return w.ID == id })
	if i < 0 {
		return list
	}
	w := &list.Workspaces[i]
	if to.Name != nil {
		w.Name = *to.Name
	}
	if to.Folders != nil {
		before := w.Folders
		w.Folders = make([]contract.WorkspaceFolder, len(*to.Folders))
		for at, path := range *to.Folders {
			w.Folders[at].Path = path
			if was := slices.IndexFunc(before, func(f contract.WorkspaceFolder) bool { return f.Path == path }); was >= 0 {
				w.Folders[at] = before[was]
			}
		}
	}
	return list
}
