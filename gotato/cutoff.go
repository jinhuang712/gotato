package gotato

import "github.com/jinhuang712/gotato/core"

// cutOffReply is what a Turn keeps of a reply whose stream broke: the text
// received so far, marked StopReasonCutOff, or no Message when no text arrived.
// Reasoning and Tool calls are left out: a provider takes reasoning back only
// whole and signed, and a Tool call that is never answered cannot be sent.
func cutOffReply(partial core.Message) core.Message {
	parts := make([]core.ContentPart, 0, len(partial.Parts))
	for _, part := range partial.Parts {
		if part.Kind == core.ContentKindText && part.Text != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return core.Message{}
	}
	return core.Message{ID: partial.ID, RunID: partial.RunID, Role: core.RoleAssistant, Parts: coalesceDeltas(parts), StopReason: core.StopReasonCutOff, Model: partial.Model}
}
