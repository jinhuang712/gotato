package wire

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// call is one call of the model: one request, sent as often as the Retry
// allows, until a reply is complete or a failure is final. It alone counts how
// often the request was sent again, so a refusal, a request that could not be
// sent and a stream cut off share one budget and one rule.
type call struct {
	client  *Client
	request *Request
	header  http.Header

	// outer is the context given to Stream. ctx is made of it and carries every
	// attempt; end ends it, and the connection with it.
	outer, ctx context.Context
	end        context.CancelCauseFunc

	// resent is how often the request was sent again.
	resent int
	// delivered is set once output of the reply reached the caller. What a reply
	// used is none: a caller takes the last count it is told.
	delivered bool
	// used is what the reply under way told it used, and unheard what replies
	// before it did when nobody listened to the retry that replaced them.
	used, unheard models.Usage
}

func newCall(ctx context.Context, client *Client, request *Request, header http.Header) *call {
	inner, end := context.WithCancelCause(ctx)
	return &call{client: client, request: request, header: header, outer: ctx, ctx: inner, end: end}
}

// counted is what the caller is told when the reply says it used usage: the
// replaced replies it did not hear of are in it.
func (c *call) counted(usage models.Usage) models.Usage {
	if usage == (models.Usage{}) {
		return usage
	}
	c.used = usage
	return c.unheard.Add(usage)
}

// endWith ends the call when ctx ends, until release is called.
func (c *call) endWith(ctx context.Context) (release func() bool) {
	if err := ctx.Err(); err != nil {
		c.end(err)
	}
	return context.AfterFunc(ctx, func() { c.end(ctx.Err()) })
}

// over is why the call was ended from outside, or nil while it goes on.
func (c *call) over() error {
	if err := c.outer.Err(); err != nil {
		return err
	}
	return context.Cause(c.ctx)
}

// connect sends the request until a reply streams, and returns the body of that
// reply, which is closed when the call ends. The error is final.
func (c *call) connect() (io.ReadCloser, error) {
	for {
		body, err := c.client.post(c.ctx, c.request.Body, c.header)
		if err == nil {
			context.AfterFunc(c.ctx, func() { _ = body.Close() })
			return body, nil
		}
		failure, ok := errors.AsType[Failure](err)
		if !ok {
			return nil, err
		}
		if err := c.again(failure); err != nil {
			return nil, err
		}
	}
}

// again decides what a failure of the call becomes. It returns nil when the
// request is to be sent again, once that is reported and waited for; otherwise
// the error that ends the call.
//
// A reply that was cut off after some of it was delivered is sent again only
// when a Session listens (models.ReportModelRetry): it drops what it received,
// and the new reply is the whole reply.
func (c *call) again(failure Failure) error {
	if err := c.over(); err != nil {
		return err
	}
	verdict := c.client.classify(failure)
	if !verdict.Retryable || c.resent >= c.client.retry.Max {
		return newError(failure, verdict)
	}
	delay, ok := c.client.retry.wait(c.resent+1, failure.Header)
	if !ok {
		return newError(failure, verdict)
	}
	c.resent++
	heard := models.ReportModelRetry(c.ctx, models.ModelRetry{Attempt: c.resent, Wait: delay, Error: retryReason(failure)})
	if c.delivered && !heard {
		// [DATA-LOSS] a reply sent again after some of it was delivered would repeat that output when nobody drops it.
		return newError(failure, verdict)
	}
	if !heard {
		c.unheard = c.unheard.Add(c.used)
	}
	c.used = models.Usage{}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-c.ctx.Done():
		return c.over()
	}
}

// retryReason says in fixed words why a request is sent again.
//
// [SECURITY] the words of a provider and of a transport error, which can name a host, stay out of the Event a client reads.
func retryReason(failure Failure) string {
	switch {
	case failure.Status != 0:
		return fmt.Sprintf("the provider answered %d", failure.Status)
	case failure.Err == nil:
		return "the provider answered with an error"
	case failure.Message == streamInterruptedMessage:
		return "the stream was cut off"
	}
	return transportMessage
}
