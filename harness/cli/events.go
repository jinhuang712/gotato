package cli

import (
	"context"
	"flag"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
)

// defaultEventLimit is the size of a page of events that names none.
const defaultEventLimit = 100

type eventPage struct {
	Epoch  string       `json:"record_epoch"`
	Head   uint64       `json:"head"`
	Events []core.Event `json:"events"`
}

func sessionEventsOperation() operation {
	var (
		after uint64
		limit int
	)
	return operation{
		path: "session events", form: "ID [--after N] [--limit N]", args: []argument{required("ID")},
		flags: func(f *flag.FlagSet) {
			f.Uint64Var(&after, "after", 0, "last event number seen")
			f.IntVar(&limit, "limit", defaultEventLimit, "maximum events")
		},
		effect: effectRead, out: object("record_epoch head events"), example: `"$id" --limit 20`,
		summary: "Read a page of stored events.",
		note:    "Page with events[-1].number as --after. Check record_epoch. Stop at head or an empty page. No live follow.",
		describe: func(m *manual) {
			m.IO["follow"] = false
			m.IO["cursor"] = "events[-1].number"
			m.IO["cursor_epoch"] = "record_epoch"
			m.IO["next_argv"] = []string{"session", "events", "ID", "--after", "LAST_NUMBER"}
		},
		run: func(ctx context.Context, in *input) error {
			// [CONTRACT] Every page must allow progress through the stored events.
			if limit <= 0 {
				return usagef("--limit must be positive")
			}
			return in.ask(ctx, func(c *client.Client) (any, error) {
				return pageOf(ctx, c, client.Position{After: after}, in.arg(0), limit)
			})
		},
	}
}

func pageOf(ctx context.Context, c *client.Client, from client.Position, session string, limit int) (eventPage, error) {
	page := eventPage{Events: []core.Event{}}
	var err error
	page.Epoch, page.Head, err = storedEvents(ctx, c, session, from, func(event core.Event) bool {
		page.Events = append(page.Events, event)
		return len(page.Events) < limit
	})
	return page, err
}

// storedEvents gives take each stored Event of the Session after a position,
// up to the last one there was as it began, until take wants no more.
func storedEvents(ctx context.Context, c *client.Client, session string, from client.Position, take func(core.Event) bool) (epoch string, head uint64, err error) {
	stream, err := c.Stream(ctx, session, from)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = stream.Close() }()
	epoch, head = stream.Epoch(), stream.Head()
	// [LIVENESS] Reading past the opening head waits for a live event.
	for n := from.After; n < head; {
		event, err := stream.Next(ctx)
		if err != nil {
			return "", 0, err
		}
		// A delta repeats the preceding number. New event kinds can still advance it.
		if event.Head().Number > n {
			if n = event.Head().Number; !take(event) {
				break
			}
		}
	}
	return epoch, head, nil
}
