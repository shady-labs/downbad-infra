// Package endpoint validates the public endpoints reviewed during setup.
package endpoint

import (
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/shady-labs/cockblock-api/internal/network"
)

var (
	simplePath = regexp.MustCompile("^[A-Za-z0-9/._~-]*$")
	dnsPart    = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
	secretPath = regexp.MustCompile("(?i)(ova_|ovi_|dba_|ovl_|gh[pousr]_|github_pat_|sk-|eyJ[a-z0-9]{8}|[a-z0-9_-]{40,})")
)

type Target struct{ Kind, Address, Name string }

// No endpoint supplied by an installer is contacted until explicitly reviewed.
// Restrict this short-lived request to a narrower format than the monitor editor.
func Parse(raw string) (Target, bool) {
	var v Target
	if len(raw) < 3 || len(raw) > 300 || strings.ContainsAny(raw, "@?#%\\") {
		return Target{}, false
	}
	var host, port string
	if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || !simplePath.MatchString(u.Path) || secretPath.MatchString(u.Path) {
			return Target{}, false
		}
		target, err := network.Endpoint(raw)
		if err != nil || !(target == raw || (u.Path == "" && target == raw+"/")) {
			return Target{}, false
		}
		host, port = u.Hostname(), u.Port()
		v = Target{"http", target, u.Host}
	} else {
		if _, err := network.TCP(raw); err != nil {
			return Target{}, false
		}
		var err error
		host, port, err = net.SplitHostPort(raw)
		if err != nil {
			return Target{}, false
		}
		v = Target{"tcp", raw, raw}
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
			return Target{}, false
		}
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.String() != host {
			return Target{}, false
		}
	} else {
		parts := strings.Split(host, ".")
		if len(parts) < 2 || len(host) > 253 {
			return Target{}, false
		}
		for _, part := range parts {
			if !dnsPart.MatchString(part) {
				return Target{}, false
			}
		}
		suffix := parts[len(parts)-1]
		if suffix[0] < 'a' || len(suffix) < 2 {
			return Target{}, false
		}
		switch suffix {
		case "localhost", "local", "internal", "home", "lan", "localdomain", "arpa", "onion":
			return Target{}, false
		}
	}
	if len(v.Name) > 80 {
		v.Name = v.Name[:80]
	}
	return v, true
}

func Valid(raw string) bool { _, ok := Parse(raw); return ok }

func (v Target) Matches(kind, target string) bool {
	if kind != v.Kind {
		return false
	}
	target = strings.TrimSpace(target)
	if kind == "http" {
		canonical, err := network.Endpoint(target)
		return err == nil && canonical == v.Address
	}
	return strings.ToLower(target) == v.Address
}

// SameTarget prevents later edits and re-linking the same IDs from
// substituting another endpoint's observations in a pending setup window.
func SameTarget(approved, kind, current string) bool {
	v, ok := Parse(approved)
	return ok && v.Matches(kind, current)
}
