package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture"
	"github.com/jinhuang712/gotato/models"
)

// fakeRemoteExecutor simulates a remote RPC execution backend (such as a
// microVM called from a K8s pod) with no host subprocesses or local disk.
type fakeRemoteExecutor struct {
	mu      sync.Mutex
	reqs    []ExecRequest
	run     func(ctx context.Context, req ExecRequest, out io.Writer) (ExecResult, error)
	closed  atomic.Bool
	spilled map[string][]byte
	// shares is what SharesFiles reports.
	shares bool
}

func (f *fakeRemoteExecutor) Run(ctx context.Context, req ExecRequest, out io.Writer) (ExecResult, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	fn := f.run
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, req, out)
	}
	return ExecResult{}, nil
}

func (f *fakeRemoteExecutor) SharesFiles() bool { return f.shares }

func (f *fakeRemoteExecutor) Close() error {
	f.closed.Store(true)
	return nil
}

// fakeSpillExecutor adds OutputSpiller and BackgroundExecutor onto fakeRemoteExecutor.
type fakeSpillExecutor struct {
	fakeRemoteExecutor

	tasks     []contract.TaskInfo
	stopped   []string
	forgot    []models.SessionID
	forgetErr error
}

func (f *fakeSpillExecutor) SpillOutput(_ context.Context, _ models.SessionID, name string, data []byte) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.spilled == nil {
		f.spilled = map[string][]byte{}
	}
	f.spilled[name] = append([]byte(nil), data...)
	return "$" + contract.ScratchpadEnv + "/" + name, nil
}

func (f *fakeSpillExecutor) StartBackground(session models.SessionID, _, _, command string) (BackgroundStart, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := fmt.Sprintf("remote-%d", len(f.tasks)+1)
	logRef := "$" + contract.ScratchpadEnv + "/" + id + ".log"
	f.tasks = append(f.tasks, contract.TaskInfo{
		ID: id, Session: string(session), Command: command, Log: logRef, StartedAt: time.Now(), Running: true,
	})
	return BackgroundStart{ID: id, Log: logRef}, nil
}

func (f *fakeSpillExecutor) Tasks() []contract.TaskInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]contract.TaskInfo(nil), f.tasks...)
}

func (f *fakeSpillExecutor) StopTask(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.tasks {
		if f.tasks[i].ID == id {
			f.tasks[i].Running = false
			f.tasks[i].EndedAt = time.Now()
			f.stopped = append(f.stopped, id)
			return nil
		}
	}
	return fmt.Errorf("%w: %s", errUnknownTask, id)
}

func (f *fakeSpillExecutor) ForgetSession(session models.SessionID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.forgetErr != nil {
		return f.forgetErr
	}
	f.forgot = append(f.forgot, session)
	return nil
}

// Desktop tool specs and ordering remain byte-identical so provider prompt
// caches do not drift across refactors.
func TestDefaultDesktopToolSpecsGolden(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	tools := s.Tools()
	wantIDs := []string{contract.ToolRead, contract.ToolWrite, contract.ToolEdit, contract.ToolBash}
	wantDescs := []string{readDescription, writeDescription, editDescription, bashDescription}
	if len(tools) != len(wantIDs) {
		t.Fatalf("got %d tools, want %d", len(tools), len(wantIDs))
	}
	for i, tool := range tools {
		spec := tool.Spec()
		if spec.ID != wantIDs[i] {
			t.Errorf("tool[%d].ID = %q, want %q", i, spec.ID, wantIDs[i])
		}
		if spec.Description != wantDescs[i] {
			t.Errorf("tool[%d].Description drifted:\ngot:  %q\nwant: %q", i, spec.Description, wantDescs[i])
		}
	}
}

// A custom Executor runs bash calls without local ScratchDir or host
// subprocesses, keeps remote workspace identifiers opaque, streams progress,
// reports changed files, and closes on Sandbox.Close.
func TestCustomExecutorRemoteFlow(t *testing.T) {
	t.Parallel()
	exec := &fakeRemoteExecutor{
		run: func(_ context.Context, req ExecRequest, out io.Writer) (ExecResult, error) {
			if req.Workspace != "microvm://tenant-1/repo" {
				t.Errorf("workspace = %q, want opaque remote ref", req.Workspace)
			}
			if req.Scratchpad != "" {
				t.Errorf("scratchpad = %q, want empty when no local ScratchDir", req.Scratchpad)
			}
			_, _ = io.WriteString(out, "remote line 1\nremote line 2\n")
			return ExecResult{
				ExitCode:    7,
				Changed:     []contract.ChangedFile{{Path: "/repo/a.go", Created: true}},
				ChangedMore: 2,
			}, nil
		},
	}
	s, err := New(Config{
		Workspace: func(models.SessionID) (string, error) { return "microvm://tenant-1/repo", nil },
		Executor:  exec,
	})
	if err != nil {
		t.Fatalf("New with custom Executor and empty ScratchDir: %v", err)
	}
	var streamed strings.Builder
	r, err := callWith(t, s, toolCall{
		id:       contract.ToolBash,
		args:     contract.BashArgs{Command: "make test", Timeout: 45},
		progress: func(piece string) { streamed.WriteString(piece) },
	})
	if err != nil {
		t.Fatalf("bash call: %v", err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := textOf(r); got != "remote line 1\nremote line 2\n[exit code 7]" {
		t.Fatalf("text = %q", got)
	}
	if streamed.String() != "remote line 1\nremote line 2\n" {
		t.Fatalf("progress = %q", streamed.String())
	}
	if r.Metadata[contract.MetaExitCode] != "7" || r.Metadata[contract.MetaChangedMore] != "2" {
		t.Fatalf("metadata = %v", r.Metadata)
	}
	var changed []contract.ChangedFile
	if err := json.Unmarshal([]byte(r.Metadata[contract.MetaChanged]), &changed); err != nil || len(changed) != 1 || changed[0].Path != "/repo/a.go" {
		t.Fatalf("changed metadata = %q (%v)", r.Metadata[contract.MetaChanged], err)
	}
	// A foreground-only Executor rejects background=true cleanly.
	bgRes := call(t, s, contract.ToolBash, contract.BashArgs{Command: "serve", Background: true})
	wantStatus(t, bgRes, models.ToolResultStatusFailed)
	wantContains(t, bgRes, "not supported")
	if err := s.Sweep(nil, time.Hour); err != nil {
		t.Fatalf("Sweep with empty ScratchDir: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !exec.closed.Load() {
		t.Fatal("Close did not close custom Executor")
	}
}

// Custom Executor error, timeout, cancellation, and oversized output without
// OutputSpiller degrade cleanly with no local disk writes.
func TestCustomExecutorFailureModesAndNoSpill(t *testing.T) {
	t.Parallel()
	mode := ""
	exec := &fakeRemoteExecutor{
		run: func(ctx context.Context, _ ExecRequest, out io.Writer) (ExecResult, error) {
			switch mode {
			case "timeout":
				_, _ = io.WriteString(out, "partial before timeout\n")
				return ExecResult{TimedOut: true}, nil
			case "error":
				return ExecResult{}, errors.New("rpc unavailable")
			case "cancel":
				_, _ = io.WriteString(out, "before cancel\n")
				<-ctx.Done()
				return ExecResult{}, ctx.Err()
			case "huge":
				for i := range 2500 {
					_, _ = fmt.Fprintf(out, "line %d\n", i+1)
				}
				return ExecResult{}, nil
			default:
				return ExecResult{}, nil
			}
		},
	}
	s, err := New(Config{
		Workspace: func(models.SessionID) (string, error) { return "/workspace", nil },
		Executor:  exec,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	mode = "timeout"
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "slow", Timeout: 5})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "Timed out after 5 s.", "partial before timeout")

	mode = "error"
	r = call(t, s, contract.ToolBash, contract.BashArgs{Command: "dial"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "rpc unavailable")

	mode = "cancel"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = callWith(t, s, toolCall{ctx: ctx, id: contract.ToolBash, args: contract.BashArgs{Command: "wait"}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled err = %v, want context.Canceled", err)
	}

	mode = "huge"
	r = call(t, s, contract.ToolBash, contract.BashArgs{Command: "seq 2500"})
	wantStatus(t, r, models.ToolResultStatusOK)
	wantContains(t, r, "Output not kept, no scratchpad configured")
}

// OutputSpiller saves oversized output into the Executor's own filesystem using
// $GOTATO_SCRATCHPAD references, and BackgroundExecutor delegates lifecycle
// without host PIDs or kill -- -pid hints.
func TestCustomExecutorSpillAndBackground(t *testing.T) {
	t.Parallel()
	exec := &fakeSpillExecutor{}
	exec.run = func(_ context.Context, _ ExecRequest, out io.Writer) (ExecResult, error) {
		for i := range 2500 {
			_, _ = fmt.Fprintf(out, "row %d\n", i+1)
		}
		return ExecResult{}, nil
	}
	s, err := New(Config{
		Workspace: func(models.SessionID) (string, error) { return "/remote/ws", nil },
		Executor:  exec,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "seq 2500"})
	wantStatus(t, r, models.ToolResultStatusOK)
	note, saved := cutNote(t, textOf(r))
	if !strings.HasPrefix(saved, "$"+contract.ScratchpadEnv+"/output-") || !strings.HasSuffix(saved, ".log") {
		t.Fatalf("saved ref = %q (note: %q), want $%s/output-*.log", saved, note, contract.ScratchpadEnv)
	}
	fileName := strings.TrimPrefix(saved, "$"+contract.ScratchpadEnv+"/")
	if got := string(exec.spilled[fileName]); !strings.HasPrefix(got, "row 1\n") || !strings.HasSuffix(got, "row 2500\n") {
		t.Fatalf("spilled output wrong: len=%d", len(got))
	}

	bg := call(t, s, contract.ToolBash, contract.BashArgs{Command: "npm run dev", Background: true})
	wantStatus(t, bg, models.ToolResultStatusOK)
	if textOf(bg) != "Started background task remote-1. Output: $GOTATO_SCRATCHPAD/remote-1.log." {
		t.Fatalf("bg text = %q", textOf(bg))
	}
	if _, hasPID := bg.Metadata[contract.MetaPID]; hasPID {
		t.Fatalf("remote task unexpectedly set MetaPID: %v", bg.Metadata)
	}
	if s.Running() != 1 || len(s.Tasks()) != 1 {
		t.Fatalf("running=%d tasks=%v", s.Running(), s.Tasks())
	}
	if err := s.StopTask("remote-1"); err != nil {
		t.Fatalf("StopTask: %v", err)
	}
	if s.Running() != 0 {
		t.Fatalf("running after stop = %d", s.Running())
	}
	if err := s.Forget(testSession); err != nil {
		t.Fatalf("Forget: %v", err)
	}
	if len(exec.forgot) != 1 || exec.forgot[0] != testSession {
		t.Fatalf("forgot = %v, want [%s]", exec.forgot, testSession)
	}
}

// DisableShell omits bash from Tools(), requires no ScratchDir, drops bash
// hints from read and view errors, and disables host sips subprocess conversion.
func TestDisableShellMode(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	s, err := New(Config{
		Workspace:    func(models.SessionID) (string, error) { return ws, nil },
		DisableShell: true,
	})
	if err != nil {
		t.Fatalf("New with DisableShell and no ScratchDir: %v", err)
	}
	defer func() { _ = s.Close() }()

	tools := s.Tools()
	if len(tools) != 3 {
		t.Fatalf("got %d tools, want 3 (read, write, edit)", len(tools))
	}
	for _, tool := range tools {
		if tool.Spec().ID == contract.ToolBash {
			t.Fatal("DisableShell included bash in Tools()")
		}
	}

	// Missing file, directory, binary file, and overlong line contain no bash hints.
	if err := os.Mkdir(filepath.Join(ws, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "bin.dat"), []byte{0, 1, 2, 3}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "long.txt"), []byte(strings.Repeat("a", maxReadBytes+100)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "img.bmp"), append([]byte("BM\x00\x00"), make([]byte, 32)...), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, args := range []contract.ReadArgs{
		{Path: "missing.txt"},
		{Path: "sub"},
		{Path: "bin.dat"},
		{Path: "long.txt"},
	} {
		r := call(t, s, contract.ToolRead, args)
		if strings.Contains(strings.ToLower(textOf(r)), "bash") {
			t.Errorf("read %+v leaked bash hint: %q", args, textOf(r))
		}
	}

	viewTool := s.View(0, 0)
	if strings.Contains(viewTool.Spec().Description, "converts itself") {
		t.Errorf("DisableShell view description advertises host conversion: %q", viewTool.Spec().Description)
	}
	for _, path := range []string{"bin.dat", "img.bmp"} {
		raw, _ := json.Marshal(contract.ViewArgs{Path: path})
		r, err := viewTool.Execute(context.Background(), models.ToolUse{SessionID: testSession, CallID: "c", ToolID: contract.ToolView, Arguments: raw}, nil)
		if err != nil {
			t.Fatalf("view %s: %v", path, err)
		}
		wantStatus(t, r, models.ToolResultStatusFailed)
		if strings.Contains(strings.ToLower(textOf(r)), "bash") || strings.Contains(strings.ToLower(textOf(r)), "magick") {
			t.Errorf("view %s leaked shell hint: %q", path, textOf(r))
		}
	}
}

// Host file tools refuse opaque remote workspace identifiers instead of
// resolving relative paths against the Daemon's working directory, and
// DisableShell rejects a conflicting Executor.
func TestCustomExecutorRemoteWorkspaceRefusesHostFileTools(t *testing.T) {
	t.Parallel()
	_, err := New(Config{
		Workspace:    func(models.SessionID) (string, error) { return t.TempDir(), nil },
		Executor:     &fakeRemoteExecutor{},
		DisableShell: true,
	})
	if err == nil {
		t.Fatal("New accepted conflicting DisableShell + Executor")
	}

	s, err := New(Config{
		Workspace: func(models.SessionID) (string, error) { return "microvm://tenant-1/repo", nil },
		Executor:  &fakeRemoteExecutor{shares: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	for _, tc := range []toolCall{
		{id: contract.ToolRead, args: contract.ReadArgs{Path: "README.md"}},
		{id: contract.ToolWrite, args: contract.WriteArgs{Path: "out.txt", Content: "nope"}},
		{id: contract.ToolEdit, args: contract.EditArgs{Path: "out.txt", OldText: "a", NewText: "b"}},
	} {
		r, err := callWith(t, s, tc)
		if err != nil {
			t.Fatalf("%s error: %v", tc.id, err)
		}
		wantStatus(t, r, models.ToolResultStatusFailed)
		wantContains(t, r, "not an absolute local path")
	}
}

// Where the commands work on the files of another machine, the model gets bash
// alone, and a cut output is read on with bash, since read would look here.
func TestFilesOfAnotherMachineAreLeftToBash(t *testing.T) {
	t.Parallel()
	exec := &fakeSpillExecutor{}
	exec.run = func(_ context.Context, _ ExecRequest, out io.Writer) (ExecResult, error) {
		for i := range 2500 {
			_, _ = fmt.Fprintf(out, "row %d\n", i+1)
		}
		return ExecResult{}, nil
	}
	s, err := New(Config{
		Workspace: func(models.SessionID) (string, error) { return "/remote/ws", nil },
		Executor:  exec,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	if tools := s.Tools(); len(tools) != 1 || tools[0].Spec().ID != contract.ToolBash {
		t.Errorf("the tools are %d, want bash alone", len(tools))
	}
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "seq 2500"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if note, _ := cutNote(t, textOf(r)); !strings.Contains(note, "with bash, for example: sed -n") {
		t.Errorf("the note does not name bash: %q", note)
	}
	kept, err := s.Keep(t.Context(), testSession, "page", ".md", []byte("words"))
	if on := kept.ReadOn(7); err != nil || on != "Read on with bash, for example: tail -n +7 "+kept.Ref {
		t.Errorf("a kept file is read on with %q, %v", on, err)
	}
	r = view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "/remote/ws/photo.png"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "on another machine")
}
