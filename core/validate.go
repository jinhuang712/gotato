package core

import (
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// validatePrompt checks that a Prompt message is a user message with content.
func validatePrompt(message models.Message) error {
	if message.Role != models.RoleUser {
		return runtimeError(models.CodeInvalidArgument, "Prompt", "Prompt message must have role user", nil)
	}
	if !hasContent(message) {
		return runtimeError(models.CodeInvalidArgument, "Prompt", "Prompt message is empty", nil)
	}
	return nil
}

// validateControlMessage checks that a Steer, Interrupt or FollowUp message is
// a user message with content.
func validateControlMessage(message models.Message, operation string) error {
	if message.Role != models.RoleUser {
		return runtimeError(models.CodeInvalidArgument, operation, operation+" message must have role user", nil)
	}
	if !hasContent(message) {
		return runtimeError(models.CodeInvalidArgument, operation, operation+" message is empty", nil)
	}
	return nil
}

// hasContent reports whether at least one Part carries substance: non-blank
// text, or binary/JSON data. A Message made only of blank text Parts is empty.
func hasContent(message models.Message) bool {
	for _, part := range message.Parts {
		switch part.Kind {
		case models.ContentKindText, models.ContentKindReasoning:
			if strings.TrimSpace(part.Text) != "" {
				return true
			}
		default:
			if len(part.Data) > 0 || strings.TrimSpace(part.Text) != "" {
				return true
			}
		}
	}
	return false
}

// validateContinuable enforces that Continue never synthesizes user input: the
// transcript must already end where a Model can pick up.
func validateContinuable(messages []models.Message) error {
	if len(messages) == 0 {
		return runtimeError(models.CodeInvalidState, "Continue", "transcript is empty", nil)
	}
	// A reply cut off mid-stream that no notice follows is not sent, so
	// Continue asks the Model again from the Message before it. One with its
	// notice ends in that notice, and the Model goes on from the reply.
	last := len(messages) - 1
	for last >= 0 && messages[last].StopReason == models.StopReasonCutOff {
		last--
	}
	if last < 0 {
		return runtimeError(models.CodeInvalidState, "Continue", "transcript does not end in a Model-continuable state", nil)
	}
	switch messages[last].Role {
	case models.RoleUser, models.RoleToolResult, models.RoleNotice:
		return nil
	default:
		return runtimeError(models.CodeInvalidState, "Continue", "transcript does not end in a Model-continuable state", nil)
	}
}
