package proposals

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/models"
)

func proposeGlobal(t *testing.T, s *Store, workspace, slug, body string) (p contract.RuleProposal, known bool) {
	t.Helper()
	p, known, err := s.Enqueue(EnqueueRequest{SessionID: "s1", Workspace: workspace, Args: contract.RememberArgs{
		Action: contract.ProposalActionCreate, ID: slug, Scope: contract.RuleScopeGlobal, Priority: "High", Body: body,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return p, known
}

// A queue whose file cannot be read is a problem of the list and an error of
// every other call, never an empty queue. Its file stays as it is.
func TestAQueueThatCannotBeReadIsNotEmpty(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	path := filepath.Join(dataDir, queueFileName)
	const broken = `{"proposals": [`
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(dataDir, t.TempDir())
	list, err := s.List("")
	if err != nil || list.Proposals == nil || len(list.Problems) != 1 || list.Problems[0].Path != path || !strings.HasPrefix(list.Problems[0].Why, "invalid JSON: ") {
		t.Errorf("List = %+v, %v, want one problem that begins with the file", list, err)
	}
	_, got := s.Get("rp_1")
	_, approved := s.Approve("rp_1", contract.ApproveProposal{})
	_, dismissed := s.Dismiss("rp_1")
	_, _, queued := s.Enqueue(EnqueueRequest{Args: contract.RememberArgs{Action: contract.ProposalActionCreate, ID: "a", Scope: contract.RuleScopeGlobal, Body: "b"}})
	for call, err := range map[string]error{"Get": got, "Approve": approved, "Dismiss": dismissed, "Enqueue": queued} {
		if errors.Is(err, ErrNotFound) || !models.IsCode(err, models.CodeInvalidArgument) || !strings.Contains(err.Error(), path) {
			t.Errorf("%s = %v, want what is wrong with the file", call, err)
		}
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != broken {
		t.Errorf("the file became %q, %v", raw, err)
	}
}

// The same global rule proposed from two folders is one proposal.
func TestAGlobalRuleProposedFromTwoFoldersIsOneProposal(t *testing.T) {
	t.Parallel()
	for name, dataDir := range map[string]string{"on disk": t.TempDir(), "in memory": ""} {
		s := New(dataDir, t.TempDir())
		first, _ := proposeGlobal(t, s, t.TempDir(), "tone", "Be kind.")
		second, known := proposeGlobal(t, s, t.TempDir(), "tone", "Be kind.")
		if !known || second.ID != first.ID {
			t.Errorf("%s: the second is %+v, known %v, want the first", name, second, known)
		}
		if list, err := s.List(""); err != nil || len(list.Proposals) != 1 || first.Priority != string(rules.PriorityHigh) {
			t.Errorf("%s: List = %+v, %v", name, list, err)
		}
	}
}

// An approval that was cut off after its rule was written is answered as it was,
// and refused when it now asks for something else.
func TestACutOffApprovalIsAnsweredAsItWas(t *testing.T) {
	t.Parallel()
	body, other := "Be very kind.", "Be brief."
	for name, c := range map[string]struct {
		again contract.ApproveProposal
		want  error
	}{
		"nothing asked": {},
		"the same":      {again: contract.ApproveProposal{Body: &body}},
		"another":       {again: contract.ApproveProposal{Body: &other}, want: ErrConflict},
	} {
		globalDir := t.TempDir()
		s := New(t.TempDir(), globalDir)
		p, _ := proposeGlobal(t, s, "", "tone", "Be kind.")
		cutOffApproval(t, s, p.ID, func(p *contract.RuleProposal) { p.Body = body })
		save(t, "the rule of the approval", dirOf(t, rules.LayerGlobal, globalDir), "tone", rules.Rule{Required: true, Priority: rules.PriorityHigh, Enabled: true, Body: body})
		got, err := s.Approve(p.ID, c.again)
		if !errors.Is(err, c.want) || err == nil && (got.Rule.Body != body || got.Proposal.Status != contract.ProposalStatusApproved) {
			t.Errorf("%s: Approve = %+v, %v, want %v", name, got, err, c.want)
		}
		if settled, err := s.Get(p.ID); err != nil || settled.Status != contract.ProposalStatusApproved || settled.Body != body {
			t.Errorf("%s: the proposal is %+v, %v", name, settled, err)
		}
	}
}

// An approval that is sent again is answered as the one it was, whoever read the
// queue in between, for as long as its rule says the same.
func TestAnApprovalSentAgainIsAnsweredWhoeverReadBetween(t *testing.T) {
	t.Parallel()
	body, other := "Be very kind.", "Be brief."
	globalDir := t.TempDir()
	s := New(t.TempDir(), globalDir)
	const slug = "manners"
	p, _ := proposeGlobal(t, s, "", slug, "Say please.")
	cutOffApproval(t, s, p.ID, func(p *contract.RuleProposal) { p.Body = body })
	dir := dirOf(t, rules.LayerGlobal, globalDir)
	save(t, "the rule of the approval", dir, slug, rules.Rule{Required: true, Priority: rules.PriorityHigh, Enabled: true, Body: body})
	if _, err := s.List(""); err != nil {
		t.Fatal(err)
	}
	for _, again := range []contract.ApproveProposal{{}, {Body: &body}} {
		got, err := s.Approve(p.ID, again)
		if err != nil || got.Rule.Body != body || got.Proposal.Status != contract.ProposalStatusApproved {
			t.Errorf("Approve again = %+v, %v, want what it was", got, err)
		}
	}
	if _, err := s.Approve(p.ID, contract.ApproveProposal{Body: &other}); !errors.Is(err, ErrConflict) {
		t.Errorf("Approve of another text = %v, want ErrConflict", err)
	}
	if _, err := dir.SetEnabled(slug, rules.AnyRevision, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(p.ID, contract.ApproveProposal{}); !errors.Is(err, ErrConflict) {
		t.Errorf("Approve once the rule says something else = %v, want ErrConflict", err)
	}
}

// The oldest settled proposals go when there are too many, and a pending one
// stays.
func TestTheQueueKeepsWhatIsPending(t *testing.T) {
	t.Parallel()
	q := &queue{}
	q.entries = append(q.entries, queueEntry{ID: "pending", Status: contract.ProposalStatusPending})
	for _, id := range []string{"oldest", "older"} {
		q.entries = append(q.entries, queueEntry{ID: id, Status: contract.ProposalStatusDismissed})
	}
	for len(q.entries) < maxStoredItems+1 {
		q.entries = append(q.entries, queueEntry{Status: contract.ProposalStatusApproved})
	}
	q.trim()
	if len(q.entries) != maxStoredItems || q.entries[0].ID != "pending" || q.entries[1].ID != "older" {
		t.Errorf("%d are left, first %q and %q", len(q.entries), q.entries[0].ID, q.entries[1].ID)
	}
}
