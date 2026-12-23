package text

import "testing"

func TestCallThroughWritesTheCallAsJSON(t *testing.T) {
	t.Parallel()
	input := struct {
		Ref  string `json:"ref"`
		Page int    `json:"page,omitempty"`
	}{Ref: "result:a \"quoted\"\a <id>"}
	want := `call {"name":"read_result","parameters":{"ref":"result:a \"quoted\"\u0007 \u003cid\u003e"}}`
	if got := CallThrough("call", "read_result", input); got != want {
		t.Errorf("CallThrough = %s, want %s", got, want)
	}
}
