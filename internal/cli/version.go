package cli

import (
	"fmt"
	"runtime"

	"github.com/spf13/cobra"
)

// Build metadata, injected at release time via goreleaser ldflags
// (-X github.com/panakour/subsnag/internal/cli.version=... etc.).
//
//nolint:gochecknoglobals
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// Version returns the human-readable build version string used by --version.
func Version() string { return fmt.Sprintf("%s (%s, built %s)", version, commit, date) }

// defaultUserAgent returns the User-Agent sent to OpenSubtitles when none is
// configured. It is derived from the build version so released binaries
// self-report their real version instead of a frozen literal.
func defaultUserAgent() string {
	return fmt.Sprintf("subsnag/%s (+https://github.com/panakour/subsnag)", version)
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print detailed version information",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			cmd.Printf("subsnag %s\n", version)
			cmd.Printf("  commit:   %s\n", commit)
			cmd.Printf("  built:    %s\n", date)
			cmd.Printf("  platform: %s/%s\n", runtime.GOOS, runtime.GOARCH)
			cmd.Printf("  go:       %s\n", runtime.Version())
		},
	}
}
