package downloader

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/panakour/subsnag/internal/opensubtitles"
)

// fakeService is an in-memory subtitleService for exercising the orchestration
// in process/Run without a live HTTP server. Each behaviour is supplied per
// test; call counts let tests assert what was (not) invoked.
type fakeService struct {
	search        func(context.Context, opensubtitles.SearchParams) (*opensubtitles.SearchResponse, error)
	download      func(context.Context, int, string) (*opensubtitles.DownloadResult, error)
	fetch         func(context.Context, string) ([]byte, error)
	searchCalls   int
	downloadCalls int
	fetchCalls    int
}

func (f *fakeService) Search(ctx context.Context, p opensubtitles.SearchParams) (*opensubtitles.SearchResponse, error) {
	f.searchCalls++
	return f.search(ctx, p)
}

func (f *fakeService) RequestDownload(ctx context.Context, fileID int, format string) (*opensubtitles.DownloadResult, error) {
	f.downloadCalls++
	return f.download(ctx, fileID, format)
}

func (f *fakeService) FetchContent(ctx context.Context, link string) ([]byte, error) {
	f.fetchCalls++
	return f.fetch(ctx, link)
}

func oneResult(release string, fileID int, hashMatch bool) *opensubtitles.SearchResponse {
	return &opensubtitles.SearchResponse{
		Data: []opensubtitles.Subtitle{{
			Attributes: opensubtitles.SubtitleAttributes{
				Release:        release,
				MovieHashMatch: hashMatch,
				Files:          []opensubtitles.SubtitleFile{{FileID: fileID}},
			},
		}},
	}
}

func writeVideo(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("small"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProcessDownloadsViaMetadataSearch(t *testing.T) {
	dir := t.TempDir()
	video := writeVideo(t, dir, "The.Matrix.1999.mkv")

	fake := &fakeService{
		search: func(context.Context, opensubtitles.SearchParams) (*opensubtitles.SearchResponse, error) {
			return oneResult("matrix-release", 555, false), nil
		},
		download: func(_ context.Context, fileID int, _ string) (*opensubtitles.DownloadResult, error) {
			if fileID != 555 {
				t.Errorf("RequestDownload fileID = %d, want 555", fileID)
			}
			return &opensubtitles.DownloadResult{Link: "http://cdn/x.srt", Remaining: 99}, nil
		},
		fetch: func(context.Context, string) ([]byte, error) {
			return []byte("1\n00:00:01,000 --> 00:00:02,000\nhi\n"), nil
		},
	}

	results, err := New(fake, io.Discard).Run(context.Background(), []string{video}, Options{Languages: []string{"en"}})
	if err != nil {
		t.Fatalf("Run err = %v", err)
	}
	if len(results) != 1 || results[0].Err != nil {
		t.Fatalf("results = %+v", results)
	}

	want := filepath.Join(dir, "The.Matrix.1999.en.srt")
	if results[0].SubtitlePath != want {
		t.Errorf("SubtitlePath = %q, want %q", results[0].SubtitlePath, want)
	}
	data, err := os.ReadFile(want)
	if err != nil {
		t.Fatalf("subtitle not written: %v", err)
	}
	if !strings.Contains(string(data), "hi") {
		t.Errorf("subtitle content = %q", data)
	}
}

func TestProcessDryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	video := writeVideo(t, dir, "Show.S01E02.mkv")

	fake := &fakeService{
		search: func(context.Context, opensubtitles.SearchParams) (*opensubtitles.SearchResponse, error) {
			return oneResult("rel", 1, false), nil
		},
		download: func(context.Context, int, string) (*opensubtitles.DownloadResult, error) {
			t.Fatal("RequestDownload must not be called in dry-run")
			return nil, nil
		},
	}

	results, err := New(fake, io.Discard).Run(context.Background(), []string{video}, Options{Languages: []string{"en"}, DryRun: true})
	if err != nil {
		t.Fatalf("Run err = %v", err)
	}
	if results[0].Reason != ReasonDryRun {
		t.Errorf("Reason = %q, want %q", results[0].Reason, ReasonDryRun)
	}
	if fake.downloadCalls != 0 {
		t.Errorf("downloadCalls = %d, want 0", fake.downloadCalls)
	}
	if _, err := os.Stat(filepath.Join(dir, "Show.S01E02.en.srt")); !os.IsNotExist(err) {
		t.Error("dry-run must not write a subtitle file")
	}
}

func TestProcessSkipsExistingSubtitle(t *testing.T) {
	dir := t.TempDir()
	video := writeVideo(t, dir, "Movie.mkv")
	if err := os.WriteFile(filepath.Join(dir, "Movie.en.srt"), []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}

	fake := &fakeService{
		search: func(context.Context, opensubtitles.SearchParams) (*opensubtitles.SearchResponse, error) {
			t.Fatal("Search must not run when the subtitle already exists")
			return nil, nil
		},
	}

	results, err := New(fake, io.Discard).Run(context.Background(), []string{video}, Options{Languages: []string{"en"}})
	if err != nil {
		t.Fatalf("Run err = %v", err)
	}
	if !results[0].Skipped {
		t.Errorf("Skipped = false, want true")
	}
	if fake.searchCalls != 0 {
		t.Errorf("searchCalls = %d, want 0", fake.searchCalls)
	}
}

func TestProcessReportsNotFound(t *testing.T) {
	dir := t.TempDir()
	video := writeVideo(t, dir, "Obscure.mkv")

	fake := &fakeService{
		search: func(context.Context, opensubtitles.SearchParams) (*opensubtitles.SearchResponse, error) {
			return &opensubtitles.SearchResponse{}, nil
		},
	}

	results, err := New(fake, io.Discard).Run(context.Background(), []string{video}, Options{Languages: []string{"en"}})
	if err != nil {
		t.Fatalf("Run err = %v", err)
	}
	if results[0].Reason != "no subtitle found" {
		t.Errorf("Reason = %q, want %q", results[0].Reason, "no subtitle found")
	}
}

func TestRunStopsOnQuotaExhaustion(t *testing.T) {
	dir := t.TempDir()
	v1 := writeVideo(t, dir, "A.mkv")
	v2 := writeVideo(t, dir, "B.mkv")

	fake := &fakeService{
		search: func(context.Context, opensubtitles.SearchParams) (*opensubtitles.SearchResponse, error) {
			return oneResult("rel", 1, false), nil
		},
		download: func(context.Context, int, string) (*opensubtitles.DownloadResult, error) {
			return &opensubtitles.DownloadResult{Link: "", Message: "quota exhausted"}, nil
		},
	}

	results, err := New(fake, io.Discard).Run(context.Background(), []string{v1, v2}, Options{Languages: []string{"en"}})
	if err != nil {
		t.Fatalf("Run err = %v (quota stop should not be a run error)", err)
	}
	if len(results) != 1 {
		t.Errorf("results = %d, want 1 (batch must stop after quota)", len(results))
	}
	if !errors.Is(results[0].Err, errQuotaExhausted) {
		t.Errorf("Err = %v, want errQuotaExhausted", results[0].Err)
	}
	if fake.downloadCalls != 1 {
		t.Errorf("downloadCalls = %d, want 1 (no further requests after quota)", fake.downloadCalls)
	}
}

func TestProcessNotAuthenticatedWrapsSentinel(t *testing.T) {
	// Regression for the removed special-case branch: a not-authenticated error
	// from RequestDownload must still be detectable via errors.Is.
	dir := t.TempDir()
	video := writeVideo(t, dir, "M.mkv")

	fake := &fakeService{
		search: func(context.Context, opensubtitles.SearchParams) (*opensubtitles.SearchResponse, error) {
			return oneResult("rel", 1, false), nil
		},
		download: func(context.Context, int, string) (*opensubtitles.DownloadResult, error) {
			return nil, opensubtitles.ErrNotAuthenticated
		},
	}

	results, err := New(fake, io.Discard).Run(context.Background(), []string{video}, Options{Languages: []string{"en"}})
	if err != nil {
		t.Fatalf("Run err = %v", err)
	}
	if !errors.Is(results[0].Err, opensubtitles.ErrNotAuthenticated) {
		t.Errorf("Err = %v, want it to wrap ErrNotAuthenticated", results[0].Err)
	}
}

func TestRunCancelledMidRequestReturnsCanceled(t *testing.T) {
	// Server blocks until the request's context is cancelled, simulating a
	// Ctrl-C arriving while an HTTP call is in flight.
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	client := opensubtitles.New(opensubtitles.Config{
		APIKey:       "k",
		UserAgent:    "ua",
		BaseURL:      srv.URL,
		Token:        "tok",
		RetryBackoff: time.Millisecond,
	})

	dir := t.TempDir()
	video := filepath.Join(dir, "Movie.2010.mkv")
	// Needs to be at least the moviehash chunk size (64 KiB) to be hashable.
	if err := os.WriteFile(video, make([]byte, 70000), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	d := New(client, io.Discard)
	_, err := d.Run(ctx, []string{video}, Options{Languages: []string{"en"}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v, want context.Canceled (process exits 130)", err)
	}
}

func sub(release string, hashMatch, trusted bool, downloads, fileID int) opensubtitles.Subtitle {
	return opensubtitles.Subtitle{
		Attributes: opensubtitles.SubtitleAttributes{
			Release:        release,
			MovieHashMatch: hashMatch,
			FromTrusted:    trusted,
			DownloadCount:  downloads,
			Files:          []opensubtitles.SubtitleFile{{FileID: fileID}},
		},
	}
}

func TestPickBestPrefersHashThenTrustedThenDownloads(t *testing.T) {
	results := []opensubtitles.Subtitle{
		sub("popular", false, false, 9000, 1),
		sub("trusted", false, true, 10, 2),
		sub("hash", true, false, 1, 3),
	}
	best, fileID, ok := pickBest(results)
	if !ok {
		t.Fatal("pickBest: ok = false, want true")
	}
	if best.Attributes.Release != "hash" {
		t.Errorf("pickBest release = %q, want %q", best.Attributes.Release, "hash")
	}
	if fileID != 3 {
		t.Errorf("pickBest fileID = %d, want 3", fileID)
	}
}

func TestPickBestTrustedBeatsDownloads(t *testing.T) {
	results := []opensubtitles.Subtitle{
		sub("popular", false, false, 9000, 1),
		sub("trusted", false, true, 10, 2),
	}
	best, _, ok := pickBest(results)
	if !ok || best.Attributes.Release != "trusted" {
		t.Errorf("pickBest = %q (ok=%v), want %q", best.Attributes.Release, ok, "trusted")
	}
}

func TestPickBestIgnoresSubtitlesWithoutFiles(t *testing.T) {
	noFiles := opensubtitles.Subtitle{Attributes: opensubtitles.SubtitleAttributes{Release: "nofiles", DownloadCount: 99999}}
	results := []opensubtitles.Subtitle{noFiles, sub("withfile", false, false, 1, 7)}
	best, fileID, ok := pickBest(results)
	if !ok || best.Attributes.Release != "withfile" || fileID != 7 {
		t.Errorf("pickBest = %q fileID=%d ok=%v, want withfile/7/true", best.Attributes.Release, fileID, ok)
	}
}

func TestPickBestEmpty(t *testing.T) {
	if _, _, ok := pickBest(nil); ok {
		t.Error("pickBest(nil): ok = true, want false")
	}
}

func TestSubtitlePath(t *testing.T) {
	got := subtitlePath("/movies/The Matrix.mkv", "en", "srt")
	want := "/movies/The Matrix.en.srt"
	if got != want {
		t.Errorf("subtitlePath = %q, want %q", got, want)
	}
}
