package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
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
	required, enabled                          bool
	paths                                      []string
}

func (f *ruleFlags) setFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	switch name {
	case "list":
		fs.StringVar(&f.dir, "dir", "", "optional workspace directory")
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
	fs.Func("path", "path glob triggering this rule (repeatable)", func(v string) error {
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
	ws, err := optionalDir(f.dir)
	if err != nil {
		return nil, err
	}
	return c.Rules(ctx, ws)
}

func rulesShow(ctx context.Context, c *client.Client, args []string) (any, error) {
	slug, rest, err := requireLeadingSlug("rules show SLUG", args)
	if err != nil {
		return nil, err
	}
	var f ruleFlags
	if err := parseNoPositional(f.setFlags("show"), rest); err != nil {
		return nil, err
	}
	scope, ws, err := resolveRuleScope(f.scope, f.dir)
	if err != nil {
		return nil, err
	}
	return c.Rule(ctx, scope, ws, slug)
}

func rulesSet(ctx context.Context, c *client.Client, args []string, in io.Reader) (any, error) {
	slug, rest, err := requireLeadingSlug("rules set SLUG", args)
	if err != nil {
		return nil, err
	}
	var f ruleFlags
	fs := f.setFlags("set")
	if err := parseNoPositional(fs, rest); err != nil {
		return nil, err
	}
	scope, ws, err := resolveRuleScope(f.scope, f.dir)
	if err != nil {
		return nil, err
	}
	body, err := resolveRuleBody(f.body, in)
	if err != nil {
		return nil, err
	}
	req := contract.SaveRule{
		Scope:       scope,
		Workspace:   ws,
		Slug:        slug,
		Description: f.desc,
		Required:    &f.required,
		Priority:    f.priority,
		Enabled:     &f.enabled,
		Paths:       f.paths,
		Body:        body,
	}
	if flagVisited(fs, "revision") {
		req.ExpectedRevision = &f.revision
	}
	return c.SaveRule(ctx, req)
}

func rulesToggle(ctx context.Context, c *client.Client, args []string, action string) (any, error) {
	slug, rest, err := requireLeadingSlug("rules "+action+" SLUG", args)
	if err != nil {
		return nil, err
	}
	var f ruleFlags
	if err := parseNoPositional(f.setFlags(action), rest); err != nil {
		return nil, err
	}
	scope, ws, err := resolveRuleScope(f.scope, f.dir)
	if err != nil {
		return nil, err
	}
	return c.SetRuleEnabled(ctx, slug, contract.SetRuleEnabled{Scope: scope, Workspace: ws, Enabled: action == "enable"})
}

func rulesDelete(ctx context.Context, c *client.Client, args []string) (any, error) {
	slug, rest, err := requireLeadingSlug("rules delete SLUG", args)
	if err != nil {
		return nil, err
	}
	var f ruleFlags
	if err := parseNoPositional(f.setFlags("delete"), rest); err != nil {
		return nil, err
	}
	scope, ws, err := resolveRuleScope(f.scope, f.dir)
	if err != nil {
		return nil, err
	}
	return serviceChanged(c.DeleteRule(ctx, scope, ws, slug, f.revision))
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

func optionalDir(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	dir, err := directory(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUsage, err)
	}
	return dir, nil
}

func resolveRuleScope(scope, rawDir string) (string, string, error) {
	ws, err := optionalDir(rawDir)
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
