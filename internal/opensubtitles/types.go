package opensubtitles

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// User describes an authenticated user's account details and quota.
type User struct {
	AllowedDownloads    int    `json:"allowed_downloads"`
	AllowedTranslations int    `json:"allowed_translations"`
	Level               string `json:"level"`
	UserID              int    `json:"user_id"`
	ExtInstalled        bool   `json:"ext_installed"`
	VIP                 bool   `json:"vip"`
	DownloadsCount      int    `json:"downloads_count"`
	RemainingDownloads  int    `json:"remaining_downloads"`
}

// LoginResult is the response from the login endpoint.
type LoginResult struct {
	Token   string `json:"token"`
	Status  int    `json:"status"`
	BaseURL string `json:"base_url"`
	User    User   `json:"user"`
}

// SearchParams holds the parameters for a subtitle search. Empty/zero fields
// are omitted from the request.
type SearchParams struct {
	Query           string
	IMDBID          string
	TMDBID          string
	MovieHash       string
	Languages       []string
	Type            string
	Year            int
	SeasonNumber    int
	EpisodeNumber   int
	HearingImpaired string
	OrderBy         string
	Page            int
}

// SearchResponse is the paginated response from the subtitle search endpoint.
type SearchResponse struct {
	TotalPages int        `json:"total_pages"`
	TotalCount int        `json:"total_count"`
	Page       int        `json:"page"`
	Data       []Subtitle `json:"data"`
}

// Subtitle is a single subtitle search result.
type Subtitle struct {
	ID         string             `json:"id"`
	Type       string             `json:"type"`
	Attributes SubtitleAttributes `json:"attributes"`
}

// SubtitleAttributes carries the detailed attributes of a subtitle result.
type SubtitleAttributes struct {
	SubtitleID        string         `json:"subtitle_id"`
	Language          string         `json:"language"`
	DownloadCount     int            `json:"download_count"`
	HearingImpaired   bool           `json:"hearing_impaired"`
	HD                bool           `json:"hd"`
	FPS               float64        `json:"fps"`
	Votes             int            `json:"votes"`
	Ratings           float64        `json:"ratings"`
	FromTrusted       bool           `json:"from_trusted"`
	AITranslated      bool           `json:"ai_translated"`
	MachineTranslated bool           `json:"machine_translated"`
	Release           string         `json:"release"`
	UploadDate        string         `json:"upload_date"`
	MovieHashMatch    bool           `json:"moviehash_match"`
	FeatureDetails    FeatureDetails `json:"feature_details"`
	Files             []SubtitleFile `json:"files"`
}

// FeatureDetails describes the movie or episode a subtitle belongs to.
type FeatureDetails struct {
	FeatureID     int    `json:"feature_id"`
	FeatureType   string `json:"feature_type"`
	Year          int    `json:"year"`
	Title         string `json:"title"`
	MovieName     string `json:"movie_name"`
	IMDBID        int    `json:"imdb_id"`
	TMDBID        int    `json:"tmdb_id"`
	SeasonNumber  int    `json:"season_number"`
	EpisodeNumber int    `json:"episode_number"`
	ParentTitle   string `json:"parent_title"`
}

// SubtitleFile is a single downloadable file of a subtitle entry.
type SubtitleFile struct {
	FileID   int    `json:"file_id"`
	CDNumber int    `json:"cd_number"`
	FileName string `json:"file_name"`
}

// DownloadResult is the response from the download endpoint and contains a
// time-limited link to fetch the subtitle content along with quota info.
type DownloadResult struct {
	Link         string `json:"link"`
	FileName     string `json:"file_name"`
	Requests     int    `json:"requests"`
	Remaining    int    `json:"remaining"`
	Message      string `json:"message"`
	ResetTime    string `json:"reset_time"`
	ResetTimeUTC string `json:"reset_time_utc"`
}

// APIError represents a non-2xx response from the API.
type APIError struct {
	StatusCode int
	Message    string
	Body       string
}

// Error implements the error interface.
func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = e.Body
	}
	return fmt.Sprintf("opensubtitles: API error %d: %s", e.StatusCode, msg)
}

// IsUnauthorized reports whether the API rejected the request for authentication
// reasons (401 Unauthorized or 403 Forbidden), e.g. an expired or revoked token.
func (e *APIError) IsUnauthorized() bool {
	return e.StatusCode == http.StatusUnauthorized || e.StatusCode == http.StatusForbidden
}

// IsRateLimited reports whether the API rejected the request with 429 Too Many
// Requests.
func (e *APIError) IsRateLimited() bool {
	return e.StatusCode == http.StatusTooManyRequests
}

// newAPIError builds an *APIError from a raw response body, making a
// best-effort attempt to extract a human-readable message.
func newAPIError(statusCode int, body []byte) *APIError {
	return &APIError{
		StatusCode: statusCode,
		Message:    extractMessage(body),
		Body:       string(body),
	}
}

// extractMessage tries to pull a message out of a JSON error body. It handles
// both {"message": "..."} and {"errors": [...]} shapes.
func extractMessage(body []byte) string {
	var payload struct {
		Message string          `json:"message"`
		Errors  json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	if payload.Message != "" {
		return payload.Message
	}
	if len(payload.Errors) > 0 {
		// errors may be an array of strings or of objects; try strings first.
		var strs []string
		if err := json.Unmarshal(payload.Errors, &strs); err == nil && len(strs) > 0 {
			return strings.Join(strs, "; ")
		}
		// fall back to the raw JSON of the errors field.
		return string(payload.Errors)
	}
	return ""
}
