// Package api serves the most followed GitHub users over HTTP.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/handlers"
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
	cache  *ttlCache[[]github.User]
	group  singleflight.Group
}

// New returns the API's HTTP handler.
func New(finder UserFinder, logger *slog.Logger) http.Handler {
	s := &server{
		finder: finder,
		logger: logger,
		cache:  newTTLCache[[]github.User](cacheTTL, cacheMaxEntries),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /most_followed_users", s.handleMostFollowedUsers)

	return secure(cors(handlers.CompressHandler(mux)))
}

func (s *server) handleMostFollowedUsers(w http.ResponseWriter, r *http.Request) {
	country, ok := NormalizeCountry(r.URL.Query().Get("country"))
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid country name")
		return
	}

	if users, ok := s.cache.Get(country); ok {
		w.Header().Set("Served-From", "Cache")
		writeJSON(w, http.StatusOK, users)
		return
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
		s.cache.Set(country, users)
		return users, nil
	})
	if err != nil {
		s.logger.Error("fetching most followed users", "country", country, "error", err)
		writeError(w, http.StatusBadGateway, "Could not fetch users from GitHub, please try again later")
		return
	}
	writeJSON(w, http.StatusOK, v.([]github.User))
}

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

// cors allows any origin to read responses.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		next.ServeHTTP(w, r)
	})
}

// secure redirects plain-HTTP requests (as reported by the TLS-terminating
// proxy) to HTTPS and sets security headers suited to a JSON API.
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-Forwarded-Proto") {
		case "http":
			http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusPermanentRedirect)
			return
		case "https":
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains; preload")
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}
