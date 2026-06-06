package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/panakour/subsnag/internal/downloader"
	"github.com/panakour/subsnag/internal/opensubtitles"
)

// downloadFlags collects the flag values for the download command.
type downloadFlags struct {
	langs           []string
	recursive       bool
	force           bool
	format          string
	dryRun          bool
	hearingImpaired string
}

// newDownloadCmd builds the `subsnag download` command which downloads subtitles
// for one or more video files or directories.
func newDownloadCmd() *cobra.Command {
	var f downloadFlags

	cmd := &cobra.Command{
		Use:   "download <path...>",
		Short: "Download subtitles for video files or directories",
		Long:  "Download subtitles for the given video files or directories. Each video is matched by its movie hash when possible, falling back to a title/year search. Subtitles are written next to the video as <name>.<lang>.<format>.",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			client, err := newClient(cfg)
			if err != nil {
				return err
			}

			langs := normalizeLangs(f.langs)
			if len(langs) == 0 {
				langs = defaultLangs(cfg.Languages)
			}

			opts := downloader.Options{
				Languages:       langs,
				Recursive:       f.recursive,
				Overwrite:       f.force,
				Format:          f.format,
				DryRun:          f.dryRun,
				HearingImpaired: f.hearingImpaired,
			}

			d := downloader.New(client, cmd.OutOrStdout())
			results, err := d.Run(cmd.Context(), args, opts)
			if err != nil {
				return fmt.Errorf("cli: download: %w", withLoginHint(err))
			}

			return summarize(cmd, results)
		},
	}

	fl := cmd.Flags()
	fl.StringSliceVarP(&f.langs, "lang", "l", nil, "languages to download, comma separated (default: config or en)")
	fl.BoolVarP(&f.recursive, "recursive", "r", false, "recurse into directories")
	fl.BoolVarP(&f.force, "force", "f", false, "overwrite existing subtitle files")
	fl.StringVar(&f.format, "format", "srt", "subtitle file format")
	fl.BoolVar(&f.dryRun, "dry-run", false, "find subtitles but do not download them")
	fl.StringVar(&f.hearingImpaired, "hearing-impaired", "", "hearing-impaired filter: include, exclude or only")
	return cmd
}

// summarize prints the run summary line and decides the command's error
// (non-nil only when every result failed, so the exit code is non-zero).
func summarize(cmd *cobra.Command, results []downloader.Result) error {
	var downloaded, skipped, notFound, matched, errCount int
	var notAuth bool

	for _, r := range results {
		switch {
		case r.Err != nil:
			errCount++
			var apiErr *opensubtitles.APIError
			if errors.Is(r.Err, opensubtitles.ErrNotAuthenticated) ||
				(errors.As(r.Err, &apiErr) && apiErr.IsUnauthorized()) {
				notAuth = true
			}
		case r.Skipped:
			skipped++
		case r.Reason == downloader.ReasonDryRun:
			matched++
		case r.SubtitlePath != "":
			downloaded++
		default:
			notFound++
		}
	}

	fmt.Fprintf(cmd.OutOrStdout(), "%d downloaded, %d skipped, %d not found, %d errors\n",
		downloaded, skipped, notFound, errCount)
	if matched > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "%d matched (dry-run, not downloaded)\n", matched)
	}

	if notAuth {
		fmt.Fprintln(cmd.OutOrStdout(), "Some downloads failed authentication; run `subsnag login` to authenticate.")
	}

	if len(results) > 0 && errCount == len(results) {
		return errors.New("cli: all downloads failed")
	}
	return nil
}
