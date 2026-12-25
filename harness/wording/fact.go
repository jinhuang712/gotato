package wording

import (
	"encoding/json"
	"iter"

	"github.com/jinhuang712/gotato/models"
)

// Fact is what a piece of a notice tells, for the harness and a Client to read.
// One of its fields is set.
type Fact struct {
	// Place is where the Session works from now on.
	Place *Place `json:"place,omitempty"`
	// Update says that the notice gives parts of the workspace context anew,
	// and not the whole. The piece that says so stands first.
	Update bool `json:"update,omitempty"`
	// Rule is a rule or a file of instructions, whose text the piece is.
	Rule *Rule `json:"rule,omitempty"`
	// Tool is a tool the model runs with call, or a group of them, which the
	// words of the piece define.
	Tool *Tool `json:"tool,omitempty"`
	// Segment is the number of a Segment that closed.
	Segment int `json:"segment,omitempty"`
}

// Place is where a Session works. Both fields are empty for one that works in
// no folder of the person's.
type Place struct {
	Folder string `json:"folder,omitempty"`
	// Name is the name of a named Workspace, whose settings Folder holds.
	Name string `json:"name,omitempty"`
}

// Rule is a rule, or a whole file of instructions such as AGENTS.md.
type Rule struct {
	// Key tells it from every other: contract.RuleKey of a rule, and the path
	// of a file of instructions.
	Key string `json:"key"`
	// Slug names a rule, and is empty for a file of instructions.
	Slug  string `json:"slug,omitempty"`
	Layer string `json:"layer,omitempty"`
	Path  string `json:"path,omitempty"`
	// Paths are the globs of the files it holds for, none when it always holds.
	Paths []string `json:"paths,omitempty"`
	// Gone says that it holds no more, and only Key is set beside it.
	Gone bool `json:"gone,omitempty"`
}

// Tool is a tool that the model runs with call, or a group of them.
type Tool struct {
	Name string `json:"name"`
	// Gone says that the model runs it no longer.
	Gone bool `json:"gone,omitempty"`
}

// metaFact is the ContentPart.Metadata key of a Fact.
const metaFact = "fact"

// Tell is the words that tell fact.
func Tell(fact Fact, words string) Text {
	// A Fact holds nothing that JSON cannot write.
	encoded, _ := json.Marshal(fact)
	return Text{{Kind: models.ContentKindText, Text: words, Metadata: map[string]string{metaFact: string(encoded)}}}
}

// Facts are the Facts that message tells, each with its words, in their order.
// Only a notice tells any.
func Facts(message models.Message) iter.Seq2[Fact, string] {
	return func(yield func(Fact, string) bool) {
		// [SECURITY] a prompt or a tool result carries Metadata of others, so it can tell no Fact.
		if message.Notice == nil {
			return
		}
		for _, piece := range message.Parts {
			var fact Fact
			if raw := piece.Metadata[metaFact]; raw == "" || json.Unmarshal([]byte(raw), &fact) != nil {
				continue
			}
			if !yield(fact, piece.Text) {
				return
			}
		}
	}
}
