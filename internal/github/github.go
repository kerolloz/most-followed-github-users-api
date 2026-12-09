// Package github queries the GitHub GraphQL API for the most followed users
// in a location.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultEndpoint is the GitHub GraphQL API endpoint.
const DefaultEndpoint = "https://api.github.com/graphql"

// maxResponseBytes caps how much of a GitHub response is read.
const maxResponseBytes = 5 << 20

// query takes the search string as a variable, so user input is never
// interpolated into the GraphQL document.
const query = `query ($q: String!) {
  search(query: $q, type: USER, first: 50) {
    nodes {
      ... on User {
        name
        login
        bio
        followers { totalCount }
      }
    }
  }
}`

// User is a GitHub user as returned by the API.
type User struct {
	Name      string    `json:"name"`
	Login     string    `json:"login"`
	Bio       string    `json:"bio"`
	Followers Followers `json:"followers"`
}

// Followers holds a user's follower count.
type Followers struct {
	TotalCount int `json:"totalCount"`
}

// Client calls the GitHub GraphQL API.
type Client struct {
	Token      string
	Endpoint   string
	HTTPClient *http.Client
}

// NewClient returns a Client for the public GitHub API, authenticated with token.
func NewClient(token string) *Client {
	return &Client{
		Token:      token,
		Endpoint:   DefaultEndpoint,
		HTTPClient: &http.Client{Timeout: 10 * time.Second},
	}
}

// SearchQuery returns the GitHub search string for a location. The location
// is quoted so multi-word names ("united states") match as a phrase, and
// type:user excludes organizations.
func SearchQuery(location string) string {
	return fmt.Sprintf("location:%q type:user sort:followers-desc", location)
}

// MostFollowedUsers returns up to 50 users whose profile location matches
// location, ordered by follower count (highest first).
func (c *Client) MostFollowedUsers(ctx context.Context, location string) ([]User, error) {
	payload, err := json.Marshal(map[string]any{
		"query":     query,
		"variables": map[string]string{"q": SearchQuery(location)},
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("github: reading response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github: unexpected status %d: %s", resp.StatusCode, truncate(body, 200))
	}

	var result struct {
		Data struct {
			Search struct {
				Nodes []User `json:"nodes"`
			} `json:"search"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("github: decoding response: %w", err)
	}
	if len(result.Errors) > 0 {
		messages := make([]string, len(result.Errors))
		for i, e := range result.Errors {
			messages[i] = e.Message
		}
		return nil, errors.New("github: " + strings.Join(messages, "; "))
	}

	// Nodes that are not users decode as empty values; drop them.
	users := make([]User, 0, len(result.Data.Search.Nodes))
	for _, u := range result.Data.Search.Nodes {
		if u.Login != "" {
			users = append(users, u)
		}
	}
	return users, nil
}

func truncate(b []byte, n int) string {
	if len(b) <= n {
		return string(b)
	}
	return string(b[:n]) + "..."
}
