// Package opensubtitles provides a minimal client for the OpenSubtitles
// REST API (https://api.opensubtitles.com/api/v1). It supports authentication,
// subtitle search, download-link requests, and content fetching.
//
// Transient failures (HTTP 429, 5xx, and network errors) are retried with
// exponential backoff that honors the server's Retry-After header. The client
// sets no overall http.Client timeout; per-request deadlines are driven by the
// context, while a custom transport bounds the connection and header phases so
// a stalled server cannot hang indefinitely.
package opensubtitles

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
)

// DefaultBaseURL is the default OpenSubtitles REST API base URL.
const DefaultBaseURL = "https://api.opensubtitles.com/api/v1"

const (
	defaultMaxAttempts = 3
	defaultBackoff     = 300 * time.Millisecond
	// maxBackoff caps the exponential backoff so doubling cannot overflow the
	// time.Duration and collapse the delay to a negative value.
	maxBackoff = 30 * time.Second
	// errorBodyLimit bounds how much of a transient error body is read to build
	// an APIError message between retries.
	errorBodyLimit = 4 << 10 // 4 KiB
	// maxResponseBytes bounds JSON API responses to guard against a misbehaving
	// server streaming an unbounded body into memory.
	maxResponseBytes = 8 << 20 // 8 MiB
)

var errRequestFailed = errors.New("opensubtitles: request failed")

// ErrNotAuthenticated is returned by methods that require a login token when
// no token is set on the client.
var ErrNotAuthenticated = errors.New("opensubtitles: not authenticated (no token); run: subsnag login")

// Config configures a Client. Only APIKey and UserAgent are typically
// required; the remaining fields have sensible defaults.
type Config struct {
	// APIKey is the OpenSubtitles consumer API key (sent as the Api-Key header).
	APIKey string
	// UserAgent is the value sent as the User-Agent header.
	UserAgent string
	// BaseURL overrides the API base URL. Defaults to DefaultBaseURL when empty.
	BaseURL string
	// Token is an existing bearer token (from a prior login).
	Token string
	// HTTP is the HTTP client used for requests. Defaults to a context-driven
	// client (no overall timeout) when nil.
	HTTP *http.Client
	// MaxAttempts bounds the total attempts for transient failures (429, 5xx,
	// network errors). Values < 1 fall back to the default of 3.
	MaxAttempts int
	// RetryBackoff is the initial delay between retries; it doubles each attempt
	// unless the server sends Retry-After. Values <= 0 fall back to 300ms.
	RetryBackoff time.Duration
}

// Client is an OpenSubtitles REST API client. Its request methods (Search,
// RequestDownload, FetchContent, UserInfo) are safe for concurrent use on a
// configured client; Login mutates the stored token and base URL and so must
// not run concurrently with other calls on the same Client.
type Client struct {
	apiKey      string
	userAgent   string
	baseURL     string
	token       string
	httpClient  *http.Client
	maxAttempts int
	backoff     time.Duration
}

// New creates a Client from cfg, applying defaults for BaseURL, HTTP, and the
// retry policy.
func New(cfg Config) *Client {
	httpClient := cfg.HTTP
	if httpClient == nil {
		httpClient = defaultHTTPClient()
	}

	maxAttempts := cfg.MaxAttempts
	if maxAttempts < 1 {
		maxAttempts = defaultMaxAttempts
	}

	backoff := cfg.RetryBackoff
	if backoff <= 0 {
		backoff = defaultBackoff
	}

	return &Client{
		apiKey:      cfg.APIKey,
		userAgent:   cfg.UserAgent,
		baseURL:     cmp.Or(cfg.BaseURL, DefaultBaseURL),
		token:       cfg.Token,
		httpClient:  httpClient,
		maxAttempts: maxAttempts,
		backoff:     backoff,
	}
}

// defaultHTTPClient returns a client with no overall timeout (cancellation is
// driven by the request context) but with transport-level bounds on the
// connection and header phases so a stalled server cannot hang forever while
// streaming a subtitle body remains uncapped.
func defaultHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
		},
	}
}

// Token returns the current bearer token (empty if not authenticated).
func (c *Client) Token() string { return c.token }

// BaseURL returns the API base URL in use by the client.
func (c *Client) BaseURL() string { return c.baseURL }

// setHeaders applies the standard API headers. When hasBody is true the
// Content-Type header is added. When a token is set, the Authorization header
// is added.
func (c *Client) setHeaders(req *http.Request, hasBody bool) {
	req.Header.Set("Api-Key", c.apiKey)
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")
	if hasBody {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
}

// send executes the request returned by build, retrying transient failures
// (429, 5xx, and — for idempotent GETs only — network errors) with exponential
// backoff that honors Retry-After. build is called once per attempt so the
// request body is freshly readable on each try. On success it returns the
// response with its body still open for the caller to read and close. POST
// requests are not retried on network errors, since the server may have already
// accepted the request (and consumed download quota).
func (c *Client) send(ctx context.Context, build func() (*http.Request, error)) (*http.Response, error) {
	delay := c.backoff

	var lastErr error

	for attempt := 0; attempt < c.maxAttempts; attempt++ {
		req, err := build()
		if err != nil {
			return nil, err
		}

		resp, err := c.httpClient.Do(req)
		if err == nil && !shouldRetryStatus(resp.StatusCode) {
			return resp, nil
		}

		var wait time.Duration

		if err != nil {
			lastErr = fmt.Errorf("opensubtitles: http request: %w", err)
			// A network error on a non-idempotent request may mean the server
			// already processed it; do not risk double-spending quota.
			if req.Method != http.MethodGet {
				return nil, lastErr
			}
			wait = delay
		} else {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyLimit))
			wait = backoffFor(resp, delay)
			// Drain the rest of the body (bounded) before closing so the
			// keep-alive connection can be reused on the next attempt.
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBytes))
			_ = resp.Body.Close()
			lastErr = newAPIError(resp.StatusCode, body)
		}

		if attempt+1 >= c.maxAttempts {
			break
		}

		// Use an explicit timer so it is released immediately on cancellation
		// rather than lingering until a (possibly minutes-long) Retry-After.
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()

			return nil, fmt.Errorf("opensubtitles: %w", ctx.Err())
		case <-timer.C:
		}

		// Double the backoff for the next attempt, capped so it cannot overflow.
		delay = min(delay*2, maxBackoff)
	}

	if lastErr == nil {
		lastErr = errRequestFailed
	}

	return nil, lastErr
}

// doJSON performs an API request and decodes a 2xx JSON response into out.
// On any non-2xx response it returns an *APIError. The request body, if any,
// is provided already encoded as body with hasBody set accordingly.
func (c *Client) doJSON(ctx context.Context, method, url string, body []byte, hasBody bool, out any) error {
	resp, err := c.send(ctx, func() (*http.Request, error) {
		var reader io.Reader
		if hasBody {
			reader = bytes.NewReader(body)
		}

		req, err := http.NewRequestWithContext(ctx, method, url, reader)
		if err != nil {
			return nil, fmt.Errorf("opensubtitles: build request: %w", err)
		}

		c.setHeaders(req, hasBody)

		return req, nil
	})
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("opensubtitles: read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return newAPIError(resp.StatusCode, respBody)
	}

	if out != nil {
		if err := json.Unmarshal(respBody, out); err != nil {
			return fmt.Errorf("opensubtitles: decode response: %w", err)
		}
	}

	return nil
}

// shouldRetryStatus reports whether a status code is a transient failure worth
// retrying: 429 (rate limited) or any 5xx.
func shouldRetryStatus(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}

// backoffFor returns the server's Retry-After delay (integer seconds or an
// HTTP-date) when present and in the future, otherwise the fallback.
func backoffFor(resp *http.Response, fallback time.Duration) time.Duration {
	if resp == nil {
		return fallback
	}

	v := resp.Header.Get("Retry-After")
	if v == "" {
		return fallback
	}

	if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second
	}

	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}

	return fallback
}
