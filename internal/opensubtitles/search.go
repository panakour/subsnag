package opensubtitles

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Search queries the subtitles endpoint. Only non-empty/non-zero parameters
// are included in the request. Language codes are lowercased, sorted
// ascending, and comma-joined. order_by defaults to "download_count".
func (c *Client) Search(ctx context.Context, p SearchParams) (*SearchResponse, error) {
	values := url.Values{}

	if p.Query != "" {
		values.Set("query", p.Query)
	}
	if p.IMDBID != "" {
		values.Set("imdb_id", p.IMDBID)
	}
	if p.TMDBID != "" {
		values.Set("tmdb_id", p.TMDBID)
	}
	if p.MovieHash != "" {
		values.Set("moviehash", strings.ToLower(p.MovieHash))
	}
	if len(p.Languages) > 0 {
		langs := make([]string, 0, len(p.Languages))
		for _, l := range p.Languages {
			if l == "" {
				continue
			}
			langs = append(langs, strings.ToLower(l))
		}
		if len(langs) > 0 {
			slices.Sort(langs)
			values.Set("languages", strings.Join(langs, ","))
		}
	}
	if p.Type != "" {
		values.Set("type", p.Type)
	}
	if p.Year > 0 {
		values.Set("year", strconv.Itoa(p.Year))
	}
	if p.SeasonNumber > 0 {
		values.Set("season_number", strconv.Itoa(p.SeasonNumber))
	}
	if p.EpisodeNumber > 0 {
		values.Set("episode_number", strconv.Itoa(p.EpisodeNumber))
	}
	if p.HearingImpaired != "" {
		values.Set("hearing_impaired", p.HearingImpaired)
	}
	orderBy := p.OrderBy
	if orderBy == "" {
		orderBy = "download_count"
	}
	values.Set("order_by", orderBy)
	if p.Page > 0 {
		values.Set("page", strconv.Itoa(p.Page))
	}

	u := c.baseURL + "/subtitles?" + values.Encode()

	var result SearchResponse
	if err := c.doJSON(ctx, "GET", u, nil, false, &result); err != nil {
		return nil, err
	}
	return &result, nil
}
