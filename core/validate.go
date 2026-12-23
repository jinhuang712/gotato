package core

import (
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// validateUserMessage checks that the message of a Prompt, a Steer, an
// Interrupt or a FollowUp is a user message with content.
func validateUserMessage(message models.Message, operation string) error {
	if message.Role != models.RoleUser {
		return runtimeError(models.CodeInvalidArgument, operation, operation+" message must have role user", nil)
	}
	if !hasContent(message) {
		return runtimeError(models.CodeInvalidArgument, operation, operation+" message is empty", nil)
	}
	return nil
}

// hasContent reports whether at least one Part carries substance: data, or text
// that is not blank.
func hasContent(message models.Message) bool {
	return slices.ContainsFunc(message.Parts, func(part models.ContentPart) bool {
		return len(part.Data) > 0 || strings.TrimSpace(part.Text) != ""
	})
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
	for _, message := range slices.Backward(messages) {
		if message.StopReason == models.StopReasonCutOff {
			continue
		}
		switch message.Role {
		case models.RoleUser, models.RoleToolResult, models.RoleNotice:
			return nil
		}
		break
	}
	return runtimeError(models.CodeInvalidState, "Continue", "transcript does not end in a Model-continuable state", nil)
}
