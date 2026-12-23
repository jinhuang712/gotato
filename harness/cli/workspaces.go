package cli

import (
	"context"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/folder"
)

func workspaceOperations() []operation {
	return []operation{
		{
			path: "workspace list", effect: effectRead, out: object("workspaces problems?"),
			summary: "Show named workspaces and their folders.",
			note:    "Use the returned dir with gotato -C.",
			run: func(ctx context.Context, in *input) error {
				return in.ask(ctx, func(c *client.Client) (any, error) { return c.Workspaces(ctx) })
			},
		},
		{
			path: "workspace create", args: []argument{words("NAME"), {Name: "DIR", Type: "directory", Count: countAny}},
			effect: "create", out: object("id dir folders"), example: "Docs .",
			summary: "Group folders into a named workspace.",
			note:    "Folder paths are resolved from the current directory.",
			run:     createWorkspace,
		},
		{
			path: "workspace rename", args: []argument{required("ID"), words("NAME")},
			effect: "edit", out: object("id dir name"), example: `"$id" 'Design notes'`,
			summary: "Rename a workspace without moving its files.",
			note:    "Get the workspace ID from workspace list.",
			run: func(ctx context.Context, in *input) error {
				name := in.arg(1)
				return in.ask(ctx, func(c *client.Client) (any, error) {
					return c.ChangeWorkspace(ctx, in.arg(0), contract.ChangeWorkspace{Name: &name})
				})
			},
		},
	}
}

func createWorkspace(ctx context.Context, in *input) error {
	names := in.args[1:]
	folders := make([]string, 0, len(names))
	for _, name := range names {
		dir, err := folder.Resolve(name)
		if err != nil {
			return err
		}
		folders = append(folders, dir)
	}
	return in.ask(ctx, func(c *client.Client) (any, error) {
		return c.NewWorkspace(ctx, contract.NewWorkspace{Name: in.arg(0), Folders: folders})
	})
}
