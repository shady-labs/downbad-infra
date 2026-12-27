package publicapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type badgeStore struct {
	Store
	badges map[string]Badge
	asked  []string
}

func (s *badgeStore) PublicBadge(_ context.Context, slug, id string, _ int64) (Badge, error) {
	s.asked = append(s.asked, slug+"/"+id)
	b, ok := s.badges[slug+"/"+id]
	if !ok {
		return Badge{}, ErrPageNotFound
	}
	return b, nil
}

func ptr[T any](v T) *T { return &v }

func TestBadge(t *testing.T) {
	now := time.UnixMilli(10_000_000)
	store := &badgeStore{badges: map[string]Badge{
		"acme/id-fresh":   {Name: "API", State: "operational", Freshness: "fresh", CheckedAt: ptr(now.UnixMilli() - 100_000), IntervalSeconds: ptr(60)},
		"acme/id-stale":   {Name: "API", State: "operational", Freshness: "stale", CheckedAt: ptr(now.UnixMilli() - 900_000), IntervalSeconds: ptr(60)},
		"acme/id-pending": {Name: "New", State: "pending", Freshness: "pending", IntervalSeconds: ptr(60)},
		"acme/id-paused":  {Name: "Old", State: "paused", Freshness: "paused", IntervalSeconds: ptr(60)},
		"acme/id-manual":  {Name: `Billing <"&">`, State: "maintenance", Freshness: "manual"},
		"acme/id-long":    {Name: strings.Repeat("x", 80), State: "down", Freshness: "manual"},
	}}
	h := &handler{store: store, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), now: func() time.Time { return now },
		fallback: http.NotFoundHandler()}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	for _, tc := range []struct{ id, message, cache string }{
		// Fresh until 100s+60s+90s after the check: 50s left of the 60s cap.
		{"id-fresh", "operational", "public, max-age=50"},
		{"id-stale", "unknown", "public, max-age=30"},
		{"id-pending", "unknown", "public, max-age=30"},
		{"id-paused", "paused", "public, max-age=60"},
		{"id-manual", "maintenance", "public, max-age=60"},
		{"id-long", "down", "public, max-age=60"},
	} {
		w := get("/status/acme/badge/" + tc.id + ".svg")
		body := w.Body.String()
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml; charset=utf-8" || w.Header().Get("Cache-Control") != tc.cache {
			t.Fatalf("%s: %d %v", tc.id, w.Code, w.Header())
		}
		if !strings.Contains(body, `role="img"`) || !strings.Contains(body, ": "+tc.message+"</title>") || strings.Contains(body, "id-") {
			t.Fatalf("%s: %s", tc.id, body)
		}
		if w.Header().Get("Content-Security-Policy") != "default-src 'none'" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: missing safety headers", tc.id)
		}
	}
	if body := get("/status/acme/badge/id-manual.svg").Body.String(); strings.Contains(body, `<"&">`) || !strings.Contains(body, "Billing &lt;&#34;&amp;&#34;&gt;") {
		t.Fatalf("name not escaped: %s", body)
	}
	if body := get("/status/acme/badge/id-long.svg").Body.String(); strings.Contains(body, strings.Repeat("x", 40)) || !strings.Contains(body, strings.Repeat("x", 39)+"…") {
		t.Fatalf("long name not truncated: %s", body)
	}
	missing := get("/status/acme/badge/private.svg")
	if missing.Code != 404 || missing.Header().Get("Cache-Control") != "no-store" || strings.Contains(missing.Body.String(), "private") {
		t.Fatalf("hidden component: %d %s", missing.Code, missing.Body)
	}
	store.asked = nil
	for _, path := range []string{"/status/acme/badge/../x.svg", "/status/acme/badge/a%2Fb.svg", "/status/AC/badge/id-fresh.svg", "/status/acme/badge/fresh", "/status/acme/badge/" + strings.Repeat("a", 65) + ".svg"} {
		if w := get(path); w.Code != 404 {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
	if len(store.asked) != 0 {
		t.Fatalf("malformed paths reached the store: %v", store.asked)
	}
}
