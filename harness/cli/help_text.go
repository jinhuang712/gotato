package cli

import (
	"fmt"
	"io"
	"strings"
)

const labelWidth = 9

// helpText wraps on spaces. It never splits an option, session ID or quoted word.
type helpText struct {
	strings.Builder

	width int
}

func (h *helpText) row(label, text string) {
	indent := 0
	if label != "" {
		indent = max(len(label)+2, labelWidth)
	}
	line := label
	for word := range strings.FieldsSeq(text) {
		if len(line) > 0 && max(indent, len(line)+1)+len(word) > h.width {
			h.WriteString(line + "\n")
			line = ""
			indent = min(indent, labelWidth)
		}
		if line != "" {
			line += " "
		}
		if len(line) < indent {
			line += strings.Repeat(" ", indent-len(line))
		}
		line += word
	}
	h.WriteString(line + "\n")
}

func (m manual) text(out io.Writer, width int) error {
	h := helpText{width: width}
	switch {
	case m.Topic == "":
		m.index(&h)
	case len(m.Commands) == 1 && m.Commands[0].Path == m.Topic:
		m.describeOperation(&h)
	default:
		m.describeGroup(&h)
	}
	_, err := io.WriteString(out, h.String())
	return err
}

func (op operation) shape() string {
	shape := "JSON " + op.fields
	switch op.Path {
	case "config providers sign-in":
		shape = "JSONL states. Check the final state and exit code."
	case "config models default", "config models soft-ceiling":
		shape += " on read, ok on write"
	case "config list":
		shape = "JSON object keyed by preference"
	case "config get":
		shape = "JSON value or group"
	case "task list":
		shape = "JSON array of background tasks"
	}
	return shape
}

func (m manual) describeOperation(h *helpText) {
	op := m.Commands[0]
	h.row("", m.Usage)
	h.row(op.effect, op.Summary)
	h.row("note", m.Notes)
	for _, o := range m.Options {
		desc := o.Description
		if o.Default != nil {
			desc += " (default " + fmt.Sprint(o.Default) + ")"
		}
		h.row(o.Name, desc)
	}
	h.row("stdout", op.shape())
	if strings.HasPrefix(op.Path, "session ") && strings.Contains(op.Usage, " ID") {
		h.row("id", "session list -> sessions[].id")
	}
	if example := m.Examples[0]; len(example) <= h.width {
		if len(example)+labelWidth <= h.width {
			h.row("example", example)
		} else {
			h.row("", example)
		}
	}
}

func (m manual) describeGroup(h *helpText) {
	h.row("", m.Usage)
	seen := map[string]bool{}
	for _, op := range m.Commands {
		sub, _, group := strings.Cut(strings.TrimPrefix(op.Path, m.Topic+" "), " ")
		if seen[sub] {
			continue
		}
		seen[sub] = true
		if group {
			h.row(sub, strings.Join(m.actions(m.Topic+" "+sub), " "))
			continue
		}
		h.row(sub, op.Summary)
	}
	h.row("details", "gotato "+m.Topic+" "+strings.TrimPrefix(m.Commands[0].Path, m.Topic+" ")+" --help [--json]")
}

func (m manual) actions(group string) []string {
	var names []string
	for _, op := range m.Commands {
		if name, ok := strings.CutPrefix(op.Path, group+" "); ok && !strings.Contains(name, " ") {
			names = append(names, name)
		}
	}
	return names
}

func (m manual) groupMembers(group string) []string {
	names := m.actions(group)
	if group != "rules" {
		return names
	}
	if len(m.actions("rules proposals")) > 0 {
		names = append(names, "proposals")
	}
	return names
}

func hasFlag(options []switchHelp, name string) bool {
	for _, opt := range options {
		if opt.Name == name {
			return true
		}
	}
	return false
}

func (m manual) index(h *helpText) {
	h.row("", runUsage+"   ("+m.Build+")")
	h.row("help", "gotato [PATH] --help [--json] for arguments, effects and examples")
	h.row("input", "Flags first. Text or stdin. Use -- for literal commands.")
	h.row("resume", "-r, --resume ID | -c, --continue. Add --fork [--at SEQ|--before MSG].")

	if hasFlag(m.Options, "--desktop") {
		h.row("window", "--desktop follows this session. Requires persistence.")
	}
	h.row("new", "--title TEXT, --temporary, --unbound, --no-subagents.")
	h.row("files", "-C DIR sets base. Repeat -f PATH for the first prompt.")
	h.row("batch", "--prompt-file FILE or --prompts FILE (JSON array). - reads stdin.")
	h.row("model", "-m PROVIDER/MODEL  --effort LEVEL  --timeout 30s")
	h.row("output", "--format text|json|jsonl (--json), -o FILE, --dry-run (plan).")
	h.WriteByte('\n')
	for _, g := range []string{"session", "workspace", "rules", "task", "config", "config models", "config providers", "config mcp"} {
		if names := m.groupMembers(g); len(names) > 0 {
			h.row(g, strings.Join(names, " "))
		}
	}
	h.row("status", "check daemon state / version shows build metadata")
	h.WriteByte('\n')
	h.row("errors", "Queries emit JSON. Put --json-errors first for JSONL on stderr.")
}
