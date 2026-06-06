package opensubtitles

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSearchRetriesOnTransientThenSucceeds(t *testing.T) {
	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"slow down"}`))
		case 2:
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"total_pages":1,"total_count":1,"page":1,"data":[]}`))
		}
	}))
	defer srv.Close()

	c := New(Config{APIKey: "k", UserAgent: "ua", BaseURL: srv.URL, RetryBackoff: time.Millisecond})

	if _, err := c.Search(context.Background(), SearchParams{Query: "x"}); err != nil {
		t.Fatalf("Search returned error after retries: %v", err)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("server calls = %d, want 3 (2 transient + 1 success)", got)
	}
}

func TestSearchExhaustsRetriesAndReturnsAPIError(t *testing.T) {
	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"message":"unavailable"}`))
	}))
	defer srv.Close()

	c := New(Config{APIKey: "k", UserAgent: "ua", BaseURL: srv.URL, MaxAttempts: 3, RetryBackoff: time.Millisecond})

	_, err := c.Search(context.Background(), SearchParams{Query: "x"})
	if err == nil {
		t.Fatal("expected error after exhausting retries, got nil")
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError after retries, got %T: %v", err, err)
	}
	if apiErr.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("StatusCode = %d, want %d", apiErr.StatusCode, http.StatusServiceUnavailable)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("server calls = %d, want 3 (MaxAttempts)", got)
	}
}

func TestNonRetriableStatusIsNotRetried(t *testing.T) {
	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad token"}`))
	}))
	defer srv.Close()

	c := New(Config{APIKey: "k", UserAgent: "ua", BaseURL: srv.URL, RetryBackoff: time.Millisecond})

	_, err := c.Search(context.Background(), SearchParams{Query: "x"})

	var apiErr *APIError
	if !errors.As(err, &apiErr) || !apiErr.IsUnauthorized() {
		t.Fatalf("expected unauthorized *APIError, got %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("server calls = %d, want 1 (401 must not be retried)", got)
	}
}

func TestSearchSendsHeadersAndEncodesLanguages(t *testing.T) {
	var gotAPIKey, gotUserAgent, gotAccept, gotLanguages, gotOrderBy string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAPIKey = r.Header.Get("Api-Key")
		gotUserAgent = r.Header.Get("User-Agent")
		gotAccept = r.Header.Get("Accept")
		gotLanguages = r.URL.Query().Get("languages")
		gotOrderBy = r.URL.Query().Get("order_by")

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"total_pages":1,"total_count":1,"page":1,"data":[{"id":"42","type":"subtitle","attributes":{"language":"en","download_count":7,"files":[{"file_id":99,"file_name":"x.srt"}]}}]}`))
	}))
	defer srv.Close()

	c := New(Config{
		APIKey:    "test-key",
		UserAgent: "test-agent/1.0",
		BaseURL:   srv.URL,
	})

	resp, err := c.Search(context.Background(), SearchParams{
		Query:     "the matrix",
		Languages: []string{"pt-br", "en", "es"},
	})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}

	if gotAPIKey != "test-key" {
		t.Errorf("Api-Key header = %q, want %q", gotAPIKey, "test-key")
	}
	if gotUserAgent != "test-agent/1.0" {
		t.Errorf("User-Agent header = %q, want %q", gotUserAgent, "test-agent/1.0")
	}
	if gotAccept != "application/json" {
		t.Errorf("Accept header = %q, want %q", gotAccept, "application/json")
	}
	if want := "en,es,pt-br"; gotLanguages != want {
		t.Errorf("languages = %q, want %q (sorted, comma-joined, lowercase)", gotLanguages, want)
	}
	if want := "download_count"; gotOrderBy != want {
		t.Errorf("order_by = %q, want default %q", gotOrderBy, want)
	}

	if resp.TotalCount != 1 || len(resp.Data) != 1 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.Data[0].Attributes.Files[0].FileID != 99 {
		t.Errorf("file_id = %d, want 99", resp.Data[0].Attributes.Files[0].FileID)
	}
}

func TestSearchAPIErrorOn401(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid api key"}`))
	}))
	defer srv.Close()

	c := New(Config{APIKey: "bad", UserAgent: "test-agent/1.0", BaseURL: srv.URL})

	_, err := c.Search(context.Background(), SearchParams{Query: "x"})
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.StatusCode != http.StatusUnauthorized {
		t.Errorf("StatusCode = %d, want %d", apiErr.StatusCode, http.StatusUnauthorized)
	}
	if apiErr.Message != "invalid api key" {
		t.Errorf("Message = %q, want %q", apiErr.Message, "invalid api key")
	}
}

func TestRequestDownloadRequiresToken(t *testing.T) {
	c := New(Config{APIKey: "k", UserAgent: "ua"})
	if _, err := c.RequestDownload(context.Background(), 1, "srt"); !errors.Is(err, ErrNotAuthenticated) {
		t.Errorf("RequestDownload without token: got %v, want ErrNotAuthenticated", err)
	}
}

func TestUserInfoRequiresToken(t *testing.T) {
	c := New(Config{APIKey: "k", UserAgent: "ua"})
	if _, err := c.UserInfo(context.Background()); !errors.Is(err, ErrNotAuthenticated) {
		t.Errorf("UserInfo without token: got %v, want ErrNotAuthenticated", err)
	}
}

func TestNewAppliesDefaults(t *testing.T) {
	c := New(Config{APIKey: "k", UserAgent: "ua"})
	if c.BaseURL() != DefaultBaseURL {
		t.Errorf("BaseURL = %q, want default %q", c.BaseURL(), DefaultBaseURL)
	}
	if c.Token() != "" {
		t.Errorf("Token = %q, want empty", c.Token())
	}
}

func TestLoginStoresTokenAndBaseURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"token":"tok123","status":200,"base_url":"vip-api.opensubtitles.com","user":{"level":"VIP","vip":true,"allowed_downloads":1000}}`))
	}))
	defer srv.Close()

	c := New(Config{APIKey: "k", UserAgent: "ua", BaseURL: srv.URL})
	res, err := c.Login(context.Background(), "user", "pass")
	if err != nil {
		t.Fatalf("Login error: %v", err)
	}
	if res.Token != "tok123" {
		t.Errorf("result token = %q, want tok123", res.Token)
	}
	if c.Token() != "tok123" {
		t.Errorf("client token = %q, want tok123", c.Token())
	}
	if want := "https://vip-api.opensubtitles.com/api/v1"; c.BaseURL() != want {
		t.Errorf("client BaseURL = %q, want %q", c.BaseURL(), want)
	}
}
