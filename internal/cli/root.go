// Package cli implements the cobra command tree for the subsnag binary,
// wiring together configuration loading, the OpenSubtitles client and the
// downloader so subtitles can be searched and fetched from the terminal.
package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/panakour/subsnag/internal/config"
	"github.com/panakour/subsnag/internal/opensubtitles"
)

// Persistent flag values shared across all commands.
//
//nolint:gochecknoglobals
var (
	flagConfigPath string
	flagAPIKey     string
	flagUserAgent  string
	flagVerbose    bool
)

// Execute builds the root command tree, runs it under a signal-aware context,
// and returns the process exit code: 0 on success, 130 on cancellation
// (Ctrl-C / SIGTERM), and 1 on any other error.
func Execute() int {
	ctx, cancel := signalContext()
	defer cancel()

	err := newRootCmd().ExecuteContext(ctx)

	switch {
	case err == nil:
		return 0
	case errors.Is(err, context.Canceled):
		fmt.Fprintln(os.Stderr, "canceled")

		return 130
	default:
		fmt.Fprintln(os.Stderr, "error: "+err.Error())

		return 1
	}
}

// newRootCmd constructs the root cobra command and attaches every subcommand
// and persistent flag.
func newRootCmd() *cobra.Command {
	rootCmd := &cobra.Command{
		Use:           "subsnag",
		Short:         "Find and download subtitles from OpenSubtitles",
		Long:          "subsnag searches OpenSubtitles for subtitles matching your local video files and downloads them, matching by movie hash when possible.",
		Version:       Version(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	pf := rootCmd.PersistentFlags()
	pf.StringVar(&flagConfigPath, "config", "", "path to config file (overrides default location)")
	pf.StringVar(&flagAPIKey, "api-key", "", "OpenSubtitles API key (overrides config and env)")
	pf.StringVar(&flagUserAgent, "user-agent", "", "User-Agent header sent to the API (overrides config)")
	pf.BoolVarP(&flagVerbose, "verbose", "v", false, "enable verbose output")

	rootCmd.AddCommand(
		newLoginCmd(),
		newLogoutCmd(),
		newConfigCmd(),
		newSearchCmd(),
		newDownloadCmd(),
		newVersionCmd(),
	)

	return rootCmd
}

// signalContext returns a context that is cancelled on SIGINT or SIGTERM.
func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// withLoginHint augments authentication failures — the pre-flight
// ErrNotAuthenticated and a server-side 401/403 (expired or revoked token) —
// with guidance to run `subsnag login`. Other errors are returned unchanged.
func withLoginHint(err error) error {
	if err == nil {
		return nil
	}

	var apiErr *opensubtitles.APIError
	if errors.Is(err, opensubtitles.ErrNotAuthenticated) || (errors.As(err, &apiErr) && apiErr.IsUnauthorized()) {
		return fmt.Errorf("%w\nrun `subsnag login` to authenticate", err)
	}

	return err
}

// loadConfig honours the --config flag (by exporting SUBSNAG_CONFIG before the
// config package reads it) and then loads the on-disk configuration. Env
// overrides (SUBSNAG_API_KEY, SUBSNAG_USER_AGENT) are applied later at the point of
// use by resolveAPIKey/resolveUserAgent, never persisted.
func loadConfig() (*config.Config, error) {
	if flagConfigPath != "" {
		if err := os.Setenv("SUBSNAG_CONFIG", flagConfigPath); err != nil {
			return nil, fmt.Errorf("cli: set SUBSNAG_CONFIG: %w", err)
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("cli: load config: %w", err)
	}
	if flagVerbose {
		if p, perr := config.Path(); perr == nil {
			fmt.Fprintf(os.Stderr, "verbose: config=%s\n", p)
		}
	}
	return cfg, nil
}

// resolveAPIKey resolves the API key using the precedence
// flag > SUBSNAG_API_KEY env > config.
func resolveAPIKey(cfg *config.Config) string {
	if flagAPIKey != "" {
		return flagAPIKey
	}
	if env := os.Getenv("SUBSNAG_API_KEY"); env != "" {
		return env
	}
	return cfg.APIKey
}

// resolveUserAgent resolves the User-Agent using the precedence
// flag > SUBSNAG_USER_AGENT env > config > built-in default.
func resolveUserAgent(cfg *config.Config) string {
	if flagUserAgent != "" {
		return flagUserAgent
	}
	if env := os.Getenv("SUBSNAG_USER_AGENT"); env != "" {
		return env
	}
	if cfg.UserAgent != "" {
		return cfg.UserAgent
	}
	return defaultUserAgent()
}

// newClient builds a configured OpenSubtitles client from the loaded config and
// the global flags. It returns a clear error when no API key is available.
func newClient(cfg *config.Config) (*opensubtitles.Client, error) {
	apiKey := resolveAPIKey(cfg)
	if apiKey == "" {
		return nil, errors.New("cli: no API key configured; set one with `subsnag config set-key <APIKEY>` or the SUBSNAG_API_KEY env var")
	}
	userAgent := resolveUserAgent(cfg)
	if flagVerbose {
		baseURL := cfg.BaseURL
		if baseURL == "" {
			baseURL = opensubtitles.DefaultBaseURL
		}
		fmt.Fprintf(os.Stderr, "verbose: api=%s user-agent=%q authenticated=%t\n", baseURL, userAgent, cfg.Token != "")
	}
	return opensubtitles.New(opensubtitles.Config{
		APIKey:    apiKey,
		UserAgent: userAgent,
		BaseURL:   cfg.BaseURL,
		Token:     cfg.Token,
	}), nil
}
