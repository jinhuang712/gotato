package adapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/jinhuang712/gotato/eval/internal/program"
)

// The raw output files of a gotato trial, and the prompts file it is given.
const (
	eventsFile  = "events.jsonl"
	stderrFile  = "stderr.txt"
	promptsFile = "prompts.json"
)

// stopGrace is how long gotato has, once interrupted at its limit, to
// close its harness and its tools' processes and exit before it is killed.
const stopGrace = 10 * time.Second

// gotatoName is the agent name a gotato trace records.
const gotatoName = "gotato"

// Gotato runs the harness through the gotato CLI.
type Gotato struct {
	// Binary is the path of the gotato executable.
	Binary string
	// NoSubagents passes --no-subagents to gotato for ablation runs.
	NoSubagents bool
}

var _ Adapter = (*Gotato)(nil)

// Name implements Adapter.
func (*Gotato) Name() string { return gotatoName }

// BuildGotato builds gotato from the harness in harnessDir into out and
// returns the executable's path. It builds in the command's own folder, so go
// finds the module that holds the command: harness/cmd, or the harness itself
// in an older tree, which the base of a comparison may be.
func BuildGotato(ctx context.Context, harnessDir, out string) (string, error) {
	bin, err := filepath.Abs(filepath.Join(out, gotatoName))
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, ".")
	cmd.Dir = filepath.Join(harnessDir, "cmd", "gotato")
	if msg, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("adapter: build gotato: %w\n%s", err, msg)
	}
	return bin, nil
}

// Run implements Adapter. It keeps the Events gotato prints in
// events.jsonl and reads the trace from them, and interrupts it once it has used
// its limit, killing it if it has not exited stopGrace later. What the provider
// has it wait is not in that time, as agentClock says. What it left running ends
// with it, as program.Program says. A Job runs in a home of its own, but for one on a sign-in
// (inTrialHome).
func (g *Gotato) Run(ctx context.Context, job Job) (Result, error) {
	outDir, err := filepath.Abs(job.OutDir)
	if err != nil {
		return Result{}, err
	}
	files := filesIn(outDir)
	limited, stop := context.WithCancel(ctx)
	defer stop()
	cmd, err := g.command(limited, job, files.prompts)
	if err != nil {
		return Result{}, err
	}
	leave, err := inTrialHome(cmd.Cmd, job)
	if err != nil {
		return Result{}, err
	}
	printed, closeFiles, err := printTo(files, cmd.Cmd)
	if err != nil {
		return Result{}, errors.Join(err, leave())
	}
	start := time.Now()
	printed.clock = startClock(job.Limit, stop)
	defer printed.clock.timer.Stop()
	runErr := cmd.Run()
	wall := time.Since(start).Seconds()
	if err := errors.Join(closeFiles(), leave(), startFailure(cmd.Cmd, runErr), ctx.Err()); err != nil {
		return Result{}, err
	}
	tr := parseGotato(printed.events)
	tr.Process.WallSeconds, tr.Process.PeakRSSBytes = &wall, peakRSS(cmd.ProcessState)
	tr.Process.TimedOut = limited.Err() != nil
	said, err := os.ReadFile(files.stderr)
	return Result{Trace: tr, Stderr: string(said)}, err
}

// trialFiles are the paths of a trial's files: the Events and the standard
// error the command prints, and the prompts it is given.
type trialFiles struct{ events, stderr, prompts string }

// filesIn are the files of a trial whose output goes to dir.
func filesIn(dir string) trialFiles {
	return trialFiles{
		events: filepath.Join(dir, eventsFile), stderr: filepath.Join(dir, stderrFile),
		prompts: filepath.Join(dir, promptsFile),
	}
}

// printTo has cmd print into files, and returns the log that takes its Events
// with what closes those files.
func printTo(files trialFiles, cmd *exec.Cmd) (printed *eventLog, closeFiles func() error, err error) {
	events, err := os.Create(files.events)
	if err != nil {
		return nil, nil, fmt.Errorf("adapter: %w", err)
	}
	stderr, err := os.Create(files.stderr)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("adapter: %w", err), events.Close())
	}
	printed = &eventLog{file: events}
	cmd.Stdout, cmd.Stderr = printed, stderr
	return printed, func() error { return errors.Join(events.Close(), stderr.Close()) }, nil
}

// command builds the gotato process of job, whose prompts it writes to the file
// at prompts.
func (g *Gotato) command(ctx context.Context, job Job, prompts string) (program.Program, error) {
	raw, err := json.Marshal(job.Prompts)
	if err != nil {
		return program.Program{}, fmt.Errorf("adapter: %w", err)
	}
	if err := os.WriteFile(prompts, raw, privateFileMode); err != nil {
		return program.Program{}, fmt.Errorf("adapter: %w", err)
	}
	args := []string{"--temporary", "--json"}
	if job.Model != "" {
		args = append(args, "--model", job.Model)
	}
	if job.Effort != "" {
		args = append(args, "--effort", job.Effort)
	}
	if g.NoSubagents {
		args = append(args, "--no-subagents")
	}
	cmd := program.New(ctx, stopGrace, g.Binary, append(args, "--prompts", prompts)...)
	cmd.Dir = job.Dir
	cmd.Env = cmd.Environ()
	return cmd, nil
}

// startFailure is err when the process could not be started, and nil when
// it ran, whatever its exit: an exit code, a stop at the limit or a kill.
func startFailure(cmd *exec.Cmd, err error) error {
	if err == nil || cmd.ProcessState != nil {
		return nil
	}
	return fmt.Errorf("adapter: run gotato: %w", err)
}
