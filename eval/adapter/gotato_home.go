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
)

// The harness's configuration folder under a home, and the files of it a
// trial's home holds: the keys of the providers, and what the person states
// of their models.
const (
	homeVariable   = "HOME"
	configFolder   = ".config/gotato"
	keysFile       = "env"
	modelsFile     = "models.json"
	softCeilings   = "soft_ceiling_tokens"
	homePattern    = "gotato-eval-home-"
	homeDirMode    = 0o700
	modelsFileMode = 0o600
)

// errNoModel refuses a soft ceiling with no model to state it for.
var errNoModel = errors.New("adapter: a soft ceiling needs a model")

// trialHome builds the home of one trial whose conversations on model compact
// past tokens, and returns it with what removes it. The home holds the
// person's models file with that soft ceiling stated, and a link to their
// keys. A sign-in is left out, since the harness renews its tokens by writing
// the file again, which would leave the person's own copy stale: a task with a
// soft ceiling runs on a provider with a key.
func trialHome(from, model string, tokens int) (home string, remove func() error, err error) {
	if model == "" {
		return "", nil, errNoModel
	}
	home, err = os.MkdirTemp("", homePattern)
	if err != nil {
		return "", nil, fmt.Errorf("adapter: %w", err)
	}
	// [SECURITY] the home is removed with its link to the keys, never the keys: RemoveAll does not follow a link.
	remove = func() error { return os.RemoveAll(home) }
	if err := fillHome(filepath.Join(from, configFolder), filepath.Join(home, configFolder), model, tokens); err != nil {
		return "", nil, errors.Join(fmt.Errorf("adapter: %w", err), remove())
	}
	return home, remove, nil
}

// fillHome writes the configuration folder to, from the person's in from.
func fillHome(from, to, model string, tokens int) error {
	if err := os.MkdirAll(to, homeDirMode); err != nil {
		return err
	}
	settings, err := withSoftCeiling(filepath.Join(from, modelsFile), model, tokens)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(to, modelsFile), settings, modelsFileMode); err != nil {
		return err
	}
	keys := filepath.Join(from, keysFile)
	if _, err := os.Stat(keys); errors.Is(err, fs.ErrNotExist) {
		// The keys may be in the environment alone.
		return nil
	}
	// [SECURITY] the keys are linked and never copied, so no second copy of a secret is left on the disk.
	return os.Symlink(keys, filepath.Join(to, keysFile))
}

// withSoftCeiling is the models file at path, or an empty one when there is
// none, with tokens stated as the soft ceiling of model.
func withSoftCeiling(path, model string, tokens int) ([]byte, error) {
	settings := map[string]json.RawMessage{}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(raw, &settings); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	sizes := map[string]int{}
	if stated, ok := settings[softCeilings]; ok {
		if err := json.Unmarshal(stated, &sizes); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", path, softCeilings, err)
		}
	}
	sizes[model] = tokens
	if settings[softCeilings], err = json.Marshal(sizes); err != nil {
		return nil, err
	}
	return json.MarshalIndent(settings, "", "  ")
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

// inTrialHome gives cmd a home that states the soft ceiling of job, when it
// has one, and returns what removes that home once cmd has run.
func inTrialHome(cmd *exec.Cmd, job Job) (leave func() error, err error) {
	if job.SoftCeilingTokens <= 0 {
		return func() error { return nil }, nil
	}
	from, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("adapter: %w", err)
	}
	home, remove, err := trialHome(from, job.Model, job.SoftCeilingTokens)
	if err != nil {
		return nil, err
	}
	cmd.Env = withHome(cmd.Env, home)
	return remove, nil
}
