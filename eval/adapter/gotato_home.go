package adapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/models/provider"
)

// The harness's configuration folder under a home, and the files of it a
// trial's home holds: the keys of the providers, and what the person states
// of their models.
const (
	homeVariable   = "HOME"
	configFolder   = ".config/gotato"
	keysFile       = "env"
	modelsFile     = "models.json"
	mcpFile        = "mcp.json"
	softCeilings   = "soft_ceiling_tokens"
	homePattern    = "gotato-eval-home-"
	homeDirMode    = 0o700
	modelsFileMode = 0o600
)

// errNoModel refuses a soft ceiling or a window with no model to state it for.
var errNoModel = errors.New("adapter: a soft ceiling or a window needs a model, as <provider>/<model>")

// trialHome builds a home for the Job's configuration and returns its cleanup.
// It links the person's keys. Sign-in tokens stay in the person's home because
// a refresh in the trial's home would leave the person's copy stale.
func trialHome(from string, job Job) (home string, remove func() error, err error) {
	// [CONTRACT] the soft ceiling and the window are configured per model.
	if job.sized() && !strings.Contains(job.Model, "/") {
		return "", nil, errNoModel
	}
	home, err = os.MkdirTemp("", homePattern)
	if err != nil {
		return "", nil, fmt.Errorf("adapter: %w", err)
	}
	// [SECURITY] the home is removed with its link to the keys, never the keys: RemoveAll does not follow a link.
	remove = func() error { return os.RemoveAll(home) }
	if err := fillHome(filepath.Join(from, configFolder), filepath.Join(home, configFolder), job); err != nil {
		return "", nil, errors.Join(fmt.Errorf("adapter: %w", err), remove())
	}
	return home, remove, nil
}

// fillHome writes the configuration folder to, from the person's in from.
func fillHome(from, to string, job Job) error {
	if err := os.MkdirAll(to, homeDirMode); err != nil {
		return err
	}
	if err := writeTrialModels(from, to, job); err != nil {
		return err
	}
	if len(job.MCPConfig) > 0 {
		if err := os.WriteFile(filepath.Join(to, mcpFile), job.MCPConfig, modelsFileMode); err != nil {
			return err
		}
	}
	keys := filepath.Join(from, keysFile)
	if _, err := os.Stat(keys); errors.Is(err, fs.ErrNotExist) {
		// The keys may be in the environment alone.
		return nil
	}
	// [SECURITY] the keys are linked and never copied, so no second copy of a secret is left on the disk.
	return os.Symlink(keys, filepath.Join(to, keysFile))
}

// writeTrialModels carries the person's model settings into the trial home.
func writeTrialModels(from, to string, job Job) error {
	path := filepath.Join(from, modelsFile)
	var settings []byte
	var err error
	if job.sized() {
		settings, err = withSizes(path, job)
	} else {
		settings, err = os.ReadFile(path)
		// [CONTRACT] the model may be configured in the environment alone.
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
	}
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(to, modelsFile), settings, modelsFileMode)
}

// sized reports whether the Job states a size of its model, which its
// configuration then carries.
func (job Job) sized() bool { return job.SoftCeilingTokens > 0 || job.WindowTokens > 0 }

// withSizes is the models file at path, or an empty one when there is none,
// with the soft ceiling and the window that job states for its model.
func withSizes(path string, job Job) ([]byte, error) {
	settings, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if job.SoftCeilingTokens > 0 {
		if settings, err = stated(settings, job.SoftCeilingTokens, softCeilings, job.Model); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	if job.WindowTokens > 0 {
		name, model, _ := strings.Cut(job.Model, "/")
		if settings, err = stated(settings, job.WindowTokens, "providers", name, "models", model, "window"); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	var out bytes.Buffer
	err = json.Indent(&out, settings, "", "  ")
	return out.Bytes(), err
}

// stated is the JSON object raw with tokens at the end of path, through the
// objects that are there and new ones where none is.
func stated(raw json.RawMessage, tokens int, path ...string) (json.RawMessage, error) {
	if len(path) == 0 {
		return json.Marshal(tokens)
	}
	object := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &object); err != nil {
			return nil, err
		}
	}
	inner, err := stated(object[path[0]], tokens, path[1:]...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path[0], err)
	}
	return json.Marshal(merged(object, path[0], inner))
}

// merged is object with value under key; a JSON null reads as no object.
func merged(object map[string]json.RawMessage, key string, value json.RawMessage) map[string]json.RawMessage {
	if object == nil {
		object = map[string]json.RawMessage{}
	}
	object[key] = value
	return object
}

// SignsIn reports whether model, a "<provider>/<model>", is reached through
// a sign-in, whose tokens the harness keeps in the person's home and renews.
func SignsIn(model string) bool {
	name, _, _ := strings.Cut(model, "/")
	return name == provider.ChatGPT
}

// withHome is env with its home replaced by home.
func withHome(env []string, home string) []string {
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, homeVariable+"=") {
			out = append(out, entry)
		}
	}
	return append(out, homeVariable+"="+home)
}

// inTrialHome gives cmd a home of its own, so that no trial reads or writes
// what another does or what the person keeps for their own use, and returns
// what removes the home once cmd has run. A trial on a provider of a
// sign-in, with no size stated and no MCP configuration, keeps the person's
// home, where its tokens are.
func inTrialHome(cmd *exec.Cmd, job Job) (leave func() error, err error) {
	// [SECURITY] a sign-in's tokens are renewed by writing their file again, so a trial renews them in the person's home, or the person's copy goes stale.
	if SignsIn(job.Model) && !job.sized() && len(job.MCPConfig) == 0 {
		return func() error { return nil }, nil
	}
	from, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("adapter: %w", err)
	}
	home, remove, err := trialHome(from, job)
	if err != nil {
		return nil, err
	}
	cmd.Env = withHome(cmd.Env, home)
	return remove, nil
}
