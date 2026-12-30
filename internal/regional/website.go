package regional

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/shady-labs/cockblock-api/internal/network"
)

var digest = regexp.MustCompile("^[a-f0-9]{64}$")

// Missing, incomplete or inconsistent optional measurements must never
// invalidate a signed uptime result or imply a missing security header.
func websiteReply(data json.RawMessage, target string) *network.Website {
	var w struct {
		TLS, DNS           string
		ValidUntil         int64
		HSTS, CSP, NoSniff *bool
	}
	if len(data) == 0 || json.Unmarshal(data, &w) != nil || w.HSTS == nil || w.CSP == nil || w.NoSniff == nil {
		return nil
	}
	switch w.TLS {
	case "none":
		if !strings.HasPrefix(strings.ToLower(target), "http://") || w.ValidUntil != 0 {
			return nil
		}
	case "1.0", "1.1", "1.2", "1.3":
		if !strings.HasPrefix(strings.ToLower(target), "https://") || w.ValidUntil <= 0 || w.ValidUntil > 253402300799999 {
			return nil
		}
	default:
		return nil
	}
	if !digest.MatchString(w.DNS) {
		w.DNS = ""
	}
	return &network.Website{TLS: w.TLS, ValidUntil: w.ValidUntil, DNS: w.DNS, HSTS: *w.HSTS, CSP: *w.CSP, NoSniff: *w.NoSniff}
}
