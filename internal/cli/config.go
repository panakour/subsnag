package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/panakour/subsnag/internal/config"
)

// newConfigCmd builds the `subsnag config` command group used to inspect and
// mutate the persisted configuration.
func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect and modify the subsnag configuration",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(
		newConfigShowCmd(),
		newConfigPathCmd(),
		newConfigSetKeyCmd(),
		newConfigSetAgentCmd(),
		newConfigSetLangsCmd(),
	)
	return cmd
}

// maskToken shows a fixed-width mask plus the last four characters of the
// rotating session token, enough for a debugging fingerprint without revealing
// the token's true length.
func maskToken(token string) string {
	if token == "" {
		return "(none)"
	}
	if len(token) <= 4 {
		return "****"
	}
	return "****" + token[len(token)-4:]
}

// maskSecret hides a durable secret (the API key) entirely, reporting only
// whether it is set. Unlike the rotating token it is never partially echoed,
// since `config show` output is routinely pasted into bug reports.
func maskSecret(secret string) string {
	if secret == "" {
		return "(none)"
	}
	return "(set)"
}

func newConfigShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Print the current configuration (token masked)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			ua := cfg.UserAgent
			if ua == "" {
				ua = defaultUserAgent() + " (default)"
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "api_key:    %s\n", maskSecret(cfg.APIKey))
			fmt.Fprintf(out, "user_agent: %s\n", ua)
			fmt.Fprintf(out, "username:   %s\n", emptyDash(cfg.Username))
			fmt.Fprintf(out, "token:      %s\n", maskToken(cfg.Token))
			fmt.Fprintf(out, "base_url:   %s\n", emptyDash(cfg.BaseURL))
			fmt.Fprintf(out, "languages:  %s\n", emptyDash(strings.Join(cfg.Languages, ",")))
			return nil
		},
	}
}

// emptyDash renders an empty string as a dash for readable output.
func emptyDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func newConfigPathCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "Print the path to the configuration file",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if flagConfigPath != "" {
				fmt.Fprintln(cmd.OutOrStdout(), flagConfigPath)
				return nil
			}
			p, err := config.Path()
			if err != nil {
				return fmt.Errorf("cli: resolve config path: %w", err)
			}
			fmt.Fprintln(cmd.OutOrStdout(), p)
			return nil
		},
	}
}

func newConfigSetKeyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set-key <APIKEY>",
		Short: "Store the OpenSubtitles API key",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return mutateConfig(func(cfg *config.Config) { cfg.APIKey = args[0] }, cmd, "API key saved.")
		},
	}
}

func newConfigSetAgentCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set-agent <USERAGENT>",
		Short: "Store the User-Agent header value",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return mutateConfig(func(cfg *config.Config) { cfg.UserAgent = args[0] }, cmd, "User-Agent saved.")
		},
	}
}

func newConfigSetLangsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set-langs <en,es,pt-br>",
		Short: "Store the default subtitle languages (comma separated)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			langs := parseLangs(args[0])
			return mutateConfig(func(cfg *config.Config) { cfg.Languages = langs }, cmd, "Languages saved.")
		},
	}
}

// parseLangs splits a comma list into trimmed, lower-cased, non-empty language
// codes.
func parseLangs(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// mutateConfig loads the config, applies fn, saves it, and prints msg.
func mutateConfig(fn func(*config.Config), cmd *cobra.Command, msg string) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	fn(cfg)
	if err := cfg.Save(); err != nil {
		return fmt.Errorf("cli: save config: %w", err)
	}
	fmt.Fprintln(cmd.OutOrStdout(), msg)
	return nil
}
