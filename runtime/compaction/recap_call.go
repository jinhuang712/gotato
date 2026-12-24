package compaction

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// This file makes the model call of a Recap, and holds its reply to the frame of
// one.

// complete sends request to model and reads the Recap from the reply. An error
// comes with a Message that holds what the call used, as far as the model said.
func (m ModelRecap) complete(ctx context.Context, model models.Model, request models.ModelRequest) (models.Message, error) {
	ctx, cancel := context.WithTimeout(ctx, m.timeout())
	defer cancel()
	stream, err := model.Stream(ctx, request)
	if err != nil {
		return models.Message{}, err
	}
	if stream == nil {
		return models.Message{}, errors.New("compaction: Model returned a nil stream")
	}
	defer func() { _ = stream.Close() }()
	reply, err := readReply(ctx, stream)
	message := models.Message{Role: models.RoleAssistant, Usage: reply.Usage}
	if err != nil {
		return message, err
	}
	recap, err := recapIn(reply)
	if err != nil {
		return message, err
	}
	message.Parts = models.AssistantMessage(recap).Parts
	return message, nil
}

// readReply reads the reply of stream to its end. An error comes with what was
// read until then.
func readReply(ctx context.Context, stream models.ModelStream) (models.Message, error) {
	reply := models.NewReplyBuilder(models.Message{}, core.DefaultLimits().MaxMessageBytes)
	for !reply.Done() {
		event, err := stream.Recv(ctx)
		if errors.Is(err, io.EOF) {
			err = errors.New("compaction: model stream ended before ModelEventKindDone")
		}
		if err != nil {
			return reply.Message(), err
		}
		if err := reply.Add(event); err != nil {
			return reply.Message(), err
		}
	}
	return reply.Message(), nil
}

// recapIn returns the Recap that a whole reply holds.
func recapIn(reply models.Message) (string, error) {
	switch reply.StopReason {
	case models.StopReasonToolCalls:
		return "", fmt.Errorf("%w: the reply called a tool", ErrBadRecap)
	case models.StopReasonMaxTokens:
		return "", fmt.Errorf("%w: the reply was cut off at the output limit", ErrBadRecap)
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
		return "", fmt.Errorf("%w: it does not start with one of the five headings", ErrBadRecap)
	}
	happened := false
	for line := range strings.SplitSeq(recap, "\n") {
		name, ok := recapHeading(line)
		if !ok {
			continue
		}
		if !isRecapHeading(name) {
			return "", fmt.Errorf("%w: unknown heading %q", ErrBadRecap, name)
		}
		happened = happened || name == headingHappened
	}
	if !happened {
		return "", fmt.Errorf("%w: no "+headingMark+headingHappened, ErrBadRecap)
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
