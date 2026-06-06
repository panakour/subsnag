package opensubtitles

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// maxContentBytes bounds the size of a fetched subtitle body to guard against a
// misbehaving CDN streaming an unbounded response into memory.
const maxContentBytes = 50 << 20 // 50 MiB

// RequestDownload requests a time-limited download link for the given file ID.
// When format is non-empty it is sent as the requested sub_format. It requires
// a token and returns ErrNotAuthenticated when none is set.
func (c *Client) RequestDownload(ctx context.Context, fileID int, format string) (*DownloadResult, error) {
	if c.token == "" {
		return nil, ErrNotAuthenticated
	}

	payload := map[string]any{"file_id": fileID}
	if format != "" {
		payload["sub_format"] = format
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("opensubtitles: marshal download request: %w", err)
	}

	var result DownloadResult
	if err := c.doJSON(ctx, http.MethodPost, c.baseURL+"/download", body, true, &result); err != nil {
		return nil, err
	}

	return &result, nil
}

// FetchContent performs a plain GET of a download link and returns the response
// body (transient failures are retried). The Api-Key and Authorization headers
// are intentionally not sent; only the User-Agent is set. Non-2xx responses
// yield an error, and bodies larger than maxContentBytes are rejected.
//
// The link is supplied by the API response, so FetchContent requires it to be
// https: a tampered or malicious link cannot then redirect the fetch to a local
// file (file://) or an internal host over plaintext.
func (c *Client) FetchContent(ctx context.Context, link string) ([]byte, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, fmt.Errorf("opensubtitles: parse download link: %w", err)
	}
	if u.Scheme != "https" {
		return nil, fmt.Errorf("opensubtitles: refusing non-https download link (scheme %q)", u.Scheme)
	}

	resp, err := c.send(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		if err != nil {
			return nil, fmt.Errorf("opensubtitles: build request: %w", err)
		}

		req.Header.Set("User-Agent", c.userAgent)

		return req, nil
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxContentBytes+1))
	if err != nil {
		return nil, fmt.Errorf("opensubtitles: read content body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, newAPIError(resp.StatusCode, data)
	}

	if int64(len(data)) > maxContentBytes {
		return nil, fmt.Errorf("opensubtitles: subtitle content exceeds %d bytes", maxContentBytes)
	}

	return data, nil
}
