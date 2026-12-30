package worker

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type registryFixture func(*http.Request) *http.Response

func (r registryFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	return r(req), nil
}

const fixtureRecord = `{"objectClassName":"domain","ldhName":"EXAMPLE.COM","events":[{"eventAction":"expiration","eventDate":"2030-02-03T00:00:00Z"}]}`

func TestRegistration(t *testing.T) {
	for host, want := range map[string]string{
		"api.Example.COM.":       "example.com",
		"example.net":            "example.net",
		"app.tenant.appspot.com": "",
		"api.example.co.uk":      "",
		"192.0.2.1":              "",
		"2001:db8::1":            "",
		"bad..example.com":       "",
		"example.com:443":        "",
		"example.com/user.net":   "",
		"com":                    "",
	} {
		if got := registrationDomain(host); got != want {
			t.Errorf("%s: %q, want %q", host, got, want)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	for _, tt := range []struct {
		status      int
		body, retry string
		delay       time.Duration
	}{
		{200, strings.Replace(fixtureRecord, "EXAMPLE.COM", "OTHER.COM", 1), "", 0},
		{200, strings.Replace(fixtureRecord, "expiration", "registration", 1), "", 0},
		{200, fixtureRecord + strings.Repeat(" ", 128<<10), "", 0},
		{200, strings.Replace(fixtureRecord, "2030-02-03", "bad-date", 1), "", 0},
		{302, fixtureRecord, "", 0},
		{429, "", "7200", 2 * time.Hour},
		{503, "", now.Add(3 * time.Hour).Format(http.TimeFormat), 3 * time.Hour},
		{429, "", "malformed", time.Hour},
	} {
		calls := 0
		mock := registryFixture(func(req *http.Request) *http.Response {
			calls++
			return &http.Response{StatusCode: tt.status, Header: http.Header{"Location": {"https://other.invalid"}, "Retry-After": {tt.retry}}, Body: io.NopCloser(strings.NewReader(tt.body))}
		})
		until, retry := registrationExpiry(t.Context(), mock, "example.com", now)
		if calls != 1 || until != 0 || tt.delay != 0 && !retry.Equal(now.Add(tt.delay)) {
			t.Fatal("invalid or unavailable result", tt.status, until, retry)
		}
	}
}

func TestRegistrationCache(t *testing.T) {
	f := setup(t)
	now := f.now
	f.Worker.now = func() time.Time { return now }
	clearCache := func() {
		if _, err := f.pool.Exec(f.ctx, "DELETE FROM overline.registration_cache WHERE cache_key<>'verisign'; UPDATE overline.registration_cache SET checked_at=0 WHERE cache_key='verisign'"); err != nil {
			t.Fatal(err)
		}
	}
	clearCache()
	defer clearCache()
	var calls atomic.Int32
	mock := registryFixture(func(req *http.Request) *http.Response {
		if calls.Add(1) == 1 {
			if req.URL.String() != "https://rdap.verisign.com/com/v1/domain/example.com" {
				t.Errorf("unexpected URL %v", req.URL)
			}
			if _, ok := req.Context().Deadline(); !ok {
				t.Error("missing deadline")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fixtureRecord))}
		}
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"7200"}}, Body: http.NoBody}
	})
	var group sync.WaitGroup
	for range 5 {
		group.Go(func() { f.registrationWith(f.ctx, "site.example.com", mock) })
	}
	group.Wait()
	now = now.Add(23 * time.Hour)
	valid, observed := f.registrationWith(f.ctx, "other.example.com", mock)
	if calls.Load() != 1 || valid != time.Date(2030, 2, 3, 0, 0, 0, 0, time.UTC).UnixMilli() || observed != f.now.UnixMilli() {
		t.Fatal("wrong cached reading", valid, observed, calls.Load())
	}
	now = now.Add(time.Hour)
	if valid, observed = f.registrationWith(f.ctx, "example.com", mock); valid != 0 || observed != now.UnixMilli() || calls.Load() != 2 {
		t.Fatal("stale success after unavailable refresh", valid, observed, calls.Load())
	}
	now = now.Add(time.Hour)
	f.registrationWith(f.ctx, "example.net", mock)
	if calls.Load() != 2 {
		t.Fatal("ignored registry backoff")
	}
	now = now.Add(time.Hour)
	f.registrationWith(f.ctx, "example.net", mock)
	f.registrationWith(f.ctx, "example.com", mock)
	if calls.Load() != 3 {
		t.Fatal("unexpected registry budget", calls.Load())
	}
}
