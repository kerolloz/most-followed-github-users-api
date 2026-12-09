// Package github queries the GitHub GraphQL API for the most followed users
// in a location.
package github

import (
	"context"
	"fmt"
	"time"

	"github.com/shurcooL/githubv4"
	"golang.org/x/oauth2"
)

const endpoint = "https://api.github.com/graphql"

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
	gql *githubv4.Client
}

// NewClient returns a Client for the public GitHub API, authenticated with token.
func NewClient(token string) *Client {
	return newClient(endpoint, token)
}

func newClient(url, token string) *Client {
	httpClient := oauth2.NewClient(context.Background(), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token}))
	httpClient.Timeout = 10 * time.Second
	return &Client{gql: githubv4.NewEnterpriseClient(url, httpClient)}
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
	var q struct {
		Search struct {
			Nodes []struct {
				User User `graphql:"... on User"`
			}
		} `graphql:"search(query: $q, type: USER, first: 50)"`
	}
	if err := c.gql.Query(ctx, &q, map[string]any{"q": githubv4.String(SearchQuery(location))}); err != nil {
		return nil, fmt.Errorf("github: %w", err)
	}

	// Nodes that are not users decode as empty values; drop them.
	users := make([]User, 0, len(q.Search.Nodes))
	for _, n := range q.Search.Nodes {
		if n.User.Login != "" {
			users = append(users, n.User)
		}
	}
	return users, nil
}
