package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

func (cmd Command) operations() []operation {
	ops := slices.Concat(commonCommands, sessionCommands)
	if cmd.Preferences != nil {
		ops = append(ops, preferenceCommands...)
	}
	if cmd.OpenDesktop != nil {
		ops = append(ops, windowCommands...)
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
	if len(args) > 1 && args[len(args)-1] == "--json" {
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

func managementPath(word string) bool {
	return word == "version" || word == "status" || isGroup([]string{word})
}

func isGroup(args []string) bool {
	if len(args) == 1 {
		return slices.Contains([]string{"session", "config", "workspace", "task", "rules"}, args[0])
	}
	if len(args) == 2 && args[0] == "rules" && args[1] == "proposals" {
		return true
	}
	return len(args) == 2 && args[0] == "config" && slices.Contains([]string{"models", "mcp", "providers", "scenarios"}, args[1])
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
	HelpVersion int            `json:"help_version"`
	Build       string         `json:"build"`
	Topic       string         `json:"topic"`
	Usage       string         `json:"usage"`
	Commands    []operation    `json:"commands"`
	Arguments   []argument     `json:"arguments,omitempty"`
	Options     []switchHelp   `json:"options,omitempty"`
	Rules       map[string]any `json:"rules,omitempty"`
	IO          map[string]any `json:"io,omitempty"`
	Notes       string         `json:"notes,omitempty"`
	Examples    []string       `json:"examples,omitempty"`
	Preferences string         `json:"window_settings,omitempty"`
	ExitCodes   map[int]string `json:"exit_codes"`
	Diagnostics string         `json:"diagnostics"`
}

type argument struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Count   string   `json:"count"`
	Choices []string `json:"choices,omitempty"`
}

type switchHelp struct {
	Name        string   `json:"name"`
	Short       string   `json:"short,omitempty"`
	Type        string   `json:"type"`
	Default     any      `json:"default,omitempty"`
	Minimum     *int     `json:"minimum,omitempty"`
	Choices     []string `json:"choices,omitempty"`
	Repeatable  bool     `json:"repeatable,omitempty"`
	Description string   `json:"description"`
}

func (cmd Command) manual(topic string) manual {
	m := manual{Name: "gotato", Build: "standalone", HelpVersion: 1, Topic: topic,
		ExitCodes:   map[int]string{0: "success", 1: "failure", exitUsage: "invalid arguments", exitTimeout: "timeout", exitInterrupted: "interrupted"},
		Diagnostics: "Put --json-errors before the command for JSON lines on stderr. Check exit before trusting an answer."}
	if cmd.OpenDesktop != nil || cmd.Preferences != nil {
		m.Build = "bundled"
	}
	for _, op := range cmd.operations() {
		if topic == "" || op.Path == topic || strings.HasPrefix(op.Path, topic+" ") {
			m.Commands = append(m.Commands, op)
		}
	}
	switch {
	case topic == "":
		m.prompt(cmd)
	case len(m.Commands) == 1 && m.Commands[0].Path == topic:
		m.leaf(cmd, m.Commands[0])
		if topic == "config set" || topic == "config get" || topic == "config reset" {
			m.Preferences = cmd.PreferenceHelp
		}
	default:
		m.Usage = "gotato " + topic + " ACTION [ARGS]"
	}
	return m
}

func (m *manual) prompt(cmd Command) {
	m.Usage = strings.TrimPrefix(runUsage, "usage: ")
	m.Arguments = []argument{{Name: "PROMPT", Type: "text", Count: "*"}}
	m.Notes = "Put flags before text. Use -- for literal commands or options. With no prompt, read stdin. Resume idle sessions by ID. Steer active sessions with session message."
	m.Options = cmd.describeFlags(new(options).flags())
	exclusive := [][]string{{"--resume", "--continue"}, {"--before", "--at"}, {"--unbound", "--cd"}, {"--temporary", "--resume"}, {"--temporary", "--continue"}, {"PROMPT", "--prompt-file", "--prompts"}, {"--json", "--format=json"}}
	m.Examples = []string{"gotato --format json 'Review this folder'", `gotato --resume "$id" "Continue"`, "gotato session list --dir ."}
	if cmd.OpenDesktop != nil {
		exclusive = append(exclusive, []string{"--desktop", "--temporary"})
		m.Examples = append(m.Examples, `gotato --desktop --resume "$id" "Check tests"`)
	}
	m.Rules = map[string]any{
		"exclusive":           exclusive,
		"requires_any":        map[string][]string{"--fork": {"--continue", "--resume"}, "--at": {"--fork"}, "--before": {"--fork"}},
		"new_or_fork_only":    []string{"--title", "--unbound", "--no-subagents"},
		"resume_cd_needs":     "--fork",
		"flags_before_prompt": true,
	}
	m.IO = map[string]any{
		"effect": map[string]string{"default": "submit", "--dry-run": "preview"},
		"stdin":  "text when omitted or -, JSON string array for --prompts -",
		"stdout": map[string]any{"default": "text", "selectors": []map[string]any{{"flag": "--format", "values": outputFormats}, {"flag": "--json", "equivalent": "--format jsonl"}},
			"json":  map[string]any{"type": "object", "fields": []string{"session_id", "temporary", "status", "answer", "runs"}, "answer_type": "string"},
			"jsonl": "one event per line", "text": "one answer per successful run", "override": map[string]string{"--dry-run": "json plan"}},
		"answer_file": map[string]string{"flag": "--output-last-message", "content": "last successful answer", "mode": "replace"},
		"resumable":   map[string]bool{"default": true, "--temporary": false, "--dry-run": false},
		"daemon":      map[string]any{"may_start": true, "except": []string{"--temporary", "--dry-run"}},
	}
}

// describeFlags reads the same flag values as the parser, including defaults.
func (cmd Command) describeFlags(f *flag.FlagSet) []switchHelp {
	var items []switchHelp
	f.VisitAll(func(v *flag.Flag) {
		if len(v.Name) == 1 || v.Name == "desktop" && cmd.OpenDesktop == nil {
			return
		}
		items = append(items, describeFlag(f, v))
	})
	return items
}

func describeFlag(f *flag.FlagSet, v *flag.Flag) switchHelp {
	item := switchHelp{Name: "--" + v.Name, Type: "string", Description: v.Usage}
	if short := runAliases[v.Name]; short != "" && f.Lookup(short) != nil {
		item.Short = "-" + short
	}
	item.describeType(v)
	switch v.Name {
	case "format":
		item.Choices = outputFormats
	case "kind":
		item.Choices = messageKinds
	case "file", "path":
		item.Repeatable = true
	case "at":
		minimum := 1
		item.Minimum = &minimum
		item.Default = nil
	case "limit":
		if f.Name() == "events" {
			minimum := 1
			item.Minimum = &minimum
		}
	}
	return item
}

func (item *switchHelp) describeType(v *flag.Flag) {
	if g, ok := v.Value.(flag.Getter); ok {
		switch value := g.Get().(type) {
		case bool:
			item.Type = "boolean"
			item.Default = value
		case int, uint64:
			item.Type = "integer"
			item.Default = value
			item.Minimum = new(int)
		case string:
			if value != "" {
				item.Default = value
			}
		default:
			item.Type = "duration"
			item.Default = v.DefValue
		}
	}
}

func (m *manual) leaf(cmd Command, op operation) {
	m.Usage = "gotato " + op.Usage
	m.Notes = op.note
	m.Examples = []string{strings.TrimSpace("gotato " + op.Path + " " + op.example)}
	m.Arguments = op.arguments()
	if flags := op.flags(); flags != nil {
		m.Options = cmd.describeFlags(flags)
	}
	output := op.output()
	prefs := strings.TrimPrefix(op.Path, "config ")
	m.IO = map[string]any{"stdout": output, "stdin": "none", "effect": op.effect, "daemon": map[string]bool{"may_start": op.Path != "version" && !isPreference(prefs)}}
	m.describeIO(op.Path)
}

// flags are the switches of the operation, or nil when it takes none.
func (op operation) flags() *flag.FlagSet {
	switch op.Path {
	case "session workspace":
		return new(scopeFlags).flagSet()
	case "config scenarios set":
		return scenarioFlags(new(contract.NamedScenario))
	}
	if action, ok := strings.CutPrefix(op.Path, "session "); ok {
		return new(sessionOperands).flags(action)
	}
	if action, ok := strings.CutPrefix(op.Path, "rules proposals "); ok {
		return new(proposalFlags).flagSet(action)
	}
	if action, ok := strings.CutPrefix(op.Path, "rules "); ok {
		return new(ruleFlags).setFlags(action)
	}
	return nil
}

func (op operation) output() map[string]any {
	output := map[string]any{"default": "json", "type": "object", "selectors": []string{}}
	var fields, optional []string
	for field := range strings.FieldsSeq(op.fields) {
		key, opt := strings.CutSuffix(field, "?")
		fields = append(fields, key)
		if opt {
			optional = append(optional, key)
		}
	}
	if len(fields) > 0 {
		output["fields"] = fields
	}
	if len(optional) > 0 {
		output["optional"] = optional
	}
	switch op.Path {
	case "config providers sign-in":
		output["default"] = "jsonl"
	case "config models default", "config models soft-ceiling":
		delete(output, "fields")
		output["read_fields"] = fields
		output["write_fields"] = []string{"ok"}
	case "config get":
		delete(output, "fields")
		output["type"] = "value"
		output["examples"] = map[string]string{"keymap": "object", "keymap.send": "string"}
	case "task list":
		output["type"] = "array"
		delete(output, "fields")
		output["item_fields"] = []string{"id", "session", "running"}
	}
	return output
}

func (m *manual) describeIO(path string) {
	if strings.HasPrefix(path, "session ") {
		m.describeSessionIO(path)
		return
	}
	switch path {
	case "rules list":
		m.Rules = map[string]any{"exclusive": [][]string{{"--dir", "--everywhere"}}}
	case "rules set":
		m.IO["stdin"] = "Markdown rule body if --body is omitted or -"
	case "config experimental":
		m.IO["effect"] = map[string]string{"get": "read", "set": "edit"}
	case "config set", "config reset":
		m.IO["verify_argv"] = []string{"config", "get", "KEY"}
		m.IO["apply"] = "next_launch"
		m.IO["atomic"] = true
	case "config providers key":
		m.IO["stdin"] = map[string]string{"set": "one secret line", "remove": "none"}
	case "config providers add":
		m.IO["stdin"] = "one JSON definition if PROVIDER omitted"
	case "config mcp put":
		m.IO["stdin"] = "one JSON definition"
	case "config models default", "config models soft-ceiling":
		m.IO["effect"] = map[string]string{"without_model": "read", "with_model": "edit"}
		if path == "config models soft-ceiling" {
			m.Options = []switchHelp{{Name: "--suggest", Type: "boolean", Description: "Estimate thresholds from prior compactions"}}
			m.Rules = map[string]any{"exclusive": [][]string{{"--suggest", "MODEL TOKENS"}}}
		}
	}
}

func (m *manual) describeSessionIO(path string) {
	switch path {
	case "session list":
		m.IO["id_field"] = "sessions[].id"
		m.IO["next_argv"] = []string{"session", "history", "ID"}
	case "session history":
		m.IO["follow"] = false
		m.IO["next_argv"] = []string{"session", "fork", "ID", "--at", "SEQ"}
	case "session fork":
		m.Rules = map[string]any{"exclusive": [][]string{{"--at", "--before"}}}
	case "session workspace":
		m.Rules = map[string]any{
			"exclusive":    [][]string{{"--cd", "--detach"}},
			"required_one": [][]string{{"--cd", "--detach"}},
		}
	case "session events":
		m.IO["follow"] = false
		m.IO["cursor"] = "events[-1].number"
		m.IO["cursor_epoch"] = "record_epoch"
		m.IO["next_argv"] = []string{"session", "events", "ID", "--after", "LAST_NUMBER"}
	case "session message":
		m.IO["stdin"] = "text if omitted or -"
		m.IO["active"] = map[string]string{"steer": "next_turn", "follow_up": "after_run", "interrupt": "interrupt_now"}
		m.IO["idle"] = map[string]string{"steer": "start", "follow_up": "start", "interrupt": "reject"}
		m.IO["withdraw_argv"] = []string{"session", "withdraw", "ID", "MESSAGE_ID"}
	case "session pause", "session resume":
		m.IO["verify_argv"] = []string{"session", "show", "ID"}
	}
}

func (cmd Command) help(topic, format string, out io.Writer) error {
	m := cmd.manual(topic)
	if len(m.Commands) == 0 {
		return fmt.Errorf("%w: unknown help topic", ErrUsage)
	}
	if format == "json" {
		return json.NewEncoder(out).Encode(m)
	}
	const minWidth, defaultWidth, maxWidth = 60, 80, 100
	width, _ := strconv.Atoi(os.Getenv("COLUMNS"))
	if width <= 0 {
		width = defaultWidth
	}
	return m.text(out, max(minWidth, min(width, maxWidth)))
}
