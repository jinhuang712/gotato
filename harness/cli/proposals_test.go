package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func TestProposalsCommandsRouteToDaemon(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotQuery string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.RawQuery
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		switch r.URL.Path {
		case contract.RouteRuleProposals:
			_ = json.NewEncoder(w).Encode(contract.RuleProposalList{Proposals: []contract.RuleProposal{{ID: "rp_1", Status: contract.ProposalStatusPending}}})
		case "/daemon/v1/rule-proposals/rp_1/approve":
			_ = json.NewEncoder(w).Encode(contract.ApprovedProposal{Proposal: contract.RuleProposal{ID: "rp_1", Status: contract.ProposalStatusApproved}})
		case "/daemon/v1/rule-proposals/rp_1/dismiss":
			_ = json.NewEncoder(w).Encode(contract.RuleProposal{ID: "rp_1", Status: contract.ProposalStatusDismissed})
		}
	}))
	defer srv.Close()
	c := client.New(client.Config{BaseURL: srv.URL})
	ctx := context.Background()

	if _, err := proposalsCommand(ctx, c, []string{"list"}); err != nil {
		t.Fatalf("proposals list: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != contract.RouteRuleProposals || gotQuery != "status=pending" {
		t.Fatalf("list hit %s %s?%s", gotMethod, gotPath, gotQuery)
	}

	if _, err := proposalsCommand(ctx, c, []string{"list", "--status", "all"}); err != nil {
		t.Fatalf("proposals list all: %v", err)
	}
	if gotQuery != "" {
		t.Fatalf("list all query = %q, want empty", gotQuery)
	}

	if _, err := proposalsCommand(ctx, c, []string{"approve", "rp_1", "--body", "Updated body.", "--priority", "high"}); err != nil {
		t.Fatalf("proposals approve: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/daemon/v1/rule-proposals/rp_1/approve" || gotBody["body"] != "Updated body." {
		t.Fatalf("approve hit %s %s body=%+v", gotMethod, gotPath, gotBody)
	}

	if _, err := proposalsCommand(ctx, c, []string{"dismiss", "rp_1"}); err != nil {
		t.Fatalf("proposals dismiss: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/daemon/v1/rule-proposals/rp_1/dismiss" {
		t.Fatalf("dismiss hit %s %s", gotMethod, gotPath)
	}
}
