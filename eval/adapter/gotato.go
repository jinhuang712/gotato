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

	"github.com/jinhuang712/gotato/eval/trace"
)

// The raw output files of a gotato trial, and the prompts file it is given.
const (
	eventsFile  = "events.jsonl"
	stderrFile  = "stderr.txt"
	promptsFile = "prompts.json"
)

// promptsMode is the mode of the prompts file.
const promptsMode = 0o600

// stopGrace is how long gotato has, once interrupted at its limit, to
// close its harness and exit before it is killed.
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
func (g *Gotato) Name() string { return gotatoName }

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
// events.jsonl and reads the trace from them, and interrupts it at the limit,
// killing it if it has not exited stopGrace later. A Job runs in a home of
// its own, but for one on a sign-in (inTrialHome).
func (g *Gotato) Run(ctx context.Context, job Job) (Result, error) {
	outDir, err := filepath.Abs(job.OutDir)
	if err != nil {
		return Result{}, err
	}
	files := filesIn(outDir)
	limited, cancel := context.WithTimeout(ctx, job.Limit)
	defer cancel()
	cmd, closeFiles, err := g.command(limited, job, files)
	if err != nil {
		return Result{}, err
	}
	leave, err := inTrialHome(cmd, job)
	if err != nil {
		return Result{}, errors.Join(err, closeFiles())
	}
	start := time.Now()
	runErr := cmd.Run()
	wall := time.Since(start).Seconds()
	if err := errors.Join(closeFiles(), leave(), startFailure(cmd, runErr), ctx.Err()); err != nil {
		return Result{}, err
	}
	tr, err := parseGotatoFile(files.events)
	if err != nil {
		return Result{}, err
	}
	tr.Process = trace.Process{WallSeconds: &wall, PeakRSSBytes: peakRSS(cmd.ProcessState)}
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

// command builds the gotato process of job, its prompts and its output in
// files, and returns it with what closes those files.
func (g *Gotato) command(ctx context.Context, job Job, files trialFiles) (*exec.Cmd, func() error, error) {
	prompts, err := json.Marshal(job.Prompts)
	if err != nil {
		return nil, nil, fmt.Errorf("adapter: %w", err)
	}
	if err := os.WriteFile(files.prompts, prompts, promptsMode); err != nil {
		return nil, nil, fmt.Errorf("adapter: %w", err)
	}
	stdout, err := os.Create(files.events)
	if err != nil {
		return nil, nil, fmt.Errorf("adapter: %w", err)
	}
	stderr, err := os.Create(files.stderr)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("adapter: %w", err), stdout.Close())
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
	cmd := exec.CommandContext(ctx, g.Binary, append(args, "--prompts", files.prompts)...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = job.Dir, stdout, stderr
	cmd.Env = cmd.Environ()
	// [LIVENESS] an interrupt lets gotato close its harness and its tools' processes; the kill after stopGrace ends one that hangs.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = stopGrace
	closeFiles := func() error { return errors.Join(stdout.Close(), stderr.Close()) }
	return cmd, closeFiles, nil
}

// startFailure is err when the process could not be started, and nil when
// it ran, whatever its exit: an exit code, a stop at the limit or a kill.
func startFailure(cmd *exec.Cmd, err error) error {
	if err == nil || cmd.ProcessState != nil {
		return nil
	}
	return fmt.Errorf("adapter: run gotato: %w", err)
}
