// Package clitest configures the private model used in offline CLI evaluations.
package clitest

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/models/catalog"
)

const (
	provider  = "gotato-eval-local"
	modelName = "echo"
	// Model is the local fixture's only provider/model pair.
	Model   = provider + "/" + modelName
	keyName = "GOTATO_EVAL_LOOPBACK_KEY"
)

// Configure points the CLI in a prepared temporary home at the test server.
func Configure(home, url string) error {
	config, err := json.Marshal(struct {
		Default   map[string]string           `json:"default"`
		Providers map[string]catalog.Provider `json:"providers"`
	}{
		Default: map[string]string{"model": Model},
		Providers: map[string]catalog.Provider{
			provider: {Name: "Local fixture", Wire: catalog.WireAnthropicMessages,
				Env: []string{keyName}, Endpoint: url + "/v1/messages",
				Models: map[string]catalog.Model{modelName: {Window: 200000, Output: 4096}}},
		},
	})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, ".config", "gotato", "models.json"), config, 0o600)
}

// Env is the complete child environment for an isolated CLI invocation.
func Env(home, url string) []string {
	// [SECURITY] A malformed fixture cannot activate a built-in provider or inherit the user's keys.
	return []string{"HOME=" + home, keyName + "=isolated-eval", "HTTP_PROXY=" + url, "HTTPS_PROXY=" + url}
}
