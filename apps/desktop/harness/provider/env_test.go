package provider

import (
	"os"
	"path/filepath"
	"testing"
)

// The environment wins, and names the model and the effort too.
func TestFromEnvReadsTheEnvironment(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ANTHROPIC_API_KEY", "from-env")
	t.Setenv("GOTATO_MODEL", "claude-opus-5-5")
	t.Setenv("GOTATO_EFFORT", "low")
	t.Setenv("GOTATO_ENDPOINT", "http://localhost:1/v1/messages")
	got, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	want := Config{Endpoint: "http://localhost:1/v1/messages", APIKey: "from-env", Model: "claude-opus-5-5", Effort: "low"}
	if got != want {
		t.Errorf("FromEnv = %+v, want %+v", got, want)
	}
}

// With no key in the environment, the key comes from the file in the home
// directory, and the model and the effort take their defaults.
func TestFromEnvFallsBackToTheFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GOTATO_MODEL", "")
	t.Setenv("GOTATO_EFFORT", "")
	t.Setenv("GOTATO_ENDPOINT", "")
	dir := filepath.Join(home, ".config", "gotato")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "env"), []byte("# a comment\nANTHROPIC_API_KEY=from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	want := Config{APIKey: "from-file", Model: DefaultModel, Effort: DefaultEffort}
	if got != want {
		t.Errorf("FromEnv = %+v, want %+v", got, want)
	}
}

// With no key anywhere, FromEnv says where it looked.
func TestFromEnvWithNoKeyIsAnError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ANTHROPIC_API_KEY", "")
	cfg, err := FromEnv()
	if err == nil {
		t.Error("FromEnv returned no error with no key anywhere")
	}
	if cfg.Model != DefaultModel || cfg.Effort != DefaultEffort || cfg.APIKey != "" {
		t.Errorf("FromEnv = %+v, want the defaults and no key", cfg)
	}
}
