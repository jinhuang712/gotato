// Package local assembles the harness's services into the one a desk runs:
// the Shared Sandbox, the Service Registry and the protocol tools behind one
// Harness, all in one process. The Daemon and the headless command start
// here, so both run the same Agent with the same tools.
package local

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/accounts"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/protocol"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/sandbox"
)

// tasksDir is the directory under the data directory where a background
// task writes its output.
const tasksDir = "tasks"

// Config is what a local harness is built from.
type Config struct {
	// DataDir holds the Sessions and the output of background tasks. Empty
	// keeps the Sessions in memory and the output in a temporary directory.
	DataDir string
	// GlobalDir is the person's configuration directory: the Global layer of
	// rules and skills, and the key file and models file.
	GlobalDir string
	// Version is the Daemon's version.
	Version string
	// Socket is the Daemon's socket, reported in its Status.
	Socket string
	// NewModel builds the model of a model ID and an effort. Nil builds it
	// on its provider.
	NewModel func(model, effort string) (models.Model, error)
}

// Local is a Harness with the services it was assembled from.
type Local struct {
	*harness.Harness
	sandbox *sandbox.Sandbox
}

// New assembles the harness's services.
func New(cfg Config) (*Local, error) {
	tasks, err := taskDir(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	l := &Local{}
	// The tools ask the Harness for a Session's workspace on every call, and
	// the Harness is built after them.
	l.sandbox, err = sandbox.New(sandbox.Config{
		TaskDir:   tasks,
		Workspace: func(session models.SessionID) (string, error) { return l.Workspace(session) },
	})
	if err != nil {
		return nil, fmt.Errorf("local: start the sandbox: %w", err)
	}
	reg := registry.New(registry.Config{GlobalDir: cfg.GlobalDir})
	// update_session asks the Harness, built after it, who gave a Session's title.
	byPerson := func(session models.SessionID) bool { return l.TitleByPerson(session) }
	tools := append(l.sandbox.Tools(), protocol.UpdateSession(byPerson), protocol.LoadSkill(reg.Held))
	l.Harness, err = harness.New(harness.Config{
		DataDir: cfg.DataDir, GlobalDir: cfg.GlobalDir, Version: cfg.Version, Socket: cfg.Socket,
		Models:   accounts.New(accounts.Config{Dir: cfg.GlobalDir, CatalogDir: cfg.DataDir}),
		NewModel: cfg.NewModel,
		Tools:    tools, ContextBuilder: reg.ContextBuilder(),
		Pin:      pinWith(reg),
		Describe: describeWith(reg),
		Tasks:    taskSource{l.sandbox},
	})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("local: start the harness: %w", err), l.sandbox.Close())
	}
	return l, nil
}

// Close closes the Harness and stops every background task.
func (l *Local) Close(ctx context.Context) error {
	return errors.Join(l.Harness.Close(ctx), l.sandbox.Close())
}

// taskDir is where background tasks write: under the data directory, or in
// a temporary directory when there is none.
func taskDir(dataDir string) (string, error) {
	if dataDir != "" {
		return filepath.Join(dataDir, tasksDir), nil
	}
	dir, err := os.MkdirTemp("", "gotato-tasks-")
	if err != nil {
		return "", fmt.Errorf("local: make a directory for background tasks: %w", err)
	}
	return dir, nil
}

// pinWith pins a workspace's snapshot for a Run.
func pinWith(reg *registry.Registry) func(models.SessionID, string) (func(), error) {
	return func(session models.SessionID, workspace string) (func(), error) {
		_, release, err := reg.Pin(session, workspace)
		return release, err
	}
}

// describeWith lists the rules and skills a new Run in a workspace would
// carry.
func describeWith(reg *registry.Registry) func(string) ([]contract.RuleInfo, []contract.SkillInfo, []string) {
	return func(workspace string) ([]contract.RuleInfo, []contract.SkillInfo, []string) {
		if workspace == "" {
			return nil, nil, nil
		}
		snap, err := reg.Current(workspace)
		if err != nil {
			return nil, nil, []string{err.Error()}
		}
		rules := make([]contract.RuleInfo, len(snap.Rules))
		for i, r := range snap.Rules {
			rules[i] = contract.RuleInfo{Layer: string(r.Layer), Path: r.Path, Bytes: int(r.Bytes)}
		}
		skills := make([]contract.SkillInfo, len(snap.Skills))
		for i, s := range snap.Skills {
			skills[i] = contract.SkillInfo{Name: s.Name, Description: s.Description, Layer: string(s.Layer), Path: s.Path, Bytes: int(s.Bytes)}
		}
		return rules, skills, snap.Problems
	}
}

// taskSource shows the sandbox's background tasks in the Daemon's wire form.
type taskSource struct{ *sandbox.Sandbox }

// Tasks lists every task, newest first.
func (t taskSource) Tasks() []contract.TaskInfo {
	tasks := t.Sandbox.Tasks()
	out := make([]contract.TaskInfo, len(tasks))
	for i, task := range tasks {
		out[i] = contract.TaskInfo{
			ID: task.ID, Session: string(task.Session), Command: task.Command, PID: task.PID, Log: task.Log,
			StartedAt: task.StartedAt, EndedAt: task.EndedAt, Running: task.Running, ExitCode: task.ExitCode,
		}
	}
	return out
}
