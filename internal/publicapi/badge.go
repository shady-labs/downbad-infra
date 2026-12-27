package publicapi

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/http"
	"strconv"
	"unicode/utf8"
)

const (
	badgeMaxAge   = 60
	unknownMaxAge = 30
	badgeNameMax  = 40
	// Matches the stale cutoff used by public status pages.
	staleGrace = 90000
)

// Badge is the minimum needed to render one published component.
type Badge struct {
	Name            string
	State           string
	Freshness       string
	CheckedAt       *int64
	IntervalSeconds *int
}

var badgeColors = map[string]string{
	"operational": "#f8d75a",
	"degraded":    "#b9a3f5",
	"maintenance": "#b9a3f5",
	"down":        "#f28b74",
}

// message never reports a reading that is missing or older than the stale cutoff.
func (b Badge) message() string {
	switch b.Freshness {
	case "paused":
		return "paused"
	case "manual", "fresh":
		if _, ok := badgeColors[b.State]; ok {
			return b.State
		}
	}
	return "unknown"
}

// maxAge keeps a cached fresh badge from outliving its stale cutoff.
func (b Badge) maxAge(now int64) int {
	if b.message() == "unknown" {
		return unknownMaxAge
	}
	if b.Freshness != "fresh" {
		return badgeMaxAge
	}
	left := (*b.CheckedAt + int64(*b.IntervalSeconds)*1000 + staleGrace - now) / 1000
	return int(max(0, min(left, badgeMaxAge)))
}

func label(name string) string {
	if utf8.RuneCountInString(name) <= badgeNameMax {
		return name
	}
	return string([]rune(name)[:badgeNameMax-1]) + "…"
}

func escape(s string) string {
	var out bytes.Buffer
	_ = xml.EscapeText(&out, []byte(s))
	return out.String()
}

func (b Badge) svg() []byte {
	name, message := label(b.Name), b.message()
	color, ok := badgeColors[message]
	if !ok {
		color = "#c9c9c9"
	}
	left := 7*utf8.RuneCountInString(name) + 20
	right := 7*len(message) + 20
	width := left + right
	text := escape(name + ": " + message)
	return fmt.Appendf(nil, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s">`+
		`<title>%s</title>`+
		`<rect width="%d" height="20" fill="#1f1f22"/><rect x="%d" width="%d" height="20" fill="%s"/>`+
		`<g font-family="Verdana,DejaVu Sans,sans-serif" font-size="11" text-anchor="middle">`+
		`<text x="%d" y="14" fill="#ffffff">%s</text><text x="%d" y="14" fill="#111114">%s</text></g></svg>`,
		width, text, text, width, left, right, color, left/2, escape(name), left+right/2, message)
}

func writeBadge(w http.ResponseWriter, b Badge, now int64) {
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml; charset=utf-8")
	h.Set("Cache-Control", "public, max-age="+strconv.Itoa(b.maxAge(now)))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b.svg())
}
