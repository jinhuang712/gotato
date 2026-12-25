// Package task reads the tasks of an evaluation. A task is a folder named for
// its ID that holds task.json (what to ask and what to count), files/ (the
// workspace the Agent starts in, copied fresh for each trial) and check.sh
// (run in the trial's workspace after the trial; exit 0 is a pass). check.sh
// stays in the task folder and is never copied into the workspace, so the
// Agent cannot read it.
package task

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/eval/trace"
)

// The parts of a task folder.
const (
	specFile  = "task.json"
	filesDir  = "files"
	checkFile = "check.sh"
	mcpFile   = "mcp.json"
)

// Task is one task: what task.json states, and the folder it was read from.
type Task struct {
	ID string `json:"id"`
	// Purpose says in one line what the task is for.
	Purpose string `json:"purpose"`
	// Suites are the tags a run picks tasks by, such as "smoke".
	Suites []string `json:"suites"`
	// LimitSeconds is the time an agent may take before its trial is stopped,
	// without what the provider has it wait.
	LimitSeconds int `json:"limit_seconds"`
	// Prompts are sent in order to one conversation.
	Prompts []string `json:"prompts"`
	// Counts are what to count in each trial's tool calls.
	Counts []Count `json:"counts,omitempty"`
	// SoftCeilingTokens is the size past which the trial's conversation
	// compacts when a Run ends, for a task that reads what a compaction
	// keeps. 0 keeps the agent's own.
	SoftCeilingTokens int `json:"soft_ceiling_tokens,omitempty"`

	dir       string
	mcpConfig []byte
}

// Count names a number taken from a trial: the tool calls that match it.
type Count struct {
	Name string `json:"name"`
	// Tool is the tool a call must be of. Empty matches every tool.
	Tool string `json:"tool,omitempty"`
	// Args is a regular expression the call's raw JSON arguments must
	// match. Empty matches every call.
	Args string `json:"args,omitempty"`
	// Status is how a call must have ended, trace.StatusRefused for one that
	// never ran among them. Empty matches every status.
	Status trace.CallStatus `json:"status,omitempty"`

	pattern *regexp.Regexp
}

// Matches reports whether call is one that c counts.
func (c Count) Matches(call trace.Call) bool {
	return (c.Tool == "" || c.Tool == call.Tool) &&
		(c.pattern == nil || c.pattern.MatchString(call.Arguments)) &&
		(c.Status == "" || call.Ended(c.Status))
}

// Load reads the task in dir and checks it: task.json holds only fields of a
// Task, its ID is the folder's name, it holds a prompt, a positive limit,
// files/ and check.sh, and its soft ceiling, counts and optional MCP
// configuration are ones a trial can use.
func Load(dir string) (Task, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Task{}, fmt.Errorf("task: %w", err)
	}
	t, err := read(dir)
	if err != nil {
		return Task{}, fmt.Errorf("task %s: %w", dir, err)
	}
	return t, nil
}

// read reads the task in dir, an absolute path.
func read(dir string) (Task, error) {
	raw, err := os.ReadFile(filepath.Join(dir, specFile))
	if err != nil {
		return Task{}, err
	}
	t := Task{dir: dir}
	fields := json.NewDecoder(bytes.NewReader(raw))
	// A field misspelled is a reading or a limit the task does not have.
	fields.DisallowUnknownFields()
	if err := fields.Decode(&t); err != nil {
		return Task{}, fmt.Errorf("%s: %w", specFile, err)
	}
	if err := t.validate(); err != nil {
		return Task{}, err
	}
	if err := compileCounts(t.Counts); err != nil {
		return Task{}, err
	}
	t.mcpConfig, err = loadMCPConfig(dir)
	return t, err
}

// validate checks what task.json states and the parts of the folder.
func (t Task) validate() error {
	switch {
	case t.ID == "" || t.ID != filepath.Base(t.dir):
		return fmt.Errorf("the id %q is not the folder's name", t.ID)
	case len(t.Prompts) == 0:
		return errors.New("no prompt")
	case t.LimitSeconds <= 0:
		return errors.New("limit_seconds must be positive")
	case t.SoftCeilingTokens < 0:
		return errors.New("soft_ceiling_tokens must not be negative")
	}
	for i, p := range t.Prompts {
		if strings.TrimSpace(p) == "" {
			return fmt.Errorf("prompt %d is empty", i+1)
		}
	}
	if _, err := os.ReadDir(t.Files()); err != nil {
		return err
	}
	_, err := os.Stat(t.Check())
	return err
}

// taskDirMark is what mcp.json writes where its server needs the path of the
// task's folder.
const taskDirMark = "{{TASK_DIR}}"

// loadMCPConfig reads the optional mcp.json of the task in dir, an absolute
// path, which takes the place of taskDirMark.
func loadMCPConfig(dir string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(dir, mcpFile))
	// [CONTRACT] tasks may omit their MCP configuration.
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	quoted, _ := json.Marshal(dir)
	raw = bytes.ReplaceAll(raw, []byte(taskDirMark), quoted[1:len(quoted)-1])
	var config map[string]json.RawMessage
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, fmt.Errorf("%s: %w", mcpFile, err)
	}
	var servers map[string]json.RawMessage
	// [CONTRACT] the harness expects an object of server definitions.
	if err := json.Unmarshal(config["mcpServers"], &servers); err != nil || servers == nil {
		return nil, fmt.Errorf("%s: mcpServers must be an object", mcpFile)
	}
	return raw, nil
}

// compileCounts compiles each count, and refuses a repeated name.
func compileCounts(counts []Count) error {
	seen := map[string]bool{}
	for i, c := range counts {
		if c.Name == "" || seen[c.Name] {
			return fmt.Errorf("count %d: a count needs a name of its own", i+1)
		}
		seen[c.Name] = true
		compiled, err := c.compiled()
		if err != nil {
			return fmt.Errorf("count %s: %w", c.Name, err)
		}
		counts[i] = compiled
	}
	return nil
}

// compiled is c with its pattern. It refuses a status no call ends with, which
// would count nothing for ever.
func (c Count) compiled() (Count, error) {
	if c.Status != "" && !c.Status.Known() {
		return c, fmt.Errorf("no call has the status %q", c.Status)
	}
	if c.Args == "" {
		return c, nil
	}
	pattern, err := regexp.Compile(c.Args)
	c.pattern = pattern
	return c, err
}

// MCPConfig returns the expanded mcp.json bytes for a task that supplies one, or nil.
func (t Task) MCPConfig() []byte { return bytes.Clone(t.mcpConfig) }

// Dir is the task's folder.
func (t Task) Dir() string { return t.dir }

// Files is the folder copied into each trial's workspace.
func (t Task) Files() string { return filepath.Join(t.dir, filesDir) }

// Check is the script that says whether a trial passed.
func (t Task) Check() string { return filepath.Join(t.dir, checkFile) }

// Limit is the time a trial may take.
func (t Task) Limit() time.Duration { return time.Duration(t.LimitSeconds) * time.Second }

// InSuite reports whether the task is tagged with suite.
func (t Task) InSuite(suite string) bool { return slices.Contains(t.Suites, suite) }

// LoadAll reads every task under the given folders: each subfolder that
// holds task.json. It returns them ordered by ID, and refuses an ID found
// twice.
func LoadAll(dirs ...string) ([]Task, error) {
	var tasks []Task
	seen := map[string]string{}
	for _, dir := range dirs {
		found, err := loadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, t := range found {
			if other, ok := seen[t.ID]; ok {
				return nil, fmt.Errorf("task: %s is in both %s and %s", t.ID, other, t.dir)
			}
			seen[t.ID] = t.dir
			tasks = append(tasks, t)
		}
	}
	slices.SortFunc(tasks, func(a, b Task) int { return cmp.Compare(a.ID, b.ID) })
	return tasks, nil
}

// loadDir reads the tasks directly under dir.
func loadDir(dir string) ([]Task, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("task: %w", err)
	}
	var tasks []Task
	for _, e := range entries {
		sub := filepath.Join(dir, e.Name())
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(sub, specFile)); err != nil {
			continue
		}
		t, err := Load(sub)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, nil
}
