// Package downloader orchestrates discovering video files, searching
// OpenSubtitles for matching subtitles, and writing the subtitle files
// next to their videos.
package downloader

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/panakour/subsnag/internal/fsutil"
	"github.com/panakour/subsnag/internal/hash"
	"github.com/panakour/subsnag/internal/media"
	"github.com/panakour/subsnag/internal/opensubtitles"
)

// ReasonDryRun is the Result.Reason set for a dry-run match (nothing written).
const ReasonDryRun = "dry-run (not downloaded)"

// errQuotaExhausted marks a result whose download was refused because the daily
// OpenSubtitles download quota is exhausted. Run stops the batch when it sees
// this rather than re-requesting a link for every remaining pair.
var errQuotaExhausted = errors.New("daily download quota exhausted")

// Options controls how Run discovers videos and downloads subtitles.
type Options struct {
	// Languages is the list of ISO-639-1 language codes to fetch. Empty
	// defaults to ["en"].
	Languages []string
	// Recursive walks directories recursively when true.
	Recursive bool
	// Overwrite re-downloads subtitles even if the target file exists.
	Overwrite bool
	// Format is the subtitle format (file extension). Empty defaults to "srt".
	Format string
	// DryRun resolves the best subtitle but does not download or write it.
	DryRun bool
	// HearingImpaired filters by hearing-impaired status ("", "include",
	// "exclude", "only").
	HearingImpaired string
}

// Result describes the outcome of processing a single (video, language) pair.
type Result struct {
	// VideoPath is the source video file.
	VideoPath string
	// Language is the ISO-639-1 language code that was requested.
	Language string
	// SubtitlePath is the destination subtitle path (set when a target was
	// determined, even on skip or dry-run).
	SubtitlePath string
	// Release is the release name of the chosen subtitle, if any.
	Release string
	// MatchedByHash reports whether the chosen subtitle matched by moviehash.
	MatchedByHash bool
	// Skipped reports that processing was skipped (e.g. file already exists).
	Skipped bool
	// Reason is a short human-readable explanation of the outcome.
	Reason string
	// Err holds any error encountered while processing this pair.
	Err error
}

// subtitleService is the subset of the OpenSubtitles client that the downloader
// needs. Defining it here (rather than in the opensubtitles package) keeps the
// abstraction small and consumer-owned; *opensubtitles.Client satisfies it
// implicitly, and tests can supply a fake.
type subtitleService interface {
	Search(ctx context.Context, p opensubtitles.SearchParams) (*opensubtitles.SearchResponse, error)
	RequestDownload(ctx context.Context, fileID int, format string) (*opensubtitles.DownloadResult, error)
	FetchContent(ctx context.Context, link string) ([]byte, error)
}

// Downloader ties together an OpenSubtitles client and an output writer to
// run subtitle download workflows.
type Downloader struct {
	client subtitleService
	out    io.Writer
}

// New returns a Downloader using the given client and output writer. If out is
// nil, output is discarded.
func New(client subtitleService, out io.Writer) *Downloader {
	if out == nil {
		out = io.Discard
	}
	return &Downloader{client: client, out: out}
}

// Run discovers video files under the given paths and downloads subtitles for
// each requested language. It continues past per-file errors, recording them
// in the corresponding Result.Err. It returns an error only when no videos can
// be discovered at all (no paths, or all paths fail discovery).
func (d *Downloader) Run(ctx context.Context, paths []string, opts Options) ([]Result, error) {
	if len(opts.Languages) == 0 {
		opts.Languages = []string{"en"}
	}
	if opts.Format == "" {
		opts.Format = "srt"
	}

	if len(paths) == 0 {
		return nil, errors.New("downloader: no paths provided")
	}

	var videos []string
	var discoverErrs []error
	for _, p := range paths {
		found, err := media.Discover(p, opts.Recursive)
		if err != nil {
			discoverErrs = append(discoverErrs, fmt.Errorf("discover %q: %w", p, err))
			continue
		}
		videos = append(videos, found...)
	}

	// Only fail outright if discovery of all paths failed.
	if len(videos) == 0 && len(discoverErrs) == len(paths) && len(discoverErrs) > 0 {
		return nil, fmt.Errorf("downloader: failed to discover videos: %w", errors.Join(discoverErrs...))
	}

	videos = dedupeSorted(videos)

	var results []Result
	for _, video := range videos {
		for _, lang := range opts.Languages {
			// Abort promptly on cancellation (e.g. Ctrl-C) rather than
			// emitting a context-cancelled error for every remaining pair.
			if err := ctx.Err(); err != nil {
				return results, fmt.Errorf("downloader: %w", err)
			}
			res := d.process(ctx, video, lang, opts)
			results = append(results, res)
			d.writeStatus(res)

			// If this pair was aborted by cancellation (e.g. Ctrl-C arrived
			// mid-request), surface it as the run error so the caller exits 130
			// rather than reporting "all downloads failed".
			if errors.Is(res.Err, context.Canceled) || ctx.Err() != nil {
				return results, fmt.Errorf("downloader: %w", context.Canceled)
			}

			// Once the daily quota is exhausted every further /download would
			// fail identically, so stop the batch cleanly instead.
			if errors.Is(res.Err, errQuotaExhausted) {
				fmt.Fprintln(d.out, "Stopping: daily download quota exhausted; remaining files were skipped.")

				return results, nil
			}
		}
	}

	return results, nil
}

// process handles a single video/language pair per the contract.
func (d *Downloader) process(ctx context.Context, video, lang string, opts Options) Result {
	outPath := subtitlePath(video, lang, opts.Format)

	if !opts.Overwrite {
		if _, err := os.Stat(outPath); err == nil {
			return Result{
				VideoPath:    video,
				Language:     lang,
				SubtitlePath: outPath,
				Skipped:      true,
				Reason:       "subtitle already exists",
			}
		}
	}

	h, _ := hash.Compute(video) // ignore error; h may be "".
	info := media.Parse(video)

	var results []opensubtitles.Subtitle

	// Attempt 1: search by moviehash, keep only confirmed hash matches.
	if h != "" {
		resp, err := d.client.Search(ctx, opensubtitles.SearchParams{
			MovieHash:       h,
			Languages:       []string{lang},
			HearingImpaired: opts.HearingImpaired,
		})
		if err != nil {
			return Result{
				VideoPath: video,
				Language:  lang,
				Err:       fmt.Errorf("downloader: search by hash for %q: %w", video, err),
			}
		}
		if resp != nil {
			for _, sub := range resp.Data {
				if sub.Attributes.MovieHashMatch {
					results = append(results, sub)
				}
			}
		}
	}

	// Attempt 2: metadata search if attempt 1 yielded nothing usable.
	if len(results) == 0 {
		typ := "movie"
		if info.IsShow {
			typ = "episode"
		}
		resp, err := d.client.Search(ctx, opensubtitles.SearchParams{
			Query:           info.Query(),
			Languages:       []string{lang},
			HearingImpaired: opts.HearingImpaired,
			Year:            info.Year,
			Type:            typ,
			SeasonNumber:    info.Season,
			EpisodeNumber:   info.Episode,
		})
		if err != nil {
			return Result{
				VideoPath: video,
				Language:  lang,
				Err:       fmt.Errorf("downloader: search for %q: %w", video, err),
			}
		}
		if resp != nil {
			results = resp.Data
		}
	}

	best, fileID, ok := pickBest(results)
	if !ok {
		return Result{
			VideoPath: video,
			Language:  lang,
			Reason:    "no subtitle found",
		}
	}

	if opts.DryRun {
		return Result{
			VideoPath:     video,
			Language:      lang,
			SubtitlePath:  outPath,
			Release:       best.Attributes.Release,
			MatchedByHash: best.Attributes.MovieHashMatch,
			Reason:        ReasonDryRun,
		}
	}

	dl, err := d.client.RequestDownload(ctx, fileID, opts.Format)
	if err != nil {
		// ErrNotAuthenticated is preserved through %w; the CLI layer detects it
		// and prints the "run subsnag login" hint once, so no special case here.
		return Result{
			VideoPath: video,
			Language:  lang,
			Err:       fmt.Errorf("downloader: request download for %q: %w", video, err),
		}
	}

	// The API can return HTTP 200 with an empty link when the daily download
	// quota is exhausted; surface that message instead of a cryptic GET error
	// and mark it so Run can stop the batch rather than retry every pair.
	if dl.Link == "" {
		msg := dl.Message
		if msg == "" {
			msg = "no download link returned (quota exhausted?)"
		}
		return Result{
			VideoPath: video,
			Language:  lang,
			Err:       fmt.Errorf("downloader: %s: %w", msg, errQuotaExhausted),
		}
	}

	data, err := d.client.FetchContent(ctx, dl.Link)
	if err != nil {
		return Result{
			VideoPath: video,
			Language:  lang,
			Err:       fmt.Errorf("downloader: fetch content for %q: %w", video, err),
		}
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return Result{
			VideoPath: video,
			Language:  lang,
			Err:       fmt.Errorf("downloader: create directory for %q: %w", outPath, err),
		}
	}
	if err := fsutil.WriteFileAtomic(outPath, data, 0o644); err != nil {
		return Result{
			VideoPath: video,
			Language:  lang,
			Err:       fmt.Errorf("downloader: write subtitle %q: %w", outPath, err),
		}
	}

	return Result{
		VideoPath:     video,
		Language:      lang,
		SubtitlePath:  outPath,
		Release:       best.Attributes.Release,
		MatchedByHash: best.Attributes.MovieHashMatch,
	}
}

// pickBest selects the best subtitle from results. It ignores subtitles with no
// files, then sorts by (MovieHashMatch desc, FromTrusted desc, DownloadCount
// desc) and returns the first along with its first file ID.
func pickBest(results []opensubtitles.Subtitle) (opensubtitles.Subtitle, int, bool) {
	candidates := make([]opensubtitles.Subtitle, 0, len(results))
	for _, sub := range results {
		if len(sub.Attributes.Files) > 0 {
			candidates = append(candidates, sub)
		}
	}
	if len(candidates) == 0 {
		return opensubtitles.Subtitle{}, 0, false
	}

	slices.SortStableFunc(candidates, func(x, y opensubtitles.Subtitle) int {
		a, b := x.Attributes, y.Attributes
		if a.MovieHashMatch != b.MovieHashMatch {
			if a.MovieHashMatch {
				return -1
			}
			return 1
		}
		if a.FromTrusted != b.FromTrusted {
			if a.FromTrusted {
				return -1
			}
			return 1
		}
		// Higher DownloadCount first (note the reversed argument order).
		return cmp.Compare(b.DownloadCount, a.DownloadCount)
	})

	best := candidates[0]
	return best, best.Attributes.Files[0].FileID, true
}

// subtitlePath builds the destination path: base (without ext) + "." + lang +
// "." + format, in the same directory as video.
func subtitlePath(video, lang, format string) string {
	ext := filepath.Ext(video)
	base := strings.TrimSuffix(video, ext)
	return base + "." + lang + "." + format
}

// dedupeSorted returns the unique paths sorted ascending, without modifying the
// caller's slice.
func dedupeSorted(paths []string) []string {
	out := slices.Clone(paths)
	slices.Sort(out)
	return slices.Compact(out)
}

// writeStatus prints a one-line human-readable status for a Result.
func (d *Downloader) writeStatus(r Result) {
	name := filepath.Base(r.VideoPath)
	switch {
	case r.Err != nil:
		fmt.Fprintf(d.out, "[%s] %s: error: %v\n", r.Language, name, r.Err)
	case r.Skipped:
		fmt.Fprintf(d.out, "[%s] %s: skipped (%s)\n", r.Language, name, r.Reason)
	case r.Reason == "no subtitle found":
		fmt.Fprintf(d.out, "[%s] %s: not found\n", r.Language, name)
	case r.Reason == ReasonDryRun:
		fmt.Fprintf(d.out, "[%s] %s: dry-run -> %s (%s)\n", r.Language, name, filepath.Base(r.SubtitlePath), r.Release)
	default:
		match := ""
		if r.MatchedByHash {
			match = " [hash match]"
		}
		fmt.Fprintf(d.out, "[%s] %s: downloaded -> %s%s\n", r.Language, name, filepath.Base(r.SubtitlePath), match)
	}
}
