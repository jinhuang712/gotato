package wire

import "github.com/jinhuang712/gotato/models"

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

// responsesMessageState is what is known of a message item before it is
// finished: the phase it named as it began, and that some of its text came.
type responsesMessageState struct {
	phase    models.TextPhase
	streamed bool
}

// messageAt returns the message item at an output index, starting one if there
// is none.
func (d *responsesDecoder) messageAt(index int) *responsesMessageState {
	message := d.messages[index]
	if message == nil {
		message = &responsesMessageState{}
		d.messages[index] = message
	}
	return message
}

// messageDone takes a finished message. It adds the text when none of it
// streamed, or the phase when the item named none as it began.
func (d *responsesDecoder) messageDone(index int, item responsesOutputItem) {
	message, phase := d.messageAt(index), responsesPhase(item.Phase)
	if message.streamed {
		if phase != "" && message.phase == "" {
			d.phase(phase)
		}
		return
	}
	for _, content := range item.Content {
		switch content.Type {
		case "output_text":
			d.text(content.Text, phase)
		case "refusal":
			d.text(content.Refusal, phase)
		}
	}
}
