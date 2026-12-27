package network

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestClassifyBoundaries(t *testing.T) {
	for _, tc := range []struct {
		code, ms, slow int
		want           string
	}{
		{200, 499, 500, "operational"},
		{200, 500, 500, "degraded"},
		{200, 501, 500, "degraded"},
		{204, 9000, 0, "operational"}, // a zero limit disables latency warnings
		{302, 10, 500, "down"},        // redirects are never followed
		{503, 10, 500, "down"},
		{0, 499, 500, "operational"}, // TCP has no status code
		{0, 500, 500, "degraded"},
	} {
		if got := Classify(tc.code, tc.ms, tc.slow); got != tc.want {
			t.Errorf("Classify(%d, %d, %d) = %s, want %s", tc.code, tc.ms, tc.slow, got, tc.want)
		}
	}
}

// fake serves one HTTP exchange over a pipe after the given delays.
func fake(headerDelay, bodyDelay time.Duration, lookups *int) transport {
	return transport{
		lookup: func(context.Context, string, string) ([]netip.Addr, error) {
			*lookups++
			time.Sleep(5 * time.Millisecond)
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			time.Sleep(5 * time.Millisecond)
			client, server := net.Pipe()
			go func() {
				defer server.Close()
				server.SetDeadline(time.Now().Add(2 * time.Second))
				if _, err := http.ReadRequest(bufio.NewReader(server)); err != nil {
					return
				}
				if headerDelay < 0 {
					<-ctx.Done()
					return
				}
				time.Sleep(headerDelay)
				fmt.Fprint(server, "HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\n")
				time.Sleep(bodyDelay)
				fmt.Fprint(server, "hello")
			}()
			return client, nil
		},
	}
}

func TestProbePhases(t *testing.T) {
	t.Run("delayed headers", func(t *testing.T) {
		lookups := 0
		r := fake(60*time.Millisecond, 0, &lookups).probe(t.Context(), "http", "http://example.invalid/", time.Second, 50)
		p := r.Phases
		if r.State != "degraded" || p == nil || p.DNSMs == nil || p.ConnectMs == nil || p.TLSMs != nil || p.FirstByteMs == nil {
			t.Fatalf("%+v %+v", r, p)
		}
		if *p.FirstByteMs < 60 || !p.Valid(*r.Duration) || *p.FirstByteMs < *p.DNSMs+*p.ConnectMs {
			t.Fatalf("first byte must be cumulative and fit the total: %+v total %d", *p, *r.Duration)
		}
	})
	t.Run("delayed body is excluded", func(t *testing.T) {
		lookups := 0
		r := fake(0, 400*time.Millisecond, &lookups).probe(t.Context(), "http", "http://example.invalid/", time.Second, 300)
		if r.State != "operational" || *r.Duration >= 300 {
			t.Fatalf("body wait counted toward latency: %+v", r)
		}
	})
	t.Run("literal IP skips DNS", func(t *testing.T) {
		lookups := 0
		r := fake(0, 0, &lookups).probe(t.Context(), "http", "http://93.184.216.34/", time.Second, 500)
		if lookups != 0 || r.Phases == nil || r.Phases.DNSMs != nil || r.Phases.ConnectMs == nil {
			t.Fatalf("lookups %d %+v", lookups, r.Phases)
		}
	})
	t.Run("timeout keeps reached phases", func(t *testing.T) {
		lookups := 0
		r := fake(-1, 0, &lookups).probe(t.Context(), "http", "http://example.invalid/", 100*time.Millisecond, 500)
		if r.State != "down" || r.Detail != "Check timed out" || r.Phases == nil || r.Phases.ConnectMs == nil || r.Phases.FirstByteMs != nil {
			t.Fatalf("%+v %+v", r, r.Phases)
		}
	})
	t.Run("TCP records DNS and connect only", func(t *testing.T) {
		lookups := 0
		r := fake(0, 0, &lookups).probe(t.Context(), "tcp", "example.invalid:443", time.Second, 500)
		if r.State != "operational" || r.Phases == nil || r.Phases.DNSMs == nil || r.Phases.ConnectMs == nil || r.Phases.TLSMs != nil || r.Phases.FirstByteMs != nil {
			t.Fatalf("%+v %+v", r, r.Phases)
		}
	})
	t.Run("TLS handshake is timed", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		defer server.Close()
		tr := transport{
			lookup: func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			},
			dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
			},
		}
		// The test certificate is untrusted, so the check fails after a timed handshake.
		r := tr.probe(t.Context(), "http", "https://example.invalid/", time.Second, 500)
		if r.State != "down" || r.Phases == nil || r.Phases.TLSMs == nil || r.Phases.FirstByteMs != nil {
			t.Fatalf("%+v %+v", r, r.Phases)
		}
	})
}

func TestTimingsValid(t *testing.T) {
	five, ten, neg := 5, 10, -1
	if !(&Timings{DNSMs: &five, FirstByteMs: &ten}).Valid(10) {
		t.Fatal("phases within the total rejected")
	}
	if (&Timings{FirstByteMs: &ten}).Valid(9) || (&Timings{TLSMs: &neg}).Valid(10) {
		t.Fatal("impossible phases accepted")
	}
}
