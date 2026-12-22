package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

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
	case "history":
		return sessionHistoryCommand(ctx, c, id, rest)
	case "events":
		return sessionEvents(ctx, c, id, rest)
	case "message":
		return sessionMessage(ctx, c, id, rest, in)
	case "fork":
		return sessionFork(ctx, c, id, rest)
	case "workspace":
		return sessionWorkspace(ctx, c, id, rest)
	default:
		return sessionAction(ctx, c, action, id, rest)
	}
}

type forkFlagsSet struct {
	at, before, dir, title bool
}

func sessionFork(ctx context.Context, c *client.Client, id string, rest []string) (any, error) {
	var o sessionOperands
	flags := o.flags("fork")
	if err := parseSessionFlags(flags, rest); err != nil {
		return nil, err
	}
	var set forkFlagsSet
	flags.Visit(func(v *flag.Flag) {
		switch v.Name {
		case "at":
			set.at = true
		case "before":
			set.before = true
		case "cd", "C":
			set.dir = true
		case "title":
			set.title = true
		}
	})
	if err := o.checkFork(set); err != nil {
		return nil, err
	}
	var dir string
	if set.dir {
		var err error
		if dir, err = directory(o.dir); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUsage, err)
		}
	}
	return c.Fork(ctx, id, contract.Fork{Before: o.before, At: o.at, Workspace: dir, Title: o.title})
}

func (o sessionOperands) checkFork(set forkFlagsSet) error {
	switch {
	case set.at && o.at == 0:
		return fmt.Errorf("%w: --at must be positive", ErrUsage)
	case set.before && strings.TrimSpace(o.before) == "":
		return fmt.Errorf("%w: --before requires a message ID", ErrUsage)
	case set.before && set.at:
		return fmt.Errorf("%w: choose --before or --at, not both", ErrUsage)
	case set.dir && strings.TrimSpace(o.dir) == "":
		return fmt.Errorf("%w: --cd requires a directory", ErrUsage)
	case set.title && strings.TrimSpace(o.title) == "":
		return fmt.Errorf("%w: --title must not be blank", ErrUsage)
	}
	return nil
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

type sessionOperands struct {
	dir, search, kind, before, title string
	limit                            int
	after, at                        uint64
}

func (o *sessionOperands) flags(action string) *flag.FlagSet {
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	switch action {
	case "list":
		flags.StringVar(&o.dir, "dir", "", "workspace directory")
		flags.StringVar(&o.search, "search", "", "title or conversation text")
		flags.IntVar(&o.limit, "limit", 0, "maximum sessions (zero for all)")
	case "history":
		flags.IntVar(&o.limit, "limit", 0, "maximum runs from the end (zero for all)")
	case "events":
		const defaultEventLimit = 100
		flags.Uint64Var(&o.after, "after", 0, "last event number seen")
		flags.IntVar(&o.limit, "limit", defaultEventLimit, "maximum events")
	case "fork":
		flags.Uint64Var(&o.at, "at", 0, "keep history through entry number SEQ (inclusive)")
		flags.StringVar(&o.before, "before", "", "first message to omit")
		flags.StringVar(&o.dir, "cd", "", "use DIR as the forked session's workspace")
		flags.Var(flags.Lookup("cd").Value, "C", "cd")
		flags.StringVar(&o.title, "title", "", "name the forked session")
	case "message":
		flags.StringVar(&o.kind, "kind", contract.MessageSteer, "message kind")
	}
	return flags
}

func parseSessionFlags(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %v", ErrUsage, err)
	}
	if flags.NArg() > 0 {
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
	var o sessionOperands
	if err := parseSessionFlags(o.flags("list"), args); err != nil {
		return nil, err
	}
	// [CONTRACT] A negative limit cannot name a number of sessions.
	if o.limit < 0 {
		return nil, fmt.Errorf("%w: --limit must be nonnegative", ErrUsage)
	}
	if o.dir != "" {
		path, err := directory(o.dir)
		if err != nil {
			return nil, err
		}
		o.dir = path
	}
	rows, err := matchingSessions(ctx, c, o.search)
	if err != nil {
		return nil, err
	}
	return sessionList(rows, o.dir, o.limit), nil
}

func sessionList(rows []contract.SessionInfo, dir string, limit int) contract.SessionList {
	out := contract.SessionList{Sessions: []contract.SessionInfo{}}
	for _, row := range rows {
		if dir != "" && !sameWorkspace(row.Workspace, dir) {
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

var messageKinds = []string{contract.MessageSteer, contract.MessageFollowUp, contract.MessageInterrupt}

func sessionMessage(ctx context.Context, c *client.Client, id string, args []string, in io.Reader) (any, error) {
	var o sessionOperands
	flags := o.flags("message")
	words, literal, err := parseTextFlags(flags, args)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUsage, err)
	}
	// [CONTRACT] Reject unknown kinds before waiting for stdin.
	if !slices.Contains(messageKinds, o.kind) {
		return nil, fmt.Errorf("%w: invalid message kind %q", ErrUsage, o.kind)
	}
	text, err := promptsOf(options{words: words, literal: literal}, in)
	if err != nil {
		return nil, err
	}
	return c.Send(ctx, id, contract.Message{Kind: o.kind, Text: text[0]})
}

type eventPage struct {
	Epoch  string       `json:"record_epoch"`
	Head   uint64       `json:"head"`
	Events []core.Event `json:"events"`
}

func sessionEvents(ctx context.Context, c *client.Client, id string, args []string) (any, error) {
	var o sessionOperands
	if err := parseSessionFlags(o.flags("events"), args); err != nil {
		return nil, err
	}
	// [CONTRACT] Every page must allow progress through the stored events.
	if o.limit <= 0 {
		return nil, fmt.Errorf("%w: --limit must be positive", ErrUsage)
	}
	stream, err := c.Stream(ctx, id, client.Position{After: o.after})
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	page := eventPage{Epoch: stream.Epoch(), Head: stream.Head(), Events: []core.Event{}}
	// [LIVENESS] Reading past the opening head waits for a live event.
	for n := o.after; n < page.Head && len(page.Events) < o.limit; {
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
