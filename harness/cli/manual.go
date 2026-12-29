package cli

import (
	"encoding/json"
	"flag"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

func isHelp(word string) bool { return word == "-h" || word == "--help" || word == "help" }

// helpRequest is the topic that args ask the manual of, and its form. A group
// with no operation asks for its own.
func helpRequest(ops []operation, args []string) (topic string, form format, ok bool) {
	form = formatText
	if len(args) > 1 && args[len(args)-1] == "--json" {
		form = formatJSON
		args = args[:len(args)-1]
	}
	if isHelp(args[0]) {
		return strings.Join(args[1:], " "), form, true
	}
	last := len(args) - 1
	if args[last] == "--help" || args[last] == "-h" {
		topic := strings.Join(args[:last], " ")
		if isGroup(ops, topic) || slices.ContainsFunc(ops, func(op operation) bool { return op.path == topic }) {
			return topic, form, true
		}
	}
	topic = strings.Join(args, " ")
	return topic, form, isGroup(ops, topic)
}

type manual struct {
	Name        string         `json:"name"`
	HelpVersion int            `json:"help_version"`
	Build       string         `json:"build"`
	Topic       string         `json:"topic"`
	Usage       string         `json:"usage"`
	Commands    []entry        `json:"commands"`
	Arguments   []argument     `json:"arguments,omitempty"`
	Options     []switchHelp   `json:"options,omitempty"`
	Rules       map[string]any `json:"rules,omitempty"`
	IO          map[string]any `json:"io,omitempty"`
	Notes       string         `json:"notes,omitempty"`
	Examples    []string       `json:"examples,omitempty"`
	Preferences string         `json:"window_settings,omitempty"`
	ExitCodes   map[int]string `json:"exit_codes"`
	Diagnostics string         `json:"diagnostics"`

	// leaf is the operation the topic names; nil for a group and for the index.
	leaf *operation
}

// entry is an operation in the list of those of a topic.
type entry struct {
	Path    string `json:"path"`
	Usage   string `json:"usage"`
	Summary string `json:"summary"`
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
		ExitCodes: map[int]string{
			exitOK: "success", exitFailure: "failure", exitUsage: "invalid arguments", exitTimeout: "timeout", exitInterrupted: "interrupted",
		},
		Diagnostics: "Put --json-errors before the command for JSON lines on stderr. Check exit before trusting an answer."}
	if cmd.OpenDesktop != nil || cmd.Preferences != nil {
		m.Build = "bundled"
	}
	for _, op := range cmd.operations() {
		if op.path == topic {
			m.leaf = &op
		}
		if topic == "" || op.path == topic || strings.HasPrefix(op.path, topic+" ") {
			m.Commands = append(m.Commands, entry{Path: op.path, Usage: op.usage(), Summary: op.summary})
		}
	}
	switch {
	case topic == "":
		m.prompt(cmd)
	case m.leaf != nil:
		m.describe(*m.leaf)
	default:
		m.Usage = "gotato " + topic + " ACTION [ARGS]"
	}
	return m
}

func (m *manual) prompt(cmd Command) {
	m.Usage = runUsage
	m.Arguments = []argument{{Name: "PROMPT", Type: "text", Count: "*"}}
	m.Notes = "Put flags before text. Use -- for literal commands or options (and to skip piped stdin). With no prompt, read stdin; piped stdin is appended to prompt words. Resume idle sessions by ID. Steer active sessions with session message."
	m.Options = describeFlags(new(options).flags())
	if cmd.OpenDesktop == nil {
		m.Options = slices.DeleteFunc(m.Options, func(item switchHelp) bool { return item.Name == "--desktop" })
	}
	exclusive := [][]string{
		{"--resume", "--continue"}, {"--before", "--at"}, {"--unbound", "--cd"}, {"--temporary", "--resume"},
		{"--temporary", "--continue"}, {"PROMPT", "--prompt-file", "--prompts"}, {"--json", "--format=json"},
	}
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
		"stdin":  "text when omitted or -, appended to prompt words when piped (skipped after --), JSON string array for --prompts -",
		"stdout": map[string]any{"default": "text", "selectors": []map[string]any{{"flag": "--format", "values": outputFormats}, {"flag": "--json", "equivalent": "--format jsonl"}},
			"json":  map[string]any{"type": "object", "fields": []string{"session_id", "temporary", "status", "answer", "runs"}, "answer_type": "string"},
			"jsonl": "one event per line", "text": "one answer per successful run", "override": map[string]string{"--dry-run": "json plan"}},
		"answer_file": map[string]string{"flag": "--output-last-message", "content": "last successful answer", "mode": "replace"},
		"resumable":   map[string]bool{"default": true, "--temporary": false, "--dry-run": false},
		"daemon":      map[string]any{"may_start": true, "except": []string{"--temporary", "--dry-run"}},
	}
}

// describeFlags reads the same flag values as the parser, including defaults.
func describeFlags(f *flag.FlagSet) []switchHelp {
	var items []switchHelp
	f.VisitAll(func(v *flag.Flag) {
		if len(v.Name) > 1 {
			items = append(items, describeFlag(f, v))
		}
	})
	return items
}

func describeFlag(f *flag.FlagSet, v *flag.Flag) switchHelp {
	item := switchHelp{Name: "--" + v.Name, Type: "string", Description: v.Usage}
	if short := shortNames[v.Name]; short != "" && f.Lookup(short) != nil {
		item.Short = "-" + short
	}
	item.describeType(v)
	if c, ok := v.Value.(interface{ names() []string }); ok {
		item.Choices = c.names()
	}
	if _, ok := v.Value.(repeated); ok {
		item.Repeatable = true
	}
	if v.Name == "at" {
		// Zero is no entry of a session, and says that the flag was left out.
		item.Minimum, item.Default = new(1), nil
	}
	return item
}

func (item *switchHelp) describeType(v *flag.Flag) {
	g, ok := v.Value.(flag.Getter)
	if !ok {
		return
	}
	switch value := g.Get().(type) {
	case bool:
		item.Type = "boolean"
		item.Default = value
	case int:
		item.Type = "integer"
		item.Default = value
		// A number of things takes no zero, unless zero is its default and means all.
		item.Minimum = new(min(value, 1))
	case uint64:
		item.Type = "integer"
		item.Default = value
		item.Minimum = new(0)
	case string:
		if value != "" {
			item.Default = value
		}
	default:
		item.Type = "duration"
		item.Default = v.DefValue
	}
}

// option is one of the options described, by the name of its flag, for an
// operation to say more of.
func (m *manual) option(name string) *switchHelp {
	return &m.Options[slices.IndexFunc(m.Options, func(item switchHelp) bool { return item.Name == "--"+name })]
}

func (m *manual) describe(op operation) {
	m.Usage = "gotato " + op.usage()
	m.Notes = op.note
	m.Examples = []string{strings.TrimSpace("gotato " + op.path + " " + op.example)}
	m.Arguments = op.args
	m.Options = describeFlags(op.flagSet())
	m.IO = map[string]any{"stdout": op.out.stdout(), "stdin": "none", "effect": op.effect, "daemon": map[string]bool{"may_start": !op.offline}}
	if op.describe != nil {
		op.describe(m)
	}
}

func (cmd Command) help(topic string, form format, out io.Writer) error {
	m := cmd.manual(topic)
	if len(m.Commands) == 0 {
		return usagef("unknown help topic")
	}
	if form == formatJSON {
		return json.NewEncoder(out).Encode(m)
	}
	const minWidth, defaultWidth, maxWidth = 60, 80, 100
	width, _ := strconv.Atoi(os.Getenv("COLUMNS"))
	if width <= 0 {
		width = defaultWidth
	}
	return m.text(out, max(minWidth, min(width, maxWidth)))
}
