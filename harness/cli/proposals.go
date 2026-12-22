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

func proposalsCommand(ctx context.Context, c *client.Client, args []string) (any, error) {
	if len(args) == 0 {
		return proposalsList(ctx, c, nil)
	}
	switch args[0] {
	case "list":
		return proposalsList(ctx, c, args[1:])
	case "approve":
		return proposalsApprove(ctx, c, args[1:])
	case "dismiss":
		return proposalsDismiss(ctx, c, args[1:])
	default:
		return nil, fmt.Errorf("%w: use rules proposals list, approve, or dismiss", ErrUsage)
	}
}

type proposalFlags struct {
	status, scope, slug, desc, priority, body string
	required                                  bool
	paths                                     []string
}

func (f *proposalFlags) flagSet(action string) *flag.FlagSet {
	fs := flag.NewFlagSet(action, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	switch action {
	case "list":
		fs.StringVar(&f.status, "status", contract.ProposalStatusPending, "filter status: pending, approved, dismissed, or all")
	case "approve":
		fs.StringVar(&f.scope, "scope", "", "override scope: global or workspace")
		fs.StringVar(&f.slug, "slug", "", "override rule slug")
		fs.StringVar(&f.desc, "description", "", "override one-line summary")
		fs.BoolVar(&f.required, "required", true, "override required flag")
		fs.StringVar(&f.priority, "priority", "", "override priority: high, normal, or low")
		fs.StringVar(&f.body, "body", "", "override rule Markdown body")
		fs.Func("path", "override path globs (repeatable)", func(v string) error {
			f.paths = append(f.paths, v)
			return nil
		})
	}
	return fs
}

func proposalsList(ctx context.Context, c *client.Client, args []string) (any, error) {
	var f proposalFlags
	if err := parseNoPositional(f.flagSet("list"), args); err != nil {
		return nil, err
	}
	status := strings.TrimSpace(f.status)
	if status == "all" {
		status = ""
	}
	switch status {
	case "", contract.ProposalStatusPending, contract.ProposalStatusApproved, contract.ProposalStatusDismissed:
		return c.RuleProposals(ctx, status)
	default:
		return nil, fmt.Errorf("%w: --status must be pending, approved, dismissed, or all", ErrUsage)
	}
}

func proposalsApprove(ctx context.Context, c *client.Client, args []string) (any, error) {
	id, rest, err := requireLeadingSlug("rules proposals approve ID", args)
	if err != nil {
		return nil, err
	}
	var f proposalFlags
	fs := f.flagSet("approve")
	if err := parseNoPositional(fs, rest); err != nil {
		return nil, err
	}
	ov := contract.ApproveProposal{Scope: f.scope, Slug: f.slug, Priority: f.priority}
	if flagVisited(fs, "description") {
		ov.Description = &f.desc
	}
	if flagVisited(fs, "required") {
		ov.Required = &f.required
	}
	if flagVisited(fs, "body") {
		ov.Body = &f.body
	}
	if flagVisited(fs, "path") {
		paths := append([]string(nil), f.paths...)
		ov.Paths = &paths
	}
	return c.ApproveRuleProposal(ctx, id, ov)
}

func proposalsDismiss(ctx context.Context, c *client.Client, args []string) (any, error) {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" || strings.HasPrefix(args[0], "-") {
		return nil, fmt.Errorf("%w: use rules proposals dismiss ID", ErrUsage)
	}
	return c.DismissRuleProposal(ctx, args[0])
}
