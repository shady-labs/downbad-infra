package worker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shady-labs/cockblock-api/internal/network"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// Reject private suffixes: a tenant of a hosting provider does not own its
// parent registration. Never send paths, ports or subdomains to the registry.
func registrationDomain(hostname string) string {
	host, err := idna.Lookup.ToASCII(strings.TrimSuffix(hostname, "."))
	if err != nil || len(host) > 253 {
		return ""
	}
	suffix, icann := publicsuffix.PublicSuffix(host)
	if !icann || (suffix != "com" && suffix != "net") {
		return ""
	}
	domain, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return ""
	}
	return domain
}

// Reserve both budgets in one statement before any network call. A crash or
// negative response consumes the day's slot. A cache hit keeps its original
// source time, and the registry request never holds a database connection.
const reserveRegistration = `
WITH cached AS (
  SELECT valid_until,checked_at FROM overline.registration_cache
    WHERE cache_key=$1 AND checked_at>$2
), slot AS (
  UPDATE overline.registration_cache SET checked_at=$3
    WHERE cache_key='verisign' AND checked_at<=$4 AND NOT EXISTS (SELECT FROM cached)
    RETURNING 1
), claim AS (
  INSERT INTO overline.registration_cache (cache_key,checked_at)
    SELECT $1,$4 FROM slot
    ON CONFLICT(cache_key) DO UPDATE SET checked_at=$4,valid_until=NULL
      WHERE overline.registration_cache.checked_at<=$2
    RETURNING 1
)
SELECT valid_until,checked_at,false FROM cached WHERE valid_until IS NOT NULL AND checked_at<=$4
UNION ALL SELECT 0,0,true FROM claim`

// Both values are UTC Unix milliseconds. Zero expiry means unavailable.
// Zero observation time means no completed registration lookup.
func (w *Worker) registration(ctx context.Context, hostname string) (validUntil, observedAt int64) {
	return w.registrationWith(ctx, hostname, network.PublicTransport())
}

func (w *Worker) registrationWith(ctx context.Context, hostname string, transport http.RoundTripper) (int64, int64) {
	domain := registrationDomain(hostname)
	if domain == "" {
		return 0, 0
	}
	hash := sha256.Sum256([]byte(domain))
	key := hex.EncodeToString(hash[:])
	now := w.now()
	var until, observed int64
	var claimed bool
	err := w.pool.QueryRow(ctx, reserveRegistration, key, now.Add(-24*time.Hour).UnixMilli(),
		now.Add(15*time.Minute).UnixMilli(), now.UnixMilli()).Scan(&until, &observed, &claimed)
	if err != nil {
		return 0, 0
	}
	if !claimed {
		return until, observed
	}
	until, retry := registrationExpiry(ctx, transport, domain, now)
	_, err = w.pool.Exec(ctx, `WITH backoff AS (
		UPDATE overline.registration_cache SET checked_at=$4 WHERE cache_key='verisign' AND checked_at<$4
	), prune AS (
		DELETE FROM overline.registration_cache WHERE cache_key<>'verisign' AND checked_at<$5
	)
	UPDATE overline.registration_cache SET valid_until=$2 WHERE cache_key=$1 AND checked_at=$3`,
		key, until, now.UnixMilli(), retry.UnixMilli(), now.Add(-7*24*time.Hour).UnixMilli())
	if err != nil {
		return 0, 0
	}
	return until, now.UnixMilli()
}

func registrationExpiry(ctx context.Context, transport http.RoundTripper, domain string, now time.Time) (int64, time.Time) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	_, suffix, _ := strings.Cut(domain, ".")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://rdap.verisign.com/"+suffix+"/v1/domain/"+domain, nil)
	if err != nil {
		return 0, time.Time{}
	}
	req.Header.Set("Accept", "application/rdap+json")
	res, err := transport.RoundTrip(req) // One HTTPS request. Never follow referrals or redirects.
	if err != nil {
		return 0, now.Add(time.Hour)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var retry time.Time
		if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 {
			retry = now.Add(time.Hour)
		}
		value := res.Header.Get("Retry-After")
		when, _ := http.ParseTime(value)
		if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
			when = now.Add(time.Duration(seconds) * time.Second)
		}
		if when.After(retry) {
			retry = when
		}
		return 0, retry
	}
	const limit = 128 << 10
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var record struct {
		ObjectClassName, LDHName string
		Events                   []struct{ EventAction, EventDate string }
	}
	if err != nil || len(body) > limit || json.Unmarshal(body, &record) != nil ||
		record.ObjectClassName != "domain" || !strings.EqualFold(record.LDHName, domain) {
		return 0, time.Time{}
	}
	var expiry int64
	for _, event := range record.Events {
		if event.EventAction != "expiration" {
			continue
		}
		date, err := time.Parse(time.RFC3339, event.EventDate)
		if err != nil || date.UnixMilli() <= 0 || expiry != 0 && expiry != date.UnixMilli() {
			return 0, time.Time{}
		}
		expiry = date.UnixMilli()
	}
	return expiry, time.Time{}
}
