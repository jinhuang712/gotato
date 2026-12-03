package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
)

// signInOutcome is the line of JSON a sign-in prints.
type signInOutcome struct {
	Provider string `json:"provider"`
	State    string `json:"state"`
	Message  string `json:"message,omitempty"`
}

// signIn starts the harness of cfg, starts a sign-in to the provider id,
// writes its URL to tell, waits until it connects or fails, and prints its
// outcome to out. It never opens a browser, and fails when the sign-in did.
func signIn(ctx context.Context, cfg local.Config, id string, tell, out io.Writer) (err error) {
	daemon, closeHarness, err := serve(cfg)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeHarness()) }()
	started, err := daemon.SignIn(ctx, id)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(tell, "Open this address in your browser to sign in with ChatGPT:\n%s\n", started.URL); err != nil {
		return err
	}
	ended, err := waitSignIn(ctx, daemon, id)
	if err != nil {
		return err
	}
	line, err := json.Marshal(signInOutcome{Provider: id, State: ended.State, Message: ended.Message})
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "%s\n", line); err != nil {
		return err
	}
	if ended.State != contract.SignInConnected {
		return fmt.Errorf("the sign-in failed: %s", ended.Message)
	}
	return nil
}

// waitSignIn reads the sign-in's state until it is no longer pending. The
// harness ends a pending sign-in at its timeout.
func waitSignIn(ctx context.Context, daemon *client.Client, id string) (contract.SignIn, error) {
	tick := time.NewTicker(signInPoll)
	defer tick.Stop()
	for {
		s, err := daemon.SignInState(ctx, id)
		if err != nil || s.State != contract.SignInPending {
			return s, err
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return contract.SignIn{}, ctx.Err()
		}
	}
}
