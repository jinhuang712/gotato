package cli

import (
	"context"
	"flag"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/folder"
)

func sessionOperations() []operation {
	return []operation{
		listSessionsOperation(),
		sessionQuery("show", "Inspect one session and preview its last reply.",
			"pause is pausing or paused while a run is held, and running stays true. The reply preview can be shorter than the original answer.",
			"id running pause? last?",
			func(ctx context.Context, c *client.Client, id string) (any, error) { return c.Session(ctx, id) }),
		sessionHistoryOperation(),
		sessionEventsOperation(),
		sessionQuery("context", "Inspect the context for the next model turn.",
			"The next request can include private text. It may differ from earlier requests.",
			"session_id approx_tokens request",
			func(ctx context.Context, c *client.Client, id string) (any, error) { return c.Context(ctx, id) }),
		sessionMessageOperation(),
		{
			path: "session withdraw", args: []argument{required("ID"), required("MESSAGE_ID")}, effect: "withdraw", out: object("text"), example: `"$id" "$message"`,
			summary: "Take back a queued message.",
			note:    "Only pending instructions can be withdrawn. Use the message_id from session message.",
			run: func(ctx context.Context, in *input) error {
				return in.ask(ctx, func(c *client.Client) (any, error) { return c.Withdraw(ctx, in.arg(0), in.arg(1)) })
			},
		},
		sessionOrder("stop", "Request a stop for the current run.",
			"Tools may already have changed files. Check session show before continuing.", (*client.Client).Abort),
		verified(sessionOrder("pause", "Pause the current run and the helpers it depends on.",
			"Work in flight can finish first. Check pause in session show. Go on with session resume, or end the run with session stop.", (*client.Client).Pause)),
		verified(sessionOrder("resume", "Let a paused run go on where it is.",
			"Lifts only the pause from session pause. Sends no prompt and starts no run. Check session show. For a new prompt use gotato --resume ID.", (*client.Client).Resume)),
		sessionForkOperation(),
		{
			path: "session rename", args: []argument{required("ID"), words("TITLE")}, effect: "edit", out: object("id"), example: `"$id" 'API review'`,
			summary: "Change the title of a session.",
			note:    "The session ID stays the same.",
			run: func(ctx context.Context, in *input) error {
				return in.order(ctx, func(c *client.Client) error { return c.Rename(ctx, in.arg(0), in.arg(1)) })
			},
		},
		sessionWorkspaceOperation(),
	}
}

// sessionQuery reads one thing about a session.
func sessionQuery(name, summary, note, fields string, question func(ctx context.Context, c *client.Client, id string) (any, error)) operation {
	return operation{
		path: "session " + name, args: []argument{required("ID")}, effect: effectRead, out: object(fields), example: `"$id"`,
		summary: summary, note: note,
		run: func(ctx context.Context, in *input) error {
			return in.ask(ctx, func(c *client.Client) (any, error) { return question(ctx, c, in.arg(0)) })
		},
	}
}

// sessionOrder changes what the Run of a session does. The effect is named as
// the order is.
func sessionOrder(name, summary, note string, order func(c *client.Client, ctx context.Context, id string) error) operation {
	return operation{
		path: "session " + name, args: []argument{required("ID")}, effect: name, out: object("id"), example: `"$id"`,
		summary: summary, note: note,
		run: func(ctx context.Context, in *input) error {
			return in.order(ctx, func(c *client.Client) error { return order(c, ctx, in.arg(0)) })
		},
	}
}

// verified is an order whose effect session show tells.
func verified(op operation) operation {
	op.describe = func(m *manual) { m.IO["verify_argv"] = []string{"session", "show", "ID"} }
	return op
}

// order has the Daemon do something to the session that the first operand
// names, and prints its ID.
func (in *input) order(ctx context.Context, do func(c *client.Client) error) error {
	return in.ask(ctx, func(c *client.Client) (any, error) { return map[string]string{"id": in.arg(0)}, do(c) })
}

func listSessionsOperation() operation {
	var (
		dir, search string
		limit       int
	)
	return operation{
		path: "session list", form: "[--limit N] [--dir DIR] [--search TEXT]",
		flags: func(f *flag.FlagSet) {
			f.StringVar(&dir, "dir", "", "workspace directory")
			f.StringVar(&search, "search", "", "title or conversation text")
			f.IntVar(&limit, "limit", 0, "maximum sessions (zero for all)")
		},
		effect: effectRead, out: object("sessions"), example: "--dir . --limit 5",
		summary: "Find sessions by folder or search text.",
		note:    "Read sessions[].id. Inspect with session show or session events. Use --resume ID for an idle session, session message ID to steer active work.",
		describe: func(m *manual) {
			m.IO["id_field"] = "sessions[].id"
			m.IO["next_argv"] = []string{"session", "history", "ID"}
		},
		run: func(ctx context.Context, in *input) error {
			if err := checkLimit(limit); err != nil {
				return err
			}
			path := ""
			if dir != "" {
				var err error
				if path, err = folder.Resolve(dir); err != nil {
					return err
				}
			}
			return in.ask(ctx, func(c *client.Client) (any, error) {
				rows, err := matchingSessions(ctx, c, search)
				return sessionList(rows, path, limit), err
			})
		},
	}
}

// checkLimit refuses a number of things that is less than none.
func checkLimit(limit int) error {
	if limit < 0 {
		return usagef("--limit must be nonnegative")
	}
	return nil
}

func sessionList(rows []contract.SessionInfo, dir string, limit int) contract.SessionList {
	out := contract.SessionList{Sessions: []contract.SessionInfo{}}
	for _, row := range rows {
		if dir != "" && folder.Real(row.Workspace) != dir {
			continue
		}
		if row.Last != nil {
			row.Last.Reply = ""
		}
		out.Sessions = append(out.Sessions, row)
		if len(out.Sessions) == limit {
			break
		}
	}
	return out
}

func matchingSessions(ctx context.Context, c *client.Client, query string) ([]contract.SessionInfo, error) {
	if query == "" {
		return c.Sessions(ctx)
	}
	result, err := c.Search(ctx, contract.SearchQuery{Text: query})
	if err != nil {
		return nil, err
	}
	rows := make([]contract.SessionInfo, len(result.Sessions))
	for i, match := range result.Sessions {
		rows[i] = match.Session
	}
	return rows, nil
}

func sessionMessageOperation() operation {
	kind := contract.MessageSteer
	kinds := choice[string]{&kind, []string{contract.MessageSteer, contract.MessageFollowUp, contract.MessageInterrupt}}
	return operation{
		path: "session message", form: "ID [--kind steer|follow_up|interrupt] [TEXT...]",
		args:   []argument{required("ID"), {Name: "TEXT", Type: typeText, Count: countAny}},
		flags:  func(f *flag.FlagSet) { f.Var(kinds, "kind", "message kind") },
		effect: "send", out: object("queued message_id? text?"), example: `"$id" --kind steer 'Focus on tests'`,
		summary: "Send an instruction to a session.",
		note: "Put --kind before text. Steer at next turn (default), follow_up after the run, interrupt now. " +
			"Idle: steer and follow_up start a run. Interrupt requires active work. A queued message can be withdrawn by message_id.",
		describe: func(m *manual) {
			m.IO["stdin"] = "text if omitted or -"
			m.IO["active"] = map[string]string{"steer": "next_turn", "follow_up": "after_run", "interrupt": "interrupt_now"}
			m.IO["idle"] = map[string]string{"steer": "start", "follow_up": "start", "interrupt": "reject"}
			m.IO["withdraw_argv"] = []string{"session", "withdraw", "ID", "MESSAGE_ID"}
		},
		run: func(ctx context.Context, in *input) error {
			text, err := in.prompt(in.stdin)
			if err != nil {
				return err
			}
			return in.ask(ctx, func(c *client.Client) (any, error) {
				return c.Send(ctx, in.arg(0), contract.Message{Kind: kind, Text: text})
			})
		},
	}
}

func sessionForkOperation() operation {
	var place placeFlags
	return operation{
		path: "session fork", form: "ID [--at SEQ|--before MSG] [--cd DIR] [--title TEXT]", args: []argument{required("ID")},
		flags: func(f *flag.FlagSet) {
			f.Uint64Var(&place.at, "at", 0, "keep history through entry number SEQ (inclusive)")
			f.StringVar(&place.before, "before", "", "first message to omit")
			f.StringVar(&place.dir, "cd", "", "use DIR as the forked session's workspace")
			f.StringVar(&place.title, "title", "", "name the forked session")
			addShortNames(f)
		},
		effect: "create", out: object("id workspace title"), example: `"$id" --at 10`,
		summary:  "Copy history into a separate session.",
		note:     "Use session history ID to find SEQ or MSG. --at cuts mid-Run too. Pass --cd DIR to set the forked session's workspace.",
		describe: func(m *manual) { m.Rules = map[string]any{"exclusive": [][]string{{"--at", "--before"}}} },
		run: func(ctx context.Context, in *input) error {
			place.note(in.flags)
			if err := place.check(); err != nil {
				return err
			}
			dir, err := in.dirOf("cd", place.dir)
			if err != nil {
				return err
			}
			fork := contract.Fork{Before: place.before, At: place.at, Workspace: dir, Title: place.title}
			return in.ask(ctx, func(c *client.Client) (any, error) { return c.Fork(ctx, in.arg(0), fork) })
		},
	}
}

func sessionWorkspaceOperation() operation {
	var (
		dir    string
		detach bool
	)
	return operation{
		path: "session workspace", form: "ID (--cd DIR | --detach)", args: []argument{required("ID")},
		flags: func(f *flag.FlagSet) {
			f.StringVar(&dir, "cd", "", "assign or switch the session to DIR")
			f.BoolVar(&detach, "detach", false, "detach the session from its workspace (make it unbound)")
			addShortNames(f)
		},
		effect: "edit", out: object("id workspace"), example: `"$id" --cd .`,
		summary: "Assign, switch, or detach a session's workspace between runs.",
		note:    "Refused while a run is active. Next run delivers scope deltas without breaking cache prefixes.",
		describe: func(m *manual) {
			m.Rules = map[string]any{"exclusive": [][]string{{"--cd", "--detach"}}, "required_one": [][]string{{"--cd", "--detach"}}}
		},
		run: func(ctx context.Context, in *input) error {
			switch given := in.given("cd"); {
			case detach && given:
				return usagef("choose --cd or --detach, not both")
			case !detach && !given:
				return usagef("pass --cd DIR or --detach")
			}
			workspace, err := in.dirOf("cd", dir)
			if err != nil {
				return err
			}
			return in.ask(ctx, func(c *client.Client) (any, error) {
				return c.SetSessionWorkspace(ctx, in.arg(0), contract.SetSessionWorkspace{Workspace: workspace, Detach: detach})
			})
		},
	}
}
