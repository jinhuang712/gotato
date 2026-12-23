// Package sandbox holds the environment tools of the harness: read, write,
// edit and bash, and view for a model that takes images. One Sandbox serves every
// Session of the Daemon at once. It asks for a Session's workspace on every call
// and keeps, for a Session, only its Scratchpad and the background tasks that
// bash starts.
//
// No tool asks for approval. A call that cannot do what was asked goes back
// to the model as a failed result that says what to do next, and only a
// canceled context ends a call with a Go error.
package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
	"github.com/jinhuang712/gotato/models"
)

// The limits a result is held to.
const (
	// maxReadBytes is the most file text a read returns. With its closing note
	// a result stays within the default page of a ReadBack (32 KiB), past which
	// the runtime would move it out of the Context and keep only its start.
	maxReadBytes = 30 * 1024
	// maxOutputBytes is the most of a command's output a result holds. It is
	// half the default page of a ReadBack, past which the runtime would move
	// the result out of the Context and keep only its start.
	maxOutputBytes = 16 * 1024
	// maxResultLines is the most lines a read or a command returns.
	maxResultLines = 2000
	// dirMode is the mode of a directory a write creates.
	dirMode = 0o755
	// scratchMode is the mode of a Session's Scratchpad: what a command
	// printed is the person's alone.
	scratchMode = 0o700
)

// Config of a Sandbox.
type Config struct {
	// Workspace returns the directory a Session's tools work in: a folder, or
	// the directory of a named Workspace, whose bound folders are Folders. It
	// is asked on every call.
	Workspace func(session models.SessionID) (string, error)
	// ScratchDir holds the Scratchpad of each Session, a folder named for the
	// Session: the log of a background task, the whole of a cut output, and the
	// files the Agent keeps there. Required for the default local shell; may be
	// empty when Executor is set or DisableShell is true.
	ScratchDir string
	// DefaultWorkspace is the durable Gotato-owned directory used when a
	// Session is unbound (Workspace returns ""). Unlike ScratchDir, it persists
	// across idle Set Aside and Daemon restarts.
	DefaultWorkspace string
	// Folders returns the folders, besides the workspace, whose changes a
	// command names: the folders a named Workspace binds. It is asked at each
	// command. Nil means none.
	Folders func(workspace string) []string
	// Executor runs shell commands for the bash tool. When nil, Sandbox runs
	// commands through the local host shell unless DisableShell is true.
	// An Executor may also implement BackgroundExecutor, TaskOutputReader,
	// OutputSpiller, and io.Closer.
	Executor Executor
	// DisableShell omits the bash tool from Tools(), disables host subprocess
	// conversion in view, and removes bash-specific hints from tool errors.
	DisableShell bool
	// CommandDir is a folder a command finds programs in after those of its
	// PATH, so a program the person has of the same name comes first. Empty
	// adds none.
	CommandDir string
}

// Sandbox serves the environment tools to every Session of a Daemon.
type Sandbox struct {
	cfg Config
	// backend runs the commands: Config.Executor, the shell of this machine, or
	// nothing.
	backend backend
	specs   [4]models.ToolSpec
	// viewSpec is the spec of view, which Tools does not return.
	viewSpec models.ToolSpec
	// system is the operating system the tools run on, as runtime.GOOS
	// names it.
	system string
	// now returns the current time for Scratchpad age checks.
	now func() time.Time
	// starts lets background tasks start until Close.
	starts startGate
	// scratch guards the Scratchpad folders.
	scratch scratchBook
}

// backend is an Executor with the optional interfaces it implements, each nil
// when it does not. The backend of a Sandbox without a shell is the zero one.
type backend struct {
	Executor

	background BackgroundExecutor
	output     TaskOutputReader
	spiller    OutputSpiller
	closer     io.Closer
}

// backendOf returns the backend that cfg asks for.
func backendOf(cfg Config) backend {
	exec := cfg.Executor
	switch {
	case cfg.DisableShell:
		return backend{}
	case exec == nil:
		exec = newLocalShell(cfg)
	}
	b := backend{Executor: exec}
	b.background, _ = exec.(BackgroundExecutor)
	b.output, _ = exec.(TaskOutputReader)
	b.spiller, _ = exec.(OutputSpiller)
	b.closer, _ = exec.(io.Closer)
	return b
}

// New returns a Sandbox for cfg. It creates cfg.ScratchDir when configured and
// missing.
func New(cfg Config) (*Sandbox, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	scratchDir, err := prepareScratchDir(cfg.ScratchDir)
	if err != nil {
		return nil, err
	}
	cfg.ScratchDir = scratchDir
	if cfg.DefaultWorkspace = strings.TrimSpace(cfg.DefaultWorkspace); cfg.DefaultWorkspace != "" {
		if cfg.DefaultWorkspace, err = filepath.Abs(cfg.DefaultWorkspace); err != nil {
			return nil, fmt.Errorf("sandbox: resolve the default workspace: %w", err)
		}
	}
	s := &Sandbox{cfg: cfg, backend: backendOf(cfg), system: runtime.GOOS, now: time.Now}
	if err := s.buildSpecs(); err != nil {
		return nil, err
	}
	return s, nil
}

// Close starts no more background tasks, stops those that run, and waits for
// them and for the commands of canceled calls to end.
func (s *Sandbox) Close() error {
	s.starts.close()
	if s.backend.closer == nil {
		return nil
	}
	return s.backend.closer.Close()
}

func validateConfig(cfg Config) error {
	if cfg.Workspace == nil {
		return errors.New("sandbox: Config.Workspace is nil")
	}
	if cfg.DisableShell && cfg.Executor != nil {
		return errors.New("sandbox: Config.Executor cannot be set when DisableShell is true")
	}
	if cfg.ScratchDir == "" && cfg.Executor == nil && !cfg.DisableShell {
		return errors.New("sandbox: Config.ScratchDir is empty")
	}
	return nil
}

func prepareScratchDir(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("sandbox: resolve the scratch directory: %w", err)
	}
	if err := os.MkdirAll(abs, scratchMode); err != nil {
		return "", fmt.Errorf("sandbox: create the scratch directory: %w", err)
	}
	return abs, nil
}

// hasShell reports whether the model has bash.
func (s *Sandbox) hasShell() bool { return s.backend.Executor != nil }

// sharesFiles reports whether the Session's files are on this machine.
func (s *Sandbox) sharesFiles() bool { return !s.hasShell() || s.backend.SharesFiles() }

// withShell is text, and what the model can do with bash when it has it.
func (s *Sandbox) withShell(text, hint string) string {
	if !s.hasShell() {
		return text
	}
	return text + hint
}

// Tools returns read, write, edit and bash, in this order: without bash when
// the Sandbox has no shell, and bash alone when its commands work on the files
// of another machine.
func (s *Sandbox) Tools() []models.Tool {
	switch {
	case !s.hasShell():
		return []models.Tool{readTool{s}, writeTool{s}, editTool{s}}
	case !s.sharesFiles():
		return []models.Tool{bashTool{s}}
	}
	return []models.Tool{readTool{s}, writeTool{s}, editTool{s}, bashTool{s}}
}

// The descriptions the model reads.
const (
	readDescription  = "Reads text by line, up to 2,000 lines or 30 KiB. If the requested range continues, use the next offset and limit shown."
	writeDescription = "Creates a file, or replaces its whole content, creating missing directories; with append, " +
		"adds content at the end of the file instead. To change part of a file, use edit."
	editDescription = "Replaces one exact piece of text in a file: old_text must match the file exactly and be " +
		"found once, or set replace_all to replace every place it is found. For several changes, make several calls."
	bashDescription = "Runs a shell command in the workspace. Timeout is 120 seconds by default, at most 3,600. Use background for long-running commands. " +
		"Output over 16 KiB or 2,000 lines shows the start and end. Search the saved log for details instead of rerunning the command. " +
		"$" + contract.ScratchpadEnv + " is your Scratchpad."
)

// buildSpecs derives the specs from the contract's argument structs.
func (s *Sandbox) buildSpecs() error {
	var err error
	specs := [4]func() (models.ToolSpec, error){
		func() (models.ToolSpec, error) {
			return specFor[contract.ReadArgs](contract.ToolRead, readDescription, models.ToolEffectRead, false)
		},
		func() (models.ToolSpec, error) {
			return specFor[contract.WriteArgs](contract.ToolWrite, writeDescription, models.ToolEffectWriteLocal, true)
		},
		func() (models.ToolSpec, error) {
			return specFor[contract.EditArgs](contract.ToolEdit, editDescription, models.ToolEffectWriteLocal, true)
		},
		func() (models.ToolSpec, error) {
			return specFor[contract.BashArgs](contract.ToolBash, bashDescription, models.ToolEffectDestructive, true)
		},
	}
	for i, build := range specs {
		if s.specs[i], err = build(); err != nil {
			return err
		}
	}
	// The description is the model's own, since it states the model's limit: viewTool.Spec writes it.
	s.viewSpec, err = specFor[contract.ViewArgs](contract.ToolView, "", models.ToolEffectRead, false)
	return err
}

// specFor builds a ToolSpec whose InputSchema the runtime derives from In.
func specFor[In any](id, description string, effect models.ToolEffect, sequential bool) (models.ToolSpec, error) {
	derived, err := models.NewFuncTool(id, description, func(context.Context, In) (string, error) { return "", nil })
	if err != nil {
		return models.ToolSpec{}, fmt.Errorf("sandbox: derive the schema of %s: %w", id, err)
	}
	spec := derived.Spec()
	spec.Effect = effect
	spec.Sequential = sequential
	return spec, nil
}

// scratchpad returns the folder of session under the scratch directory. It
// does not create it: the first command, background task or write that uses
// it does.
func (s *Sandbox) scratchpad(session models.SessionID) (string, error) {
	if s.cfg.ScratchDir == "" {
		return "", errors.New("sandbox: no scratch directory configured")
	}
	name := string(session)
	// [SECURITY] a Session ID that is not one path element would name a folder outside the scratch directory.
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("sandbox: the Session ID %q does not name a folder", name)
	}
	return filepath.Join(s.cfg.ScratchDir, fsname.Encode(name)), nil
}

// MakeScratchpad returns the Scratchpad of session, and creates the folder
// when it is missing.
func (s *Sandbox) MakeScratchpad(session models.SessionID) (string, error) {
	dir, err := s.scratchpad(session)
	if err != nil {
		return "", err
	}
	return dir, s.scratch.create(dir)
}

// Forget stops the background tasks of session, waits for them, and removes
// its Scratchpad. A Session with neither is left as it is.
func (s *Sandbox) Forget(session models.SessionID) error {
	if s.backend.background != nil {
		if err := s.backend.background.ForgetSession(session); err != nil {
			// [DATA-LOSS] a task that could not be stopped still writes to the Scratchpad.
			return err
		}
	}
	if s.cfg.ScratchDir == "" {
		return nil
	}
	dir, err := s.scratchpad(session)
	if err != nil {
		return err
	}
	if err := s.scratch.remove(dir); err != nil {
		return fmt.Errorf("sandbox: remove the Scratchpad of Session %s: %w", session, err)
	}
	return nil
}

// workspace returns the workspace of session: an absolute folder of this
// machine, or what Config.Workspace names when the files are elsewhere.
func (s *Sandbox) workspace(session models.SessionID) (string, error) {
	ws, err := s.cfg.Workspace(session)
	if err != nil {
		return "", fmt.Errorf("no workspace for Session %s: %w", session, err)
	}
	if ws == "" {
		return s.defaultWorkspace(session)
	}
	if !s.sharesFiles() {
		return ws, nil
	}
	// [SECURITY] a name that is no path would be a folder of the Daemon's own working directory.
	if !filepath.IsAbs(ws) {
		return "", fmt.Errorf("workspace %q is not an absolute local path", ws)
	}
	return filepath.Clean(ws), nil
}

// defaultWorkspace returns the folder an unbound Session works in, which the
// first use creates.
func (s *Sandbox) defaultWorkspace(session models.SessionID) (string, error) {
	dir := s.cfg.DefaultWorkspace
	if dir == "" {
		return "", fmt.Errorf("no workspace for Session %s", session)
	}
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return "", fmt.Errorf("create default workspace %s: %w", dir, err)
	}
	return dir, nil
}

// prepare decodes the arguments of use into args and returns the workspace of
// its Session, or why the call cannot run.
func (s *Sandbox) prepare(use models.ToolUse, args any) (ws string, failure string) {
	// [FAILURE-CLASS] arguments the runtime let through but that do not decode go back to the model.
	if err := json.Unmarshal(use.Arguments, args); err != nil {
		return "", "The arguments are not valid: " + err.Error() + "."
	}
	ws, err := s.workspace(use.SessionID)
	if err != nil {
		return "", "Cannot use the workspace: " + err.Error() + "."
	}
	return ws, ""
}

// expand replaces the Scratchpad's variable at the start of path, written
// $GOTATO_SCRATCHPAD or ${GOTATO_SCRATCHPAD}, with the Scratchpad of session.
// A file tool runs no shell, so without it the name would be a folder of the
// workspace.
func (s *Sandbox) expand(session models.SessionID, path string) string {
	for _, name := range []string{"$" + contract.ScratchpadEnv, "${" + contract.ScratchpadEnv + "}"} {
		rest, found := strings.CutPrefix(path, name)
		if !found || (rest != "" && rest[0] != '/' && rest[0] != filepath.Separator) {
			continue
		}
		if scratch, err := s.scratchpad(session); err == nil {
			return scratch + rest
		}
	}
	return path
}

// resolvePath returns path as an absolute cleaned path, as every file tool
// reads it: the Scratchpad's variable expanded, and a relative path taken
// against ws.
func (s *Sandbox) resolvePath(session models.SessionID, ws, path string) string {
	path = s.expand(session, path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(ws, path)
	}
	return filepath.Clean(path)
}

// okResult is an ok result with text and meta.
func okResult(text string, meta map[string]string) models.ToolResult {
	return textResult(models.ToolResultStatusOK, text, meta)
}

// failedResult is a failed result with text and meta.
func failedResult(text string, meta map[string]string) models.ToolResult {
	return textResult(models.ToolResultStatusFailed, text, meta)
}

func textResult(status models.ToolResultStatus, text string, meta map[string]string) models.ToolResult {
	return models.ToolResult{
		Status:   status,
		Content:  []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
		Metadata: meta,
	}
}
