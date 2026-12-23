package wire

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// wantOpened reads the next event of stream, which says a call to tool began:
// it has an ID and no arguments yet.
func wantOpened(t *testing.T, stream models.ModelStream, tool string) {
	t.Helper()
	event, err := stream.Recv(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if call := event.ToolCall; event.Kind != models.ModelEventKindToolCallOpened || call == nil || call.ID == "" || call.ToolID != tool || call.Arguments != nil {
		t.Fatalf("event = %+v, want a call to %s opened", event, tool)
	}
}

// replyOf is the reply the events of a decoder add up to.
func replyOf(t *testing.T, decoder Decoder, lines []string) models.Message {
	t.Helper()
	events, done, err := decodeAll(t, decoder, lines)
	if err != nil || !done {
		t.Fatalf("done = %v, err = %v", done, err)
	}
	reply := models.NewReplyBuilder(models.Message{ID: "m1"}, 0)
	for _, event := range events {
		if err := reply.Add(event); err != nil {
			t.Fatal(err)
		}
	}
	return reply.Message()
}

// phasesOf is each Part of a reply as its phase and its text.
func phasesOf(m models.Message) []string {
	var out []string
	for _, part := range m.Parts {
		out = append(out, string(m.PhaseOf(part))+": "+part.Text)
	}
	return out
}

// A model that writes notes between its Tool calls is asked for them, and a
// note comes as commentary that goes back as the block it came in. The
// reasoning beside it stays reasoning with no text.
func TestAnthropicAsksForNotesAndReadsThemAsCommentary(t *testing.T) {
	facts := models.ModelFacts{ThinkingBinding: true, ProgressNotes: true}
	server := newHeaderServer(t, APIAnthropicMessages)
	header := server.send(t, clientSetup{wire: AnthropicMessages{}, conn: Connection{APIKey: "k"}, model: modelOf(facts)}, context.Background(), hello())
	if got := header.Get("anthropic-beta"); got != anthropicBindingBeta+","+anthropicNotesBeta {
		t.Errorf("anthropic-beta = %q", got)
	}
	for want, facts := range map[string]models.ModelFacts{
		`"thinking":{"type":"adaptive","block_binding":{"prefix_mismatch_behavior":"drop_block"},"display":"updates"}`: facts,
		`"thinking":{"type":"adaptive","display":"updates"}`:                                                           {ProgressNotes: true},
	} {
		body, _, err := encodeAnthropicRequest(modelOf(facts), hello())
		if err != nil || !strings.Contains(string(body), want) {
			t.Errorf("request = %s (%v), want %s", body, err, want)
		}
	}

	m := replyOf(t, newAnthropicDecoder(toolNames{}, anthropicThinkingPhase(facts)), []string{
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-1"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"thinking_delta","thinking":"Found it."}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"signature_delta","signature":"sig-2"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"c1","name":"edit"}}`,
		`{"type":"content_block_stop","index":2}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`,
		`{"type":"message_stop"}`,
	})
	if got := phasesOf(m); !slices.Equal(got, []string{": ", "commentary: Found it."}) {
		t.Fatalf("parts = %q", got)
	}
	blocks, err := anthropicAssistantBlocks(m, toolNames{}, reasoningKept)
	if err != nil || len(blocks) != 3 || blocks[1]["type"] != "thinking" || blocks[1]["thinking"] != "Found it." || blocks[1]["signature"] != "sig-2" {
		t.Fatalf("sent back = %v (%v), want the note as the block it came in", blocks, err)
	}
}

// The thinking of a model that is asked for no notes is reasoning, also when
// it has a text.
func TestAnthropicThinkingWithATextIsNoNoteUnlessAsked(t *testing.T) {
	events, _, err := decodeAll(t, newAnthropicDecoder(toolNames{}, anthropicThinkingPhase(models.ModelFacts{})), []string{
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"plan"}}`,
	})
	if err != nil || len(events) != 1 || events[0].Phase != "" {
		t.Fatalf("events = %+v (%v), want reasoning with no phase", events, err)
	}
}

// The phase a Responses message names is the phase of its text from the first
// delta on, or from its end when only the finished item names it, and it goes
// back as it came. A message that names none goes back with none.
func TestResponsesMessageKeepsItsPhase(t *testing.T) {
	m := replyOf(t, newResponsesDecoder(toolNames{}), []string{
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"message","phase":"commentary"}}`,
		`{"type":"response.output_text.delta","output_index":0,"delta":"Looking."}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"message","phase":"commentary","content":[{"type":"output_text","text":"Looking."}]}}`,
		`{"type":"response.output_item.added","output_index":1,"item":{"type":"message"}}`,
		`{"type":"response.output_text.delta","output_index":1,"delta":"It is "}`,
		`{"type":"response.output_text.delta","output_index":1,"delta":"fixed."}`,
		`{"type":"response.output_item.done","output_index":1,"item":{"type":"message","phase":"final_answer","content":[{"type":"output_text","text":"It is fixed."}]}}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	})
	if got := phasesOf(m); !slices.Equal(got, []string{"commentary: Looking.", "answer: It is fixed."}) {
		t.Fatalf("parts = %q", got)
	}
	for _, tc := range []struct {
		message models.Message
		want    []string
	}{{m, []string{"commentary", "final_answer"}}, {models.AssistantMessage("plain"), []string{""}}} {
		items, err := convertResponsesMessage(tc.message, toolNames{}, reasoningKept)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, item := range items {
			raw, err := json.Marshal(item)
			if err != nil {
				t.Fatal(err)
			}
			var sent struct {
				Phase string `json:"phase"`
			}
			if err := json.Unmarshal(raw, &sent); err != nil {
				t.Fatal(err)
			}
			got = append(got, sent.Phase)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("phases sent back = %q, want %q", got, tc.want)
		}
	}
}
