package window

import (
	"context"
	"errors"
	"io"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// Remote is the Backend of a real Daemon: the client of its HTTP contract.
type Remote struct {
	*client.Client
}

// NewRemote returns the Backend that talks to the Daemon behind c.
func NewRemote(c *client.Client) *Remote { return &Remote{Client: c} }

// Watch follows a conversation until ctx ends, reattaching when the
// connection drops.
func (r *Remote) Watch(ctx context.Context, session string, w Watcher) error {
	return r.Client.Watch(ctx, session, client.Watcher{
		Apply: w.Apply, CaughtUp: w.CaughtUp,
		Reset: w.Reset,
		State: func(state client.ConnState, _ error) { w.Link(state == client.ConnStateConnected) },
	})
}

// Notices calls open once the stream of the Daemon's notices is open, which its
// answer says, and then fn for each notice until ctx ends or the connection
// drops.
func (r *Remote) Notices(ctx context.Context, open func(), fn func(contract.Notice)) error {
	notices, err := r.Client.Notices(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = notices.Close() }()
	open()
	for {
		n, err := notices.Next(ctx)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		fn(n)
	}
}
