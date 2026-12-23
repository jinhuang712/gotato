// Package proposals manages the Daemon's durable non-blocking queue of rule
// change proposals created by the experimental remember tool.
package proposals

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
)

// Sentinel errors returned by proposal queue operations.
var (
	// ErrNotFound reports that no proposal exists with the requested ID.
	ErrNotFound = errors.New("proposals: not found")
	// ErrInvalid reports malformed proposal input, scope, action, or rule fields.
	ErrInvalid = errors.New("proposals: invalid")
	// ErrConflict reports a concurrent rule modification, duplicate rule, or
	// already-settled proposal.
	ErrConflict = errors.New("proposals: conflict")
)

const proposalIDBytes = 8

// EnqueueRequest is the validated input to queue one rule proposal.
type EnqueueRequest struct {
	SessionID string
	Workspace string
	// Folders are the folders that Workspace binds when it is a named one: a
	// Session in it is given their rules as well.
	Folders []string
	Args    contract.RememberArgs
}

func resolveTarget(scope, globalDir, workspace string) (rules.Layer, string, error) {
	switch scope {
	case contract.RuleScopeGlobal:
		if strings.TrimSpace(globalDir) == "" {
			return "", "", fmt.Errorf("%w: no global configuration directory is configured", ErrInvalid)
		}
		return rules.LayerGlobal, globalDir, nil
	case contract.RuleScopeWorkspace:
		if strings.TrimSpace(workspace) == "" {
			return "", "", fmt.Errorf("%w: workspace-scoped rule requires a bound folder or named Workspace; use scope \"global\" for unbound conversations", ErrInvalid)
		}
		return rules.LayerWorkspace, workspace, nil
	default:
		return "", "", fmt.Errorf("%w: unsupported scope %q (want global or workspace)", ErrInvalid, scope)
	}
}

func normalizePriority(raw string) (rules.Priority, error) {
	p := rules.Priority(strings.TrimSpace(raw))
	if p == "" {
		return rules.PriorityNormal, nil
	}
	if !rules.ValidatePriority(p) {
		return "", fmt.Errorf("%w: unsupported priority %q (want high, normal, or low)", ErrInvalid, raw)
	}
	return p, nil
}

func validatePaths(paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	out := make([]string, len(paths))
	for i, pat := range paths {
		if err := rules.ValidateGlob(pat); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		out[i] = pat
	}
	return out, nil
}

// sameRule reports whether two proposals change the same rule file.
func sameRule(a, b contract.RuleProposal) bool {
	return a.Scope == b.Scope && a.Slug == b.Slug && (a.Scope == contract.RuleScopeGlobal || a.Workspace == b.Workspace)
}

func samePendingProposal(a, b contract.RuleProposal) bool {
	return a.Status == contract.ProposalStatusPending &&
		a.Scope == b.Scope &&
		a.Workspace == b.Workspace &&
		a.Slug == b.Slug &&
		a.Action == b.Action &&
		a.Description == b.Description &&
		a.Required == b.Required &&
		a.Priority == b.Priority &&
		boolPtrEqual(a.Enabled, b.Enabled) &&
		slices.Equal(a.Paths, b.Paths) &&
		a.Body == b.Body &&
		strPtrEqual(a.ExpectedRevision, b.ExpectedRevision)
}

func boolPtrEqual(a, b *bool) bool {
	if a == nil || b == nil {
		return proposalEnabledVal(a) == proposalEnabledVal(b)
	}
	return *a == *b
}

func proposalEnabledVal(v *bool) bool {
	return v == nil || *v
}

func strPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func newProposalID() string {
	var raw [proposalIDBytes]byte
	_, _ = rand.Read(raw[:])
	return "rp_" + hex.EncodeToString(raw[:])
}

// RuleInfo converts a parsed rules.Rule into its wire contract DTO.
func RuleInfo(r rules.Rule) contract.AtomicRuleInfo {
	return contract.AtomicRuleInfo{
		Key:         r.Key,
		Slug:        r.Slug,
		Layer:       string(r.Layer),
		Source:      r.Source,
		Path:        r.Path,
		Description: r.Description,
		Required:    r.Required,
		Priority:    string(r.Priority),
		Enabled:     r.Enabled,
		Paths:       slices.Clone(r.Paths),
		Body:        r.Body,
		Bytes:       r.Bytes,
		Hash:        r.Hash,
		Revision:    r.Revision,
	}
}
