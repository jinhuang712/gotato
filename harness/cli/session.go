package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// sessionFor is the Session the prompts go to, and the number of the last
// stored Event it held before them. It is a new Session whose Workspace is
// workspace, or, by --continue, the newest Session of workspace that has no
// Parent, or the one --resume names.
func sessionFor(ctx context.Context, c *client.Client, workspace string, o options) (id string, after uint64, err error) {
	switch {
	case o.session != "":
		id = o.session
	case o.cont:
		if id, err = newestOf(ctx, c, workspace); err != nil {
			return "", 0, err
		}
	default:
		var created contract.SessionInfo
		created, err = c.NewSession(ctx, contract.NewSession{Workspace: workspace, Model: o.model, Effort: o.effort, NoSubagents: o.noSubagents})
		return created.ID, 0, err
	}
	if o.fork {
		req := contract.Fork{Before: o.before, At: o.at, Title: o.title, NoSubagents: o.noSubagents, DetachWorkspace: o.unbound}
		if o.session != "" && o.dirSet {
			req.Workspace = o.dir
		}
		fork, err := c.Fork(ctx, id, req)
		if err != nil {
			return "", 0, err
		}
		id = fork.ID
	}
	if after, err = lastEventOf(ctx, c, id); err != nil {
		return "", 0, fmt.Errorf("the conversation %s: %w", id, err)
	}
	return id, after, nil
}

// newestOf is the ID of the Session of workspace that was updated last and is
// a top-level conversation (not a hidden wait/notify helper). Independent
// detached Sessions count as top-level conversations. It fails with
// errNoConversation when there is none.
func newestOf(ctx context.Context, c *client.Client, workspace string) (string, error) {
	sessions, err := c.Sessions(ctx)
	if err != nil {
		return "", err
	}
	for _, s := range sessions {
		if !s.IsHelper() && (s.Parent == "" || s.SpawnMode == contract.SpawnModeDetach) && sameWorkspace(s.Workspace, workspace) {
			return s.ID, nil
		}
	}
	return "", fmt.Errorf("%w: %s", errNoConversation, workspace)
}

// sameWorkspace accepts both a symlink chosen in Desktop and the resolved CLI directory.
func sameWorkspace(stored, selected string) bool {
	if stored == selected {
		return true
	}
	a, err := os.Stat(stored)
	if err != nil {
		return false
	}
	b, err := os.Stat(selected)
	return err == nil && os.SameFile(a, b)
}

// lastEventOf is the number of the last stored Event of the Session, which
// fails when the Session does not exist.
func lastEventOf(ctx context.Context, c *client.Client, session string) (uint64, error) {
	stream, err := c.Stream(ctx, session, client.Position{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = stream.Close() }()
	return stream.Head(), nil
}
