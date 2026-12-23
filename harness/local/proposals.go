package local

import (
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/proposals"
	"github.com/jinhuang712/gotato/harness/workspaces"
)

// localProposals is the queue of rule proposals of a desk with named
// Workspaces.
type localProposals struct {
	*proposals.Store

	named *workspaces.Store
}

// Enqueue implements harness.ProposalService. It names the folders that the
// Workspace binds, whose rules a proposal can change too.
func (p localProposals) Enqueue(req proposals.EnqueueRequest) (contract.RuleProposal, bool, error) {
	if w, ok := p.named.Find(req.Workspace); ok {
		req.Folders = append(req.Folders, boundDirs(w)...)
	}
	return p.Store.Enqueue(req)
}
