package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// newLoginCmd builds the `subsnag login` command which authenticates against
// OpenSubtitles and persists the returned token.
func newLoginCmd() *cobra.Command {
	var (
		username string
		password string
	)

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate with OpenSubtitles and store the session token",
		Long:  "Log in to OpenSubtitles using your account credentials. The username may be supplied with --username or via the saved config; the password may be supplied with --password, the SUBSNAG_PASSWORD env var, or an interactive secure prompt.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}

			client, err := newClient(cfg)
			if err != nil {
				return err
			}

			user := resolveUsername(cmd, username, cfg.Username)
			if user == "" {
				return errors.New("cli: username is required")
			}

			pass, err := resolvePassword(cmd, password)
			if err != nil {
				return err
			}
			if pass == "" {
				return errors.New("cli: password is required")
			}

			result, err := client.Login(cmd.Context(), user, pass)
			if err != nil {
				return fmt.Errorf("cli: login: %w", err)
			}

			cfg.Token = result.Token
			cfg.Username = user
			cfg.BaseURL = client.BaseURL()
			if err := cfg.Save(); err != nil {
				return fmt.Errorf("cli: save config: %w", err)
			}

			fmt.Fprintf(cmd.OutOrStdout(), "Logged in as %s\n", user)
			fmt.Fprintf(cmd.OutOrStdout(), "  level:              %s\n", result.User.Level)
			fmt.Fprintf(cmd.OutOrStdout(), "  vip:                %t\n", result.User.VIP)
			fmt.Fprintf(cmd.OutOrStdout(), "  allowed_downloads:  %d\n", result.User.AllowedDownloads)
			return nil
		},
	}

	cmd.Flags().StringVar(&username, "username", "", "OpenSubtitles account username")
	cmd.Flags().StringVar(&password, "password", "", "OpenSubtitles account password (insecure; prefer the prompt or SUBSNAG_PASSWORD)")
	return cmd
}

// resolveUsername resolves the username from the flag, then the config, then an
// interactive stdin prompt.
func resolveUsername(cmd *cobra.Command, flagVal, cfgVal string) string {
	if flagVal != "" {
		return flagVal
	}
	if cfgVal != "" {
		return cfgVal
	}
	fmt.Fprint(cmd.ErrOrStderr(), "Username: ")
	reader := bufio.NewReader(cmd.InOrStdin())
	line, _ := reader.ReadString('\n')
	return strings.TrimSpace(line)
}

// resolvePassword resolves the password from the flag, then SUBSNAG_PASSWORD, then
// a secure terminal prompt.
func resolvePassword(cmd *cobra.Command, flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	if env := os.Getenv("SUBSNAG_PASSWORD"); env != "" {
		return env, nil
	}
	fmt.Fprint(cmd.ErrOrStderr(), "Password: ")
	data, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(cmd.ErrOrStderr())
	if err != nil {
		return "", fmt.Errorf("cli: read password: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}
