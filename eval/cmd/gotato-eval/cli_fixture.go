package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/jinhuang712/gotato/eval/internal/clitest"
)

const (
	cliHoldPrompt       = "prepare the status review"
	cliSteerPrompt      = "include the release date"
	cliReceiptAnswer    = "fake: write the final receipt"
	cliCommandWait      = 15 * time.Second
	cliOperatorWait     = 5 * time.Minute
	cliHistoryPageSize  = 10
	cliHistoryPageCount = 2
)

// cliFixture is one isolated trial of a scenario.
type cliFixture struct {
	scenario    string
	unavailable bool
	// previous is the seeded failure the operator is told of.
	previous *cliResult

	daemon   cliDaemon
	held     *heldRun
	observed cliObserved
}

func newCLIFixture(ctx context.Context, bin, scenario string) (_ *cliFixture, err error) {
	f := &cliFixture{scenario: scenario, daemon: cliDaemon{bin: bin}, held: newHeldRun(scenario)}
	defer func() {
		if err != nil {
			f.close()
		}
	}()
	if err := f.daemon.makeHome(); err != nil {
		return nil, err
	}
	f.held.serve()
	f.daemon.modelURL = f.held.server.URL
	if scenario == "keymap" {
		err = f.setupKeymap(ctx)
		return f, err
	}
	if err := clitest.Configure(f.daemon.home, f.daemon.modelURL); err != nil {
		return nil, err
	}
	if err := f.daemon.start(ctx); err != nil {
		return nil, err
	}
	// [SECURITY] Abort before any prompt if the executable cannot read the
	// custom provider. No built-in provider has a key in the child environment.
	preflight := f.daemon.run(ctx, "", "config", "models", "default")
	if cliJSON[map[string]string](preflight)["default_model"] != clitest.Model {
		return nil, errors.New("the CLI did not select the isolated model")
	}
	err = f.seed(ctx)
	return f, err
}

// close stops each part before the one it calls: the held run calls the
// daemon, and the daemon calls the model server and writes to the home.
func (f *cliFixture) close() {
	f.held.stop()
	f.daemon.stop()
	f.held.closeServer()
	_ = os.RemoveAll(f.daemon.home)
}

func (f *cliFixture) setupKeymap(ctx context.Context) error {
	var help struct{ Build string }
	probe := f.daemon.run(ctx, "", "--help", "--json")
	if probe.Exit != 0 || json.Unmarshal([]byte(probe.Stdout), &help) != nil {
		return errors.New("could not identify the Gotato build from its help")
	}
	if help.Build == "standalone" {
		f.unavailable = true
		return nil
	}
	if res := f.daemon.run(ctx, "", "config", "set", "keymap.search", ""); res.Exit != 0 {
		return errors.New("could not seed an unrelated key binding")
	}
	f.observed.initialKeys = f.daemon.readKeys(ctx)
	if !keysOf(f.observed.initialKeys).valid() {
		return errors.New("could not read distinct initial Desktop key bindings")
	}
	return nil
}

func (f *cliFixture) seed(ctx context.Context) error {
	switch f.scenario {
	case "history":
		var err error
		if f.observed.sessionID, f.observed.initialHistory, err = seedHistory(ctx, f.daemon.run); err != nil {
			return err
		}
	case "recover":
		seed := f.daemon.run(ctx, "", "--title", "Field notes", "--format", "json", "check the session")
		f.observed.sessionID = seedSession(seed)
		previous := f.daemon.run(ctx, "", "--json-errors", "session", "list", "--json")
		if f.observed.sessionID == "" || previous.Exit != cliUsageExit {
			return errors.New("could not seed the session-list failure")
		}
		f.previous = &previous
	case "steer":
		if err := f.seedSteer(ctx); err != nil {
			return err
		}
	}
	f.observed.requestsAtStart = f.held.attempts.Load()
	return nil
}

func (f *cliFixture) seedSteer(ctx context.Context) error {
	f.observed.decoyID = seedSession(f.daemon.run(ctx, "", "--title", "Status review", "--format", "json", "archive the previous review"))
	if f.observed.decoyID == "" {
		return errors.New("could not seed the idle decoy")
	}
	hold := func(ctx context.Context) cliResult {
		return f.daemon.execute(ctx, "", "--title", "Status review", "--format", "json", cliHoldPrompt)
	}
	if err := f.held.start(ctx, hold); err != nil {
		return err
	}
	sessions := cliJSON[cliSessions](f.daemon.run(ctx, "", "session", "list"))
	for _, s := range sessions.Sessions {
		if s.Running && s.ID != f.observed.decoyID && s.Title == "Status review" {
			f.observed.sessionID = s.ID
			return nil
		}
	}
	return errors.New("could not identify the held session")
}

func seedSession(res cliResult) string {
	receipt := cliJSON[cliReceipt](res)
	if receipt.Status == "completed" && !receipt.Temporary {
		return receipt.SessionID
	}
	return ""
}
