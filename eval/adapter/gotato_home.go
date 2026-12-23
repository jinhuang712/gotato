package adapter

import (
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

// homeVariable names a person's home in the environment, and homePattern the
// folder a trial's own home is made as.
const (
	homeVariable = "HOME"
	homePattern  = "gotato-eval-home-"
)

// The harness's configuration folder under a home, and the files of it a
// trial's home holds: the keys of the providers, what the person states of
// their models, and the MCP servers.
const (
	configFolder = ".config/gotato"
	keysFile     = "env"
	modelsFile   = "models.json"
	mcpFile      = "mcp.json"
)

// softCeilings is the field of models.json that states the soft ceiling of each
// model.
const softCeilings = "soft_ceiling_tokens"

// The modes of the folders and files a trial is given, which nobody else reads.
const (
	privateDirMode  = 0o700
	privateFileMode = 0o600
)

// errNoModel refuses a soft ceiling with no model to state it for.
var errNoModel = errors.New("adapter: a soft ceiling needs a model")

// trialHome builds a home for the Job's configuration and returns its cleanup.
// It links the person's keys. Sign-in tokens stay in the person's home because
// a refresh in the trial's home would leave the person's copy stale.
func trialHome(from string, job Job) (home string, remove func() error, err error) {
	// [CONTRACT] the soft ceiling is configured per model.
	if job.SoftCeilingTokens > 0 && job.Model == "" {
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
	if err := os.MkdirAll(to, privateDirMode); err != nil {
		return err
	}
	if err := writeTrialModels(from, to, job); err != nil {
		return err
	}
	if len(job.MCPConfig) > 0 {
		if err := os.WriteFile(filepath.Join(to, mcpFile), job.MCPConfig, privateFileMode); err != nil {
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
	if job.SoftCeilingTokens > 0 {
		settings, err = withSoftCeiling(path, job.Model, job.SoftCeilingTokens)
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
	return os.WriteFile(filepath.Join(to, modelsFile), settings, privateFileMode)
}

// withSoftCeiling is the models file at path, or an empty one when there is
// none, with tokens stated as the soft ceiling of model.
func withSoftCeiling(path, model string, tokens int) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	settings, err := objectOf[json.RawMessage](raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	sizes, err := objectOf[int](settings[softCeilings])
	if err != nil {
		return nil, fmt.Errorf("%s: %s: %w", path, softCeilings, err)
	}
	sizes[model] = tokens
	if settings[softCeilings], err = json.Marshal(sizes); err != nil {
		return nil, err
	}
	return json.MarshalIndent(settings, "", "  ")
}

// objectOf is the fields of a JSON object, and none for a null or for no text.
func objectOf[T any](raw []byte) (map[string]T, error) {
	var fields map[string]T
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
	}
	if fields == nil {
		fields = map[string]T{}
	}
	return fields, nil
}

// SignsIn reports whether model, a "<provider>/<model>", is reached through
// a sign-in, whose tokens the harness keeps in the person's home and renews.
func SignsIn(model string) bool {
	name, _, _ := strings.Cut(model, "/")
	return name == provider.ChatGPT
}

// inTrialHome gives cmd a home of its own, so that no trial reads or writes
// what another does or what the person keeps for their own use, and returns
// what removes the home once cmd has run. A trial on a provider of a
// sign-in, with no soft ceiling and no MCP configuration, keeps the person's
// home, where its tokens are.
func inTrialHome(cmd *exec.Cmd, job Job) (leave func() error, err error) {
	// [SECURITY] a sign-in's tokens are renewed by writing their file again, so a trial renews them in the person's home, or the person's copy goes stale.
	if SignsIn(job.Model) && job.SoftCeilingTokens <= 0 && len(job.MCPConfig) == 0 {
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
	cmd.Env = append(cmd.Env, homeVariable+"="+home)
	return remove, nil
}
