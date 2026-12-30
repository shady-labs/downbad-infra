package regional

import (
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shady-labs/cockblock-api/internal/network"
)

func TestSignedProbe(t *testing.T) {
	for _, region := range []string{"bom1", "sin1"} {
		key := rand.Text() + rand.Text()
		server := httptest.NewTLSServer(Handler(region, key))
		defer server.Close()
		p := peer{server.URL + path, key}
		j := job{ID: rand.Text(), Region: region, Target: "http://127.0.0.1", Issued: time.Now().UnixMilli(), Timeout: 2, Slow: 500}
		gap := func(p peer, j job) {
			t.Helper()
			if r := p.send(t.Context(), server.Client(), j); r.State != "" {
				t.Fatal("invalid result accepted")
			}
		}
		gap(p, j)
		j.Target = "https://example.org"
		gap(peer{p.url, "wrong"}, j)
		j.Issued -= 10000
		gap(p, j)
		j.Issued += 10000
		j.Region = "iad1"
		gap(p, j)
		j.Region = region
		// A synthetic target response goes through the real signed transport.
		s := httptest.NewTLSServer(handler(region, key, func(_ *http.Request, j job) network.Result {
			return network.Result{State: "degraded", Code: 200, Duration: new(500), Latency: new(500)}
		}))
		defer s.Close()
		p.url = s.URL + path
		if r := p.send(t.Context(), s.Client(), j); r.Region != region || r.State != "degraded" || r.Detail != "HTTP 200" {
			t.Fatal(r)
		}
		if r := p.send(t.Context(), s.Client(), j); r.State != "" {
			t.Fatal("replay")
		}
		// Phase timings are optional: keep plausible ones, drop impossible ones
		// without discarding the observation.
		for _, tc := range []struct {
			first int
			keep  bool
		}{{120, true}, {900, false}} {
			first := tc.first
			ps := httptest.NewTLSServer(handler(region, key, func(_ *http.Request, j job) network.Result {
				return network.Result{State: "degraded", Code: 200, Duration: new(500), Latency: new(500), Phases: &network.Timings{FirstByteMs: &first}}
			}))
			j.ID = rand.Text()
			r := peer{ps.URL + path, key}.send(t.Context(), ps.Client(), j)
			ps.Close()
			if r.State != "degraded" || (r.Phases != nil) != tc.keep {
				t.Fatalf("phases %d: %+v", tc.first, r)
			}
		}
		s.Close()
		if r := p.send(t.Context(), s.Client(), j); r.State != "" {
			t.Fatal("disconnect")
		}
	}
}

func TestVerifiedHosts(t *testing.T) {
	for _, r := range []string{"bom1", "sin1"} {
		prefix := "OVERLINE_PROBE_" + strings.ToUpper(r) + "_"
		valid := r + ".probe.pninefive.xyz"
		other := map[string]string{"bom1": "sin1", "sin1": "bom1"}[r] + ".probe.pninefive.xyz"
		key := rand.Text() + rand.Text()
		for _, tc := range []struct {
			hostname, verified, secret string
			ok                         bool
		}{
			{valid, valid, key, true},
			{"owned-probe.vercel.app", "owned-probe.vercel.app", key, true},
			{valid, "", key, false},
			{valid, other, key, false},
			{valid, valid, "short", false},
			{other, other, key, false},
			{"probe.pninefive.xyz", "probe.pninefive.xyz", key, false},
			{"evil." + valid, "evil." + valid, key, false},
			{valid + ".invalid", valid + ".invalid", key, false},
			{valid + ":443", valid + ":443", key, false},
			{valid + "/path", valid + "/path", key, false},
		} {
			t.Setenv(prefix+"HOST", tc.hostname)
			t.Setenv(prefix+"VERIFIED", tc.verified)
			t.Setenv(prefix+"KEY", tc.secret)
			p, ok := configured(r)
			if ok != tc.ok || slices.Contains(Available(), r) != tc.ok || ok && p.url != "https://"+tc.hostname+path || !ok && p != (peer{}) {
				t.Fatalf("region %s host %q verified %q accepted=%v", r, tc.hostname, tc.verified, ok)
			}
		}
	}
	if _, ok := configured("iad1"); ok {
		t.Fatal("local region must not be dispatched")
	}
}

func TestTargetFailureRequiresValidReceipt(t *testing.T) {
	key := rand.Text() + rand.Text()
	h := handler("bom1", key, func(_ *http.Request, _ job) network.Result {
		return network.Result{State: "down", Code: 503, Duration: new(12)}
	})
	for _, proof := range []string{"valid", "missing", "invalid"} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			switch proof {
			case "valid":
				w.Header().Set(signature, rec.Header().Get(signature))
			case "invalid":
				w.Header().Set(signature, mac(key, "response", []byte("different")))
			}
			w.WriteHeader(rec.Code)
			w.Write(rec.Body.Bytes())
		}))
		j := job{ID: rand.Text(), Region: "bom1", Target: "https://example.org", Issued: time.Now().UnixMilli(), Timeout: 2, Slow: 500}
		r := peer{server.URL + path, key}.send(t.Context(), server.Client(), j)
		server.Close()
		if proof == "valid" {
			if r.State != "down" || r.Code != 503 || r.Detail != "HTTP 503" {
				t.Fatalf("target failure lost: %+v", r)
			}
		} else if r.State != "" || r.Code != 0 {
			t.Fatalf("%s receipt accepted", proof)
		}
	}
}
