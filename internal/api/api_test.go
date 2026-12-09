package api

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kerolloz/most-followed-github-users-api/internal/github"
)

type fakeFinder struct {
	calls atomic.Int32
	fn    func(ctx context.Context, country string) ([]github.User, error)
}

func (f *fakeFinder) MostFollowedUsers(ctx context.Context, country string) ([]github.User, error) {
	f.calls.Add(1)
	return f.fn(ctx, country)
}

func usersFor(country string) []github.User {
	return []github.User{{Name: "Ada", Login: country + "-ada", Followers: github.Followers{TotalCount: 10}}}
}

func newHandler(f *fakeFinder) http.Handler {
	return New(f, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func get(t *testing.T, h http.Handler, target string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestNormalizeCountry(t *testing.T) {
	tests := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"egypt", "egypt", true},
		{"  United   States ", "united states", true},
		{"EGYPT", "egypt", true},
		{"", "", false},
		{"a", "", false},
		{"egypt\nx", "egypt x", true},
		{`egypt"`, "", false},
		{"côte divoire", "", false},
		{"egypt1", "", false},
	}
	for _, tt := range tests {
		got, ok := NormalizeCountry(tt.in)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("NormalizeCountry(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestMostFollowedUsers(t *testing.T) {
	f := &fakeFinder{fn: func(_ context.Context, country string) ([]github.User, error) {
		return usersFor(country), nil
	}}
	h := newHandler(f)

	rec := get(t, h, "/most_followed_users?country=Egypt", map[string]string{"Origin": "https://gh-most-followed.pages.dev"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Access-Control-Allow-Origin = %q", got)
	}
	var users []github.User
	if err := json.Unmarshal(rec.Body.Bytes(), &users); err != nil {
		t.Fatalf("decoding body: %v", err)
	}
	if len(users) != 1 || users[0].Login != "egypt-ada" || users[0].Followers.TotalCount != 10 {
		t.Errorf("users = %+v", users)
	}

	// Same country in another spelling is served from the cache.
	rec = get(t, h, "/most_followed_users?country=+egypt+", nil)
	if rec.Header().Get("Served-From") != "Cache" {
		t.Error("second request was not served from the cache")
	}
	if n := f.calls.Load(); n != 1 {
		t.Errorf("finder called %d times, want 1", n)
	}
}

func TestMostFollowedUsersInvalidCountry(t *testing.T) {
	f := &fakeFinder{fn: func(context.Context, string) ([]github.User, error) { return nil, nil }}
	rec := get(t, newHandler(f), `/most_followed_users?country=x%22`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	if f.calls.Load() != 0 {
		t.Error("finder should not be called for an invalid country")
	}
}

func TestMostFollowedUsersUpstreamErrorIsNotCached(t *testing.T) {
	f := &fakeFinder{fn: func(context.Context, string) ([]github.User, error) {
		return nil, errors.New("rate limited")
	}}
	h := newHandler(f)
	for range 2 {
		rec := get(t, h, "/most_followed_users?country=egypt", nil)
		if rec.Code != http.StatusBadGateway {
			t.Errorf("status = %d, want 502", rec.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["message"] == "" {
			t.Errorf("body = %q, want a JSON error message", rec.Body.String())
		}
	}
	if n := f.calls.Load(); n != 2 {
		t.Errorf("finder called %d times, want 2 (errors must not be cached)", n)
	}
}

func TestMostFollowedUsersSharesConcurrentLoads(t *testing.T) {
	release := make(chan struct{})
	f := &fakeFinder{fn: func(_ context.Context, country string) ([]github.User, error) {
		<-release
		return usersFor(country), nil
	}}
	h := newHandler(f)

	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rec := get(t, h, "/most_followed_users?country=egypt", nil); rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond) // let the requests reach the shared load
	close(release)
	wg.Wait()

	if n := f.calls.Load(); n != 1 {
		t.Errorf("finder called %d times, want 1", n)
	}
}

func TestCompression(t *testing.T) {
	f := &fakeFinder{fn: func(_ context.Context, country string) ([]github.User, error) {
		return usersFor(country), nil
	}}
	rec := get(t, newHandler(f), "/most_followed_users?country=egypt", map[string]string{"Accept-Encoding": "gzip"})
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Errorf("Vary = %q, want Accept-Encoding", rec.Header().Get("Vary"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	var users []github.User
	if err := json.NewDecoder(zr).Decode(&users); err != nil || len(users) != 1 {
		t.Errorf("decoded %+v, %v", users, err)
	}
}

func TestRouting(t *testing.T) {
	f := &fakeFinder{fn: func(context.Context, string) ([]github.User, error) { return nil, nil }}
	h := newHandler(f)
	if rec := get(t, h, "/unknown", nil); rec.Code != http.StatusNotFound {
		t.Errorf("/unknown: status = %d, want 404", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/most_followed_users?country=egypt", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: status = %d, want 405", rec.Code)
	}
}

func TestRank(t *testing.T) {
	f := &fakeFinder{fn: func(context.Context, string) ([]github.User, error) {
		users := make([]github.User, 25)
		for i := range users {
			users[i].Login = fmt.Sprintf("user%d", i+1)
		}
		users[19].Login = "kerolloz"
		return users, nil
	}}
	h := newHandler(f)

	tests := []struct {
		path     string
		wantCode int
		wantRank string
	}{
		{"/rank/egypt/kerolloz", http.StatusOK, "20th"},
		{"/rank/Egypt/KeRoLLoZ", http.StatusOK, "20th"},
		{"/rank/egypt/user1", http.StatusOK, "1st"},
		{"/rank/egypt/user22", http.StatusOK, "22nd"},
		{"/rank/egypt/nobody", http.StatusOK, "not found"},
		{"/rank/egypt%22x/kerolloz", http.StatusBadRequest, ""},
		{"/rank/egypt/bad%22name", http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		rec := get(t, h, tt.path, nil)
		if rec.Code != tt.wantCode {
			t.Errorf("%s: status = %d, want %d", tt.path, rec.Code, tt.wantCode)
			continue
		}
		if tt.wantRank == "" {
			continue
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["rank"] != tt.wantRank {
			t.Errorf("%s: body = %s, want rank %q", tt.path, rec.Body.String(), tt.wantRank)
		}
	}

	// Every lookup in a country shares one cached list: one GitHub call total.
	if n := f.calls.Load(); n != 1 {
		t.Errorf("finder called %d times, want 1", n)
	}
}
