package client

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
)

// Notices is the stream of the Daemon's Notices. While it is open it is this
// Client's lease on the Daemon. Its methods are not for concurrent use.
type Notices struct {
	frames *frames
}

// Notices opens the stream of the Daemon's Notices.
func (c *Client) Notices(ctx context.Context) (*Notices, error) {
	_, frames, err := c.openStream(ctx, contract.RouteEvents)
	if err != nil {
		return nil, err
	}
	return &Notices{frames: frames}, nil
}

// Next returns the next Notice. A frame's event name is its Kind when its
// data names none. It returns io.EOF when the Daemon closes the stream.
func (n *Notices) Next(ctx context.Context) (contract.Notice, error) {
	fr, err := n.frames.next(ctx)
	if err != nil {
		return contract.Notice{}, err
	}
	var notice contract.Notice
	if fr.data != "" {
		if err := json.Unmarshal([]byte(fr.data), &notice); err != nil {
			return contract.Notice{}, fmt.Errorf("client: decode the %q notice: %w", fr.event, err)
		}
	}
	if notice.Kind == "" {
		notice.Kind = fr.event
	}
	return notice, nil
}

// Close ends the stream, and with it the lease.
func (n *Notices) Close() error {
	return n.frames.close()
}
