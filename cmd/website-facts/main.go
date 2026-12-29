// Command website-facts converts a previously collected measurement to a
// website observation. It never contacts a host, reads a URL or sends data.
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

type exclusion struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type metadata struct {
	AssetID     string `json:"assetId"`
	EventID     string `json:"eventId"`
	Rule        string `json:"rule"`
	ObservedAt  int64  `json:"observedAt"`
	ExpiresAt   int64  `json:"expiresAt,omitempty"`
	EvidenceRef string `json:"evidenceRef,omitempty"`
	GapReason   string `json:"gapReason,omitempty"`
}

type input struct {
	metadata
	Certificate     string      `json:"certificatePEM"`
	Registration    string      `json:"registrationExpiresAt"`
	TLS             string      `json:"tls"`
	Headers         []string    `json:"headerNames"`
	ExpectedDNS     []string    `json:"expectedDNS"`
	ObservedDNS     []string    `json:"observedDNS"`
	OptIn           bool        `json:"optIn"`
	ExpectedContent string      `json:"expectedContent"`
	ObservedContent string      `json:"observedContent"`
	Exclude         []exclusion `json:"exclude"`
}

type output struct {
	metadata
	Facts map[string]any `json:"facts,omitempty"`
}

func main() {
	if !convert(os.Stdin, os.Stdout, os.Getenv("PNINEFIVE_COMPARISON_KEY")) {
		fmt.Fprintln(os.Stderr, "No website observation produced. Check the source, limits and comparison settings.")
		os.Exit(1)
	}
}

var eventName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$")

func validID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id != uuid.Nil && id.String() == s
}

func convert(r io.Reader, w io.Writer, key string) bool {
	const max = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil || len(raw) > max || !utf8.Valid(raw) {
		return false
	}
	var in input
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || !validID(in.AssetID) || !eventName.MatchString(in.EventID) || in.ObservedAt <= 0 || in.ObservedAt > time.Now().UnixMilli() {
		return false
	}
	out := output{metadata: in.metadata}
	if in.GapReason == "" {
		if !validID(in.EvidenceRef) || in.ExpiresAt <= in.ObservedAt || in.ExpiresAt-in.ObservedAt > 30*86400000 {
			return false
		}
		out.Facts = in.normalize(key)
		if out.Facts == nil {
			return false
		}
	} else if in.ExpiresAt != 0 || in.EvidenceRef != "" ||
		!slices.Contains([]string{"unavailable", "timeout", "disconnected"}, in.GapReason) ||
		!slices.Contains([]string{"certificate-expiry", "domain-expiry", "dns-change", "https-settings", "response-headers", "content-change"}, in.Rule) {
		return false
	}
	return json.NewEncoder(w).Encode(out) == nil
}

func (in input) normalize(key string) map[string]any {
	switch in.Rule {
	case "certificate-expiry":
		block, _ := pem.Decode([]byte(in.Certificate))
		if block == nil || block.Type != "CERTIFICATE" {
			return nil
		}
		leaf, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil
		}
		return map[string]any{"validUntil": leaf.NotAfter.UnixMilli()}
	case "domain-expiry":
		until, err := time.Parse(time.RFC3339, in.Registration)
		if err != nil {
			return nil
		}
		return map[string]any{"validUntil": until.UnixMilli()}
	case "https-settings":
		if !slices.Contains([]string{"none", "1.0", "1.1", "1.2", "1.3"}, in.TLS) {
			return nil
		}
		return map[string]any{"tls": in.TLS}
	case "response-headers":
		if in.Headers == nil || len(in.Headers) > 128 {
			return nil
		}
		names := make(map[string]bool)
		for _, n := range in.Headers {
			names[strings.ToLower(n)] = true
		}
		return map[string]any{"hsts": names["strict-transport-security"], "csp": names["content-security-policy"], "noSniff": names["x-content-type-options"]}
	case "dns-change", "content-change":
		k, err := hex.DecodeString(key)
		if err != nil || len(k) != 32 {
			return nil
		}
		out := map[string]any{}
		var expected, observed string
		if in.Rule == "dns-change" {
			expected, observed = dns(in.ExpectedDNS), dns(in.ObservedDNS)
		} else {
			if !in.OptIn || len(in.Exclude) > 8 {
				return nil
			}
			expected, observed = content(in.ExpectedContent, in.Exclude), content(in.ObservedContent, in.Exclude)
			out["optIn"] = true
			out["excludedSections"] = len(in.Exclude)
		}
		if expected == "" || observed == "" {
			return nil
		}
		digest := func(value string) string {
			mac := hmac.New(sha256.New, k)
			// Bind the digest to this asset, rule and exclusion policy.
			_ = json.NewEncoder(mac).Encode([]any{in.AssetID, in.Rule, in.Exclude, value})
			return hex.EncodeToString(mac.Sum(nil))
		}
		out["expected"], out["observed"] = digest(expected), digest(observed)
		return out
	}
	return nil
}

func dns(records []string) string {
	if len(records) == 0 || len(records) > 64 {
		return ""
	}
	addrs := make([]string, 0, len(records))
	for _, r := range records {
		a, err := netip.ParseAddr(r)
		if err != nil || a.Zone() != "" {
			return ""
		}
		addrs = append(addrs, a.Unmap().String())
	}
	slices.Sort(addrs)
	return strings.Join(slices.Compact(addrs), ",")
}

// Each literal boundary must appear once, in order. Missing or overlapping
// sections are ambiguous, so stop rather than hiding unrelated changes.
func content(body string, exclusions []exclusion) string {
	if len(body) > 256<<10 || strings.TrimSpace(body) == "" {
		return ""
	}
	var pieces []string
	cursor := 0
	for _, e := range exclusions {
		if len(e.Start) == 0 || len(e.End) == 0 || len(e.Start) > 128 || len(e.End) > 128 || strings.Count(body, e.Start) != 1 || strings.Count(body, e.End) != 1 {
			return ""
		}
		left, right := strings.Index(body, e.Start), strings.Index(body, e.End)
		if left < cursor || right < left+len(e.Start) {
			return ""
		}
		pieces = append(pieces, body[cursor:left])
		cursor = right + len(e.End)
	}
	pieces = append(pieces, body[cursor:])
	if strings.TrimSpace(strings.Join(pieces, "")) == "" {
		return ""
	}
	b, _ := json.Marshal(pieces)
	return string(b)
}
