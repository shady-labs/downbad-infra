package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"
)

func TestCertificateRotation(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1800000000, 0)
	for _, days := range []int{5, 120} {
		tpl := &x509.Certificate{SerialNumber: big.NewInt(int64(days)), NotBefore: base, NotAfter: base.AddDate(0, 0, days)}
		der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, public, private)
		if err != nil {
			t.Fatal(err)
		}
		s := input{metadata: metadata{Rule: "certificate-expiry"}, Certificate: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}
		if got := s.normalize(""); len(got) != 1 || got["validUntil"] != tpl.NotAfter.UnixMilli() {
			t.Fatal("missing certificate lifetime")
		}
	}
}
func TestOfflineFacts(t *testing.T) {
	key := strings.Repeat("ab", 32)
	sample := input{metadata: metadata{Rule: "content-change", AssetID: "00000000-0000-4000-8000-000000000001", EventID: "run-1", EvidenceRef: "00000000-0000-4000-8000-000000000002", ExpiresAt: 2000, ObservedAt: 1000},
		ExpectedContent: "static <time>12</time> page", ObservedContent: "static <time>45</time> page", Exclude: []exclusion{{"<time>", "</time>"}}}
	if sample.normalize(key) != nil {
		t.Fatal("missing consent")
	}
	sample.OptIn = true
	if sample.normalize("") != nil {
		t.Fatal("missing comparison key")
	}
	facts := sample.normalize(key)
	if facts == nil || facts["observed"] != facts["expected"] {
		t.Fatal("dynamic section was included")
	}
	sample.ObservedContent = "updated <time>45</time> page"
	if f := sample.normalize(key); f == nil || f["observed"] == f["expected"] {
		t.Fatal("static change missed")
	}
	b, _ := json.Marshal(sample)
	var dst bytes.Buffer
	if !convert(bytes.NewReader(b), &dst, key) || strings.Contains(dst.String(), "updated") || strings.Contains(dst.String(), "static") || strings.Contains(dst.String(), key) {
		t.Fatal("unsafe conversion")
	}
	for _, s := range []string{"", "no markers", "<time>x</time>", "static <time>x</time></time>", "static </time><time>"} {
		sample.ObservedContent = s
		if sample.normalize(key) != nil {
			t.Fatal("ambiguous content")
		}
	}
	d := input{metadata: metadata{Rule: "dns-change"}, ExpectedDNS: []string{"192.0.2.1", "2001:db8::1"}, ObservedDNS: []string{"2001:db8::1", "192.0.2.1", "192.0.2.1"}}
	if f := d.normalize(key); f == nil || f["expected"] != f["observed"] {
		t.Fatal("record ordering")
	}
	d.ObservedDNS = []string{"192.0.2.2"}
	if f := d.normalize(key); f == nil || f["expected"] == f["observed"] {
		t.Fatal("DNS change missed")
	}
	d.ObservedDNS = nil
	if d.normalize(key) != nil {
		t.Fatal("missing DNS")
	}
	h := input{metadata: metadata{Rule: "response-headers"}, Headers: []string{"Strict-Transport-Security", "Set-Cookie", "X-Content-Type-Options"}}
	if f := h.normalize(""); f["hsts"] != true || f["csp"] != false || f["noSniff"] != true || len(f) != 3 {
		t.Fatal("header presence")
	}
}
