package wording

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Said is a message to a Session: the words of its sender, and what the harness
// knows of it. The model reads both in one text, and the harness and a Client
// read them here, so that words which look like the harness's stay the sender's.
type Said struct {
	// From is the sender, and nil when the person wrote the message.
	From *contract.Sender
	// Words are the sender's own.
	Words string
	// Files are handed over with the message, and Words name each by its mark.
	Files []contract.Attachment
}

// around is what the text of a message holds beside the words.
type around struct {
	From  *contract.Sender      `json:"from,omitempty"`
	Files []contract.Attachment `json:"files,omitempty"`
	// Before and After are how many bytes of the text stand before the words and
	// after them.
	Before int `json:"before,omitempty"`
	After  int `json:"after,omitempty"`
}

// metaSaid is the ContentPart.Metadata key of what stands around the words.
//
// [SECURITY] a Client names no Metadata in a request, so only the harness says who sent a message.
const metaSaid = "said"

// Written is the message as the model reads it: the words between before and
// after, which the harness tells the model with them, with a line for the sender
// and one for each file. Read gives the message back from the metadata, which is
// nil for words alone.
func (s Said) Written(before, after string) (text string, metadata map[string]string) {
	before += frameOf(s.From)
	after += fileLines(s.Files)
	words := s.Words
	if after != "" {
		words = strings.TrimRight(words, " \t\r\n")
	}
	if before != "" || after != "" || s.From != nil {
		// An around holds nothing that JSON cannot write.
		encoded, _ := json.Marshal(around{From: s.From, Files: s.Files, Before: len(before), After: len(after)})
		metadata = map[string]string{metaSaid: string(encoded)}
	}
	return before + words + after, metadata
}

// frameOf is the line that tells the model who sent a message, and what it may
// answer. The task of a caller has none: the rules before it say so.
func frameOf(from *contract.Sender) string {
	switch {
	case from == nil:
		return ""
	case from.Kind == contract.SenderAgent && from.ReplyTo != "":
		return fmt.Sprintf("[agent_message from=%s expect=%s reply_to=%s]\n(Reply expected — %s is waiting. Respond using send(to=%q, reply_to=%q, message=...) as soon as you can.)\n\n",
			from.ID, from.Expect, from.ReplyTo, from.ID, from.ID, from.ReplyTo)
	case from.Kind == contract.SenderAgent && from.Expect == contract.SendExpectMustRespond:
		return fmt.Sprintf("[agent_message from=%s expect=%s]\n(Reply expected — respond to %s using send(to=%q, message=...) when ready.)\n\n",
			from.ID, from.Expect, from.ID, from.ID)
	case from.Kind == contract.SenderAgent:
		return fmt.Sprintf("[agent_message from=%s expect=%s]\n(Notification only — no reply back is needed.)\n\n", from.ID, from.Expect)
	case from.Kind == contract.SenderHelper:
		return fmt.Sprintf("[spawn_callback session=%s status=%s]\n", from.ID, from.Status)
	case from.Kind == contract.SenderSchedule:
		return fmt.Sprintf("[scheduled_run schedule=%s expr=%q]\n", from.ID, from.Expr)
	}
	return ""
}

// fileLines tell the model where the files are, under an empty line.
func fileLines(files []contract.Attachment) string {
	if len(files) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n")
	for _, f := range files {
		b.WriteString("\n" + f.Mark() + ": " + f.Path + " (" + f.Note + ")")
	}
	return b.String()
}

// Read is the message that Written wrote. All of any other is words.
func Read(message models.Message) Said {
	text := models.TextOf(message)
	if len(message.Parts) != 1 {
		return Said{Words: text}
	}
	beside := aroundOf(message.Parts[0])
	// [LIVENESS] a Record changed by hand must not end the Client that shows it.
	if beside.Before < 0 || beside.After < 0 || beside.Before > len(text)-beside.After {
		return Said{Words: text}
	}
	return Said{From: beside.From, Words: text[beside.Before : len(text)-beside.After], Files: beside.Files}
}

// FilesOf are the files of a message, or of every message that a Segment joined
// into this one.
func FilesOf(message models.Message) []contract.Attachment {
	var files []contract.Attachment
	for _, part := range message.Parts {
		files = append(files, aroundOf(part).Files...)
	}
	return files
}

// aroundOf is what a Part says it holds beside the words, and nothing for one
// that says nothing.
func aroundOf(part models.ContentPart) around {
	var beside around
	if raw := part.Metadata[metaSaid]; raw != "" && json.Unmarshal([]byte(raw), &beside) != nil {
		return around{}
	}
	return beside
}
