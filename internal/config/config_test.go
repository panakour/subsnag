package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestPathUsesSUBSNAGConfig(t *testing.T) {
	want := filepath.Join(t.TempDir(), "custom.json")
	t.Setenv("SUBSNAG_CONFIG", want)

	got, err := Path()
	if err != nil {
		t.Fatalf("Path() error = %v", err)
	}
	if got != want {
		t.Fatalf("Path() = %q, want %q", got, want)
	}
}

func TestPathUsesXDGConfigHome(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("SUBSNAG_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", xdg)

	got, err := Path()
	if err != nil {
		t.Fatalf("Path() error = %v", err)
	}
	want := filepath.Join(xdg, "subsnag", "config.json")
	if got != want {
		t.Fatalf("Path() = %q, want %q", got, want)
	}
}

// TestPathDefaultsToDotConfig pins the cross-platform default: with no
// SUBSNAG_CONFIG and no XDG_CONFIG_HOME, the path is ~/.config/subsnag on every
// platform (no macOS Application Support split).
func TestPathDefaultsToDotConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SUBSNAG_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}

	got, err := Path()
	if err != nil {
		t.Fatalf("Path() error = %v", err)
	}
	want := filepath.Join(home, ".config", "subsnag", "config.json")
	if got != want {
		t.Fatalf("Path() = %q, want %q", got, want)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("SUBSNAG_CONFIG", cfgPath)

	want := &Config{
		APIKey:    "abc123",
		UserAgent: "test-agent/1.0",
		Username:  "alice",
		Token:     "tok-xyz",
		BaseURL:   "https://vip-api.opensubtitles.com/api/v1",
		Languages: []string{"en", "es"},
	}

	if err := want.Save(); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	got, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}
}

func TestLoadMissingFileReturnsEmpty(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "does-not-exist.json")
	t.Setenv("SUBSNAG_CONFIG", cfgPath)

	got, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}
	if !reflect.DeepEqual(got, &Config{}) {
		t.Fatalf("Load() = %+v, want empty Config", got)
	}
}

func TestLoadIgnoresEnvOverrides(t *testing.T) {
	// Load returns exactly what is on disk; env precedence is resolved by the
	// CLI at the point of use, never folded into the persisted struct.
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("SUBSNAG_CONFIG", cfgPath)

	base := &Config{APIKey: "from-file", UserAgent: "file-agent/1.0"}
	if err := base.Save(); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	t.Setenv("SUBSNAG_API_KEY", "from-env")
	t.Setenv("SUBSNAG_USER_AGENT", "env-agent/2.0")

	got, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.APIKey != "from-file" {
		t.Errorf("APIKey = %q, want %q (env must not be folded in)", got.APIKey, "from-file")
	}
	if got.UserAgent != "file-agent/1.0" {
		t.Errorf("UserAgent = %q, want %q (env must not be folded in)", got.UserAgent, "file-agent/1.0")
	}
}

func TestSaveDoesNotPersistEnvOverrides(t *testing.T) {
	// Regression: a mutate-then-save cycle with env vars set must not leak the
	// ephemeral env values into the on-disk config file.
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("SUBSNAG_CONFIG", cfgPath)

	base := &Config{APIKey: "from-file"}
	if err := base.Save(); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	t.Setenv("SUBSNAG_API_KEY", "from-env")
	t.Setenv("SUBSNAG_USER_AGENT", "env-agent/2.0")

	// Simulate `subsnag config set-langs en`: load, mutate, save.
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	cfg.Languages = []string{"en"}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	reloaded, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if reloaded.APIKey != "from-file" {
		t.Errorf("APIKey = %q, want %q (env leaked to disk)", reloaded.APIKey, "from-file")
	}
	if reloaded.UserAgent != "" {
		t.Errorf("UserAgent = %q, want empty (env leaked to disk)", reloaded.UserAgent)
	}
}

func TestSaveEnforcesFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file mode semantics differ on Windows")
	}
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("SUBSNAG_CONFIG", cfgPath)

	// Pre-create a world-readable file; Save must tighten it to 0600.
	if err := os.WriteFile(cfgPath, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{Token: "secret"}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("config file mode = %v, want %v", info.Mode().Perm(), os.FileMode(0o600))
	}
}
