package wire

import (
	"context"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func textPart(text string) models.ContentPart {
	return models.ContentPart{Kind: models.ContentKindText, Text: text}
}

// takenByEveryFake sends a history to the fake of each wire, which refuses what
// its provider refuses, and returns what each was sent.
func takenByEveryFake(t *testing.T, historyOf func(api apiKind) []models.Message) map[apiKind]string {
	t.Helper()
	bodies := make(map[apiKind]string)
	for _, w := range fakeWires {
		api := apiKind(w.name)
		for _, known := range wireAPIs {
			if endpointPaths[known] == w.path {
				api = known
			}
		}
		fake, client := newFake(t, w)
		stream, err := client.Stream(context.Background(), models.ModelRequest{Messages: signedBy(client, historyOf(api))})
		if err != nil {
			t.Errorf("%s: %v", api, err)
		} else {
			drain(t, stream)
		}
		bodies[api] = string(fake.Requests()[0].Body)
	}
	return bodies
}

// A model that spends its output limit on thinking leaves a reply of reasoning
// alone, which no provider takes back. The notice the Run goes on with follows
// it in its Round, so its reasoning is that of the current Round.
func TestAReplyOfReasoningAloneIsNotSent(t *testing.T) {
	bodies := takenByEveryFake(t, func(api apiKind) []models.Message {
		return []models.Message{models.UserMessage("q"), reasoned(api, "r1", ""), notice("<system:continue>go on</system:continue>")}
	})
	for api, body := range bodies {
		if strings.Contains(body, sentReasoning(api, "r1")) {
			t.Errorf("%s was sent a reply of reasoning alone: %s", api, body)
		}
	}
}

// Anthropic refuses a reply that ends in thinking, and Responses a reasoning
// item with no output after it. The reasoning before the text stays, and a wire
// that takes such a reply is sent all of it.
func TestReasoningThatNothingFollowsIsLeftOutWhereItIsRefused(t *testing.T) {
	bodies := takenByEveryFake(t, func(api apiKind) []models.Message {
		reply := reasoned(api, "r1", "answer")
		reply.Parts = append(reply.Parts, reasoningPart(api, "r2"))
		return []models.Message{models.UserMessage("q"), reply, notice("<system:continue>go on</system:continue>")}
	})
	refuses := map[apiKind]bool{APIAnthropicMessages: true, APIResponses: true}
	for api, body := range bodies {
		if !strings.Contains(body, sentReasoning(api, "r1")) || !strings.Contains(body, "answer") {
			t.Errorf("%s lost the reasoning before the text, or the text: %s", api, body)
		}
		if strings.Contains(body, sentReasoning(api, "r2")) == refuses[api] {
			t.Errorf("%s: the last reasoning is sent = %v: %s", api, !refuses[api], body)
		}
	}
}

// Gemini may sign the end of a reply in an empty last part, which is kept as
// reasoning after the text. It is that text's signature.
func TestGeminiKeepsTheSignatureOfAnEmptyLastPart(t *testing.T) {
	_, body := sentBack(t, APIGemini, []string{
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"answer"}]}}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"","thoughtSignature":"sig-end"}]},"finishReason":"STOP"}]}`,
	})
	if !strings.Contains(string(body), `{"text":"answer","thoughtSignature":"sig-end"}`) {
		t.Errorf("the signature is lost: %s", body)
	}
}

// A provider refuses a text of white space alone, and with it every request
// that holds it, so it is sent nowhere: not before a call, not in a prompt, not
// beside the image of a Tool Result.
func TestATextOfWhiteSpaceAloneIsNotSent(t *testing.T) {
	const blank = "\n \t\n"
	call := echoCall("c1")
	result := textResult("c1", blank)
	result.Parts = append(result.Parts, testImage)
	bodies := takenByEveryFake(t, func(apiKind) []models.Message {
		return []models.Message{
			{Role: models.RoleUser, Parts: []models.ContentPart{textPart(blank), testImage}},
			{Role: models.RoleAssistant, Parts: []models.ContentPart{textPart(blank)}, ToolCalls: []models.ToolCall{call}},
			result,
			{Role: models.RoleAssistant, Parts: []models.ContentPart{textPart(blank)}},
			models.UserMessage("next"),
		}
	})
	for api, body := range bodies {
		if strings.Contains(body, `\t`) {
			t.Errorf("%s was sent white space alone: %s", api, body)
		}
	}
}

// Neighbouring texts are one text that came in pieces, so white space between
// two words stays between them. Beside a text of another phase it is nothing.
func TestWhiteSpaceBetweenTwoWordsStays(t *testing.T) {
	commentary := textPart("\t")
	commentary.Phase = models.TextPhaseCommentary
	for name, tc := range map[string]struct {
		parts []models.ContentPart
		want  []string
	}{
		"between":           {[]models.ContentPart{textPart("a"), textPart("\n\n"), textPart("b")}, []string{"a\n\n", "b"}},
		"before":            {[]models.ContentPart{textPart("\n"), textPart("\n"), textPart("b")}, []string{"\n\nb"}},
		"after":             {[]models.ContentPart{textPart("a"), textPart("\n")}, []string{"a\n"}},
		"of another phase":  {[]models.ContentPart{textPart("a"), commentary, textPart("b")}, []string{"a", "b"}},
		"nothing but blank": {[]models.ContentPart{textPart("\n"), textPart("\n")}, nil},
	} {
		sent := readied(t, models.Message{Role: models.RoleAssistant, Parts: tc.parts}, nil)
		var got []string
		for _, part := range sent.Parts {
			got = append(got, part.Text)
		}
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%s: sent %q, want %q", name, got, tc.want)
		}
	}
}

// A failed result whose only text is white space says its safe error beside its
// image.
func TestAnImageWithABlankTextKeepsTheSafeError(t *testing.T) {
	result := textResult("c1", "\n")
	result.Parts = append(result.Parts, testImage)
	result.ToolResult.Status, result.ToolResult.SafeError = models.ToolResultStatusFailed, "the page did not load"
	if got := models.TextOf(readied(t, result, nil)); got != "the page did not load" {
		t.Errorf("the result says %q", got)
	}
}
