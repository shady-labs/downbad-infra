package agents

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReportIP(t *testing.T) {
	req := httptest.NewRequest("POST", "/v1/agent/report", nil)
	req.Header.Set("X-Vercel-Forwarded-For", "8.8.8.8")
	req.Header.Set("X-Forwarded-For", "1.1.1.1")
	t.Setenv("VERCEL", "")
	if reportIP(req) != "" {
		t.Fatal("used an untrusted proxy")
	}
	t.Setenv("VERCEL", "1")
	if reportIP(req) != "8.8.8.8" {
		t.Fatal("wrong ingress")
	}
	req.Header.Set("User-Agent", "node")
	if reportIP(req) != "" {
		t.Fatal("old proxy used")
	}
	req.Header.Set("User-Agent", "Go-http-client/1.1")
	for _, ip := range []string{"", "localhost", "127.0.0.1", "10.0.0.1", "192.168.0.1", "100.64.0.1", "::1", "::ffff:127.0.0.1", "2001:db8::1", "fc00::7", "8.8.8.8, 1.1.1.1", "8.8.8.8:1234", "2606:4700::1%zone"} {
		req.Header.Set("X-Vercel-Forwarded-For", ip)
		if reportIP(req) != "" {
			t.Fatal("accepted invalid input", ip)
		}
	}
	req.Header.Set("X-Vercel-Forwarded-For", "2606:4700:4700::1111")
	if reportIP(req) != "2606:4700:4700::1111" {
		t.Fatal("IPv6")
	}
	req.Header.Add("X-Vercel-Forwarded-For", "1.1.1.1")
	if reportIP(req) != "" {
		t.Fatal("duplicate headers")
	}
}

func TestRelay(t *testing.T) {
	req := httptest.NewRequest("POST", "/v1/agent/report", nil)
	t.Setenv("VERCEL", "1")
	key := strings.Repeat("x", 64)
	t.Setenv("DOWNBAD_REPORT_RELAY_KEY", "")
	req.Header.Set("X-Vercel-Forwarded-For", "8.8.8.8")
	req.Header.Set("User-Agent", "downbad-report-gateway")
	req.Header.Set("Authorization", "Bearer test")
	req.Header.Set("Downbad-Report-IP", "1.1.1.1")
	if reportIP(req) != "" {
		t.Fatal("trust without key")
	}
	t.Setenv("DOWNBAD_REPORT_RELAY_KEY", key)
	req.Header.Set("Downbad-Report-Time", "1730000000")
	req.Header.Set("Downbad-Report-Signature", "7e58296422fa0ac0ac4c7dd9eb56242011a0e444f6bbc67e0ba6074a21ecbee9")
	if !validRelay(req, 1730000000) || validRelay(req, 1730000061) || validRelay(req, 1729999900) {
		t.Fatal("invalid relay window")
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("downbad.report.v1\n" + ts + "\n1.1.1.1\nBearer test"))
	req.Header.Set("Downbad-Report-Time", ts)
	req.Header.Set("Downbad-Report-Signature", hex.EncodeToString(mac.Sum(nil)))
	if reportIP(req) != "1.1.1.1" {
		t.Fatal("lost signed observation")
	}
	req.Header.Set("Authorization", "Bearer other")
	if reportIP(req) != "" {
		t.Fatal("cross agent hint")
	}
	req.Header.Set("Authorization", "Bearer test")
	req.Header.Set("Downbad-Report-IP", "8.8.4.4")
	if reportIP(req) != "" {
		t.Fatal("unverified hint")
	}
}
