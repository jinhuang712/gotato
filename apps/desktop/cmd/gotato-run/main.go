// Command gotato-run runs one prompt through the harness with no window. It
// prints each Event of the Run as a line of JSON and exits when the Run
// settles. It is a tool for tests and measurements: its flags, fields and
// exit codes promise nothing.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/jinhuang712/gotato/gotato"

	"github.com/jinhuang712/gotato/apps/desktop/harness/provider"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "gotato-run:", err)
		os.Exit(1)
	}
}

// run sends the words of args as one prompt and writes the Run's Events to out.
func run(args []string, out io.Writer) (err error) {
	prompt := strings.TrimSpace(strings.Join(args, " "))
	if prompt == "" {
		return errors.New("no prompt given")
	}
	cfg, err := provider.FromEnv()
	if err != nil {
		return err
	}
	m, err := provider.New(cfg)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	session, err := gotato.NewSession(ctx, gotato.WithModel(m))
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := session.Close(context.WithoutCancel(ctx)); err == nil {
			err = closeErr
		}
	}()
	events, err := session.Subscribe(ctx)
	if err != nil {
		return err
	}
	printed := make(chan error, 1)
	go func() { printed <- printEvents(ctx, events, out) }()
	result, promptErr := session.Prompt(ctx, gotato.UserMessage(prompt))
	events.End()
	if printErr := <-printed; promptErr == nil {
		promptErr = printErr
	}
	if promptErr != nil {
		return promptErr
	}
	if result.Error != nil {
		return fmt.Errorf("the Run ended as %s: %s", result.Status, result.Error.Message)
	}
	return nil
}

// printEvents writes each Event of the subscription as one line of JSON.
func printEvents(ctx context.Context, events gotato.Subscription, out io.Writer) error {
	for {
		event, err := events.Next(ctx)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		line, err := gotato.MarshalEvent(event)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "%s\n", line); err != nil {
			return err
		}
	}
}
