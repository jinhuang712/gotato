package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

var sessionCommands = []operation{
	{Path: "session list", Usage: "session list [--limit N] [--dir DIR] [--search TEXT]", Summary: "List sessions newest first without replies. Search titles and conversations."},
	{Path: "session show", Usage: "session show ID", Summary: "Show session metadata and the last run, including its reply preview."},
	{Path: "session events", Usage: "session events ID [--after N] [--limit N]", Summary: "Read up to 100 stored events by default, starting after event N. Never follow live events."},
	{Path: "session context", Usage: "session context ID", Summary: "Inspect the context for the next model turn."},
	{Path: "session fork", Usage: "session fork ID [--before MSG]", Summary: "Copy the history, optionally stopping before a run's first message. Files remain shared."},
	{Path: "session rename", Usage: "session rename ID TITLE", Summary: "Set the session title."},
	{Path: "session stop", Usage: "session stop ID", Summary: "Stop the current run."},
	{Path: "session message", Usage: "session message ID [--kind steer|follow_up|interrupt] [TEXT...]", Summary: "Send text or stdin. Steer (default) and follow_up start a run if idle. Interrupt requires an active run."},
	{Path: "session withdraw", Usage: "session withdraw ID MESSAGE_ID", Summary: "Take back a queued steer or follow-up and return its text."},
}

func sessionCommand(ctx context.Context, c *client.Client, args []string, in io.Reader) (any, error) {
	// [CONTRACT] Only list can run without a session ID.
	if len(args) > 0 && args[0] == "list" {
		return listSessions(ctx, c, args[1:])
	}
	if len(args) < 2 || args[1] == "" || strings.HasPrefix(args[1], "-") {
		return nil, fmt.Errorf("%w: expected a session action and ID", ErrUsage)
	}
	action, id, rest := args[0], args[1], args[2:]
	switch action {
	case "events":
		return sessionEvents(ctx, c, id, rest)
	case "message":
		return sessionMessage(ctx, c, id, rest, in)
	case "fork":
		flags := sessionFlags(action)
		var f contract.Fork
		flags.StringVar(&f.Before, "before", "", "first message to omit")
		if err := parseSessionFlags(flags, rest); err != nil {
			return nil, err
		}
		return c.Fork(ctx, id, f)
	default:
		return sessionAction(ctx, c, action, id, rest)
	}
}

func sessionAction(ctx context.Context, c *client.Client, action, id string, args []string) (any, error) {
	ack := map[string]string{"id": id}
	switch len(args) {
	case 0:
		switch action {
		case "stop":
			return ack, c.Abort(ctx, id)
		case "context":
			return c.Context(ctx, id)
		case "show":
			return showSession(ctx, c, id)
		}
	case 1:
		switch action {
		case "rename":
			return ack, c.Rename(ctx, id, args[0])
		case "withdraw":
			return c.Withdraw(ctx, id, args[0])
		}
	}
	return nil, fmt.Errorf("%w: invalid arguments for session %s", ErrUsage, action)
}

func sessionFlags(action string) *flag.FlagSet {
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags
}

func parseSessionFlags(flags *flag.FlagSet, args []string) error {
	// [CONTRACT] Only message accepts positional text after flags.
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %v", ErrUsage, err)
	}
	if flags.NArg() > 0 && flags.Name() != "message" {
		return fmt.Errorf("%w: unexpected argument %q", ErrUsage, flags.Arg(0))
	}
	return nil
}

func showSession(ctx context.Context, c *client.Client, id string) (any, error) {
	rows, err := c.Sessions(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ID == id {
			return row, nil
		}
	}
	return nil, &client.Error{Code: string(models.CodeNotFound), Message: "no session " + id, NotRun: true}
}

func listSessions(ctx context.Context, c *client.Client, args []string) (any, error) {
	flags := sessionFlags("list")
	dir := flags.String("dir", "", "workspace directory")
	query := flags.String("search", "", "title or conversation text")
	limit := flags.Int("limit", 0, "maximum sessions (zero for all)")
	if err := parseSessionFlags(flags, args); err != nil {
		return nil, err
	}
	// [CONTRACT] A negative limit cannot name a number of sessions.
	if *limit < 0 {
		return nil, fmt.Errorf("%w: --limit must be nonnegative", ErrUsage)
	}
	if *dir != "" {
		path, err := directory(*dir)
		if err != nil {
			return nil, err
		}
		*dir = path
	}
	rows, err := matchingSessions(ctx, c, *query)
	if err != nil {
		return nil, err
	}
	return sessionList(rows, *dir, *limit), nil
}

func sessionList(rows []contract.SessionInfo, dir string, limit int) contract.SessionList {
	out := contract.SessionList{Sessions: []contract.SessionInfo{}}
	for _, row := range rows {
		if dir != "" && row.Workspace != dir {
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

func sessionMessage(ctx context.Context, c *client.Client, id string, args []string, in io.Reader) (any, error) {
	flags := sessionFlags("message")
	kind := flags.String("kind", contract.MessageSteer, "message kind")
	if err := parseSessionFlags(flags, args); err != nil {
		return nil, err
	}
	// [CONTRACT] Reject unknown kinds before waiting for stdin.
	switch *kind {
	case contract.MessageSteer, contract.MessageFollowUp, contract.MessageInterrupt:
	default:
		return nil, fmt.Errorf("%w: invalid message kind %q", ErrUsage, *kind)
	}
	text, err := promptsOf(options{words: flags.Args()}, in)
	if err != nil {
		return nil, err
	}
	return c.Send(ctx, id, contract.Message{Kind: *kind, Text: text[0]})
}

type eventPage struct {
	Epoch  string       `json:"record_epoch"`
	Head   uint64       `json:"head"`
	Events []core.Event `json:"events"`
}

func sessionEvents(ctx context.Context, c *client.Client, id string, args []string) (any, error) {
	const defaultLimit = 100
	flags := sessionFlags("events")
	after := flags.Uint64("after", 0, "last event number seen")
	limit := flags.Int("limit", defaultLimit, "maximum events")
	if err := parseSessionFlags(flags, args); err != nil {
		return nil, err
	}
	// [CONTRACT] Every page must allow progress through the stored events.
	if *limit <= 0 {
		return nil, fmt.Errorf("%w: --limit must be positive", ErrUsage)
	}
	stream, err := c.Stream(ctx, id, client.Position{After: *after})
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	page := eventPage{Epoch: stream.Epoch(), Head: stream.Head(), Events: []core.Event{}}
	// [LIVENESS] Reading past the opening head waits for a live event.
	for n := *after; n < page.Head && len(page.Events) < *limit; {
		event, err := stream.Next(ctx)
		if err != nil {
			return nil, err
		}
		// A delta repeats the preceding number. New event kinds can still advance it.
		if event.Head().Number > n {
			page.Events = append(page.Events, event)
			n = event.Head().Number
		}
	}
	return page, nil
}
