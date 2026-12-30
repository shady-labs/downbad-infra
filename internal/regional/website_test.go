package regional

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shady-labs/cockblock-api/internal/network"
)

func TestOptionalRegionalFacts(t *testing.T) {
	const target = "https://example.invalid/"
	for _, region := range []string{"bom1", "sin1"} {
		t.Run(region, func(t *testing.T) {
			key := rand.Text() + rand.Text()
			monitorKey := sha256.Sum256([]byte("fixture"))
			ctx := network.WithWebsite(t.Context(), monitorKey[:])
			expectedScope := network.WebsiteScope(ctx, target)
			var count atomic.Int32
			server := httptest.NewTLSServer(handler(region, key, func(r *http.Request, j job) network.Result {
				count.Add(1)
				result := network.Result{State: "operational", Code: 200, Duration: new(10), Latency: new(10)}
				if network.WebsiteScope(r.Context(), target) != "" {
					if j.WebsiteScope != expectedScope || network.WebsiteScope(r.Context(), target) == expectedScope {
						t.Error("scope was not bound to the regional peer")
					}
					result.Website = &network.Website{TLS: "1.3", HSTS: true, ValidUntil: 1893456000000, DNS: strings.Repeat("a", 64)}
				}
				return result
			}))
			defer server.Close()
			p := peer{server.URL + path, key}
			j := job{ID: rand.Text(), Region: region, Target: target, Issued: time.Now().UnixMilli(), Timeout: 2}
			r := p.send(ctx, server.Client(), j)
			if r.State != "operational" || r.Website == nil || !r.Website.HSTS || r.Website.CSP || r.Website.ValidUntil != 1893456000000 || len(r.Website.DNS) != 64 {
				t.Fatal("missing signed evidence")
			}
			j.ID = rand.Text()
			if r := p.send(t.Context(), server.Client(), j); r.State != "operational" || r.Website != nil || count.Load() != 2 {
				t.Fatal("changed old caller behavior")
			}

			legacy := httptest.NewTLSServer(handler(region, key, func(*http.Request, job) network.Result {
				return network.Result{State: "operational", Code: 200, Duration: new(10), Latency: new(10)}
			}))
			defer legacy.Close()
			if r := (peer{legacy.URL + path, key}).send(ctx, legacy.Client(), j); r.State != "operational" || r.Website != nil {
				t.Fatal("old probe must retain uptime without coverage")
			}

			j.ID = rand.Text()
			j.Target += "?" + strings.Repeat("&", 1335)
			if r := p.send(ctx, server.Client(), j); r.State != "operational" || r.Website != nil {
				t.Fatal("optional metadata displaced an otherwise valid long request")
			}
		})
	}
}

func TestWebsiteEvidenceValidation(t *testing.T) {
	const target = "https://example.invalid"
	for _, body := range []string{
		`{"TLS":"1.3","ValidUntil":125}`,
		`{"TLS":"none","CSP":true,"HSTS":true,"NoSniff":false}`,
		`{"TLS":"1.2","ValidUntil":1,"HSTS":null,"CSP":true,"NoSniff":true}`,
		`{"TLS":"1.2","HSTS":true,"CSP":true,"NoSniff":true}`,
	} {
		if websiteReply(json.RawMessage(body), target) != nil {
			t.Fatal("malformed website evidence accepted")
		}
	}
	raw := json.RawMessage(`{"TLS":"1.2","ValidUntil":123,"CSP":true,"NoSniff":false,"HSTS":true,"DNS":"example.invalid"}`)
	if f := websiteReply(raw, target); f == nil || f.DNS != "" || websiteReply(raw, "http://example.invalid") != nil {
		t.Fatal("wrong scheme or unsafe DNS value accepted")
	}
}
