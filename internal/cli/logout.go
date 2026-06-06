package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

// newLogoutCmd builds the `subsnag logout` command which clears the stored session
// token.
func newLogoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Clear the stored OpenSubtitles session token",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			cfg.Token = ""
			if err := cfg.Save(); err != nil {
				return fmt.Errorf("cli: save config: %w", err)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Logged out; session token cleared.")
			return nil
		},
	}
}
