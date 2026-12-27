// Package radar defines the three first-party checks that must identify the
// page they reached. Other monitors keep their ordinary HTTP semantics.
package radar

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
)

type Target struct {
	ID, URL string
}

var (
	Home   = Target{"636cf9f7-1c07-47b4-9379-6b3b0258b158", "https://pninefive.xyz/"}
	Health = Target{"fbc41ef0-c609-4cbb-8f62-e37531b01af1", "https://pninefive.xyz/health"}
	Status = Target{"d34cf0d1-0ec4-4428-adb3-50c5d8df4ca4", "https://pninefive.xyz/status/pilot"}
)

func Match(workspace, id, url string) *Target {
	if workspace == "pilot" {
		for _, t := range []*Target{&Home, &Health, &Status} {
			if id == t.ID && url == t.URL {
				return t
			}
		}
	}
	return nil
}

func (t Target) Accept() string {
	if t == Health {
		return "application/json"
	}
	// Without an explicit HTML request the homepage is a JSON API index.
	return "text/html"
}

func (t Target) Valid(r *http.Response) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || r.StatusCode != http.StatusOK || kind != t.Accept() {
		return false
	}
	// Only consume a small prefix of the HTML. Never store response bodies.
	const limit = 4096
	body, err := io.ReadAll(io.LimitReader(r.Body, limit))
	if err != nil {
		return false
	}
	if t == Health {
		var health struct{ API, Worker string }
		return len(body) < limit && json.Unmarshal(body, &health) == nil &&
			health.API == "online" && health.Worker == "online"
	}
	head, _, _ := bytes.Cut(body, []byte("</head>"))
	return bytes.Contains(head, []byte(`<link rel="canonical" href="`+t.URL+`"`))
}
