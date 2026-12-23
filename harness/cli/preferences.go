package cli

import (
	"context"
	"strings"

	"github.com/jinhuang712/gotato/harness/client"
)

// preferenceOperations are those over the settings of the window, which
// Desktop reads and writes itself.
func (cmd Command) preferenceOperations() []operation {
	ops := []operation{
		{
			path: "config list", effect: effectRead, out: output{text: "JSON object keyed by preference"},
			summary: "Read all Desktop preferences.",
			note:    "Includes shortcut bindings and card positions.",
		},
		{
			path: "config get", args: []argument{required("KEY")}, effect: effectRead, example: "keymap",
			out: output{
				shape: map[string]any{"type": "value", "examples": map[string]string{"keymap": "object", "keymap.send": "string"}},
				text:  "JSON value or group",
			},
			summary:  "Read one preference or a group of settings.",
			note:     "A single key like keymap.send gives a JSON string. Use keymap for all bindings. List keys with config list.",
			describe: cmd.describePreferences,
		},
		{
			path: "config set", args: []argument{{Name: "KEY VALUE", Type: typePair, Count: countSome}}, effect: "edit", out: ok(), example: "theme dark zoom 1.25",
			summary:  "Save Desktop preferences together.",
			note:     "Save config get KEY first. Use config get keymap for bindings. Swap conflicting keys together. Empty unbinds. Read back after writing. Applies on the next launch.",
			describe: cmd.describeChange,
		},
		{
			path: "config reset", args: []argument{{Name: "KEY", Type: "string", Count: countSome}}, effect: "edit", out: ok(), example: "keymap.send",
			summary:  "Restore the defaults for the selected keys.",
			note:     "Takes effect on the next launch. Resetting keymap resets every shortcut.",
			describe: cmd.describeChange,
		},
	}
	for i, op := range ops {
		ops[i].offline = true
		ops[i].run = func(_ context.Context, in *input) error { return cmd.preference(op.path, in) }
	}
	return ops
}

func (cmd Command) preference(path string, in *input) error {
	home, err := homeDir()
	if err != nil {
		return err
	}
	action := strings.TrimPrefix(path, "config ")
	return in.print(cmd.Preferences(home, append([]string{action}, in.args...)))
}

func (cmd Command) describePreferences(m *manual) { m.Preferences = cmd.PreferenceHelp }

func (cmd Command) describeChange(m *manual) {
	cmd.describePreferences(m)
	m.IO["verify_argv"] = []string{"config", "get", "KEY"}
	m.IO["apply"] = "next_launch"
	m.IO["atomic"] = true
}

func (cmd Command) openOperation() operation {
	return operation{
		path: "session open", args: []argument{required("ID")}, effect: "open_window", out: object("session_id"), example: `"$id"`,
		summary: "Show an existing session in Desktop.",
		note:    "No prompt or run. Get the conversation ID from session list.",
		run: func(ctx context.Context, in *input) error {
			return in.ask(ctx, func(c *client.Client) (any, error) {
				id := in.arg(0)
				if _, err := lastEventOf(ctx, c, id); err != nil {
					return nil, err
				}
				return map[string]string{"session_id": id}, cmd.OpenDesktop(id)
			})
		},
	}
}
