package publicapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type widgetStore struct {
	Store
	widgets map[string]Widget
	asked   []string
}

func (s *widgetStore) PublicWidget(_ context.Context, id string, _ int64) (Widget, error) {
	s.asked = append(s.asked, id)
	w, ok := s.widgets[id]
	if !ok {
		return Widget{}, ErrPageNotFound
	}
	// Return a copy so each request starts from the stored readings.
	w.Metrics = append([]string(nil), w.Metrics...)
	if w.Current != nil {
		c := *w.Current
		w.Current = &c
	}
	w.History.Items = append([]WidgetReading(nil), w.History.Items...)
	return w, nil
}

func reading(at int64) WidgetReading {
	return WidgetReading{Time: at, CPU: ptr(12.5), Memory: ptr(40.0), Disk: ptr(70.0), RX: ptr(3.0), TX: ptr(1.0)}
}

func TestWidget(t *testing.T) {
	now := time.UnixMilli(50_000_000)
	at := now.UnixMilli()
	const (
		fresh  = "aaaaaaaaaaaaaaaaaaaaaaaaaa"
		old    = "bbbbbbbbbbbbbbbbbbbbbbbbbb"
		empty  = "cccccccccccccccccccccccccc"
		edge   = "dddddddddddddddddddddddddd"
		absent = "zzzzzzzzzzzzzzzzzzzzzzzzzz"
	)
	recent, stale := reading(at-10_000), reading(at-91_000)
	nearly := reading(at - 80_000)
	history := WidgetHistory{Until: at, Width: 120_000, Slots: 30, Items: []WidgetReading{reading(at - 240_000), reading(at - 120_000)}}
	store := &widgetStore{widgets: map[string]Widget{
		fresh: {Name: "Legion", Range: "1h", Metrics: []string{"cpu", "network"}, Origins: []string{"https://muktanshu.xyz"}, Current: &recent, History: history},
		old: {Name: "Old", Range: "24h", Metrics: []string{"memory"}, AnySite: true, Current: &stale, History: history,
			Specs: &WidgetSpecs{OS: ptr("linux"), Cores: ptr(int64(4)), Memory: ptr(int64(8 << 30))}},
		empty: {Name: "New", Range: "7d", Metrics: []string{"disk"}, AnySite: true},
		edge:  {Name: "Edge", Range: "1h", Metrics: []string{"disk"}, AnySite: true, Current: &nearly},
	}}
	h := &handler{store: store, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), now: func() time.Time { return now },
		fallback: http.NotFoundHandler()}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	decode := func(w *httptest.ResponseRecorder) map[string]any {
		t.Helper()
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}

	w := get("/widget/" + fresh + "/data")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "public, max-age=30" || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("fresh widget: %d %v", w.Code, w.Header())
	}
	body := decode(w)
	keys := make([]string, 0, len(body))
	for k := range body {
		keys = append(keys, k)
	}
	if len(body) != 8 || body["specs"] != nil || body["name"] != "Legion" || body["range"] != "1h" || body["anySite"] != false {
		t.Fatalf("unexpected widget fields %v", keys)
	}
	for _, forbidden := range []string{"host", "ip", "server", "workspace", "slug", "agent", "version", "id"} {
		if strings.Contains(strings.ToLower(w.Body.String()), `"`+forbidden) {
			t.Fatalf("public widget leaked %q", forbidden)
		}
	}
	current := body["current"].(map[string]any)
	if current["cpu"] != 12.5 || current["rx"] != 3.0 || current["tx"] != 1.0 || current["memory"] != nil || current["disk"] != nil || len(current) != 6 {
		t.Fatalf("current must hold only chosen metrics: %v", current)
	}
	items := body["history"].(map[string]any)["items"].([]any)
	if len(items) != 2 {
		t.Fatal("history items")
	}
	for _, raw := range items {
		item := raw.(map[string]any)
		if item["cpu"] != 12.5 || item["rx"] != 3.0 || item["memory"] != nil || item["disk"] != nil {
			t.Fatalf("history must hold only chosen metrics: %v", item)
		}
	}

	// A reading past the stale cutoff is blank, never carried forward.
	w = get("/widget/" + old + "/data")
	body = decode(w)
	if w.Code != 200 || body["current"] != nil || w.Header().Get("Cache-Control") != "public, max-age=30" {
		t.Fatalf("stale current: %d %s", w.Code, w.Body)
	}
	// Specs ignore the stale cutoff and the metric filter, and hold exactly five keys.
	specs, _ := body["specs"].(map[string]any)
	if len(specs) != 5 || specs["os"] != "linux" || specs["arch"] != nil || specs["cores"] != 4.0 || specs["memory"] != float64(8<<30) || specs["disk"] != nil {
		t.Fatalf("specs: %v", specs)
	}
	for _, raw := range body["history"].(map[string]any)["items"].([]any) {
		item := raw.(map[string]any)
		if item["memory"] != 40.0 || item["cpu"] != nil || item["rx"] != nil || item["tx"] != nil {
			t.Fatalf("network must control rx and tx: %v", item)
		}
	}
	// Empty history and origins encode as arrays.
	if w = get("/widget/" + empty + "/data"); !strings.Contains(w.Body.String(), `"origins":[]`) || !strings.Contains(w.Body.String(), `"items":[]`) || !strings.Contains(w.Body.String(), `"current":null`) {
		t.Fatalf("empty widget: %s", w.Body)
	}
	// 80 s after the report only 10 s remain before the cutoff.
	if w = get("/widget/" + edge + "/data"); w.Header().Get("Cache-Control") != "public, max-age=10" {
		t.Fatalf("cache must stop at the stale cutoff: %v", w.Header())
	}

	store.asked = nil
	for _, path := range []string{
		"/widget/" + absent + "/data",
		"/widget/" + strings.ToUpper(fresh) + "/data",
		"/widget/" + fresh[:25] + "/data",
		"/widget/" + fresh + "a/data",
		"/widget/" + fresh[:25] + "1/data",
		"/widget//data",
		"/widget/" + fresh[:24] + "%2F/data",
	} {
		if w := get(path); w.Code != 404 || w.Body.String() != "{\"error\":\"Resource not found.\"}\n" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if len(store.asked) != 1 || store.asked[0] != absent {
		t.Fatalf("malformed IDs must not reach storage: %v", store.asked)
	}
	if w := get("/widget/" + fresh); w.Code != 404 {
		t.Fatal("widget page is served by the web app")
	}
}
