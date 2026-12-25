package compaction

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// This file makes the model call of a Recap, and holds its reply to the frame of
// one.

// complete sends request to model and reads the Recap from the reply. An error
// comes with a Message that holds what the call used, as far as the model said.
// It hears when the model sends the request again: the reply so far is void then,
// and the compaction is told.
func (m ModelRecap) complete(ctx context.Context, model models.Model, request models.ModelRequest) (models.Message, error) {
	ctx, cancel := context.WithTimeout(ctx, m.timeout())
	defer cancel()
	reply, tell := newRecapReply(), retryTeller(ctx)
	ctx = models.WithModelRetryReporter(ctx, func(retry models.ModelRetry) {
		reply.startOver()
		tell(retry)
	})
	stream, err := model.Stream(ctx, request)
	if err != nil {
		return models.Message{Role: models.RoleAssistant, Usage: reply.usage()}, err
	}
	if stream == nil {
		return models.Message{}, errors.New("compaction: Model returned a nil stream")
	}
	defer func() { _ = stream.Close() }()
	err = reply.read(ctx, stream)
	message := models.Message{Role: models.RoleAssistant, Usage: reply.usage()}
	if err != nil {
		return message, err
	}
	recap, err := recapIn(reply.Message())
	if err != nil {
		return message, err
	}
	message.Parts = models.AssistantMessage(recap).Parts
	return message, nil
}

// recapReply is the reply to the request for a Recap, as it comes in.
type recapReply struct {
	*models.ReplyBuilder

	// void is what the replies used that broke off and were replaced.
	void models.Usage
}

func newRecapReply() *recapReply { return &recapReply{ReplyBuilder: emptyReply()} }

func emptyReply() *models.ReplyBuilder {
	return models.NewReplyBuilder(models.Message{}, core.DefaultLimits().MaxMessageBytes)
}

// startOver drops what came of the reply: the next one is the whole reply.
func (r *recapReply) startOver() { r.void, r.ReplyBuilder = r.usage(), emptyReply() }

// usage is what every request for the Recap used, as far as the model said.
func (r *recapReply) usage() models.Usage { return r.void.Add(r.Message().Usage) }

// read reads the reply from stream to its end.
func (r *recapReply) read(ctx context.Context, stream models.ModelStream) error {
	for !r.Done() {
		event, err := stream.Recv(ctx)
		if errors.Is(err, io.EOF) {
			return errors.New("compaction: model stream ended before ModelEventKindDone")
		}
		if err != nil {
			return err
		}
		if err := r.Add(event); err != nil {
			return err
		}
	}
	return nil
}

type retryTellerKey struct{}

// withRetryTeller returns a copy of ctx in which a ModelRecap tells the
// compaction of each request it sends again. A writer of a team's own does not
// know it: a reporter of models.WithModelRetryReporter would have the model send
// a reply again that such a writer does not drop.
func withRetryTeller(ctx context.Context, tell func(models.ModelRetry)) context.Context {
	return context.WithValue(ctx, retryTellerKey{}, tell)
}

// retryTeller is what withRetryTeller put in ctx. A ModelRecap called outside a
// compaction tells nobody.
func retryTeller(ctx context.Context) func(models.ModelRetry) {
	if tell, ok := ctx.Value(retryTellerKey{}).(func(models.ModelRetry)); ok {
		return tell
	}
	return func(models.ModelRetry) {}
}

// badRecap is ErrBadRecap with the rule that a reply broke, which the record of
// the compaction shows.
// [SECURITY] why holds no word of the reply, since a client reads it.
func badRecap(why string) error {
	return &models.RuntimeError{Code: ErrBadRecap.Code, Message: ErrBadRecap.Message + ": " + why, Cause: ErrBadRecap}
}

// recapIn returns the Recap that a whole reply holds.
func recapIn(reply models.Message) (string, error) {
	switch reply.StopReason {
	case models.StopReasonToolCalls:
		return "", badRecap("it called a tool")
	case models.StopReasonMaxTokens:
		return "", badRecap("it was cut off at the output limit")
	}
	return validateRecap(models.TextOf(reply))
}

// recapHeading returns the heading that line is, if it is one.
func recapHeading(line string) (string, bool) {
	rest, ok := strings.CutPrefix(line, headingMark)
	return strings.TrimSpace(rest), ok
}

// validateRecap checks a Recap's text: it starts with one of the five
// headings, uses no other `## ` heading, and has `## What happened`. A heading
// with nothing under it is fine. It returns the text trimmed.
func validateRecap(reply string) (string, error) {
	recap := strings.TrimSpace(reply)
	first, _, _ := strings.Cut(recap, "\n")
	if name, ok := recapHeading(first); !ok || !isRecapHeading(name) {
		return "", badRecap("it does not start with one of the five headings")
	}
	happened := false
	for line := range strings.SplitSeq(recap, "\n") {
		name, ok := recapHeading(line)
		if !ok {
			continue
		}
		if !isRecapHeading(name) {
			return "", badRecap("it has a heading that is not one of the five")
		}
		happened = happened || name == headingHappened
	}
	if !happened {
		return "", badRecap("it has no heading " + headingMark + headingHappened)
	}
	return recap, nil
}

func isRecapHeading(name string) bool {
	for _, heading := range recapHeadings {
		if heading.name == name {
			return true
		}
	}
	return false
}
