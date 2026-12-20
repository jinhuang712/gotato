package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/eval/trace"
)

// The variables an older gotato-run reads: the model, its effort, and the
// file of the prompts.
const (
	modelVariable   = "GOTATO_MODEL"
	effortVariable  = "GOTATO_EFFORT"
	promptsVariable = "GOTATO_PROMPTS"
	signInVariable  = "GOTATO_SIGN_IN"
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

// probeTimeout is the time allowed for gotato to respond to the probe.
const probeTimeout = 3 * time.Second

// exitUsage is the exit code of gotato-run with flags and no prompt.
const exitUsage = 2

// commandForm is how the executable accepts a trial's prompts.
type commandForm uint8

const (
	commandEnv commandForm = iota
	commandFlags
	commandRun
)

// Gotato runs the harness through the gotato CLI.
type Gotato struct {
	// Binary is the path of the gotato executable.
	Binary string

	probe sync.Once
	form  commandForm
}

var _ Adapter = (*Gotato)(nil)

// Name implements Adapter.
func (g *Gotato) Name() string { return gotatoName }

// BuildGotato builds gotato from the harness module in harnessDir into out
// and returns the executable's path.
func BuildGotato(ctx context.Context, harnessDir, out string) (string, error) {
	bin, err := filepath.Abs(filepath.Join(out, gotatoName))
	if err != nil {
		return "", err
	}
	pkg := "./cmd/gotato"
	// [WORKAROUND] older revisions used by changed have the standalone gotato-run command.
	if _, err := os.Stat(filepath.Join(harnessDir, pkg)); errors.Is(err, os.ErrNotExist) {
		pkg = "./cmd/gotato-run"
	} else if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, pkg)
	cmd.Dir = harnessDir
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
	files := gotatoFiles(job.OutDir)
	// The probe, if this is the first Run, comes before the clock of the limit starts.
	g.probe.Do(func() { g.form = probeCommand(g.Binary) })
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
	if err := errors.Join(closeFiles(), leave(), startFailure(cmd, runErr)); err != nil {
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

// command builds the gotato process of job, its prompts in files[2] and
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
	args, env := g.invocation(job, files[2])
	cmd := exec.CommandContext(ctx, g.Binary, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.Env = job.Dir, stdout, stderr, env
	// [LIVENESS] an interrupt lets gotato close its harness and its tools' processes; the kill after stopGrace ends one that hangs.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = stopGrace
	closeFiles := func() error { return errors.Join(stdout.Close(), stderr.Close()) }
	return cmd, closeFiles, nil
}

// invocation is the arguments and environment for a trial of the CLI
// version built on this side of the comparison.
func (g *Gotato) invocation(job Job, promptsPath string) (args, env []string) {
	env = os.Environ()
	if g.form == commandEnv {
		// [WORKAROUND] a base built before gotato-run took flags reads its prompts from variables.
		return nil, append(env, modelVariable+"="+job.Model, effortVariable+"="+job.Effort, promptsVariable+"="+promptsPath)
	}
	if g.form == commandRun {
		args = []string{"run"}
	}
	args = append(args, "--temporary", "--json")
	if job.Model != "" {
		args = append(args, "--model", job.Model)
	}
	if job.Effort != "" {
		args = append(args, "--effort", job.Effort)
	}
	return append(args, "--prompts", promptsPath), env
}

// probeCommand invokes the binary with no arguments and empty stdin. The
// current CLI prints top-level usage. Older commands exit with no prompt,
// using exitUsage when they support flags. Any argument, including --help,
// could be a prompt to a command from before flags.
func probeCommand(binary string) commandForm {
	// [LIVENESS] bound the probe and the wait for its output pipes to close.
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary)
	cmd.WaitDelay = probeTimeout
	// [CONTRACT] older commands can start a trial or sign-in from these variables with no arguments.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, promptsVariable+"=") || strings.HasPrefix(kv, signInVariable+"=")
	})
	output, err := cmd.CombinedOutput()
	if bytes.Contains(output, []byte("gotato run ")) {
		return commandRun
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == exitUsage {
		return commandFlags
	}
	return commandEnv
}

// startFailure is err when the process could not be started, and nil when
// it ran, whatever its exit: an exit code, a stop at the limit or a kill.
func startFailure(cmd *exec.Cmd, err error) error {
	if err == nil || cmd.ProcessState != nil {
		return nil
	}
	return fmt.Errorf("adapter: run gotato: %w", err)
}
