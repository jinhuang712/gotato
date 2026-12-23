package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

func rulesCommand(ctx context.Context, c *client.Client, args []string, in io.Reader) (any, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("%w: expected a rules action", ErrUsage)
	}
	switch args[0] {
	case "list":
		return rulesList(ctx, c, args[1:])
	case "show":
		return rulesShow(ctx, c, args[1:])
	case "set":
		return rulesSet(ctx, c, args[1:], in)
	case "enable":
		return rulesToggle(ctx, c, args[1:], "enable")
	case "disable":
		return rulesToggle(ctx, c, args[1:], "disable")
	case "delete":
		return rulesDelete(ctx, c, args[1:])
	case "proposals":
		return proposalsCommand(ctx, c, args[1:])
	default:
		return nil, fmt.Errorf("%w: unknown rules action %q", ErrUsage, args[0])
	}
}

type ruleFlags struct {
	scope, dir, desc, priority, body, revision string
	required, enabled, everywhere              bool
	paths                                      []string
}

func (f *ruleFlags) setFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	switch name {
	case "list":
		fs.StringVar(&f.dir, "dir", "", "optional workspace directory")
		fs.BoolVar(&f.everywhere, "everywhere", false, "rules of every Workspace and of every folder a session works in")
	case "show", "enable", "disable":
		fs.StringVar(&f.scope, "scope", "", "rule scope: global or workspace")
		fs.StringVar(&f.dir, "dir", "", "workspace directory (implies workspace scope)")
	case "delete":
		fs.StringVar(&f.scope, "scope", "", "rule scope: global or workspace")
		fs.StringVar(&f.dir, "dir", "", "workspace directory (implies workspace scope)")
		fs.StringVar(&f.revision, "revision", "", "optional expected file revision")
	case "set":
		f.addSetFlags(fs)
	}
	return fs
}

func (f *ruleFlags) addSetFlags(fs *flag.FlagSet) {
	fs.StringVar(&f.scope, "scope", "", "rule scope: global or workspace")
	fs.StringVar(&f.dir, "dir", "", "workspace directory (implies workspace scope)")
	fs.StringVar(&f.desc, "description", "", "short one-line summary")
	fs.BoolVar(&f.required, "required", true, "true for hard constraint, false for preference")
	fs.StringVar(&f.priority, "priority", "normal", "high, normal, or low")
	fs.BoolVar(&f.enabled, "enabled", true, "whether the rule is active")
	fs.StringVar(&f.body, "body", "", "rule Markdown body (or - / omit to read stdin)")
	fs.StringVar(&f.revision, "revision", "", "optional expected file revision")
	fs.Func("path", "path glob triggering this rule (repeatable), or \"\" for none", func(v string) error {
		if v == "" {
			f.paths = nil
			return nil
		}
		f.paths = append(f.paths, v)
		return nil
	})
}

func rulesList(ctx context.Context, c *client.Client, args []string) (any, error) {
	var f ruleFlags
	fs := f.setFlags("list")
	if err := parseNoPositional(fs, args); err != nil {
		return nil, err
	}
	ws, err := optionalDirFlag(fs, f.dir)
	if err != nil {
		return nil, err
	}
	if f.everywhere {
		if ws != "" {
			return nil, fmt.Errorf("%w: --everywhere takes no --dir", ErrUsage)
		}
		return c.RulesEverywhere(ctx)
	}
	return c.Rules(ctx, ws)
}

type ruleTarget struct {
	slug, scope, ws string
	rev             *string
	flags           ruleFlags
	// given reports whether the person gave a flag.
	given func(name string) bool
}

// keep fills the flags that were not given from the rule as it stands, and
// expects that nobody changes it meanwhile.
func (t *ruleTarget) keep(cur contract.AtomicRuleInfo) {
	f := &t.flags
	for name, take := range map[string]func(){
		"description": func() { f.desc = cur.Description },
		"required":    func() { f.required = cur.Required },
		"priority":    func() { f.priority = cur.Priority },
		"enabled":     func() { f.enabled = cur.Enabled },
		"path":        func() { f.paths = cur.Paths },
		"revision":    func() { t.rev = &cur.Revision },
	} {
		if !t.given(name) {
			take()
		}
	}
}

func parseRuleTarget(action string, args []string) (ruleTarget, error) {
	slug, rest, err := requireLeadingSlug("rules "+action+" SLUG", args)
	if err != nil {
		return ruleTarget{}, err
	}
	var f ruleFlags
	fs := f.setFlags(action)
	if err := parseNoPositional(fs, rest); err != nil {
		return ruleTarget{}, err
	}
	scope, ws, err := resolveRuleScope(fs, f.scope, f.dir)
	if err != nil {
		return ruleTarget{}, err
	}
	rev, err := optionalRevisionFlag(fs, f.revision)
	if err != nil {
		return ruleTarget{}, err
	}
	given := func(name string) bool { return flagVisited(fs, name) }
	return ruleTarget{slug: slug, scope: scope, ws: ws, rev: rev, flags: f, given: given}, nil
}

func rulesShow(ctx context.Context, c *client.Client, args []string) (any, error) {
	t, err := parseRuleTarget("show", args)
	if err != nil {
		return nil, err
	}
	return c.Rule(ctx, t.scope, t.ws, t.slug)
}

// rulesSet makes a rule, or changes what the flags give of one that is there.
func rulesSet(ctx context.Context, c *client.Client, args []string, in io.Reader) (any, error) {
	t, err := parseRuleTarget("set", args)
	if err != nil {
		return nil, err
	}
	body, err := resolveRuleBody(t.flags.body, in)
	if err != nil {
		return nil, err
	}
	cur, err := c.Rule(ctx, t.scope, t.ws, t.slug)
	switch {
	case err == nil:
		t.keep(cur)
	case !client.IsCode(err, string(models.CodeNotFound)):
		return nil, err
	}
	req := contract.SaveRule{
		Scope:            t.scope,
		Workspace:        t.ws,
		Slug:             t.slug,
		Description:      t.flags.desc,
		Required:         &t.flags.required,
		Priority:         t.flags.priority,
		Enabled:          &t.flags.enabled,
		Paths:            t.flags.paths,
		Body:             body,
		ExpectedRevision: t.rev,
	}
	return c.SaveRule(ctx, req)
}

func rulesToggle(ctx context.Context, c *client.Client, args []string, action string) (any, error) {
	t, err := parseRuleTarget(action, args)
	if err != nil {
		return nil, err
	}
	enabled := action == "enable"
	return c.SetRuleEnabled(ctx, t.slug, contract.SetRuleEnabled{Scope: t.scope, Workspace: t.ws, Enabled: &enabled})
}

func rulesDelete(ctx context.Context, c *client.Client, args []string) (any, error) {
	t, err := parseRuleTarget("delete", args)
	if err != nil {
		return nil, err
	}
	return serviceChanged(c.DeleteRule(ctx, t.scope, t.ws, t.slug, t.rev))
}

func requireLeadingSlug(usage string, args []string) (string, []string, error) {
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" || strings.HasPrefix(args[0], "-") {
		return "", nil, fmt.Errorf("%w: use %s [flags]", ErrUsage, usage)
	}
	return args[0], args[1:], nil
}

func parseNoPositional(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w: %v", ErrUsage, err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%w: unexpected argument %q", ErrUsage, fs.Arg(0))
	}
	return nil
}

func optionalDirFlag(fs *flag.FlagSet, raw string) (string, error) {
	if !flagVisited(fs, "dir") {
		return "", nil
	}
	if strings.TrimSpace(raw) == "" {
		return "", fmt.Errorf("%w: --dir requires a directory", ErrUsage)
	}
	dir, err := directory(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUsage, err)
	}
	return dir, nil
}

func optionalRevisionFlag(fs *flag.FlagSet, raw string) (*string, error) {
	if !flagVisited(fs, "revision") {
		return nil, nil
	}
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("%w: --revision must not be empty", ErrUsage)
	}
	rev := raw
	return &rev, nil
}

func resolveRuleScope(fs *flag.FlagSet, scope, rawDir string) (string, string, error) {
	ws, err := optionalDirFlag(fs, rawDir)
	if err != nil {
		return "", "", err
	}
	scope = strings.TrimSpace(scope)
	if scope == "" {
		if ws != "" {
			return contract.RuleScopeWorkspace, ws, nil
		}
		return contract.RuleScopeGlobal, "", nil
	}
	if scope == contract.RuleScopeWorkspace && ws == "" {
		ws, err = directory(".")
		if err != nil {
			return "", "", fmt.Errorf("%w: %w", ErrUsage, err)
		}
	}
	if scope != contract.RuleScopeGlobal && scope != contract.RuleScopeWorkspace {
		return "", "", fmt.Errorf("%w: --scope must be global or workspace", ErrUsage)
	}
	return scope, ws, nil
}

func resolveRuleBody(raw string, in io.Reader) (string, error) {
	if raw != "" && raw != "-" {
		return raw, nil
	}
	data, err := readServiceInput(in)
	if err != nil {
		return "", err
	}
	body := strings.TrimSpace(string(data))
	if body == "" {
		return "", fmt.Errorf("%w: rule body is required via --body or stdin", ErrUsage)
	}
	return body, nil
}

func flagVisited(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(v *flag.Flag) {
		if v.Name == name {
			found = true
		}
	})
	return found
}
