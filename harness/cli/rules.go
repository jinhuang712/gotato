package cli

import (
	"context"
	"flag"
	"strings"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/folder"
	"github.com/jinhuang712/gotato/models"
)

func ruleOperations() []operation {
	return []operation{
		listRulesOperation(),
		showRuleOperation(),
		setRuleOperation(),
		turnRuleOperation("enable", "Enable an existing Gotato atomic rule."),
		turnRuleOperation("disable", "Disable an existing Gotato atomic rule without deleting it."),
		deleteRuleOperation(),
	}
}

func listRulesOperation() operation {
	var (
		dir        string
		everywhere bool
	)
	return operation{
		path: "rules list", form: "[--dir DIR|--everywhere]",
		flags: func(f *flag.FlagSet) {
			f.StringVar(&dir, "dir", "", "optional workspace directory")
			f.BoolVar(&everywhere, "everywhere", false, "rules of every Workspace and of every folder a session works in")
		},
		effect: effectRead, out: object("rules workspace? problems?"), example: "--dir .",
		summary:  "List Gotato atomic rules across global and optional workspace layers.",
		note:     "Global rules always appear; pass --dir to include a folder or named Workspace, or --everywhere for all of them.",
		describe: func(m *manual) { m.Rules = map[string]any{"exclusive": [][]string{{"--dir", "--everywhere"}}} },
		run: func(ctx context.Context, in *input) error {
			workspace, err := in.dirOf("dir", dir)
			switch {
			case err != nil:
				return err
			case everywhere && workspace != "":
				return usagef("--everywhere takes no --dir")
			}
			return in.ask(ctx, func(c *client.Client) (any, error) {
				if everywhere {
					return c.RulesEverywhere(ctx)
				}
				return c.Rules(ctx, workspace)
			})
		},
	}
}

func showRuleOperation() operation {
	var layer ruleLayer
	return operation{
		path: "rules show", form: "SLUG [--scope global|workspace] [--dir DIR]", args: []argument{required("SLUG")}, flags: layer.flags,
		effect: effectRead, out: object("key slug layer required priority enabled body revision"), example: "no-emoji",
		summary: "Inspect one Gotato atomic rule and its revision.",
		note:    "Defaults to workspace scope when --dir is given, otherwise global.",
		run: func(ctx context.Context, in *input) error {
			if err := layer.settle(in); err != nil {
				return err
			}
			return in.ask(ctx, func(c *client.Client) (any, error) { return c.Rule(ctx, layer.scope, layer.dir, in.arg(0)) })
		},
	}
}

// turnRuleOperation is rules enable, or disable.
func turnRuleOperation(name, summary string) operation {
	var layer ruleLayer
	return operation{
		path: "rules " + name, form: "SLUG [--scope global|workspace] [--dir DIR]", args: []argument{required("SLUG")}, flags: layer.flags,
		effect: "edit", out: object("key slug enabled revision"), example: "no-emoji",
		summary: summary,
		note:    "Takes effect on the next Run of any matching session.",
		run: func(ctx context.Context, in *input) error {
			if err := layer.settle(in); err != nil {
				return err
			}
			enabled := name == "enable"
			change := contract.SetRuleEnabled{Scope: layer.scope, Workspace: layer.dir, Enabled: &enabled}
			return in.ask(ctx, func(c *client.Client) (any, error) { return c.SetRuleEnabled(ctx, in.arg(0), change) })
		},
	}
}

func deleteRuleOperation() operation {
	var (
		layer    ruleLayer
		revision string
	)
	return operation{
		path: "rules delete", form: "SLUG [--scope global|workspace] [--dir DIR] [--revision REV]", args: []argument{required("SLUG")},
		flags: func(f *flag.FlagSet) {
			layer.flags(f)
			revisionFlag(f, &revision)
		},
		effect: "remove", out: ok(), example: "no-emoji",
		summary: "Delete a Gotato atomic rule file.",
		note:    "Pass --revision for optimistic concurrency checking.",
		run: func(ctx context.Context, in *input) error {
			if err := layer.settle(in); err != nil {
				return err
			}
			expected, err := in.revisionOf(revision)
			if err != nil {
				return err
			}
			return in.change(ctx, func(c *client.Client) error {
				return c.DeleteRule(ctx, layer.scope, layer.dir, in.arg(0), expected)
			})
		},
	}
}

// ruleEdit is what the flags of rules set give.
type ruleEdit struct {
	ruleLayer

	desc, priority, body, revision string
	required, enabled              bool
	paths                          []string
}

func (e *ruleEdit) flags(f *flag.FlagSet) {
	e.ruleLayer.flags(f)
	revisionFlag(f, &e.revision)
	f.StringVar(&e.desc, "description", "", "short one-line summary")
	f.BoolVar(&e.required, "required", true, "true for hard constraint, false for preference")
	f.StringVar(&e.priority, "priority", "normal", "high, normal, or low")
	f.BoolVar(&e.enabled, "enabled", true, "whether the rule is active")
	f.StringVar(&e.body, "body", "", "rule Markdown body (or - / omit to read stdin)")
	f.Var(repeated{values: &e.paths, blankClears: true}, "path", "path glob triggering this rule (repeatable), or \"\" for none")
}

func setRuleOperation() operation {
	var edit ruleEdit
	return operation{
		path: "rules set", form: "SLUG [--scope global|workspace] [--dir DIR] [--body TEXT]", args: []argument{required("SLUG")}, flags: edit.flags,
		effect: "edit", out: object("key slug layer required priority enabled revision"), example: "no-emoji --body 'Do not use emoji.'",
		summary:  "Create or update one Gotato atomic rule.",
		note:     "Reads Markdown body from stdin when --body is omitted or -. Any other flag left out keeps what an existing rule has.",
		describe: func(m *manual) { m.IO["stdin"] = "Markdown rule body if --body is omitted or -" },
		run:      func(ctx context.Context, in *input) error { return setRule(ctx, in, edit) },
	}
}

// setRule makes a rule, or changes what the flags give of one that is there.
func setRule(ctx context.Context, in *input, edit ruleEdit) error {
	if err := edit.settle(in); err != nil {
		return err
	}
	expected, err := in.revisionOf(edit.revision)
	if err != nil {
		return err
	}
	if edit.body, err = ruleBody(edit.body, in); err != nil {
		return err
	}
	rule := contract.SaveRule{
		Scope: edit.scope, Workspace: edit.dir, Slug: in.arg(0), Description: edit.desc, Required: &edit.required,
		Priority: edit.priority, Enabled: &edit.enabled, Paths: edit.paths, Body: edit.body, ExpectedRevision: expected,
	}
	return in.ask(ctx, func(c *client.Client) (any, error) {
		now, err := c.Rule(ctx, rule.Scope, rule.Workspace, rule.Slug)
		switch {
		case err == nil:
			keepRule(&rule, now, in)
		case !client.IsCode(err, string(models.CodeNotFound)):
			return nil, err
		}
		return c.SaveRule(ctx, rule)
	})
}

// keepRule fills what the person did not give of a rule from the rule as it
// stands, and expects that nobody changes it meanwhile.
func keepRule(rule *contract.SaveRule, now contract.AtomicRuleInfo, in *input) {
	for name, take := range map[string]func(){
		"description": func() { rule.Description = now.Description },
		"required":    func() { rule.Required = &now.Required },
		"priority":    func() { rule.Priority = now.Priority },
		"enabled":     func() { rule.Enabled = &now.Enabled },
		"path":        func() { rule.Paths = now.Paths },
		"revision":    func() { rule.ExpectedRevision = &now.Revision },
	} {
		if !in.given(name) {
			take()
		}
	}
}

// ruleLayer is where a rule is kept, as the flags of its operation say it.
type ruleLayer struct{ scope, dir string }

func (l *ruleLayer) flags(f *flag.FlagSet) {
	f.StringVar(&l.scope, "scope", "", "rule scope: global or workspace")
	f.StringVar(&l.dir, "dir", "", "workspace directory (implies workspace scope)")
}

// settle makes the layer the one that the Daemon is asked for: a scope, and the
// whole path of its directory when it has one.
func (l *ruleLayer) settle(in *input) error {
	dir, err := in.dirOf("dir", l.dir)
	if err != nil {
		return err
	}
	l.dir, l.scope = dir, strings.TrimSpace(l.scope)
	switch {
	case l.scope == "" && dir != "":
		l.scope = contract.RuleScopeWorkspace
	case l.scope == "":
		l.scope = contract.RuleScopeGlobal
	case l.scope == contract.RuleScopeWorkspace && dir == "":
		l.dir, err = directory(".")
		return err
	case l.scope != contract.RuleScopeGlobal && l.scope != contract.RuleScopeWorkspace:
		return usagef("--scope must be global or workspace")
	}
	return nil
}

func revisionFlag(f *flag.FlagSet, revision *string) {
	f.StringVar(revision, "revision", "", "optional expected file revision")
}

// revisionOf is the revision a change expects, or nil when none was given.
func (in *input) revisionOf(revision string) (*string, error) {
	if !in.given("revision") {
		return nil, nil
	}
	if strings.TrimSpace(revision) == "" {
		return nil, usagef("--revision must not be empty")
	}
	return &revision, nil
}

// dirOf is the whole path of a directory that a flag gave, or "" when the flag
// was not given.
func (in *input) dirOf(name, value string) (string, error) {
	if !in.given(name) {
		return "", nil
	}
	if strings.TrimSpace(value) == "" {
		return "", usagef("--%s requires a directory", name)
	}
	return directory(value)
}

// directory is the whole path of the directory a person named. A name of none
// is a wrong use.
func directory(name string) (string, error) {
	dir, err := folder.Resolve(name)
	if err != nil {
		return "", usagef("%w", err)
	}
	return dir, nil
}

// ruleBody is the body a flag gave, or that of standard input.
func ruleBody(given string, in *input) (string, error) {
	if given != "" && given != "-" {
		return given, nil
	}
	data, err := readInput(in.stdin)
	if err != nil {
		return "", err
	}
	body := strings.TrimSpace(string(data))
	if body == "" {
		return "", usagef("rule body is required via --body or stdin")
	}
	return body, nil
}
