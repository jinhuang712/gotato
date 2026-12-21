package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

const sendDescription = "Send a message to another Session in the same collaboration group and return immediately. " +
	"delivery chooses how it enters a running target: steer (default, next turn boundary), interrupt (cut current model call), or queue (after current run settles). " +
	"expect chooses notify_only (default, one-way) or must_respond (asks recipient to reply via send)."

// sendTool builds the Harness's cross-session send tool.
func (h *Harness) sendTool() models.Tool {
	schema, err := models.NewFuncTool(contract.ToolSend, sendDescription,
		func(context.Context, contract.SendArgs) (string, error) { return "", nil })
	if err != nil {
		panic(fmt.Sprintf("harness: build %s: %v", contract.ToolSend, err))
	}
	spec := schema.Spec()
	spec.Effect = models.ToolEffectDestructive
	spec.Sequential = false
	return &proxyTool{spec: spec, run: h.runSend}
}

type validatedSend struct {
	to       string
	message  string
	delivery string
	kind     host.MessageKind
	expect   string
}

func (h *Harness) runSend(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if h.isDraining() {
		return failedToolResult("Cannot send: the daemon is shutting down."), nil
	}
	if h.SubagentsDisabled(use.SessionID) {
		return failedToolResult("Subagents are disabled for this session."), nil
	}
	var args contract.SendArgs
	if err := json.Unmarshal(use.Arguments, &args); err != nil {
		return failedToolResult("Invalid send arguments: " + err.Error()), nil
	}
	callerID := string(use.SessionID)
	req, errMsg := validateSend(callerID, args)
	if errMsg != "" {
		return failedToolResult(errMsg), nil
	}
	if errMsg := h.authorizeSend(ctx, callerID, req.to); errMsg != "" {
		return failedToolResult(errMsg), nil
	}
	if h.isHumanStopped(ctx, req.to) {
		return failedToolResult(fmt.Sprintf("Target session %s was stopped by the user; wait for the user to resume it.", req.to)), nil
	}
	if !h.orch.takeAutoActivity(req.to) {
		return failedToolResult(fmt.Sprintf("Target session %s reached the autonomous activity limit (%d) without human input.", req.to, maxAutoActivity)), nil
	}
	return h.dispatchSend(ctx, callerID, req), nil
}

func validateSend(callerID string, args contract.SendArgs) (validatedSend, string) {
	to := strings.TrimSpace(args.To)
	if to == "" {
		return validatedSend{}, "to (target session_id) is required."
	}
	if to == callerID {
		return validatedSend{}, "cannot send a message to the same session."
	}
	msg := strings.TrimSpace(args.Message)
	if msg == "" {
		return validatedSend{}, "message is required."
	}
	delivery := strings.TrimSpace(args.Delivery)
	if delivery == "" {
		delivery = contract.SendDeliverySteer
	}
	kind, ok := messageKindForDelivery(delivery)
	if !ok {
		return validatedSend{}, fmt.Sprintf("invalid delivery %q; use steer, interrupt, or queue.", delivery)
	}
	expect := strings.TrimSpace(args.Expect)
	if expect == "" {
		expect = contract.SendExpectNotifyOnly
	}
	if expect != contract.SendExpectNotifyOnly && expect != contract.SendExpectMustRespond {
		return validatedSend{}, fmt.Sprintf("invalid expect %q; use notify_only or must_respond.", expect)
	}
	return validatedSend{to: to, message: msg, delivery: delivery, kind: kind, expect: expect}, ""
}

func messageKindForDelivery(delivery string) (host.MessageKind, bool) {
	switch delivery {
	case contract.SendDeliverySteer:
		return host.MessageKindSteer, true
	case contract.SendDeliveryInterrupt:
		return host.MessageKindInterrupt, true
	case contract.SendDeliveryQueue:
		return host.MessageKindFollowUp, true
	default:
		return "", false
	}
}

func (h *Harness) authorizeSend(ctx context.Context, callerID, targetID string) string {
	caller, err := h.facts(ctx, callerID)
	if err != nil {
		return "Cannot read caller session: " + err.Error()
	}
	target, err := h.facts(ctx, targetID)
	if err != nil {
		if isNotFound(err) {
			return fmt.Sprintf("Target session %s does not exist.", targetID)
		}
		return "Cannot read target session: " + err.Error()
	}
	// [CONTRACT] Only Sessions in the same collaboration group can message each other.
	if caller.collabGroup == "" || target.collabGroup == "" || caller.collabGroup != target.collabGroup {
		return fmt.Sprintf("Target session %s is not in the same collaboration group.", targetID)
	}
	return ""
}

func (h *Harness) dispatchSend(ctx context.Context, callerID string, req validatedSend) models.ToolResult {
	framed := contract.FormatAgentMessage(callerID, req.expect, req.message)
	meta := map[string]string{
		contract.MetaTarget:   req.to,
		contract.MetaDelivery: req.delivery,
		contract.MetaExpect:   req.expect,
	}
	msgID, err := h.deliverToSession(ctx, req.to, req.kind, framed)
	if err != nil {
		return failedToolResult(fmt.Sprintf("Failed to deliver to %s: %v", req.to, err))
	}
	text := fmt.Sprintf("Delivered to %s (target was idle; started new run, %s).", req.to, req.expect)
	if msgID != "" {
		text = fmt.Sprintf("Delivered to %s (queued as %s, %s, message %s).", req.to, req.delivery, req.expect, msgID)
	}
	return models.ToolResult{
		Status:   models.ToolResultStatusOK,
		Metadata: meta,
		Content:  []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
	}
}
