// Package api serves the most followed GitHub users over HTTP.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/gorilla/handlers"
	"github.com/hashicorp/golang-lru/v2/expirable"
	"golang.org/x/sync/singleflight"

	"github.com/kerolloz/most-followed-github-users-api/internal/github"
)

const (
	cacheTTL        = 5 * time.Minute
	cacheMaxEntries = 1000
	upstreamTimeout = 15 * time.Second
)

// UserFinder looks up the most followed users in a country.
type UserFinder interface {
	MostFollowedUsers(ctx context.Context, country string) ([]github.User, error)
}

type server struct {
	finder UserFinder
	logger *slog.Logger
	cache  *expirable.LRU[string, []github.User]
	group  singleflight.Group
}

// New returns the API's HTTP handler.
func New(finder UserFinder, logger *slog.Logger) http.Handler {
	s := &server{
		finder: finder,
		logger: logger,
		cache:  expirable.NewLRU[string, []github.User](cacheMaxEntries, nil, cacheTTL),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /most_followed_users", s.handleMostFollowedUsers)
	mux.HandleFunc("GET /rank/{country}/{username}", s.handleRank)

	cors := handlers.CORS(handlers.AllowedOrigins([]string{"*"}))
	return cors(handlers.CompressHandler(mux))
}

func (s *server) handleMostFollowedUsers(w http.ResponseWriter, r *http.Request) {
	country, ok := NormalizeCountry(r.URL.Query().Get("country"))
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid country name")
		return
	}
	users, ok := s.users(w, r, country)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, users)
}

// handleRank reports a user's rank in their country, e.g. {"rank":"20th"},
// or {"rank":"not found"} if they are not in the top 50.
func (s *server) handleRank(w http.ResponseWriter, r *http.Request) {
	country, ok := NormalizeCountry(r.PathValue("country"))
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid country name")
		return
	}
	username := r.PathValue("username")
	if !usernamePattern.MatchString(username) {
		writeError(w, http.StatusBadRequest, "Invalid username")
		return
	}
	users, ok := s.users(w, r, country)
	if !ok {
		return
	}
	rank := "not found"
	if i := slices.IndexFunc(users, func(u github.User) bool { return strings.EqualFold(u.Login, username) }); i >= 0 {
		rank = humanize.Ordinal(i + 1)
	}
	writeJSON(w, http.StatusOK, map[string]string{"rank": rank})
}

// users returns the most followed users in country from the cache or GitHub.
// On failure it writes an error response and returns false.
func (s *server) users(w http.ResponseWriter, r *http.Request, country string) ([]github.User, bool) {
	if users, ok := s.cache.Get(country); ok {
		w.Header().Set("Served-From", "Cache")
		return users, true
	}

	// Concurrent requests for the same country share one GitHub call. It is
	// detached from this request's cancellation because others may be waiting
	// on it, and only successful results are cached.
	v, err, _ := s.group.Do(country, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), upstreamTimeout)
		defer cancel()
		users, err := s.finder.MostFollowedUsers(ctx, country)
		if err != nil {
			return nil, err
		}
		s.cache.Add(country, users)
		return users, nil
	})
	if err != nil {
		s.logger.Error("fetching most followed users", "country", country, "error", err)
		writeError(w, http.StatusBadGateway, "Could not fetch users from GitHub, please try again later")
		return nil, false
	}
	return v.([]github.User), true
}

// usernamePattern matches GitHub logins: up to 39 letters, digits or hyphens.
var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9-]{1,39}$`)

var countryPattern = regexp.MustCompile(`^[a-z]+( [a-z]+)*$`)

// NormalizeCountry lowercases a country name and collapses its whitespace.
// It reports false if the result is not 2-40 letters and single spaces.
func NormalizeCountry(raw string) (string, bool) {
	country := strings.Join(strings.Fields(strings.ToLower(raw)), " ")
	if len(country) < 2 || len(country) > 40 || !countryPattern.MatchString(country) {
		return "", false
	}
	return country, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"message": message})
}
