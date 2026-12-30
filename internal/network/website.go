package network

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"net/http"
	"net/netip"
	"slices"
)

// Website contains only facts from the original, verified response. Empty
// DNS means a literal address or unavailable coverage, never an empty set.
type Website struct {
	ValidUntil         int64
	TLS                string
	HSTS, CSP, NoSniff bool
	DNS                string
}

type websiteKey struct{}

// WithWebsite enables passive measurements for one approved monitor. A key
// scoped to this monitor keeps address sets unlinkable between customers.
func WithWebsite(ctx context.Context, key []byte) context.Context {
	if len(key) != sha256.Size {
		return ctx
	}
	return context.WithValue(ctx, websiteKey{}, [sha256.Size]byte(key))
}

// WebsiteScope provides a stable regional pseudonym without sending the key.
func WebsiteScope(ctx context.Context, target string) string {
	key, ok := ctx.Value(websiteKey{}).([sha256.Size]byte)
	if !ok {
		return ""
	}
	h := hmac.New(sha256.New, key[:])
	h.Write([]byte("regional-website-v1\x00" + target))
	return hex.EncodeToString(h.Sum(nil))
}

func (r *recorder) website(ctx context.Context, res *http.Response) *Website {
	key, ok := ctx.Value(websiteKey{}).([sha256.Size]byte)
	if !ok || res == nil {
		return nil
	}
	facts := &Website{TLS: "none",
		HSTS:    res.Header.Get("Strict-Transport-Security") != "",
		CSP:     res.Header.Get("Content-Security-Policy") != "",
		NoSniff: res.Header.Get("X-Content-Type-Options") != "",
	}
	if res.TLS != nil {
		if len(res.TLS.PeerCertificates) == 0 || len(res.TLS.VerifiedChains) == 0 {
			return nil
		}
		switch res.TLS.Version {
		case tls.VersionTLS13:
			facts.TLS = "1.3"
		case tls.VersionTLS12:
			facts.TLS = "1.2"
		case tls.VersionTLS11:
			facts.TLS = "1.1"
		case tls.VersionTLS10:
			facts.TLS = "1.0"
		default:
			return nil
		}
		facts.ValidUntil = res.TLS.PeerCertificates[0].NotAfter.UnixMilli()
	}
	r.mu.Lock()
	addresses := r.addresses
	r.addresses = nil
	r.mu.Unlock()
	if len(addresses) > 0 {
		slices.SortFunc(addresses, netip.Addr.Compare)
		h := hmac.New(sha256.New, key[:])
		h.Write([]byte("website-dns-v1\x00"))
		for _, ip := range slices.Compact(addresses) {
			b := ip.As16()
			h.Write(b[:])
		}
		facts.DNS = hex.EncodeToString(h.Sum(nil))
	}
	return facts
}
