package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// signedReply scripts, per wire API, a reply that thought, spoke and called
// echo, with an artifact in each place the provider signs.
var signedReply = map[apiKind][]string{
	APIChatCompletions: {
		`{"choices":[{"delta":{"reasoning_content":"thought"}}]}`,
		`{"choices":[{"delta":{"content":"said"}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"echo","arguments":"{}"},"extra_content":{"google":{"thought_signature":"signed-call"}}}]}}]}`,
		`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`, `[DONE]`,
	},
	APIResponses: {
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_1","summary":[], "encrypted_content":"signed-<thought>"}}`,
		`{"type":"response.output_text.delta","output_index":1,"delta":"said"}`,
		`{"type":"response.output_item.done","output_index":2,"item":{"type":"function_call","id":"fc_signed-call","call_id":"c1","name":"echo","arguments":"{}"}}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	APIAnthropicMessages: {
		`{"type":"message_start","message":{"usage":{}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"thought","signature":"signed-thought"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":"said"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"c1","name":"echo"}}`,
		`{"type":"content_block_stop","index":2}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`, `{"type":"message_stop"}`,
	},
	APIGemini: {
		`{"candidates":[{"content":{"parts":[{"thought":true,"text":"thought","thoughtSignature":"signed-thought"},{"text":"said"},` +
			`{"functionCall":{"id":"c1","name":"echo","args":{}},"thoughtSignature":"signed-call"}]},"finishReason":"STOP"}]}`,
	},
}

// signer is a provider of one wire: it answers every request with the signed
// reply, and keeps the last request it was sent.
type signer struct {
	url  string
	sent string
}

func newSigner(t *testing.T, api apiKind) *signer {
	t.Helper()
	s := &signer{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.sent = string(raw)
		writeReply(t, w, signedReply[api])
	}))
	t.Cleanup(server.Close)
	s.url = server.URL
	return s
}

// answer is what the model called name of the signer replies to messages.
func (s *signer) answer(t *testing.T, api apiKind, name string, messages ...models.Message) models.Message {
	t.Helper()
	client := newClientFor(t, wireOf(api), s.url, named(name, models.ModelFacts{}))
	events, err := collectEvents(t, open(t, context.Background(), client, models.ModelRequest{Messages: messages, Tools: []models.ToolSpec{{ID: "echo"}}}))
	if err != nil {
		t.Fatal(err)
	}
	reply := models.NewReplyBuilder(models.Message{}, 0)
	for _, event := range events {
		if err := reply.Add(event); err != nil {
			t.Fatal(err)
		}
	}
	return reply.Message()
}

// A signature is of use to who wrote it alone, and another provider of the same
// wire refuses it, with every later request of the conversation. So a reply goes
// back whole to the model that wrote it at its endpoint, and to any other
// without what was signed.
func TestASignatureGoesBackToItsWriterAlone(t *testing.T) {
	for _, api := range wireAPIs {
		t.Run(string(api), func(t *testing.T) {
			writer, other := newSigner(t, api), newSigner(t, api)
			reply := writer.answer(t, api, "m", models.UserMessage("q"))
			history := []models.Message{models.UserMessage("q"), reply, echoResult("c1")}
			before, _ := json.Marshal(history)
			for _, to := range []struct {
				who, model string
				at         *signer
				whole      bool
			}{
				{"the writer", "m", writer, true},
				{"another model of the endpoint", "m2", writer, false},
				{"the same name at another endpoint", "m", other, false},
			} {
				to.at.answer(t, api, to.model, history...)
				if got := strings.Contains(to.at.sent, "signed-"); got != to.whole {
					t.Errorf("%s was sent what the first signed = %v, want %v: %s", to.who, got, to.whole, to.at.sent)
				}
				if !strings.Contains(to.at.sent, "said") || !strings.Contains(to.at.sent, "c1") {
					t.Errorf("%s was not sent the text and the call: %s", to.who, to.at.sent)
				}
			}
			if after, _ := json.Marshal(history); !bytes.Equal(after, before) {
				t.Error("a request changed the caller's Messages")
			}
		})
	}
}

// What a provider signed comes back to it byte for byte, with the fields and
// the spaces it wrote.
func TestTheBytesOfAnArtifactAreTheProviders(t *testing.T) {
	model := writerOf(modelOf(models.ModelFacts{}), Connection{Endpoint: "https://llm.example.com/v1"})
	artifact := `{"type":"reasoning", "encrypted_content":"<&>"}`
	kept := model.sealed([]byte(artifact))
	if got := model.opened(kept); string(got) != artifact {
		t.Errorf("came back as %q", got)
	}
	if len(model.sealed(nil)) != 0 {
		t.Error("a reply that was not signed has an envelope")
	}
}

// The text of a model's thinking is no signature: a chat API is sent it,
// whoever wrote it.
func TestAChatAPITakesTheThoughtsOfAnotherWriter(t *testing.T) {
	reply := newSigner(t, APIAnthropicMessages).answer(t, APIAnthropicMessages, "claude", models.UserMessage("q"))
	chat := newSigner(t, APIChatCompletions)
	chat.answer(t, APIChatCompletions, "deepseek", models.UserMessage("q"), reply, echoResult("c1"))
	if !strings.Contains(chat.sent, `"reasoning_content":"thought"`) {
		t.Errorf("the thoughts are lost: %s", chat.sent)
	}
}

// A Session may change its model from one wire to another, and may hold a reply
// that no Client brought. What was signed there is of use to no other wire.
func TestASignatureFromElsewhereIsLeftOut(t *testing.T) {
	histories := map[string]models.Message{}
	for _, api := range wireAPIs {
		histories[string(api)] = newSigner(t, api).answer(t, api, "m", models.UserMessage("q"))
	}
	bare := reasoned(APIAnthropicMessages, "bare", "said", echoCall("c1"))
	bare.ToolCalls[0].Signature = []byte("signed-call")
	histories["no Client"] = bare
	for from, reply := range histories {
		for _, api := range wireAPIs {
			if string(api) == from {
				continue
			}
			to := newSigner(t, api)
			to.answer(t, api, "m", models.UserMessage("q"), reply, echoResult("c1"))
			if strings.Contains(to.sent, "sig-") || strings.Contains(to.sent, "signed-") || !strings.Contains(to.sent, "said") {
				t.Errorf("%s was sent what %s signed, or lost its text: %s", api, from, to.sent)
			}
			// Gemini refuses a history whose calls nobody signed, unless it is told to let them pass.
			if api == APIGemini && !strings.Contains(to.sent, `"thoughtSignature":"skip_thought_signature_validator"`) {
				t.Errorf("Gemini is sent a call of %s with no signature: %s", from, to.sent)
			}
		}
	}
}

// Neither the endpoint, which may hold a key, nor the name of the model stands
// in what a Record keeps.
func TestAnEnvelopeNamesNoAddress(t *testing.T) {
	writer := writerOf(named("secret-model", models.ModelFacts{}), Connection{Endpoint: "https://llm.example.com/v1?key=k-1"})
	kept := string(writer.sealed([]byte("fc_1")))
	for _, private := range []string{"secret-model", "example", "k-1"} {
		if strings.Contains(kept, private) {
			t.Errorf("%q names %q", kept, private)
		}
	}
}
