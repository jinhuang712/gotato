package proposals

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/harness/rules"
)

// EnqueueRequest is what the Agent of a Session proposes, as it wrote it.
type EnqueueRequest struct {
	SessionID string
	Workspace string
	// Folders are the folders that Workspace binds when it is a named one: a
	// Session in it is given their rules as well.
	Folders []string
	Args    contract.RememberArgs
}

// drafts make the rule an action proposes of its arguments and of the rule that
// is held, nil when there is none.
var drafts = map[string]func(args contract.RememberArgs, held *rules.Rule) (rules.Rule, error){
	contract.ProposalActionCreate:  draftCreate,
	contract.ProposalActionUpdate:  draftUpdate,
	contract.ProposalActionDisable: draftDisable,
}

// candidate is the proposal that req asks for, beside the rule as it is on disk.
func (s *Store) candidate(req EnqueueRequest) (contract.RuleProposal, error) {
	args := req.Args
	draft, ok := drafts[args.Action]
	if !ok {
		return contract.RuleProposal{}, invalid("unsupported action %q (want create, update, or disable)", args.Action)
	}
	args.ID = strings.TrimSpace(args.ID)
	if err := rules.ValidateSlug(args.ID); err != nil {
		return contract.RuleProposal{}, invalid("%s", refusal.Text(err))
	}
	dir, err := rules.DirFor(args.Scope, s.globalDir, req.Workspace)
	if err != nil {
		return contract.RuleProposal{}, refusedField(err)
	}
	if args.Scope == contract.RuleScopeWorkspace {
		if dir, err = holderOf(args.ID, dir, req.Folders); err != nil {
			return contract.RuleProposal{}, err
		}
		req.Workspace = dir.Source()
	}
	held, err := heldIn(dir, args.ID)
	if err != nil {
		return contract.RuleProposal{}, err
	}
	want, err := draft(args, held)
	if err != nil {
		return contract.RuleProposal{}, err
	}
	now := time.Now().UTC()
	p := proposalOf(args.Scope, want)
	p.ID, p.SessionID, p.Workspace = newProposalID(), req.SessionID, req.Workspace
	p.Slug, p.Action, p.Status = args.ID, args.Action, contract.ProposalStatusPending
	p.Reason = strings.TrimSpace(args.Reason)
	p.CreatedAt, p.UpdatedAt = now, now
	p.ExpectedRevision = new(string)
	if held != nil {
		p.ExpectedRevision = &held.Revision
	}
	if args.Action == contract.ProposalActionUpdate {
		p.Was = held.Body
	}
	return p, nil
}

// heldIn is the rule slug of dir, or nil when there is none.
func heldIn(dir rules.Dir, slug string) (*rules.Rule, error) {
	held, err := dir.Get(slug)
	if errors.Is(err, rules.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &held, nil
}

// holderOf is the one of the directory own of a Workspace and of the folders it
// binds that holds the rule slug, or own when none does.
func holderOf(slug string, own rules.Dir, folders []string) (rules.Dir, error) {
	holds := func(dir rules.Dir) bool {
		_, err := dir.Get(slug)
		return !errors.Is(err, rules.ErrNotFound)
	}
	if len(folders) == 0 || holds(own) {
		return own, nil
	}
	var holders []rules.Dir
	var names []string
	for _, folder := range folders {
		dir, err := rules.DirOf(rules.LayerWorkspace, folder)
		if err != nil {
			return rules.Dir{}, refusedField(err)
		}
		if holds(dir) {
			holders, names = append(holders, dir), append(names, folder)
		}
	}
	switch len(holders) {
	case 0:
		return own, nil
	case 1:
		return holders[0], nil
	}
	return rules.Dir{}, conflict("more than one folder of this workspace has a rule %q: %s; ask the user which file to change", slug, strings.Join(names, ", "))
}

func draftCreate(args contract.RememberArgs, held *rules.Rule) (rules.Rule, error) {
	if held != nil {
		return rules.Rule{}, conflict("rule %q already exists in %s; use action \"update\"", args.ID, args.Scope)
	}
	return changed(rules.Rule{Required: true, Priority: rules.PriorityNormal, Enabled: true}, args)
}

func draftUpdate(args contract.RememberArgs, held *rules.Rule) (rules.Rule, error) {
	if held == nil {
		return rules.Rule{}, notFound("rule %q does not exist in %s; use action \"create\"", args.ID, args.Scope)
	}
	return changed(*held, args)
}

func draftDisable(args contract.RememberArgs, held *rules.Rule) (rules.Rule, error) {
	if held == nil {
		return rules.Rule{}, notFound("rule %q does not exist in %s", args.ID, args.Scope)
	}
	if !held.Enabled {
		return rules.Rule{}, conflict("rule %q in %s is already disabled", args.ID, args.Scope)
	}
	off := *held
	off.Enabled = false
	return off, nil
}

// changed is r with the body and with the fields that args gives.
func changed(r rules.Rule, args contract.RememberArgs) (rules.Rule, error) {
	r.Body = strings.TrimSpace(args.Body)
	if r.Body == "" {
		return rules.Rule{}, invalid("body is required for %s", args.Action)
	}
	if strings.TrimSpace(args.Priority) != "" {
		priority, err := rules.ParsePriority(args.Priority)
		if err != nil {
			return rules.Rule{}, refusedField(err)
		}
		r.Priority = priority
	}
	if args.Paths != nil {
		if err := rules.ValidateGlobs(args.Paths); err != nil {
			return rules.Rule{}, refusedField(err)
		}
		r.Paths = narrowing(args.Paths)
	}
	if args.Required != nil {
		r.Required = *args.Required
	}
	if description := strings.TrimSpace(args.Description); description != "" {
		r.Description = description
	}
	return r, nil
}

// narrowing are the globs a model proposed, or none when one of them matches
// every file. That one says that the rule holds everywhere, so the rule is always
// on: as a path-scoped rule it would stay out of a conversation that touches no
// file.
func narrowing(globs []string) []string {
	if slices.ContainsFunc(globs, func(glob string) bool { return glob == "*" || glob == "**" || glob == "**/*" }) {
		return nil
	}
	return slices.Clone(globs)
}
