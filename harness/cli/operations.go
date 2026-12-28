package cli

import (
	"context"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/client"
)

// operations are the commands of this build, in the order of the manual.
func (cmd Command) operations() []operation {
	ops := slices.Concat(
		[]operation{versionOperation(), statusOperation()},
		workspaceOperations(), taskOperations(), scheduleOperations(),
		providerOperations(), modelOperations(), mcpOperations(), scenarioOperations(), []operation{experimentalOperation()},
		ruleOperations(), proposalOperations(),
		sessionOperations(),
	)
	if cmd.Preferences != nil {
		ops = append(ops, cmd.preferenceOperations()...)
	}
	if cmd.OpenDesktop != nil {
		ops = append(ops, cmd.openOperation())
	}
	return ops
}

// desktopOperations are those that only the build of Desktop has.
func (cmd Command) desktopOperations() []operation {
	return append(cmd.preferenceOperations(), cmd.openOperation())
}

func versionOperation() operation {
	return operation{
		path: "version", effect: effectRead, out: object("name version revision?"), offline: true,
		summary: "Print the build version and source revision.",
		note:    "Works offline without starting the daemon.",
		run:     func(_ context.Context, in *input) error { return in.print(version(), nil) },
	}
}

func version() map[string]string {
	v := map[string]string{"name": "gotato", "version": "devel"}
	if info, ok := debug.ReadBuildInfo(); ok {
		v["version"] = strings.Trim(info.Main.Version, "()")
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				v["revision"] = setting.Value
			}
		}
	}
	return v
}

func statusOperation() operation {
	return operation{
		path: "status", effect: effectRead, out: object("pid version leases"),
		summary: "Check the local daemon and its active leases.",
		note:    "Starts a daemon if needed. Use gotato version for build metadata.",
		run: func(ctx context.Context, in *input) error {
			return in.ask(ctx, func(c *client.Client) (any, error) { return c.Status(ctx) })
		},
	}
}

func taskOperations() []operation {
	return []operation{
		{
			path: "task list", effect: effectRead,
			out: output{
				shape: map[string]any{"type": "array", "item_fields": []string{"id", "session", "running"}},
				text:  "JSON array of background tasks",
			},
			summary: "List background tasks.",
			note:    "These are background tasks. Use session list for conversations.",
			run: func(ctx context.Context, in *input) error {
				return in.ask(ctx, func(c *client.Client) (any, error) { return c.Tasks(ctx) })
			},
		},
		{
			path: "task stop", args: []argument{required("ID")}, effect: "stop", out: ok(), example: `"$id"`,
			summary: "Stop one background task.",
			note:    "Use the task ID from task list. Stopping a task cannot undo earlier writes.",
			run: func(ctx context.Context, in *input) error {
				return in.change(ctx, func(c *client.Client) error { return c.StopTask(ctx, in.arg(0)) })
			},
		},
	}
}
