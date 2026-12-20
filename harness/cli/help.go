package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
)

type operation struct {
	Path    string `json:"path"`
	Usage   string `json:"usage"`
	Summary string `json:"summary"`
}

var commonCommands = []operation{
	{"run", "run [flags] [PROMPT...]", "Run a prompt, stdin or a batch. Use --format json for a final result or --json for events."},
	{"status", "status", "Report the local Daemon's status, starting it if needed."},
	{"version", "version", "Print build metadata without starting a Daemon."},
	{"workspace list", "workspace list", "List named workspaces, folders, rules and configuration problems."},
	{"workspace create", "workspace create NAME [DIR...]", "Create a named workspace with these folders."},
	{"workspace rename", "workspace rename ID NAME", "Rename a workspace without changing its location."},
	{"task list", "task list", "List background tasks."},
	{"task stop", "task stop ID", "Stop a background task."},
	{"config models list", "config models list [PROVIDER]", "List offered models or a provider's full catalog."},
	{"config models default", "config models default [MODEL]", "Read or set the default provider/model."},
	{"config models show", "config models show MODEL", "Offer a model in the picker."},
	{"config models hide", "config models hide MODEL", "Hide a model in the picker."},
	{"config models soft-ceiling", "config models soft-ceiling [--suggest | MODEL TOKENS]", "List, suggest or set compaction thresholds. 0 restores the default and -1 disables it."},
	{"config providers list", "config providers list", "List provider connections."},
	{"config providers add", "config providers add [PROVIDER]", "Connect a catalog entry or read a custom provider as JSON on stdin."},
	{"config providers key", "config providers key set|remove PROVIDER", "Set a key from stdin or remove it."},
	{"config providers sign-in", "config providers sign-in PROVIDER", "Print a browser URL and wait for the outcome as a second JSON line."},
	{"config providers sign-in-status", "config providers sign-in-status PROVIDER", "Check browser sign-in status."},
	{"config mcp list", "config mcp list", "List MCP servers and tools."},
	{"config mcp put", "config mcp put", "Read one complete server definition as JSON on stdin to add or replace it."},
	{"config mcp remove", "config mcp remove SERVER", "Remove a server definition."},
	{"config mcp on", "config mcp on SERVER", "Enable a server."},
	{"config mcp off", "config mcp off SERVER", "Disable a server without removing it."},
	{"config mcp check", "config mcp check SERVER", "Check the connection. A failed connection exits 1."},
	{"config mcp tool", "config mcp tool on|off SERVER TOOL", "Enable or disable one tool."},
}

var preferenceCommands = []operation{
	{"config list", "config list", "List all window preferences."},
	{"config get", "config get KEY", "Read a preference, keymap or cards."},
	{"config set", "config set KEY VALUE [KEY VALUE...]", "Save a group of preferences together, effective at next launch."},
	{"config reset", "config reset KEY [KEY...]", "Restore named defaults, including keymap and cards."},
}

func (cmd Command) operations() []operation {
	ops := slices.Concat(commonCommands, sessionCommands)
	if cmd.Preferences != nil {
		ops = append(ops, preferenceCommands...)
	}
	if cmd.OpenDesktop != nil {
		ops = append(ops, operation{"session open", "session open ID", "Show the selected session in Desktop without submitting another prompt."})
	}
	return ops
}

func isPreference(name string) bool {
	return slices.ContainsFunc(preferenceCommands, func(op operation) bool { return op.Path == "config "+name })
}

func (cmd Command) known(args []string) bool {
	for _, op := range cmd.operations() {
		path := strings.Fields(op.Path)
		if len(args) >= len(path) && slices.Equal(args[:len(path)], path) {
			return true
		}
	}
	return false
}

func isHelp(s string) bool { return s == "-h" || s == "--help" || s == "help" }

func (cmd Command) helpRequest(args []string) (string, string, bool) {
	format := "text"
	if len(args) > 0 && args[len(args)-1] == "--json" {
		format = "json"
		args = args[:len(args)-1]
	}
	if len(args) == 0 {
		return "", format, true
	}
	if isHelp(args[0]) {
		return strings.Join(args[1:], " "), format, true
	}
	last := len(args) - 1
	if args[last] == "--help" || args[last] == "-h" {
		if cmd.isTopic(args[:last]) {
			return strings.Join(args[:last], " "), format, true
		}
	}
	return strings.Join(args, " "), format, isGroup(args)
}

func isGroup(args []string) bool {
	if len(args) == 1 {
		return slices.Contains([]string{"session", "config", "workspace", "task"}, args[0])
	}
	return len(args) == 2 && args[0] == "config" && slices.Contains([]string{"models", "mcp", "providers"}, args[1])
}

func (cmd Command) isTopic(args []string) bool {
	if isGroup(args) {
		return true
	}
	topic := strings.Join(args, " ")
	return slices.ContainsFunc(cmd.operations(), func(op operation) bool { return op.Path == topic })
}

type manual struct {
	Name        string         `json:"name"`
	Topic       string         `json:"topic,omitempty"`
	Commands    []operation    `json:"commands"`
	Flags       []switchHelp   `json:"run_flags,omitempty"`
	Preferences string         `json:"window_settings,omitempty"`
	Examples    []string       `json:"examples"`
	ExitCodes   map[int]string `json:"exit_codes"`
	Diagnostics string         `json:"diagnostics"`
}

type switchHelp struct {
	Name        string `json:"name"`
	Short       string `json:"short,omitempty"`
	Value       string `json:"value,omitempty"`
	Description string `json:"description"`
}

func (cmd Command) manual(topic string) manual {
	m := manual{Name: "gotato", Topic: topic, ExitCodes: map[int]string{
		0: "success", 1: "failure", exitUsage: "invalid arguments", exitTimeout: "timeout", exitInterrupted: "interrupted",
	}, Diagnostics: "Place --json-errors before the command for a JSON error on stderr."}
	for _, op := range cmd.operations() {
		if topic == "" || op.Path == topic || strings.HasPrefix(op.Path, topic+" ") {
			m.Commands = append(m.Commands, op)
		}
	}
	cmd.examples(&m)
	return m
}

func (cmd Command) examples(m *manual) {
	topic := m.Topic
	if topic == "" || topic == "run" {
		m.Flags = cmd.runFlags()
		m.Examples = append(m.Examples, "gotato run -C . --format json 'Review this folder'", "gotato run --dry-run -f README.md 'Check the examples'")
		if cmd.OpenDesktop != nil {
			m.Examples = append(m.Examples, "gotato run --desktop -c 'Continue the review'")
		}
	}
	if topic == "" || strings.HasPrefix(topic, "session") {
		m.Examples = append(m.Examples, "gotato session list --limit 5", "gotato session message ID --kind steer 'Focus on tests'")
	}
	if topic == "" || strings.HasPrefix(topic, "config") {
		m.Preferences = cmd.PreferenceHelp
		m.Examples = append(m.Examples, `echo '{"name":"docs","url":"https://example.test/mcp"}' | gotato config mcp put`, "gotato config providers key set anthropic < key.txt")
	}
}

func (cmd Command) runFlags() []switchHelp {
	var flags []switchHelp
	var o options
	o.flags().VisitAll(func(f *flag.Flag) {
		if len(f.Name) == 1 || f.Name == "desktop" && cmd.OpenDesktop == nil {
			return
		}
		item := switchHelp{Name: "--" + f.Name, Description: f.Usage}
		if short := runAliases[f.Name]; short != "" {
			item.Short = "-" + short
		}
		if _, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok {
			item.Value = "string"
		}
		flags = append(flags, item)
	})
	return flags
}

func (cmd Command) help(topic string, format string, out io.Writer) error {
	m := cmd.manual(topic)
	if len(m.Commands) == 0 {
		return fmt.Errorf("%w: unknown help topic %q", ErrUsage, topic)
	}
	if format == "json" {
		return json.NewEncoder(out).Encode(m)
	}
	if topic == "" {
		fmt.Fprintln(out, rootHelp)
		return nil
	}
	if topic == "run" {
		m.printFlags(out)
	} else {
		for _, op := range m.Commands {
			fmt.Fprintf(out, "  gotato %-43s %s\n", op.Usage, op.Summary)
		}
	}
	if m.Preferences != "" && (topic == "config" || topic == "config set") {
		fmt.Fprintln(out, m.Preferences)
	}
	for _, example := range m.Examples {
		fmt.Fprintln(out, " ", example)
	}
	return nil
}

func (m manual) printFlags(out io.Writer) {
	fmt.Fprintln(out, runUsage)
	fmt.Fprintln(out, "Pass flags before prompt words. With no words or a single -, read stdin.")
	for _, f := range m.Flags {
		label := f.Name
		if f.Short != "" {
			label = f.Short + ", " + f.Name
		}
		fmt.Fprintf(out, "  %-27s %s\n", label, f.Description)
	}
}

const rootHelp = `usage: gotato COMMAND [flags]

  gotato run [flags] [PROMPT...]   Run a prompt or read stdin
  gotato session ACTION            Inspect, fork, resume or steer a conversation
  gotato config ACTION             Manage settings, providers, models and MCP
  gotato workspace ACTION          List, create or rename workspaces
  gotato task ACTION               Inspect or stop background tasks
  gotato status                    Report local Daemon status
  gotato version                   Show build information

Try gotato run --help or gotato help session.
Use gotato --help --json for the command catalog and --json-errors before a command
for structured diagnostics. Run output defaults to text. Use --format json for
one result with a session ID, or --json for the event stream.`
