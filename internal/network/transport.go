// Package network applies the hosted monitor egress policy to probes and deliveries.
package network

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shady-labs/cockblock-api/internal/outbox"
	"github.com/shady-labs/cockblock-api/internal/radar"
)

var restricted = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}
var internet6 = netip.MustParsePrefix("2000::/3")
var errRestricted = errors.New("The destination resolved to a restricted address.")
var errPrivateIP = errors.New("The destination must use a public IP address.")

func publicAddress(addr netip.Addr) bool {
	if !addr.IsValid() || addr.Zone() != "" || (addr.Is6() && !internet6.Contains(addr)) {
		return false
	}
	for _, block := range restricted {
		if block.Contains(addr) {
			return false
		}
	}
	return true
}

type transport struct {
	radar  *radar.Target
	lookup func(context.Context, string, string) ([]netip.Addr, error)
	dial   func(context.Context, string, string) (net.Conn, error)
}

var public = transport{lookup: net.DefaultResolver.LookupNetIP, dial: (&net.Dialer{}).DialContext}
var errUnexpectedPage = errors.New("Unexpected radar response")

// Reject a mixed public/private answer in its entirety. Never let a subsequent
// DNS lookup choose a different address, or a proxy bypass the check.
func (t transport) dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	var ips []netip.Addr
	literal, literalErr := netip.ParseAddr(host)
	if literalErr == nil {
		ips = []netip.Addr{literal}
	} else {
		mark(ctx, func(r *recorder) *time.Time { return &r.dnsStart })
		ips, err = t.lookup(ctx, "ip", host)
		mark(ctx, func(r *recorder) *time.Time { return &r.dnsDone })
		if err != nil {
			return nil, err
		}
		// LookupNetIP may represent DNS A records as IPv4-mapped addresses.
		// Always validate and dial the unwrapped IPv4 value in that case.
		for i, ip := range ips {
			ips[i] = ip.Unmap()
		}
	}
	if len(ips) == 0 {
		return nil, errRestricted
	}
	for _, ip := range ips {
		if !publicAddress(ip) {
			return nil, errRestricted
		}
	}
	// Keep a bounded copy until the probe clock stops. Never sort the
	// resolver's answers in place or change the address selected for dialing.
	if literalErr != nil && len(ips) <= 64 && ctx.Value(websiteKey{}) != nil {
		if rec, ok := ctx.Value(recorderKey{}).(*recorder); ok {
			rec.mu.Lock()
			rec.addresses = slices.Clone(ips)
			rec.mu.Unlock()
		}
	}
	mark(ctx, func(r *recorder) *time.Time { return &r.connStart })
	conn, err := t.dial(ctx, "tcp", net.JoinHostPort(ips[0].String(), port))
	if err == nil {
		mark(ctx, func(r *recorder) *time.Time { return &r.connDone })
	}
	return conn, err
}

// PublicTransport applies the same address policy to trusted outbound callers.
// The caller must restrict origins, deadlines, response size and redirects.
func PublicTransport() http.RoundTripper { return public.httpTransport() }

func (t transport) httpTransport() http.RoundTripper {
	return &http.Transport{DialContext: t.dialPublic, DisableKeepAlives: true, DisableCompression: true}
}

// RoundTrip intentionally does not follow redirects. Each HTTP request retains
// its original Host and TLS name, but dials exactly one validated address.
func (t transport) request(ctx context.Context, value string, delivery *outbox.Delivery) (*http.Response, error) {
	canonical, err := Endpoint(value)
	if err != nil {
		return nil, err
	}
	method := "GET"
	var body string
	if delivery != nil {
		method = "POST"
		body = delivery.Payload
	}
	req, err := http.NewRequestWithContext(ctx, method, canonical, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "")
	if t.radar != nil {
		req.Header.Set("Accept", t.radar.Accept())
	}
	if delivery != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Overline-Delivery", delivery.ID)
	}
	res, err := t.httpTransport().RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if t.radar != nil && res.StatusCode >= 200 && res.StatusCode < 300 && !t.radar.Valid(res) {
		return res, errUnexpectedPage
	}
	return res, nil
}

// Never surface a webhook URL, credentials, resolved address or query string in
// dashboard-facing failures. Preserve the existing transport codes.
func failure(ctx context.Context, err error, action string) string {
	var dns *net.DNSError
	var nerr net.Error
	var hostname x509.HostnameError
	var authority x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &nerr) && nerr.Timeout()):
		return action + " timed out"
	case errors.Is(err, errRestricted):
		return errRestricted.Error()
	case errors.Is(err, errPrivateIP):
		return errPrivateIP.Error()
	case errors.Is(err, syscall.ECONNREFUSED):
		return "ECONNREFUSED"
	case errors.Is(err, syscall.ECONNRESET):
		return "ECONNRESET"
	case errors.Is(err, syscall.ENETUNREACH):
		return "ENETUNREACH"
	case errors.Is(err, syscall.EHOSTUNREACH):
		return "EHOSTUNREACH"
	case errors.As(err, &hostname):
		return "ERR_TLS_CERT_ALTNAME_INVALID"
	case errors.As(err, &authority):
		if authority.Cert != nil && authority.Cert.CheckSignatureFrom(authority.Cert) == nil {
			return "DEPTH_ZERO_SELF_SIGNED_CERT"
		}
		return "UNABLE_TO_VERIFY_LEAF_SIGNATURE"
	case errors.As(err, &invalid):
		if invalid.Reason == x509.Expired && invalid.Cert != nil {
			if time.Now().Before(invalid.Cert.NotBefore) {
				return "CERT_NOT_YET_VALID"
			}
			return "CERT_HAS_EXPIRED"
		}
		return "CERT_REJECTED"
	case errors.As(err, &dns):
		if dns.IsNotFound {
			return "ENOTFOUND"
		}
		return "EAI_AGAIN"
	}
	return action + " failed"
}

type Result struct {
	Website  *Website `json:"-"`
	Region   string
	Code     int
	Duration *int
	State    string
	Latency  *int
	Detail   string
	Phases   *Timings `json:",omitempty"`
}

// Classify applies the monitor's positive-response limit. A 2xx at or above a
// non-zero slow limit is degraded; any other status is down.
func Classify(code, ms, slow int) string {
	switch {
	case code != 0 && (code < 200 || code >= 300):
		return "down"
	case slow > 0 && ms >= slow:
		return "degraded"
	}
	return "operational"
}

func Probe(ctx context.Context, kind, target string, timeout time.Duration, slow int) Result {
	return public.probe(ctx, kind, target, timeout, slow)
}

func ProbeMonitor(ctx context.Context, workspace, id, kind, target string, timeout time.Duration, slow int) Result {
	t := public
	if kind == "http" {
		t.radar = radar.Match(workspace, id, target)
	}
	return t.probe(ctx, kind, target, timeout, slow)
}

func (t transport) probe(ctx context.Context, kind, target string, timeout time.Duration, slow int) Result {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ctx, rec := withRecorder(ctx, start)
	elapsed := func() int { return int(time.Since(start).Round(time.Millisecond).Milliseconds()) }
	var err error
	var res *http.Response
	detail := "TCP connection accepted"
	if kind == "tcp" {
		if _, err = TCP(target); err == nil {
			var conn net.Conn
			conn, err = t.dialPublic(ctx, "tcp", target)
			if err == nil {
				conn.Close()
			}
		}
	} else {
		res, err = t.request(ctx, target, nil)
	}
	ms := elapsed()
	phases := rec.timings()
	var code int
	var site *Website
	if res != nil {
		code = res.StatusCode
		detail = "HTTP " + strconv.Itoa(code)
		if t.radar == nil {
			site = rec.website(ctx, res)
		} else if err == nil && code == http.StatusOK {
			detail += " (radar verified)"
		}
	}
	if errors.Is(err, errUnexpectedPage) {
		return Result{State: "down", Code: code, Duration: &ms, Detail: err.Error(), Phases: phases}
	}
	if err != nil {
		return Result{State: "down", Duration: &ms, Detail: failure(ctx, err, "Check"), Phases: phases}
	}
	state := Classify(code, ms, slow)
	if state == "down" {
		return Result{State: state, Code: code, Duration: &ms, Detail: detail, Phases: phases, Website: site}
	}
	return Result{State: state, Code: code, Duration: &ms, Latency: &ms, Detail: detail, Phases: phases, Website: site}
}

func Send(ctx context.Context, item outbox.Delivery) outbox.Result {
	return public.send(ctx, item)
}

func (t transport) send(ctx context.Context, item outbox.Delivery) outbox.Result {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	res, err := t.request(ctx, item.URL, &item)
	if err != nil {
		return outbox.Result{Detail: failure(ctx, err, "Delivery")}
	}
	status := res.StatusCode
	return outbox.Result{OK: status >= 200 && status < 300, Detail: fmt.Sprintf("HTTP %d", status)}
}
