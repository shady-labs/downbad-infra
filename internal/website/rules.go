// Package website defines verdicts shared by the reporter and uptime worker.
package website

import (
	"regexp"
	"time"
)

var assetLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@ -]{0,252}$`)

func ValidLabel(s string) bool { return assetLabel.MatchString(s) }

const WarningDays = 30

func Validity(at, until int64) bool {
	return until > at+(WarningDays*24*time.Hour).Milliseconds()
}

func SecureTLS(version string) bool { return version == "1.2" || version == "1.3" }

func HeadersPresent(hsts, csp, noSniff bool) bool { return hsts && csp && noSniff }
