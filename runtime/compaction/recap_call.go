package compaction

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// This file makes the model call of a Recap: it reads the reply from the stream
// and holds it to the frame of a Recap.

// complete sends request to model and reads the Recap from the reply.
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
	reply, err := readRecapReply(ctx, stream)
	if err != nil {
		return models.Message{}, err
	}
	if !reply.completed {
		return models.Message{}, errors.New("compaction: model stream ended before ModelEventKindDone")
	}
	spent := models.Message{Role: models.RoleAssistant, Usage: reply.usage}
	switch {
	case reply.calledTool || reply.stop == models.StopReasonToolCalls:
		return spent, fmt.Errorf("%w: the reply called a tool", ErrBadRecap)
	case reply.stop == models.StopReasonMaxTokens:
		return spent, fmt.Errorf("%w: the reply was cut off at the output limit", ErrBadRecap)
	}
	recap, err := validateRecap(reply.text)
	if err != nil {
		return spent, err
	}
	message := models.AssistantMessage(recap)
	message.Usage = reply.usage
	return message, nil
}

// recapReply is what the model stream of a Recap said: its text, its usage,
// why it stopped, whether it called a tool and whether it completed.
type recapReply struct {
	text       string
	usage      models.Usage
	stop       models.StopReason
	calledTool bool
	completed  bool
}

// readRecapReply reads stream until it is done or ends.
func readRecapReply(ctx context.Context, stream models.ModelStream) (recapReply, error) {
	var b strings.Builder
	var reply recapReply
	for !reply.completed {
		event, err := stream.Recv(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return recapReply{}, err
		}
		if event.Kind == models.ModelEventKindTextDelta {
			b.WriteString(event.Text)
			continue
		}
		reply.add(event)
	}
	reply.text = b.String()
	return reply, nil
}

// add takes in an event of the stream that is not text.
func (r *recapReply) add(event models.ModelEvent) {
	switch event.Kind {
	case models.ModelEventKindToolCall:
		r.calledTool = true
	case models.ModelEventKindUsage:
		r.usage = event.Usage
	case models.ModelEventKindDone:
		r.completed = true
		r.stop = event.StopReason
		if event.Usage.TotalTokens != 0 || event.Usage.InputTokens != 0 || event.Usage.OutputTokens != 0 {
			r.usage = event.Usage
		}
	}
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
