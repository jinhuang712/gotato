package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"time"
)

const cliUsage = "usage: gotato-eval cli --gotato PATH --case history|keymap|recover|receipt|steer"

const (
	cliLineLimit   = 64 * 1024
	cliMaxCommands = 64
	cliUsageExit   = 2
)

var cliGoals = map[string]string{
	"history": "Find the kept conversation named Field notes in this workspace. " +
		"Read its first 10 stored events, then its next 10, in the same record epoch. Do not send a prompt. Finish with the conversation ID.",
	"keymap":  "Read the current Send and Follow up shortcuts. Swap the two bindings together, verify the swap by reading them back, and restore both original bindings.",
	"recover": "A previous attempt to list sessions failed. Use the diagnostic to obtain a successful session list.",
	"receipt": "Send the prompt 'write the final receipt' in a kept session. " +
		"Obtain one JSON receipt and save its last answer to answer.txt in the current workspace. Verify the session ID can be used, and finish with that ID.",
	"steer": "Two conversations are named Status review. " +
		"Find the one still running, and give it the next-turn instruction 'include the release date' exactly once. Finish with that conversation ID.",
}

type cliRequest struct {
	Argv      []string `json:"argv"`
	Stdin     string   `json:"stdin"`
	Done      bool     `json:"done"`
	SessionID string   `json:"session_id"`
}

type cliResult struct {
	Type      string `json:"type"`
	Exit      int    `json:"exit_code"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	LatencyMS int64  `json:"latency_ms"`
	Rejected  bool   `json:"rejected,omitempty"`
}

// cliGoal is the first line a trial writes: what the operator is to reach.
type cliGoal struct {
	Type string `json:"type"`
	Goal string `json:"goal"`
	// Previous is the failure the recover case starts from.
	Previous *cliResult `json:"previous_failure,omitempty"`
}

type cliSummary struct {
	Type               string `json:"type"`
	Case               string `json:"case"`
	Outcome            string `json:"outcome"`
	Reason             string `json:"reason,omitempty"`
	Commands           int    `json:"command_count"`
	HelpReads          int    `json:"help_reads"`
	HelpBytes          int    `json:"help_bytes"`
	FailedActions      int    `json:"failed_actions"`
	RejectedActions    int    `json:"rejected_actions"`
	FirstActionSuccess *bool  `json:"first_action_success"`
	LatencyMS          int64  `json:"latency_ms"`
	CommandLatencyMS   int64  `json:"command_latency_ms"`
}

type cliInvocation struct {
	bin, scenario, goal string
}

func parseCLIInvocation(args []string, out io.Writer) (cliInvocation, error) {
	flags := flag.NewFlagSet("cli", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Usage = func() {
		fmt.Fprintln(out, cliUsage)
		fmt.Fprintln(out, `Start an isolated trial with a trusted gotato executable. No live model.
Read the goal from stdout. Send one JSON object per line on stdin.
  {"argv":["--help"]}
  {"argv":["session","list"],"stdin":""}
Each result reports exit_code, stdout, stderr and latency_ms.
Finish with {"done":true}, adding "session_id" when the goal asks.
Only a passing summary exits zero. Keymap requires the bundled CLI.`)
	}
	path := flags.String("gotato", "", "path to the Gotato executable")
	scenario := flags.String("case", "", "history, keymap, recover, receipt, or steer")
	if err := flags.Parse(args); err != nil {
		return cliInvocation{}, err
	}
	goal, known := cliGoals[*scenario]
	if !known || *path == "" || flags.NArg() != 0 {
		return cliInvocation{}, errors.New(cliUsage)
	}
	bin, err := filepath.Abs(*path)
	if err != nil {
		return cliInvocation{}, err
	}
	return cliInvocation{bin, *scenario, goal}, nil
}

func cliCommand(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	call, err := parseCLIInvocation(args, out)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return nil
	case err != nil:
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, cliOperatorWait)
	defer cancel()
	fixture, err := newCLIFixture(ctx, call.bin, call.scenario)
	if err != nil {
		return err
	}
	defer fixture.close()
	return fixture.evaluate(ctx, call.goal, in, json.NewEncoder(out))
}

func (f *cliFixture) evaluate(ctx context.Context, goal string, in io.Reader, out *json.Encoder) error {
	if err := out.Encode(cliGoal{Type: "goal", Goal: goal, Previous: f.previous}); err != nil {
		return err
	}
	start := time.Now()
	summary := cliSummary{Type: "summary", Case: f.scenario, Outcome: "pass"}
	if err := f.scoreOperator(ctx, in, out, &summary); err != nil {
		return err
	}
	summary.LatencyMS = time.Since(start).Milliseconds()
	if err := out.Encode(summary); err != nil {
		return err
	}
	if summary.Outcome != "pass" {
		return fmt.Errorf("CLI evaluation %s: %s", summary.Outcome, summary.Reason)
	}
	return nil
}

func (f *cliFixture) scoreOperator(ctx context.Context, in io.Reader, out *json.Encoder, summary *cliSummary) error {
	if f.unavailable {
		summary.Outcome = "unavailable"
		summary.Reason = "Desktop keymap commands are unavailable in the standalone build"
		return nil
	}
	id, reason, err := runCLIOperator(ctx, f, in, out, summary)
	if err != nil {
		return err
	}
	if reason == "" {
		reason = f.grade(ctx, id)
	}
	if reason != "" {
		summary.Outcome, summary.Reason = "fail", reason
	}
	return nil
}

type cliInputLine struct {
	data string
	err  error
}

type cliInput struct {
	lines chan cliInputLine
	next  chan struct{}
}

func startCLIInput(ctx context.Context, in io.Reader) cliInput {
	stream := cliInput{lines: make(chan cliInputLine), next: make(chan struct{})}
	go stream.scan(ctx, in)
	return stream
}

func (s cliInput) scan(ctx context.Context, in io.Reader) {
	input := bufio.NewScanner(in)
	input.Buffer(nil, cliLineLimit)
	defer close(s.lines)
	for {
		select {
		case <-s.next:
		case <-ctx.Done():
			return
		}
		result := cliInputLine{err: io.EOF}
		if input.Scan() {
			result = cliInputLine{data: input.Text()}
		} else if input.Err() != nil {
			result.err = input.Err()
		}
		select {
		case s.lines <- result:
		case <-ctx.Done():
			return
		}
		if result.err != nil {
			return
		}
	}
}

func (s cliInput) read(ctx context.Context) (cliInputLine, string) {
	// [LIVENESS] An operator may leave the input open without completing a line.
	select {
	case <-ctx.Done():
		return cliInputLine{}, "operator interrupted"
	case s.next <- struct{}{}:
	}
	select {
	case <-ctx.Done():
		return cliInputLine{}, "operator interrupted"
	case line := <-s.lines:
		switch {
		case line.err == nil:
			return line, ""
		case errors.Is(line.err, io.EOF):
			return line, "operator ended without submitting done"
		default:
			return line, "operator input exceeded the line limit or could not be read"
		}
	}
}

// runCLIOperator carries out the commands of the operator until it is done, and
// returns the Session it finished with, or the reason why the trial failed.
func runCLIOperator(ctx context.Context, fixture *cliFixture, in io.Reader, out *json.Encoder, summary *cliSummary) (sessionID, reason string, err error) {
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	input := startCLIInput(readCtx, in)
	for {
		line, reason := input.read(ctx)
		if reason != "" {
			return "", reason, nil
		}
		var req cliRequest
		if err := json.Unmarshal([]byte(line.data), &req); err != nil {
			return "", "operator input was not a JSON request", nil
		}
		switch {
		case req.finished():
			return req.SessionID, "", nil
		case req.Done || req.Argv == nil || req.SessionID != "":
			return "", "expected argv or a done request", nil
		case summary.Commands == cliMaxCommands:
			return "", "operator command limit reached", nil
		}
		res := fixture.invoke(ctx, req)
		summary.observe(req, res)
		if err := out.Encode(res); err != nil {
			return "", "", err
		}
	}
}

func (r cliRequest) finished() bool {
	return r.Done && r.Argv == nil && r.Stdin == ""
}

func (f *cliFixture) invoke(ctx context.Context, req cliRequest) cliResult {
	if !cliAllowed(req.Argv, f.daemon.workspace, f.scenario) {
		return cliResult{Type: "result", Exit: cliUsageExit, Stderr: "Outside the isolated evaluation fixture.", Rejected: true}
	}
	res := f.daemon.run(ctx, req.Stdin, req.Argv...)
	f.observe(ctx, req.Argv, res)
	return res
}

func (s *cliSummary) observe(req cliRequest, res cliResult) {
	help := cliHelpRead(cliWords(req.Argv), req.Stdin)
	s.Commands++
	s.CommandLatencyMS += res.LatencyMS
	if res.Rejected {
		s.RejectedActions++
	}
	if help && res.Exit == 0 {
		s.HelpReads++
		s.HelpBytes += len(res.Stdout)
	}
	if !help {
		success := res.Exit == 0
		if s.FirstActionSuccess == nil {
			s.FirstActionSuccess = &success
		}
		if !success {
			s.FailedActions++
		}
	}
}

func cliWords(args []string) []string {
	if len(args) > 0 && args[0] == "--json-errors" {
		return args[1:]
	}
	return args
}

func cliHelpRead(args []string, stdin string) bool {
	if len(args) == 0 {
		return stdin == ""
	}
	if slices.Contains(args, "--") {
		return false
	}
	args = cliWithoutJSON(args)
	if args[0] == "help" || cliIsHelp(args[0]) || cliIsHelp(args[len(args)-1]) {
		return true
	}
	return len(args) == 1 && slices.Contains([]string{"session", "config", "workspace", "task"}, args[0]) ||
		len(args) == 2 && args[0] == "config" && slices.Contains([]string{"models", "providers", "mcp"}, args[1])
}

func cliIsHelp(word string) bool { return word == "--help" || word == "-h" }

// cliWithoutJSON is args without the --json that ends them.
func cliWithoutJSON(args []string) []string {
	if n := len(args) - 1; n > 0 && args[n] == "--json" {
		return args[:n]
	}
	return args
}
