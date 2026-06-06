package media

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseMovie(t *testing.T) {
	got := Parse("/x/The.Matrix.1999.1080p.BluRay.x264.mkv")
	if got.Title != "The Matrix" {
		t.Errorf("Title = %q, want %q", got.Title, "The Matrix")
	}
	if got.Year != 1999 {
		t.Errorf("Year = %d, want %d", got.Year, 1999)
	}
	if got.IsShow {
		t.Errorf("IsShow = true, want false")
	}
}

func TestParseShow(t *testing.T) {
	got := Parse("Show.Name.S01E02.720p.mkv")
	if got.Title != "Show Name" {
		t.Errorf("Title = %q, want %q", got.Title, "Show Name")
	}
	if got.Season != 1 {
		t.Errorf("Season = %d, want %d", got.Season, 1)
	}
	if got.Episode != 2 {
		t.Errorf("Episode = %d, want %d", got.Episode, 2)
	}
	if !got.IsShow {
		t.Errorf("IsShow = false, want true")
	}
}

func TestParseShowXFormat(t *testing.T) {
	got := Parse("Some Show 1x05 HDTV.avi")
	if got.Season != 1 {
		t.Errorf("Season = %d, want %d", got.Season, 1)
	}
	if got.Episode != 5 {
		t.Errorf("Episode = %d, want %d", got.Episode, 5)
	}
	if !got.IsShow {
		t.Errorf("IsShow = false, want true")
	}
	if got.Title != "Some Show" {
		t.Errorf("Title = %q, want %q", got.Title, "Some Show")
	}
}

func TestParseResolutionNotEpisode(t *testing.T) {
	// A resolution token must not be misread as an NxNN episode (regression).
	cases := []string{
		"/x/Movie.1920x1080.BluRay.x264.mkv",
		"Movie 1280x720.mkv",
	}
	for _, name := range cases {
		got := Parse(name)
		if got.IsShow {
			t.Errorf("Parse(%q): IsShow = true, want false (got %+v)", name, got)
		}
		if got.Title != "Movie" {
			t.Errorf("Parse(%q): Title = %q, want %q", name, got.Title, "Movie")
		}
	}
}

func TestParseHyphenatedTags(t *testing.T) {
	// blu-ray / web-dl have their hyphen normalised to a space before tag
	// matching, so they must still delimit the title (regression).
	cases := map[string]string{
		"The.Movie.Web-DL.mkv":       "The Movie",
		"The.Movie.Blu-Ray.x264.mkv": "The Movie",
	}
	for name, want := range cases {
		if got := Parse(name); got.Title != want {
			t.Errorf("Parse(%q): Title = %q, want %q", name, got.Title, want)
		}
	}
}

func TestParseLeadingEpisodeToken(t *testing.T) {
	// When the season/episode marker leads the name, the title is the (empty)
	// prefix before it and must NOT reintroduce the raw token (regression);
	// the season/episode params drive the search instead of "S01E01 Pilot".
	for _, name := range []string{"S01E01.Pilot.mkv", "S03E07.mkv"} {
		got := Parse(name)
		if got.Title != "" {
			t.Errorf("Parse(%q): Title = %q, want empty (token must not leak)", name, got.Title)
		}
		if !got.IsShow {
			t.Errorf("Parse(%q): IsShow = false, want true", name)
		}
	}
}

func TestParseBracketedYear(t *testing.T) {
	// Parentheses / brackets around the year must not glue punctuation to the
	// title (regression): "Movie (2010)" -> "Movie", not "Movie (".
	cases := map[string]string{
		"Movie (2010).mkv":        "Movie",
		"Movie [2010].mkv":        "Movie",
		"Another.Film.{2021}.mkv": "Another Film",
	}
	for name, want := range cases {
		got := Parse(name)
		if got.Title != want {
			t.Errorf("Parse(%q): Title = %q, want %q", name, got.Title, want)
		}
		if got.Year == 0 {
			t.Errorf("Parse(%q): Year = 0, want non-zero", name)
		}
	}
}

func TestParseLeadingYearTitle(t *testing.T) {
	// A 4-digit number that begins the name is part of the title, not the
	// release year (regression): the real release year, if any, comes later.
	t.Run("year-titled show", func(t *testing.T) {
		got := Parse("1923.2022.S01E01.mkv")
		if got.Title != "1923" {
			t.Errorf("Title = %q, want %q", got.Title, "1923")
		}
		if got.Year != 2022 {
			t.Errorf("Year = %d, want 2022", got.Year)
		}
		if got.Season != 1 || got.Episode != 1 {
			t.Errorf("season/episode = %d/%d, want 1/1", got.Season, got.Episode)
		}
	})

	t.Run("number-titled movie with later release year", func(t *testing.T) {
		got := Parse("2001.A.Space.Odyssey.1968.1080p.mkv")
		if got.Title != "2001 A Space Odyssey" {
			t.Errorf("Title = %q, want %q", got.Title, "2001 A Space Odyssey")
		}
		if got.Year != 1968 {
			t.Errorf("Year = %d, want 1968", got.Year)
		}
	})

	t.Run("year-titled movie, no release year", func(t *testing.T) {
		got := Parse("2012.1080p.mkv")
		if got.Title != "2012" {
			t.Errorf("Title = %q, want %q", got.Title, "2012")
		}
		if got.Year != 0 {
			t.Errorf("Year = %d, want 0 (no trailing release year)", got.Year)
		}
	})
}

func TestParseNoMetadata(t *testing.T) {
	got := Parse("/movies/RandomClip.mp4")
	if got.Title != "RandomClip" {
		t.Errorf("Title = %q, want %q", got.Title, "RandomClip")
	}
	if got.Year != 0 || got.IsShow {
		t.Errorf("unexpected metadata: %+v", got)
	}
}

func TestQuery(t *testing.T) {
	i := Info{Title: "  The Matrix  "}
	if got := i.Query(); got != "The Matrix" {
		t.Errorf("Query() = %q, want %q", got, "The Matrix")
	}
}

func TestIsVideo(t *testing.T) {
	if !IsVideo("foo.mkv") {
		t.Errorf("IsVideo(foo.mkv) = false, want true")
	}
	if !IsVideo("FOO.MKV") {
		t.Errorf("IsVideo(FOO.MKV) = false, want true")
	}
	if IsVideo("foo.txt") {
		t.Errorf("IsVideo(foo.txt) = true, want false")
	}
}

func TestDiscoverSingleFile(t *testing.T) {
	dir := t.TempDir()
	vid := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(vid, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Discover(vid, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{vid}) {
		t.Errorf("Discover = %v, want %v", got, []string{vid})
	}

	txt := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(txt, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = Discover(txt, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("Discover(non-video) = %v, want empty", got)
	}
}

func TestDiscoverDir(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.mkv")
	b := filepath.Join(dir, "b.mp4")
	hidden := filepath.Join(dir, ".hidden.mkv")
	txt := filepath.Join(dir, "c.txt")
	for _, p := range []string{a, b, hidden, txt} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(sub, "d.avi")
	if err := os.WriteFile(nested, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Non-recursive: only top-level videos, hidden skipped.
	got, err := Discover(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{a, b}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Discover(non-recursive) = %v, want %v", got, want)
	}

	// Recursive: include nested, hidden skipped.
	got, err = Discover(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	want = []string{a, b, nested}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Discover(recursive) = %v, want %v", got, want)
	}
}
