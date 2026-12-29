package accounts

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

func TestKeyLineParsesExportQuotesAndSkipsComments(t *testing.T) {
	cases := []struct {
		line    string
		wantVar string
		wantVal string
		wantOK  bool
	}{
		{`# export OPENAI_API_KEY="ignored"`, "", "", false},
		{`  # comment=1`, "", "", false},
		{`export OPENAI_API_KEY="sk-double"`, "OPENAI_API_KEY", "sk-double", true},
		{`export ANTHROPIC_API_KEY='sk-single'`, "ANTHROPIC_API_KEY", "sk-single", true},
		{`DEEPSEEK_API_KEY = "sk-spaced" `, "DEEPSEEK_API_KEY", "sk-spaced", true},
		{`PLAIN=abc`, "PLAIN", "abc", true},
		{`MISMATCH="abc'`, "MISMATCH", `"abc'`, true},
	}
	for _, tc := range cases {
		gotVar, gotVal, gotOK := keyLine(tc.line)
		if gotVar != tc.wantVar || gotVal != tc.wantVal || gotOK != tc.wantOK {
			t.Errorf("keyLine(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.line, gotVar, gotVal, gotOK, tc.wantVar, tc.wantVal, tc.wantOK)
		}
	}

	dir := t.TempDir()
	a := accountsIn(t, dir)
	write(t, dir, contract.KeyFile, "# comment=1\nexport DEEPSEEK_API_KEY=\"sk-from-export\"\n")
	if got := a.files.read().keys.of("DEEPSEEK_API_KEY"); got != "sk-from-export" {
		t.Fatalf("read exported quoted key = %q, want sk-from-export", got)
	}
}

func TestAddProviderUnknownWireListsValidWires(t *testing.T) {
	a := accountsIn(t, t.TempDir())
	_, err := a.AddProvider(contract.NewProvider{
		Name:     "Custom",
		Wire:     "openai-invalid",
		Endpoint: "https://example.test/v1",
	})
	if !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("err = %v, want invalid argument", err)
	}
	for _, wire := range []catalog.Wire{
		catalog.WireAnthropicMessages, catalog.WireResponses, catalog.WireChatCompletions, catalog.WireGemini,
	} {
		if !strings.Contains(err.Error(), string(wire)) {
			t.Errorf("error %q did not list wire %q", err.Error(), wire)
		}
	}
}
