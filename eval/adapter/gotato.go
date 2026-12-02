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

// The variables gotato-run reads: the model, its effort, and the file of
// the prompts.
const (
	modelVariable   = "GOTATO_MODEL"
	effortVariable  = "GOTATO_EFFORT"
	promptsVariable = "GOTATO_PROMPTS"
)

// The raw output files of a gotato trial, and the prompts file it is given.
const (
	eventsFile  = "events.jsonl"
	stderrFile  = "stderr.txt"
	promptsFile = "prompts.json"
)

// promptsMode is the mode of the prompts file, which only gotato-run reads.
const promptsMode = 0o600

// stopGrace is how long gotato-run has, once interrupted at its limit, to
// close its harness and exit before it is killed.
const stopGrace = 10 * time.Second

// gotatoName is the agent name a gotato trace records.
const gotatoName = "gotato"

// Gotato runs the harness's headless command, gotato-run.
type Gotato struct {
	// Binary is the path of the gotato-run executable.
	Binary string
}

var _ Adapter = (*Gotato)(nil)

// Name implements Adapter.
func (g *Gotato) Name() string { return gotatoName }

// BuildGotato builds gotato-run from the harness module in harnessDir into
// the folder out, and returns the executable's path.
func BuildGotato(ctx context.Context, harnessDir, out string) (string, error) {
	bin, err := filepath.Abs(filepath.Join(out, "gotato-run"))
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/gotato-run")
	cmd.Dir = harnessDir
	if msg, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("adapter: build gotato-run: %w\n%s", err, msg)
	}
	return bin, nil
}

// Run implements Adapter. It keeps the Events gotato-run prints in
// events.jsonl and reads the trace from them, and interrupts it at the limit,
// killing it if it has not exited stopGrace later.
func (g *Gotato) Run(ctx context.Context, job Job) (Result, error) {
	files := gotatoFiles(job.OutDir)
	limited, cancel := context.WithTimeout(ctx, job.Limit)
	defer cancel()
	cmd, closeFiles, err := g.command(limited, job, files)
	if err != nil {
		return Result{}, err
	}
	start := time.Now()
	runErr := cmd.Run()
	wall := time.Since(start).Seconds()
	if err := errors.Join(closeFiles(), startFailure(cmd, runErr)); err != nil {
		return Result{}, err
	}
	tr, err := parseGotatoFile(files[0])
	if err != nil {
		return Result{}, err
	}
	tr.Process = trace.Process{WallSeconds: &wall, PeakRSSBytes: peakRSS(cmd.ProcessState)}
	tr.Process.TimedOut = errors.Is(limited.Err(), context.DeadlineExceeded) && ctx.Err() == nil
	tr.Env.Agent, tr.Env.Model, tr.Env.Effort = gotatoName, job.Model, job.Effort
	return Result{Trace: tr, Files: files}, nil
}

// gotatoFiles are the paths of the files under dir: the Events, the
// standard error and the prompts.
func gotatoFiles(dir string) []string {
	return []string{filepath.Join(dir, eventsFile), filepath.Join(dir, stderrFile), filepath.Join(dir, promptsFile)}
}

// command builds the gotato-run process of job, its prompts in files[2] and
// its output going to files[0] and files[1], and returns it with what closes
// those files.
func (g *Gotato) command(ctx context.Context, job Job, files []string) (*exec.Cmd, func() error, error) {
	prompts, err := json.Marshal(job.Prompts)
	if err != nil {
		return nil, nil, fmt.Errorf("adapter: %w", err)
	}
	if err := os.WriteFile(files[2], prompts, promptsMode); err != nil {
		return nil, nil, fmt.Errorf("adapter: %w", err)
	}
	stdout, err := os.Create(files[0])
	if err != nil {
		return nil, nil, fmt.Errorf("adapter: %w", err)
	}
	stderr, err := os.Create(files[1])
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("adapter: %w", err), stdout.Close())
	}
	cmd := exec.CommandContext(ctx, g.Binary)
	cmd.Dir, cmd.Stdout, cmd.Stderr = job.Dir, stdout, stderr
	cmd.Env = append(os.Environ(), modelVariable+"="+job.Model, effortVariable+"="+job.Effort, promptsVariable+"="+files[2])
	// [LIVENESS] an interrupt lets gotato-run close its harness and its tools' processes; the kill after stopGrace ends one that hangs.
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
	return fmt.Errorf("adapter: run gotato-run: %w", err)
}
