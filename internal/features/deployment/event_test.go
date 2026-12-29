package deployment

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"
)

func TestGitHubSignatureRequiresOneHeader(t *testing.T) {
	const secret = "fixture-signature-secret"
	const name = "X-Hub-Signature-256"
	data := []byte("deployment")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(data)
	header := make(http.Header)
	header.Set(name, "sha256="+hex.EncodeToString(mac.Sum(nil)))
	if !VerifyGitHubSignature(header, data, secret) {
		t.Fatal("valid signature rejected")
	}
	header.Add(name, header.Get(name))
	if VerifyGitHubSignature(header, data, secret) {
		t.Fatal("duplicate signature accepted")
	}
}
