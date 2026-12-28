package cli

import (
	"context"
	"fmt"
	"slices"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func scheduleOperations() []operation {
	return []operation{
		{
			path: "schedule list", effect: effectRead,
			out: output{
				shape: map[string]any{
					"type": "array", "item_fields": []string{"id", "kind", "expr", "prompt", "next_run_at", "enabled"}, "optional": []string{"next_run_at"},
				},
				text: "JSON array of schedules",
			},
			summary: "List schedules and when each runs next.",
			note:    "enabled is true while runs are to come. A schedule that is done stays listed with its last_status.",
			run: func(ctx context.Context, in *input) error {
				return in.ask(ctx, func(c *client.Client) (any, error) { return c.Schedules(ctx) })
			},
		},
		{
			path: "schedule cancel", args: []argument{required("ID")}, effect: "cancel", out: ok(), example: `"$id"`,
			summary: "Cancel the future runs of a schedule.",
			note:    "Use the ID from schedule list. The schedule leaves the list too. A run that already started goes on. End it with session stop.",
			run: func(ctx context.Context, in *input) error {
				return in.change(ctx, func(c *client.Client) error { return c.DeleteSchedule(ctx, in.arg(0)) })
			},
		},
	}
}

// sayDropped writes to notes what is still to come in a harness of --temporary,
// or goes on in it, and ends with it.
func (inv invocation) sayDropped(ctx context.Context, c *client.Client) {
	// Control+C and --timeout end ctx, and drop as much as any other exit.
	ctx, cancel := afterInterrupt(ctx)
	defer cancel()
	say := func(what string, count int) {
		if count > 0 {
			inv.warn(fmt.Sprintf("--temporary %s on exit: %d. Run without it to keep them.", what, count))
		}
	}
	// [CONTRACT] a list that cannot be read must not fail a prompt that was answered.
	if schedules, err := c.Schedules(ctx); err == nil {
		done := func(s contract.ScheduleInfo) bool { return !s.Enabled }
		say("drops active schedules", len(slices.DeleteFunc(schedules, done)))
	}
	// [CONTRACT] the same goes for the Sessions.
	if sessions, err := c.Sessions(ctx); err == nil {
		stays := func(s contract.SessionInfo) bool { return !s.Running || s.SpawnMode != contract.SpawnModeDetach }
		say("stops running detached sessions", len(slices.DeleteFunc(sessions, stays)))
	}
}
