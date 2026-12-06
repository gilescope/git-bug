package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFetchActivity(t *testing.T) {
	const etag = `W/"abc123"`
	updated := "2026-06-01T12:00:00Z"

	var sawIfNoneMatch string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/widget" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("missing/wrong auth header: %q", r.Header.Get("Authorization"))
		}
		sawIfNoneMatch = r.Header.Get("If-None-Match")
		// Emulate GitHub's conditional behaviour: matching ETag → 304 (free).
		if sawIfNoneMatch == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"updated_at":"` + updated + `","name":"widget"}`))
	}))
	defer srv.Close()

	ctx := context.Background()

	// First call: no prior ETag → 200 with updated_at + ETag.
	res, err := fetchActivity(ctx, srv.Client(), srv.URL, "tok", "acme", "widget", "")
	if err != nil {
		t.Fatalf("200 path: %v", err)
	}
	if res.notModified {
		t.Fatal("expected modified on first call")
	}
	if res.etag != etag {
		t.Errorf("etag = %q, want %q", res.etag, etag)
	}
	want, _ := time.Parse(time.RFC3339, updated)
	if !res.updatedAt.Equal(want) {
		t.Errorf("updatedAt = %v, want %v", res.updatedAt, want)
	}
	if sawIfNoneMatch != "" {
		t.Errorf("first call should send no If-None-Match, sent %q", sawIfNoneMatch)
	}

	// Second call: prior ETag → 304 Not Modified (the free, common case).
	res, err = fetchActivity(ctx, srv.Client(), srv.URL, "tok", "acme", "widget", etag)
	if err != nil {
		t.Fatalf("304 path: %v", err)
	}
	if !res.notModified {
		t.Error("expected notModified=true on matching ETag")
	}
	if sawIfNoneMatch != etag {
		t.Errorf("second call should send If-None-Match %q, sent %q", etag, sawIfNoneMatch)
	}
}

func TestFetchRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rate_limit" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"resources":{"graphql":{"remaining":4321,"limit":5000},"core":{"remaining":4999,"limit":5000}}}`))
	}))
	defer srv.Close()

	remaining, limit, err := fetchRateLimit(context.Background(), srv.Client(), srv.URL, "tok")
	if err != nil {
		t.Fatalf("fetchRateLimit: %v", err)
	}
	if remaining != 4321 || limit != 5000 {
		t.Fatalf("graphql = %d/%d, want 4321/5000", remaining, limit)
	}
}

func TestFetchActivityError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	if _, err := fetchActivity(context.Background(), srv.Client(), srv.URL, "tok", "o", "p", ""); err == nil {
		t.Fatal("expected error on HTTP 403, got nil")
	}
}
