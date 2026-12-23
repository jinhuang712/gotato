package window

import (
	"context"

	"github.com/jinhuang712/gotato/harness/contract"
)

// change sends a change of a Workspace made in a part of its page. The list
// takes the Workspace the Daemon answers with, and part says that failed could
// not be done.
func (s *spaceState) change(id string, to contract.ChangeWorkspace, part *form, failed string) {
	part.asks()
	var changed contract.WorkspaceInfo
	s.list.change(change[contract.WorkspaceList]{key: id, send: func(daemon Backend, ctx context.Context) (err error) {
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
