package opensubtitles

import (
	"context"
	"encoding/json"
	"fmt"
)

// Login authenticates with the API using a username and password. On success
// it stores the returned token on the client and, if the API returns a
// dedicated base URL, switches the client to it. The decoded LoginResult is
// returned.
func (c *Client) Login(ctx context.Context, username, password string) (*LoginResult, error) {
	body, err := json.Marshal(map[string]string{
		"username": username,
		"password": password,
	})
	if err != nil {
		return nil, fmt.Errorf("opensubtitles: marshal login request: %w", err)
	}

	var result LoginResult
	if err := c.doJSON(ctx, "POST", c.baseURL+"/login", body, true, &result); err != nil {
		return nil, err
	}

	c.token = result.Token
	if result.BaseURL != "" {
		c.baseURL = "https://" + result.BaseURL + "/api/v1"
	}
	return &result, nil
}

// UserInfo fetches the authenticated user's account information. It requires a
// token and returns ErrNotAuthenticated when none is set.
func (c *Client) UserInfo(ctx context.Context) (*User, error) {
	if c.token == "" {
		return nil, ErrNotAuthenticated
	}

	var wrapper struct {
		Data User `json:"data"`
	}
	if err := c.doJSON(ctx, "GET", c.baseURL+"/infos/user", nil, false, &wrapper); err != nil {
		return nil, err
	}
	return &wrapper.Data, nil
}
