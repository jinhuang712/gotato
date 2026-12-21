package protocol_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/protocol"
	"github.com/jinhuang712/gotato/models"
)

func TestRememberToolPassesArgsAndHandlesErrors(t *testing.T) {
	t.Parallel()
	var gotSession models.SessionID
	var gotArgs contract.RememberArgs
	tool := protocol.Remember(func(_ context.Context, session models.SessionID, args contract.RememberArgs) (string, error) {
		gotSession = session
		gotArgs = args
		if args.ID == "fail" {
			return "", errors.New("disabled")
		}
		return "Queued proposal p-1.", nil
	})
	if tool.Spec().ID != contract.ToolRemember {
		t.Fatalf("Spec().ID = %q, want %q", tool.Spec().ID, contract.ToolRemember)
	}

	raw, _ := json.Marshal(contract.RememberArgs{
		Action: contract.ProposalActionCreate,
		ID:     "no-emoji",
		Scope:  contract.RuleScopeGlobal,
		Body:   "Do not use emoji.",
	})
	res, err := tool.Execute(context.Background(), models.ToolUse{SessionID: "s-1", Arguments: raw}, nil)
	if err != nil || res.Status != models.ToolResultStatusOK {
		t.Fatalf("Execute ok: res=%+v err=%v", res, err)
	}
	if gotSession != "s-1" || gotArgs.ID != "no-emoji" || !strings.Contains(models.TextOf(models.Message{Parts: res.Content}), "p-1") {
		t.Fatalf("unexpected capture: session=%q args=%+v res=%+v", gotSession, gotArgs, res)
	}

	badRaw, _ := json.Marshal(contract.RememberArgs{Action: contract.ProposalActionCreate, ID: "fail", Scope: contract.RuleScopeGlobal})
	res, err = tool.Execute(context.Background(), models.ToolUse{SessionID: "s-1", Arguments: badRaw}, nil)
	if err != nil || res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, "disabled") {
		t.Fatalf("Execute failed: res=%+v err=%v", res, err)
	}

	res, err = tool.Execute(context.Background(), models.ToolUse{SessionID: "s-1", Arguments: json.RawMessage(`{bad`)}, nil)
	if err != nil || res.Status != models.ToolResultStatusFailed {
		t.Fatalf("Execute invalid JSON: res=%+v err=%v", res, err)
	}
}
