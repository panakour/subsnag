// Package media parses video file names into structured metadata and
// discovers video files on disk for subtitle lookup.
package media

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Info holds metadata parsed from a media file name.
type Info struct {
	Title   string
	Year    int
	Season  int
	Episode int
	IsShow  bool
}

// videoExtensions is the set of recognised video file extensions, stored
// lowercase and with a leading dot. Access it through IsVideo.
var videoExtensions = map[string]bool{
	".mkv":  true,
	".mp4":  true,
	".avi":  true,
	".mov":  true,
	".m4v":  true,
	".wmv":  true,
	".flv":  true,
	".webm": true,
	".mpg":  true,
	".mpeg": true,
	".ts":   true,
	".m2ts": true,
	".vob":  true,
	".ogv":  true,
	".3gp":  true,
	".divx": true,
}

var (
	// season/episode patterns (case-insensitive)
	reSeasonEpisodeSE = regexp.MustCompile(`(?i)s(\d{1,2})e(\d{1,2})`)
	reSeasonEpisodeX  = regexp.MustCompile(`(?i)(\d{1,2})x(\d{2})`)
	// resolution token such as 1920x1080 (delimits the title; never an episode)
	reResolution = regexp.MustCompile(`(?i)(\d{3,4})x(\d{3,4})`)
	// standalone 4-digit year token (19xx or 20xx)
	reYear = regexp.MustCompile(`\b(19\d{2}|20\d{2})\b`)
	// runs of whitespace
	reSpaces = regexp.MustCompile(`\s+`)
)

// knownTags are release/quality tags (lowercase) used to delimit the title.
// Hyphens are normalised to spaces before matching, so multi-word tags such as
// "blu ray" / "web dl" are written here in their de-hyphenated form.
var knownTags = []string{
	"1080p", "720p", "2160p", "480p", "bluray", "blu ray", "brrip", "bdrip",
	"webrip", "web dl", "hdtv", "x264", "x265", "h264", "h265", "hevc",
	"aac", "dts", "ac3", "proper", "repack",
}

// Parse extracts structured Info from the given file path.
func Parse(path string) Info {
	base := filepath.Base(path)
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}

	// Replace separators and bracketing punctuation with spaces so tokens such
	// as "(2010)" or "[1080p]" never stay glued to the title.
	cleaned := strings.NewReplacer(
		".", " ", "_", " ", "-", " ",
		"(", " ", ")", " ", "[", " ", "]", " ", "{", " ", "}", " ",
	).Replace(base)
	cleaned = reSpaces.ReplaceAllString(cleaned, " ")
	cleaned = strings.TrimSpace(cleaned)

	var info Info

	// Track the earliest index at which the title should be cut.
	cutIndex := len(cleaned)

	// Detect season/episode (token-aware so resolutions like 1920x1080 are not
	// misread as an SxxExx / NxNN episode).
	if season, episode, idx, ok := findSeasonEpisode(cleaned); ok {
		info.Season = season
		info.Episode = episode
		info.IsShow = true
		if idx < cutIndex {
			cutIndex = idx
		}
	}

	// A resolution token (e.g. 1920x1080) is never part of the title.
	if loc := matchOnBoundary(reResolution, cleaned); loc != nil && loc[0] < cutIndex {
		cutIndex = loc[0]
	}

	// Detect the release year. A 4-digit year that begins the name is part of
	// the title (e.g. the show "1923", or "2001 A Space Odyssey"), not the
	// release year, so use the first year token that has title text before it.
	for _, loc := range reYear.FindAllStringSubmatchIndex(cleaned, -1) {
		if loc[0] == 0 {
			continue
		}
		info.Year, _ = strconv.Atoi(cleaned[loc[2]:loc[3]])
		if loc[0] < cutIndex {
			cutIndex = loc[0]
		}

		break
	}

	// Detect the first known release/quality tag (token-aware, case-insensitive).
	if idx := firstTagIndex(cleaned); idx >= 0 && idx < cutIndex {
		cutIndex = idx
	}

	// Everything before the earliest detected token is the title. When a token
	// leads the name (e.g. "S01E01.Pilot"), cutIndex is 0 and the title is
	// empty on purpose, so the year/season/episode params drive the search
	// instead of a token-polluted query.
	info.Title = strings.TrimSpace(cleaned[:cutIndex])

	return info
}

// firstTagIndex returns the byte index of the start of the earliest known
// release/quality tag appearing as a standalone token, or -1 if none.
func firstTagIndex(cleaned string) int {
	lower := strings.ToLower(cleaned)
	best := -1
	for _, tag := range knownTags {
		start := 0
		for {
			idx := strings.Index(lower[start:], tag)
			if idx < 0 {
				break
			}
			abs := start + idx
			if isTokenBoundary(lower, abs, abs+len(tag)) {
				if best < 0 || abs < best {
					best = abs
				}
				break
			}
			start = abs + 1
		}
	}
	return best
}

// isTokenBoundary reports whether the substring [start,end) of s sits on token
// boundaries, i.e. is preceded and followed by a space or string edge.
func isTokenBoundary(s string, start, end int) bool {
	if start > 0 && s[start-1] != ' ' {
		return false
	}
	if end < len(s) && s[end] != ' ' {
		return false
	}
	return true
}

// findSeasonEpisode detects an SxxExx or NxNN season/episode token that sits on
// token boundaries (so resolutions such as 1920x1080 are not misread). It
// returns the season, episode, the byte index of the token start, and whether a
// match was found.
func findSeasonEpisode(cleaned string) (season, episode, index int, ok bool) {
	if loc := matchOnBoundary(reSeasonEpisodeSE, cleaned); loc != nil {
		season, _ = strconv.Atoi(cleaned[loc[2]:loc[3]])
		episode, _ = strconv.Atoi(cleaned[loc[4]:loc[5]])
		return season, episode, loc[0], true
	}
	if loc := matchOnBoundary(reSeasonEpisodeX, cleaned); loc != nil {
		season, _ = strconv.Atoi(cleaned[loc[2]:loc[3]])
		episode, _ = strconv.Atoi(cleaned[loc[4]:loc[5]])
		return season, episode, loc[0], true
	}
	return 0, 0, 0, false
}

// matchOnBoundary returns the first submatch index slice for re in s whose full
// match lies on token boundaries (space or string edge on both sides), or nil.
func matchOnBoundary(re *regexp.Regexp, s string) []int {
	for _, loc := range re.FindAllStringSubmatchIndex(s, -1) {
		if isTokenBoundary(s, loc[0], loc[1]) {
			return loc
		}
	}
	return nil
}

// Query returns the trimmed title used as the free-text search query.
func (i Info) Query() string {
	return strings.TrimSpace(i.Title)
}

// IsVideo reports whether the given path has a recognised video extension.
func IsVideo(path string) bool {
	return videoExtensions[strings.ToLower(filepath.Ext(path))]
}

// Discover returns the video files reachable from root. If root is a regular
// file it returns that file when it is a video (else an empty slice). If root
// is a directory it returns the contained video files, recursing when
// recursive is true. Hidden entries (names beginning with ".") are skipped.
// The result is sorted ascending.
func Discover(root string, recursive bool) ([]string, error) {
	fi, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("media: stat %q: %w", root, err)
	}

	if fi.Mode().IsRegular() {
		if IsVideo(root) {
			return []string{root}, nil
		}
		return []string{}, nil
	}

	var files []string

	if recursive {
		err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			name := d.Name()
			// Skip hidden entries (but not the root itself).
			if strings.HasPrefix(name, ".") && path != root {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.IsDir() && IsVideo(path) {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("media: walk %q: %w", root, err)
		}
	} else {
		entries, err := os.ReadDir(root)
		if err != nil {
			return nil, fmt.Errorf("media: read dir %q: %w", root, err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if e.IsDir() {
				continue
			}
			p := filepath.Join(root, e.Name())
			if IsVideo(p) {
				files = append(files, p)
			}
		}
	}

	slices.Sort(files)
	return files, nil
}
