package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/panakour/subsnag/internal/fsutil"
	"github.com/panakour/subsnag/internal/hash"
	"github.com/panakour/subsnag/internal/opensubtitles"
)

// searchFlags collects the flag values for the search command.
type searchFlags struct {
	langs           []string
	imdb            string
	tmdb            string
	season          int
	episode         int
	year            int
	typ             string
	hashPath        string
	hearingImpaired string
	page            int
	download        int
	output          string
}

// newSearchCmd builds the `subsnag search` command which queries OpenSubtitles and
// prints a numbered result table, optionally downloading a chosen result.
func newSearchCmd() *cobra.Command {
	var f searchFlags

	cmd := &cobra.Command{
		Use:   "search [query...]",
		Short: "Search OpenSubtitles for subtitles",
		Long:  "Search OpenSubtitles by free-text query, IMDb/TMDb id, or a local video file's movie hash. Results are printed as a numbered table; use --download N to fetch the Nth result.",
		Args:  cobra.ArbitraryArgs,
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

			params := opensubtitles.SearchParams{
				Query:           joinArgs(args),
				IMDBID:          f.imdb,
				TMDBID:          f.tmdb,
				Languages:       langs,
				Type:            f.typ,
				Year:            f.year,
				SeasonNumber:    f.season,
				EpisodeNumber:   f.episode,
				HearingImpaired: f.hearingImpaired,
				Page:            f.page,
			}

			if f.hashPath != "" {
				h, err := hash.Compute(f.hashPath)
				if err != nil {
					return fmt.Errorf("cli: compute hash: %w", err)
				}
				params.MovieHash = h
			}

			ctx := cmd.Context()

			resp, err := client.Search(ctx, params)
			if err != nil {
				return fmt.Errorf("cli: search: %w", withLoginHint(err))
			}

			if len(resp.Data) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No subtitles found.")
				return nil
			}

			printResults(cmd, resp)

			if f.download > 0 {
				return downloadNth(ctx, cmd, client, resp, f)
			}
			return nil
		},
	}

	fl := cmd.Flags()
	fl.StringSliceVarP(&f.langs, "lang", "l", nil, "languages to search, comma separated (default: config or en)")
	fl.StringVar(&f.imdb, "imdb", "", "filter by IMDb id")
	fl.StringVar(&f.tmdb, "tmdb", "", "filter by TMDb id")
	fl.IntVar(&f.season, "season", 0, "filter by season number")
	fl.IntVar(&f.episode, "episode", 0, "filter by episode number")
	fl.IntVar(&f.year, "year", 0, "filter by release year")
	fl.StringVar(&f.typ, "type", "", "feature type: movie or episode")
	fl.StringVar(&f.hashPath, "hash", "", "path to a video file; search by its movie hash")
	fl.StringVar(&f.hearingImpaired, "hearing-impaired", "", "hearing-impaired filter: include, exclude or only")
	fl.IntVar(&f.page, "page", 0, "results page number")
	fl.IntVarP(&f.download, "download", "d", 0, "download the Nth listed result (1-based)")
	fl.StringVarP(&f.output, "output", "o", "", "output file or directory for --download")
	return cmd
}

// printResults renders the search response as an aligned numbered table.
func printResults(cmd *cobra.Command, resp *opensubtitles.SearchResponse) {
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "#\tLANG\tDOWNLOADS\tHASH\tRELEASE")
	for i, sub := range resp.Data {
		hashMark := ""
		if sub.Attributes.MovieHashMatch {
			hashMark = "✓"
		}
		fmt.Fprintf(w, "%d\t%s\t%d\t%s\t%s\n",
			i+1,
			sub.Attributes.Language,
			sub.Attributes.DownloadCount,
			hashMark,
			sub.Attributes.Release,
		)
	}
	_ = w.Flush()
	fmt.Fprintf(cmd.OutOrStdout(), "\nPage %d of %d (%d total)\n", resp.Page, resp.TotalPages, resp.TotalCount)
}

// downloadNth requests and writes the file for the Nth (1-based) search result.
func downloadNth(ctx context.Context, cmd *cobra.Command, client *opensubtitles.Client, resp *opensubtitles.SearchResponse, f searchFlags) error {
	if f.download < 1 || f.download > len(resp.Data) {
		return fmt.Errorf("cli: --download %d is out of range (1..%d)", f.download, len(resp.Data))
	}
	sub := resp.Data[f.download-1]
	if len(sub.Attributes.Files) == 0 {
		return errors.New("cli: selected result has no downloadable file")
	}
	file := sub.Attributes.Files[0]

	dl, err := client.RequestDownload(ctx, file.FileID, "")
	if err != nil {
		return fmt.Errorf("cli: request download: %w", withLoginHint(err))
	}

	// An empty link means the API accepted the request but returned no file,
	// typically because the daily download quota is exhausted.
	if dl.Link == "" {
		msg := dl.Message
		if msg == "" {
			msg = "no download link returned (quota exhausted?)"
		}
		return fmt.Errorf("cli: %s", msg)
	}

	data, err := client.FetchContent(ctx, dl.Link)
	if err != nil {
		return fmt.Errorf("cli: fetch subtitle: %w", err)
	}

	outPath := resolveOutputPath(f.output, dl.FileName, file.FileName)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fmt.Errorf("cli: create output directory: %w", err)
	}
	if err := fsutil.WriteFileAtomic(outPath, data, 0o644); err != nil {
		return fmt.Errorf("cli: write subtitle: %w", err)
	}

	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Downloaded %q -> %s\n", sub.Attributes.Release, outPath)
	if dl.Message != "" {
		fmt.Fprintln(out, dl.Message)
	}
	fmt.Fprintf(out, "Downloads remaining today: %d\n", dl.Remaining)
	if dl.ResetTimeUTC != "" {
		fmt.Fprintf(out, "Quota resets at: %s\n", dl.ResetTimeUTC)
	}
	return nil
}

// resolveOutputPath picks the destination path for a downloaded subtitle,
// honouring --output which may name a file or an existing directory. Names
// supplied by the API are reduced to a safe base name to prevent path
// traversal outside the intended directory.
func resolveOutputPath(output, dlName, fileName string) string {
	name := sanitizeName(cmp.Or(dlName, fileName, "subtitle.srt"))
	if output == "" {
		return name
	}
	if isExistingDir(output) {
		return filepath.Join(output, name)
	}
	return output
}

// sanitizeName reduces a (possibly server-supplied) file name to a safe base
// name, never allowing directory separators or "."/".." to escape the target.
func sanitizeName(name string) string {
	base := filepath.Base(filepath.Clean(name))
	if base == "." || base == ".." || base == string(os.PathSeparator) || base == "" {
		return "subtitle.srt"
	}
	return base
}

// isExistingDir reports whether p exists and is a directory.
func isExistingDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// joinArgs joins positional query words with single spaces.
func joinArgs(args []string) string {
	return strings.TrimSpace(strings.Join(args, " "))
}

// defaultLangs returns the configured languages or ["en"] when none are set.
func defaultLangs(cfgLangs []string) []string {
	if langs := normalizeLangs(cfgLangs); len(langs) > 0 {
		return langs
	}
	return []string{"en"}
}

// normalizeLangs lowercases and trims language codes, dropping empty entries so
// the API query and the on-disk subtitle filename always agree.
func normalizeLangs(langs []string) []string {
	out := make([]string, 0, len(langs))
	for _, l := range langs {
		if l = strings.ToLower(strings.TrimSpace(l)); l != "" {
			out = append(out, l)
		}
	}
	return out
}
