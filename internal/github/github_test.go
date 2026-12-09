package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchQuery(t *testing.T) {
	got := SearchQuery("united states")
	want := `location:"united states" type:user sort:followers-desc`
	if got != want {
		t.Errorf("SearchQuery() = %q, want %q", got, want)
	}
}

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &Client{Token: "test-token", Endpoint: srv.URL, HTTPClient: srv.Client()}
}

func TestMostFollowedUsers(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q", got)
		}
		var req struct {
			Query     string            `json:"query"`
			Variables map[string]string `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decoding request: %v", err)
		}
		if want := SearchQuery("egypt"); req.Variables["q"] != want {
			t.Errorf("variables.q = %q, want %q", req.Variables["q"], want)
		}
		if strings.Contains(req.Query, "egypt") {
			t.Error("location must be passed as a variable, not in the query document")
		}
		// The second node is an organization, which decodes as an empty user.
		w.Write([]byte(`{"data":{"search":{"nodes":[
			{"name":"Ada","login":"ada","bio":"hi","followers":{"totalCount":10}},
			{},
			{"name":"","login":"bob","bio":"","followers":{"totalCount":5}}
		]}}}`))
	})

	users, err := c.MostFollowedUsers(context.Background(), "egypt")
	if err != nil {
		t.Fatalf("MostFollowedUsers() error = %v", err)
	}
	if len(users) != 2 || users[0].Login != "ada" || users[1].Login != "bob" {
		t.Fatalf("users = %+v, want ada and bob", users)
	}
	if users[0].Followers.TotalCount != 10 {
		t.Errorf("followers = %d, want 10", users[0].Followers.TotalCount)
	}
}

func TestMostFollowedUsersErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"unauthorized", http.StatusUnauthorized, `{"message":"Bad credentials"}`, "unexpected status 401"},
		{"graphql error", http.StatusOK, `{"errors":[{"message":"API rate limit exceeded"}]}`, "API rate limit exceeded"},
		{"invalid json", http.StatusOK, `<html>`, "decoding response"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				w.Write([]byte(tt.body))
			})
			_, err := c.MostFollowedUsers(context.Background(), "egypt")
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}
