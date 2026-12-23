package cli

import (
	"context"
	"flag"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// proposalStatusAll is the word for the proposals of every status, which the
// Daemon is asked for with none.
const proposalStatusAll = "all"

func proposalOperations() []operation {
	return []operation{
		listProposalsOperation(),
		approveProposalOperation(),
		{
			path: "rules proposals dismiss", args: []argument{required("ID")}, effect: "edit", out: object("id status"), example: `"$id"`,
			summary: "Dismiss a pending rule proposal without changing rule files.",
			note:    "Get proposal IDs from rules proposals list.",
			run: func(ctx context.Context, in *input) error {
				return in.ask(ctx, func(c *client.Client) (any, error) { return c.DismissRuleProposal(ctx, in.arg(0)) })
			},
		},
	}
}

func listProposalsOperation() operation {
	var status string
	return operation{
		path: "rules proposals list", form: "[--status pending|approved|dismissed|all]",
		flags: func(f *flag.FlagSet) {
			f.StringVar(&status, "status", contract.ProposalStatusPending, "filter status: pending, approved, dismissed, or all")
		},
		effect: effectRead, out: object("proposals problems?"), example: "--status pending",
		summary: "List queued rule proposals from the remember tool.",
		note:    "Defaults to pending proposals awaiting approval.",
		run: func(ctx context.Context, in *input) error {
			asked := strings.TrimSpace(status)
			known := []string{"", proposalStatusAll, contract.ProposalStatusPending, contract.ProposalStatusApproved, contract.ProposalStatusDismissed}
			if !slices.Contains(known, asked) {
				return usagef("--status must be pending, approved, dismissed, or all")
			}
			if asked == proposalStatusAll {
				asked = ""
			}
			return in.ask(ctx, func(c *client.Client) (any, error) { return c.RuleProposals(ctx, asked) })
		},
	}
}

func approveProposalOperation() operation {
	var (
		change     contract.ApproveProposal
		desc, body string
		hard       bool
		paths      []string
	)
	return operation{
		path: "rules proposals approve", form: "ID [--body TEXT] [--priority LEVEL]", args: []argument{required("ID")},
		flags: func(f *flag.FlagSet) {
			f.StringVar(&change.Scope, "scope", "", "override scope: global or workspace")
			f.StringVar(&change.Slug, "slug", "", "override rule slug")
			f.StringVar(&desc, "description", "", "override one-line summary")
			f.BoolVar(&hard, "required", true, "override required flag")
			f.StringVar(&change.Priority, "priority", "", "override priority: high, normal, or low")
			f.StringVar(&body, "body", "", "override rule Markdown body")
			f.Var(repeated{values: &paths}, "path", "override path globs (repeatable)")
		},
		effect: "edit", out: object("proposal rule"), example: `"$id"`,
		summary: "Approve a pending rule proposal and write the rule file.",
		note:    "Optional flags override fields before writing. Returns conflict if the file changed on disk.",
		run: func(ctx context.Context, in *input) error {
			change.Description = ifGiven(in, "description", &desc)
			change.Required = ifGiven(in, "required", &hard)
			change.Body = ifGiven(in, "body", &body)
			change.Paths = ifGiven(in, "path", &paths)
			return in.ask(ctx, func(c *client.Client) (any, error) { return c.ApproveRuleProposal(ctx, in.arg(0), change) })
		},
	}
}

// ifGiven is value when the person gave the flag, and nil else, which leaves
// the proposal as it is.
func ifGiven[T any](in *input, name string, value *T) *T {
	if !in.given(name) {
		return nil
	}
	return value
}
