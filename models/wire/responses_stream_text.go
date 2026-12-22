package wire

import (
	"github.com/jinhuang712/gotato/models"
)

// The phases the provider names a message item by.
const (
	responsesCommentary  = "commentary"
	responsesFinalAnswer = "final_answer"
)

// responsesPhase is the phase an item's name of it means, or empty for an item
// that names none, or one this wire does not know.
func responsesPhase(name string) models.TextPhase {
	switch name {
	case responsesCommentary:
		return models.TextPhaseCommentary
	case responsesFinalAnswer:
		return models.TextPhaseAnswer
	}
	return ""
}

// responsesTexts are the message items of one reply by output index, as far
// as they streamed.
type responsesTexts map[int]responsesMessageState

// responsesMessageState is what is known of a message item before it is
// finished: the phase it named as it began, and that some of its text came.
type responsesMessageState struct {
	phase    models.TextPhase
	streamed bool
}

// open notes the phase an item names as it begins.
func (t responsesTexts) open(index int, item responsesOutputItem) {
	t[index] = responsesMessageState{phase: responsesPhase(item.Phase)}
}

// delta is the event of a piece of an item's text.
func (t responsesTexts) delta(event responsesEvent) []models.ModelEvent {
	if event.Delta == "" {
		return nil
	}
	state := t[event.OutputIndex]
	state.streamed = true
	t[event.OutputIndex] = state
	return []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: event.Delta, Phase: state.phase}}
}

// finish is what a finished message item adds to what streamed of it: its text
// when none streamed, or its phase when the item named none as it began.
func (t responsesTexts) finish(index int, item responsesOutputItem) []models.ModelEvent {
	phase := responsesPhase(item.Phase)
	if t[index].streamed {
		if phase == "" || t[index].phase != "" {
			return nil
		}
		return []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Phase: phase}}
	}
	var out []models.ModelEvent
	for _, content := range item.Content {
		if content.Type == "output_text" && content.Text != "" {
			out = append(out, models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: content.Text, Phase: phase})
		}
	}
	return out
}
