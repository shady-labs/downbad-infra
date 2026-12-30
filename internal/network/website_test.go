package network

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestWebsiteReusesProbe(t *testing.T) {
	key := sha256.Sum256([]byte("fixture-one"))
	ctx := WithWebsite(t.Context(), key[:])
	const target = "http://example.invalid"
	var lookups int
	tr := fake(0, 400*time.Millisecond, &lookups)
	check := tr.probe(ctx, "http", target, time.Second, 300)
	if check.State != "operational" || *check.Duration >= 300 || lookups != 1 || check.Website == nil || check.Website.TLS != "none" || check.Website.ValidUntil != 0 || len(check.Website.DNS) != 64 {
		t.Fatalf("unexpected passive result: %+v, lookups %d", check, lookups)
	}
	data, _ := json.Marshal(check)
	if bytes.Contains(data, []byte(check.Website.DNS)) {
		t.Fatal("private facts leaked into ordinary probe JSON")
	}

	tr = fake(0, 0, &lookups)
	if r := tr.probe(t.Context(), "http", target, time.Second, 0); r.Website != nil {
		t.Fatal("captured without opt-in")
	}
	if r := tr.probe(ctx, "http", "http://93.184.216.34", time.Second, 0); r.Website == nil || r.Website.DNS != "" || lookups != 2 {
		t.Fatal("DNS evidence for literal")
	}
	if r := fake(-1, 0, &lookups).probe(ctx, "http", target, 60*time.Millisecond, 0); r.Website != nil || r.State != "down" {
		t.Fatal("timeout should have missing coverage")
	}
}

func TestWebsiteTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=300")
		w.Header().Set("Content-Security-Policy", "private-header")
		w.Header().Set("Set-Cookie", "private-cookie")
		fmt.Fprint(w, "private-body")
	}))
	defer server.Close()
	response, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	ctx := WithWebsite(t.Context(), make([]byte, 32))
	rec := new(recorder)
	w := rec.website(ctx, response)
	if w == nil || w.ValidUntil != server.Certificate().NotAfter.UnixMilli() || (w.TLS != "1.2" && w.TLS != "1.3") || !w.CSP || !w.HSTS || w.NoSniff {
		t.Fatalf("unexpected measurements: %+v", w)
	}
	data, _ := json.Marshal(w)
	if bytes.Contains(data, []byte("private")) {
		t.Fatal("raw HTTP data retained")
	}
	response.TLS.VerifiedChains = nil
	if rec.website(ctx, response) != nil {
		t.Fatal("unverified TLS evidence")
	}
}

func TestWebsiteDNS(t *testing.T) {
	a, b := netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("2606:4700::1111")
	read := func(seed string, ips ...netip.Addr) string {
		key := sha256.Sum256([]byte(seed))
		return (&recorder{addresses: ips}).website(WithWebsite(t.Context(), key[:]), &http.Response{}).DNS
	}
	first := read("first", a, b)
	if len(first) != 64 || first != read("first", b, a, b) || first == read("other", a, b) || first == read("first", a) {
		t.Fatal("DNS comparison must be order independent, unique and scoped")
	}
}

func BenchmarkWebsiteCapture(b *testing.B) {
	for _, enabled := range []bool{false, true} {
		b.Run(fmt.Sprintf("enabled=%v", enabled), func(b *testing.B) {
			ctx := b.Context()
			if enabled {
				ctx = WithWebsite(ctx, make([]byte, 32))
			}
			res := &http.Response{Header: http.Header{"Content-Security-Policy": {"default-src 'self'"}}}
			addresses := []netip.Addr{netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("2606:4700::1111")}
			rec := new(recorder)
			b.ReportAllocs()
			for b.Loop() {
				if enabled {
					rec.addresses = append([]netip.Addr(nil), addresses...)
				}
				rec.website(ctx, res)
			}
		})
	}
}
