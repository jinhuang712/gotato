package contract

import "time"

// ExperimentalFile holds optional experimental feature flags under GlobalDir.
const ExperimentalFile = "experimental.json"

// ToolRemember is the ID of the experimental non-blocking rule proposal tool.
const ToolRemember = "remember"

// Rule scopes, priorities and proposal actions/statuses.
const (
	RuleScopeGlobal    = "global"
	RuleScopeWorkspace = "workspace"

	RulePriorityHigh   = "high"
	RulePriorityNormal = "normal"
	RulePriorityLow    = "low"

	ProposalActionCreate  = "create"
	ProposalActionUpdate  = "update"
	ProposalActionDisable = "disable"

	ProposalStatusPending   = "pending"
	ProposalStatusApproved  = "approved"
	ProposalStatusDismissed = "dismissed"
)

// ExperimentalFlags holds the person's experimental feature toggles.
type ExperimentalFlags struct {
	// Remember enables the /remember slash command and the remember tool.
	Remember bool `json:"remember"`
}

// ExperimentalState is the answer of GET and POST RouteExperimental.
type ExperimentalState struct {
	Flags    ExperimentalFlags `json:"flags"`
	Problems []string          `json:"problems,omitempty"`
}

// SetExperimental is the body of POST RouteExperimental. Nil fields stay unchanged.
type SetExperimental struct {
	Remember *bool `json:"remember,omitempty"`
}

// AtomicRuleInfo is one atomic rule, which is one file. Its Layer is the Scope a
// SaveRule names it by, its Source the folder of that layer, and its Slug the
// name of its file there, which RememberArgs calls the ID. Key names it among
// the rules of every layer. Hash is of what the rule says, and Revision of the
// whole file, which a change must still find.
type AtomicRuleInfo struct {
	Key   string `json:"key"`
	Slug  string `json:"slug"`
	Layer string `json:"layer"`
	// Source is the folder the rule belongs to, and Path is its file.
	Source      string   `json:"source"`
	Path        string   `json:"path"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required"`
	Priority    string   `json:"priority"`
	Enabled     bool     `json:"enabled"`
	Paths       []string `json:"paths,omitempty"`
	Body        string   `json:"body"`
	Bytes       int64    `json:"bytes"`
	Hash        string   `json:"hash"`
	Revision    string   `json:"revision"`
}

// AtomicRuleList is the answer of GET RouteRules.
type AtomicRuleList struct {
	Workspace string           `json:"workspace,omitempty"`
	Rules     []AtomicRuleInfo `json:"rules"`
	Problems  []string         `json:"problems,omitempty"`
}

// SaveRule is the body of POST RouteRules for creating or updating one atomic rule.
type SaveRule struct {
	Scope            string   `json:"scope"`
	Workspace        string   `json:"workspace,omitempty"`
	Slug             string   `json:"slug"`
	Description      string   `json:"description,omitempty"`
	Required         *bool    `json:"required,omitempty"`
	Priority         string   `json:"priority,omitempty"`
	Enabled          *bool    `json:"enabled,omitempty"`
	Paths            []string `json:"paths,omitempty"`
	Body             string   `json:"body"`
	ExpectedRevision *string  `json:"expected_revision,omitempty"`
}

// SetRuleEnabled is the body of POST RouteRule for toggling enabled on an atomic rule.
type SetRuleEnabled struct {
	Scope            string  `json:"scope"`
	Workspace        string  `json:"workspace,omitempty"`
	Enabled          *bool   `json:"enabled"`
	ExpectedRevision *string `json:"expected_revision,omitempty"`
}

// RememberArgs are the arguments of ToolRemember.
type RememberArgs struct {
	ToolCallRecapArgs

	Action      string   `json:"action" enum:"create,update,disable" description:"Whether to create a new rule, update an existing rule, or disable an existing rule"`
	ID          string   `json:"id" description:"Rule slug (single filename stem using ASCII letters, digits, '-', '_' or '.')"`
	Scope       string   `json:"scope" enum:"global,workspace" description:"global for preferences across all sessions; workspace for rules specific to the current folder or named Workspace"`
	Description string   `json:"description,omitempty" description:"Optional concise one-line summary of the rule"`
	Required    *bool    `json:"required,omitempty" description:"Default: true. True for hard constraints; false for soft preferences"`
	Priority    string   `json:"priority,omitempty" enum:"high,normal,low" description:"Default: normal. Relative precedence within the same required group"`
	Paths       []string `json:"paths,omitempty" description:"Optional glob patterns (e.g. '**/*.go'); omit for always-on rules"`
	Body        string   `json:"body,omitempty" description:"Markdown instruction body (required for create and update)"`
	Reason      string   `json:"reason,omitempty" description:"One short sentence to the user, as 'you', on why you suggest this rule"`
}

// RuleProposal is one queued rule change awaiting human approval.
type RuleProposal struct {
	ID          string   `json:"id"`
	SessionID   string   `json:"session_id,omitempty"`
	Workspace   string   `json:"workspace,omitempty"`
	Scope       string   `json:"scope"`
	Slug        string   `json:"slug"`
	Action      string   `json:"action"`
	Status      string   `json:"status"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required"`
	Priority    string   `json:"priority"`
	Enabled     *bool    `json:"enabled,omitempty"`
	Paths       []string `json:"paths,omitempty"`
	Body        string   `json:"body,omitempty"`
	// Was is the Body of the rule that an update puts Body in the place of, as
	// it read at ExpectedRevision.
	Was              string    `json:"was,omitempty"`
	Reason           string    `json:"reason,omitempty"`
	ExpectedRevision *string   `json:"expected_revision,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// RuleProposalList is the answer of GET RouteRuleProposals.
type RuleProposalList struct {
	Proposals []RuleProposal `json:"proposals"`
	Problems  []string       `json:"problems,omitempty"`
}

// ApproveProposal carries optional user edits when approving a pending proposal.
type ApproveProposal struct {
	Scope       string    `json:"scope,omitempty"`
	Slug        string    `json:"slug,omitempty"`
	Description *string   `json:"description,omitempty"`
	Required    *bool     `json:"required,omitempty"`
	Priority    string    `json:"priority,omitempty"`
	Paths       *[]string `json:"paths,omitempty"`
	Body        *string   `json:"body,omitempty"`
}

// ApprovedProposal is the answer of POST RouteRuleProposalApprove.
type ApprovedProposal struct {
	Proposal RuleProposal   `json:"proposal"`
	Rule     AtomicRuleInfo `json:"rule"`
}
