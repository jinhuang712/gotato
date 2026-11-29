// Package window is what the person sees and types into: the conversation of
// one Session, drawn as native UI. It reads the Session's Events and holds no
// logic of the Agent.
package window

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/jinhuang712/gotato/gotato"
)

// The sizes of the conversation view, in points.
const (
	// edge is the space between the window's side and its content.
	edge = 20
	// listPadding and listGap are the space around and between messages.
	listPadding = 16
	listGap     = 16
	// composerPadding is the space above and under the composer.
	composerPadding = 12
	// composerLines is the most lines the composer grows to.
	composerLines = 8
	// bubblePaddingY, bubblePaddingX and bubbleRadius shape the person's
	// message, and bubbleWidth is the widest it gets.
	bubblePaddingY = 8
	bubblePaddingX = 12
	bubbleRadius   = 14
	bubbleWidth    = 520
)

// message is one entry of the conversation: the person's prompt or the
// model's reply.
type message struct {
	id    int
	mine  bool
	text  string
	done  bool
	wrong bool
}

// Chat is the conversation view of one Session: its messages from top to
// bottom and a composer under them. Its fields are read and written on the
// UI thread only.
type Chat struct {
	session  *gotato.Session
	post     func(fn func())
	messages []*message
	draft    string
	list     ui.ListState
	markdown markdown.Options
	next     int
}

// New returns the Chat of session. post runs a function on the UI thread and
// redraws, as a window's Update does; the Chat calls it from the goroutine
// that reads the Session's Events.
func New(session *gotato.Session, post func(fn func())) *Chat {
	return &Chat{session: session, post: post}
}

// Busy reports whether a reply is under way.
func (c *Chat) Busy() bool {
	return len(c.messages) > 0 && !c.messages[len(c.messages)-1].done
}

// View builds the conversation and the composer.
func (c *Chat) View(x *ui.Context) {
	theme := x.Theme()
	c.list.Key = func(i int) any { return c.messages[i].id }
	c.list.FollowEnd = true
	ui.Column(x).Fill().Children(func() {
		ui.List(x, &c.list, len(c.messages), func(i int) {
			c.message(x, c.messages[i])
		}).Grow(1).Padding(listPadding, edge).Gap(listGap).Justify(ui.End)
		ui.Row(x).Padding(composerPadding, edge).BorderWidth(1, 0, 0, 0).BorderColor(theme.Border).Children(func() {
			ui.TextArea(x, &c.draft).Placeholder("Message").Lines(1, composerLines).Grow(1).AutoFocus().OnTextKey(c.key)
		})
	})
}

// key sends the composer's text on Enter, and leaves every other key,
// Shift+Enter among them, to the composer.
func (c *Chat) key(k ui.TextKey) bool {
	if k.Key != ui.KeyEnter || k.Mods != 0 {
		return false
	}
	if text := strings.TrimSpace(k.Text()); text != "" && !c.Busy() {
		k.SetText("")
		c.send(text)
	}
	return true
}

// message builds one message: the person's as plain text, the model's as
// Markdown that streams while the reply comes.
func (c *Chat) message(x *ui.Context, m *message) {
	theme := x.Theme()
	switch {
	case m.mine:
		ui.Row(x).Children(func() {
			ui.Spacer(x)
			ui.Text(x, m.text).Selectable().Padding(bubblePaddingY, bubblePaddingX).Radius(bubbleRadius).Background(theme.Surface).MaxWidth(bubbleWidth)
		})
	case m.wrong:
		ui.Text(x, m.text).Selectable().TextColor(theme.TextMuted)
	case m.done:
		markdown.View(x, m.text, &c.markdown)
	default:
		markdown.Stream(x, m.text, &c.markdown)
	}
}

// send adds the prompt and an empty reply to the conversation, and starts
// the Run that fills the reply.
func (c *Chat) send(prompt string) {
	c.next++
	c.messages = append(c.messages, &message{id: c.next, mine: true, text: prompt, done: true})
	c.next++
	reply := &message{id: c.next}
	c.messages = append(c.messages, reply)
	go c.run(prompt, reply)
}

// run prompts the Session and posts each piece of the reply to the UI
// thread. The text of a delta is a draft, and the Run's final Message is the
// reply.
func (c *Chat) run(prompt string, reply *message) {
	ctx := context.Background()
	events, err := c.session.Subscribe(ctx)
	if err != nil {
		c.post(func() { reply.text, reply.wrong, reply.done = err.Error(), true, true })
		return
	}
	read := make(chan struct{})
	go func() {
		defer close(read)
		c.stream(ctx, events, reply)
	}()
	result, err := c.session.Prompt(ctx, gotato.UserMessage(prompt))
	events.End()
	<-read
	c.post(func() {
		switch {
		case err != nil:
			reply.text, reply.wrong = err.Error(), true
		case result.Error != nil:
			reply.text, reply.wrong = result.Error.Message, true
		case result.FinalMessage != nil:
			reply.text = gotato.TextOf(*result.FinalMessage)
		}
		reply.done = true
	})
}

// stream appends the text of each delta to the reply until the subscription
// ends.
func (c *Chat) stream(ctx context.Context, events gotato.Subscription, reply *message) {
	for {
		event, err := events.Next(ctx)
		if errors.Is(err, io.EOF) || err != nil {
			return
		}
		if delta, ok := event.(gotato.TextDelta); ok {
			c.post(func() { reply.text += delta.Text })
		}
	}
}
