// Package regional dispatches one authenticated HTTP observation. It has no
// storage, account or scheduler dependencies.
package regional

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shady-labs/cockblock-api/internal/network"
)

const Default = "iad1"
const Interval = 300
const MaxTimeout = 8
const path = "/v1/probe"
const signature = "X-Probe-Signature"
const maxEnvelope = 8192

type job struct {
	ID, Region, Target string
	Issued             int64
	Timeout, Slow      int
	WebsiteScope       string `json:",omitempty"`
}
type reply struct {
	ID      string
	Result  network.Result
	Website json.RawMessage `json:",omitempty"`
}
type peer struct{ url, key string }

var legacyHost = regexp.MustCompile("^[a-z0-9][-a-z0-9]{1,61}[a-z0-9]\\.vercel\\.app$")

// Only operator-verified, team-owned hosts. No URL, credentials or headers
// from a monitor can influence the scheduler-to-probe transport.
func configured(region string) (peer, bool) {
	if region != "bom1" && region != "sin1" {
		return peer{}, false
	}
	prefix := "OVERLINE_PROBE_" + strings.ToUpper(region) + "_"
	h := os.Getenv(prefix + "HOST")
	key := os.Getenv(prefix + "KEY")
	// A custom domain belongs to exactly one runtime. Preserve verified
	// Vercel deployments while the two regions cut over independently.
	if (h != region+".probe.pninefive.xyz" && !legacyHost.MatchString(h)) ||
		len(key) < 32 || os.Getenv(prefix+"VERIFIED") != h {
		return peer{}, false
	}
	return peer{"https://" + h + path, key}, true
}
func Available() []string {
	var result []string
	for _, r := range []string{"bom1", "sin1"} {
		if _, ok := configured(r); ok {
			result = append(result, r)
		}
	}
	return result
}

func signatureBytes(key, domain string, data []byte) []byte {
	h := hmac.New(sha256.New, []byte(key))
	h.Write([]byte(domain))
	h.Write(data)
	return h.Sum(nil)
}
func mac(key, domain string, data []byte) string {
	return hex.EncodeToString(signatureBytes(key, domain, data))
}
func authenticated(key, domain string, body io.Reader, sig string, dest any) bool {
	data, err := io.ReadAll(io.LimitReader(body, maxEnvelope+1))
	return err == nil && len(data) <= maxEnvelope && hmac.Equal([]byte(sig), []byte(mac(key, domain, data))) && json.Unmarshal(data, dest) == nil
}

// Empty results signal unavailable coverage, never endpoint failure.
func Check(ctx context.Context, region, target string, timeout, slow int) network.Result {
	p, ok := configured(region)
	if !ok {
		return network.Result{}
	}
	return p.send(ctx, http.DefaultClient, job{ID: rand.Text(), Region: region, Target: target, Issued: time.Now().UnixMilli(), Timeout: timeout, Slow: slow})
}
func (p peer) send(ctx context.Context, client *http.Client, j job) network.Result {
	var gap network.Result
	ctx, cancel := context.WithTimeout(ctx, time.Duration(j.Timeout+5)*time.Second)
	defer cancel()
	j.WebsiteScope = network.WebsiteScope(ctx, j.Target)
	data, _ := json.Marshal(j)
	// JSON escaping can bring a long URL close to the probe's body limit.
	// Omit optional coverage rather than losing the original uptime check.
	if len(data) > maxEnvelope && j.WebsiteScope != "" {
		j.WebsiteScope = ""
		data, _ = json.Marshal(j)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", p.url, bytes.NewReader(data))
	if err != nil {
		return gap
	}
	req.Header.Set(signature, mac(p.key, "request", data))
	req.Header.Set("Content-Type", "application/json")
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Do(req)
	if err != nil {
		return gap
	}
	defer res.Body.Close()
	var response reply
	if res.StatusCode != 200 || !authenticated(p.key, "response", res.Body, res.Header.Get(signature), &response) || response.ID != j.ID || ctx.Err() != nil {
		return gap
	}
	r := response.Result
	if r.Region != j.Region || r.Duration == nil || *r.Duration < 0 || *r.Duration > (j.Timeout+1)*1000 {
		return gap
	}
	// Phase timings are optional evidence. Older probes omit them; drop any that
	// do not fit inside the total rather than losing the observation.
	if r.Phases != nil && !r.Phases.Valid(*r.Duration) {
		r.Phases = nil
	}
	// Only reconstruct allowlisted target evidence. Never persist remote prose.
	if r.Code == 0 {
		if r.State != "down" || r.Latency != nil {
			return gap
		}
		r.Detail = "HTTP request failed"
	} else {
		if r.Code < 100 || r.Code > 599 {
			return gap
		}
		r.Detail = "HTTP " + strconv.Itoa(r.Code)
		if r.Code >= 200 && r.Code < 300 {
			state := network.Classify(r.Code, *r.Duration, j.Slow)
			if r.State != state || r.Latency == nil || *r.Latency != *r.Duration {
				return gap
			}
		} else if r.State != "down" || r.Latency != nil {
			return gap
		}
	}
	if j.WebsiteScope != "" && r.Code != 0 {
		r.Website = websiteReply(response.Website, j.Target)
	}
	return r
}

// Handler admits only short-lived authenticated jobs for this runtime. The
// nonce cache bounds replay within an instance. The central lease also fences
// duplicate delivery and only the original request can commit an observation.
func Handler(region, key string) http.Handler {
	return handler(region, key, func(r *http.Request, j job) network.Result {
		return network.Probe(r.Context(), "http", j.Target, time.Duration(j.Timeout)*time.Second, j.Slow)
	})
}
func handler(region, key string, run func(*http.Request, job) network.Result) http.Handler {
	// The capacity-one channel also serializes access to seen.
	seen := map[string]int64{}
	busy := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var j job
		if len(key) < 32 || r.Method != "POST" || r.URL.Path != path || r.URL.RawQuery != "" ||
			!authenticated(key, "request", r.Body, r.Header.Get(signature), &j) {
			w.WriteHeader(401)
			return
		}
		now := time.Now().UnixMilli()
		if (region != "bom1" && region != "sin1") || j.Region != region || len(j.ID) < 20 || j.Issued > now+1000 || now-j.Issued > 4000 ||
			j.Timeout < 1 || j.Timeout > MaxTimeout || j.Slow < 0 || j.Slow > 45000 {
			w.WriteHeader(403)
			return
		}
		if _, err := network.Endpoint(j.Target); err != nil {
			w.WriteHeader(400)
			return
		}
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			w.WriteHeader(429)
			return
		}

		for id, t := range seen {
			if t < now {
				delete(seen, id)
			}
		}
		_, duplicate := seen[j.ID]
		if duplicate || len(seen) >= 32 {

			w.WriteHeader(409)
			return
		}
		seen[j.ID] = j.Issued + 4000

		capture := digest.MatchString(j.WebsiteScope)
		if capture {
			// Bind the regional DNS digest to this monitor and this probe.
			secret := signatureBytes(key, "website-dns-v1:"+region+":", []byte(j.WebsiteScope))
			r = r.WithContext(network.WithWebsite(r.Context(), secret))
		}
		result := run(r, j)
		if r.Context().Err() != nil {
			w.WriteHeader(503)
			return
		}
		result.Region = region
		slog.Info("HTTP observation", "region", region, "status", result.Code, "state", result.State, "duration_ms", result.Duration)
		response := reply{ID: j.ID, Result: result}
		if result.Website != nil && capture {
			response.Website, _ = json.Marshal(result.Website)
		}
		data, _ := json.Marshal(response)
		w.Header().Set(signature, mac(key, "response", data))
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	})
}
