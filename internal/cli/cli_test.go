package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/panakour/subsnag/internal/config"
	"github.com/panakour/subsnag/internal/opensubtitles"
)

// withFlag temporarily sets a package-level flag string and restores it.
func withFlag(t *testing.T, p *string, v string) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func TestResolveAPIKeyPrecedence(t *testing.T) {
	cfg := &config.Config{APIKey: "from-config"}

	t.Run("flag beats env and config", func(t *testing.T) {
		t.Setenv("SUBSNAG_API_KEY", "from-env")
		withFlag(t, &flagAPIKey, "from-flag")
		if got := resolveAPIKey(cfg); got != "from-flag" {
			t.Errorf("resolveAPIKey = %q, want from-flag", got)
		}
	})

	t.Run("env beats config", func(t *testing.T) {
		t.Setenv("SUBSNAG_API_KEY", "from-env")
		withFlag(t, &flagAPIKey, "")
		if got := resolveAPIKey(cfg); got != "from-env" {
			t.Errorf("resolveAPIKey = %q, want from-env", got)
		}
	})

	t.Run("config when no flag or env", func(t *testing.T) {
		t.Setenv("SUBSNAG_API_KEY", "")
		withFlag(t, &flagAPIKey, "")
		if got := resolveAPIKey(cfg); got != "from-config" {
			t.Errorf("resolveAPIKey = %q, want from-config", got)
		}
	})
}

func TestResolveUserAgentPrecedence(t *testing.T) {
	cfg := &config.Config{UserAgent: "from-config"}

	t.Run("flag beats env and config", func(t *testing.T) {
		t.Setenv("SUBSNAG_USER_AGENT", "from-env")
		withFlag(t, &flagUserAgent, "from-flag")
		if got := resolveUserAgent(cfg); got != "from-flag" {
			t.Errorf("resolveUserAgent = %q, want from-flag", got)
		}
	})

	t.Run("env beats config", func(t *testing.T) {
		t.Setenv("SUBSNAG_USER_AGENT", "from-env")
		withFlag(t, &flagUserAgent, "")
		if got := resolveUserAgent(cfg); got != "from-env" {
			t.Errorf("resolveUserAgent = %q, want from-env", got)
		}
	})

	t.Run("built-in default when nothing set", func(t *testing.T) {
		t.Setenv("SUBSNAG_USER_AGENT", "")
		withFlag(t, &flagUserAgent, "")
		if got := resolveUserAgent(&config.Config{}); got != defaultUserAgent() {
			t.Errorf("resolveUserAgent = %q, want %q", got, defaultUserAgent())
		}
	})
}

func TestWithLoginHint(t *testing.T) {
	if got := withLoginHint(nil); got != nil {
		t.Errorf("withLoginHint(nil) = %v, want nil", got)
	}

	t.Run("wraps ErrNotAuthenticated", func(t *testing.T) {
		in := fmt.Errorf("cli: download: %w", opensubtitles.ErrNotAuthenticated)
		got := withLoginHint(in)
		if !strings.Contains(got.Error(), "subsnag login") {
			t.Errorf("missing login hint: %q", got.Error())
		}
		if !errors.Is(got, opensubtitles.ErrNotAuthenticated) {
			t.Error("errors.Is chain broken")
		}
	})

	t.Run("wraps unauthorized APIError", func(t *testing.T) {
		in := error(&opensubtitles.APIError{StatusCode: 401, Message: "token expired"})
		got := withLoginHint(in)
		if !strings.Contains(got.Error(), "subsnag login") {
			t.Errorf("missing login hint: %q", got.Error())
		}
	})

	t.Run("leaves other errors unchanged", func(t *testing.T) {
		in := error(&opensubtitles.APIError{StatusCode: 500, Message: "boom"})
		if got := withLoginHint(in); got != in {
			t.Errorf("withLoginHint mutated a non-auth error: %v", got)
		}
		plain := errors.New("nope")
		if got := withLoginHint(plain); got != plain {
			t.Errorf("withLoginHint mutated a plain error: %v", got)
		}
	})
}

func TestMaskSecret(t *testing.T) {
	if got := maskSecret(""); got != "(none)" {
		t.Errorf("maskSecret(empty) = %q, want (none)", got)
	}
	if got := maskSecret("super-secret-api-key"); got != "(set)" {
		t.Errorf("maskSecret(value) = %q, want (set) (must not echo the key)", got)
	}
}

func TestMaskToken(t *testing.T) {
	if got := maskToken(""); got != "(none)" {
		t.Errorf("maskToken(empty) = %q, want (none)", got)
	}
	// Must not leak the token's true length.
	long := maskToken("abcdefghijklmnop")
	if long != "****mnop" {
		t.Errorf("maskToken = %q, want ****mnop (fixed-width, last 4)", long)
	}
	if strings.Contains(maskToken("abcd"), "a") {
		t.Errorf("maskToken(short) leaked characters: %q", maskToken("abcd"))
	}
}
