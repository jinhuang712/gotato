package cli

import (
	"fmt"
	"io"
	"slices"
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
		if line != "" && max(indent, len(line)+1)+len(word) > h.width {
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

func (m *manual) text(out io.Writer, width int) error {
	h := helpText{width: width}
	switch {
	case m.Topic == "":
		m.index(&h)
	case m.leaf != nil:
		m.operation(&h, *m.leaf)
	default:
		m.group(&h)
	}
	_, err := io.WriteString(out, h.String())
	return err
}

func (m *manual) operation(h *helpText, op operation) {
	h.row("", m.Usage)
	h.row(op.effect, op.summary)
	h.row("note", m.Notes)
	for _, o := range m.Options {
		desc := o.Description
		if o.Default != nil {
			desc += " (default " + fmt.Sprint(o.Default) + ")"
		}
		h.row(o.Name, desc)
	}
	h.row("stdout", op.out.text)
	if strings.HasPrefix(op.path, "session ") && len(op.args) > 0 && op.args[0].Name == "ID" {
		h.row("id", "session list -> sessions[].id")
	}
	if example := m.Examples[0]; len(example)+labelWidth <= h.width {
		h.row("example", example)
	} else if len(example) <= h.width {
		h.row("", example)
	}
}

func (m *manual) group(h *helpText) {
	h.row("", m.Usage)
	for _, name := range m.members(m.Topic) {
		path := m.Topic + " " + name
		if names := m.members(path); len(names) > 0 {
			h.row(name, strings.Join(names, " "))
			continue
		}
		at := slices.IndexFunc(m.Commands, func(e entry) bool { return e.Path == path })
		h.row(name, m.Commands[at].Summary)
	}
	h.row("details", "gotato "+m.Commands[0].Path+" --help [--json]")
}

// members are the words that follow a group in the paths of its operations,
// each once: operations, and groups of their own.
func (m *manual) members(group string) []string {
	var names []string
	for _, e := range m.Commands {
		if rest, ok := strings.CutPrefix(e.Path, group+" "); ok {
			if name, _, _ := strings.Cut(rest, " "); !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

// indexGroups are the groups with a row of their own in the index, those used
// most first. Any other is a word in the row of the group it is in, so that no
// group is left out and the index fits a terminal of 24 lines.
var indexGroups = []string{"session", "workspace", "rules", "task", "config", "config models", "config providers", "config mcp"}

func (m *manual) index(h *helpText) {
	h.row("", "usage: "+runUsage+"   ("+m.Build+")")
	h.row("help", "gotato [PATH] --help [--json] for arguments, effects and examples")
	h.row("input", "Flags first. Text or stdin. Use -- for literal commands.")
	h.row("resume", "-r, --resume ID | -c, --continue. Add --fork [--at SEQ|--before MSG].")
	if slices.ContainsFunc(m.Options, func(o switchHelp) bool { return o.Name == "--desktop" }) {
		h.row("window", "--desktop follows this session. Requires persistence.")
	}
	h.row("new", "--title TEXT, --temporary, --unbound, --no-subagents.")
	h.row("files", "-C DIR sets base. Repeat -f PATH for the first prompt.")
	h.row("batch", "--prompt-file FILE or --prompts FILE (JSON array). - reads stdin.")
	h.row("model", "-m PROVIDER/MODEL  --effort LEVEL  --timeout 30s")
	h.row("output", "--format text|json|jsonl (--json), -o FILE, --dry-run (plan).")
	h.WriteByte('\n')
	for _, g := range indexGroups {
		names := slices.DeleteFunc(m.members(g), func(name string) bool { return slices.Contains(indexGroups, g+" "+name) })
		h.row(g, strings.Join(names, " "))
	}
	h.row("status", "check daemon state / version shows build metadata")
	h.WriteByte('\n')
	h.row("errors", "Queries emit JSON. Put --json-errors first for JSONL on stderr.")
}
