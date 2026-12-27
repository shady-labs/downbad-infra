package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shady-labs/cockblock-api/internal/brand"
)

func TestOriginBoundUpgrade(t *testing.T) {
	dir := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "AppData", "APPDATA"} {
		t.Setenv(k, dir)
	}
	t.Setenv("DOWNBAD_URL", "")
	origin, err := apiOrigin()
	if err != nil || origin != brand.Public {
		t.Fatal("wrong default origin")
	}
	path, err := credentialPath()
	if err != nil || !strings.HasPrefix(path, dir) {
		t.Fatal("expected disposable path")
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", ".mcp"} {
		if err = os.WriteFile(path+suffix, []byte(brand.Pilot+"\ndba_"+strings.Repeat("a", 43)), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("DOWNBAD_URL", "")
		c := client{origin: origin}
		if c.loadCredential(suffix) != nil || c.origin != brand.Pilot {
			t.Fatal("lost previous session")
		}
		t.Setenv("DOWNBAD_URL", brand.Public)
		c = client{origin: origin}
		if c.loadCredential(suffix) == nil || c.token != "" {
			t.Fatal("changed credential origin")
		}
	}
}

func TestPublishedHelpUsesPublicGuide(t *testing.T) {
	if !strings.Contains(help, brand.Public+"/source/cli/guide") || strings.Contains(help, "cockblock") {
		t.Fatal("use the public CLI guide")
	}
}

func TestFirstRequestUsesSavedIssuer(t *testing.T) {
	dir := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "AppData", "APPDATA"} {
		t.Setenv(k, dir)
	}
	t.Setenv("DOWNBAD_URL", "")
	path, err := credentialPath()
	if err != nil || !strings.HasPrefix(path, dir) {
		t.Fatal("expected isolated credentials")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	prior := transport.Transport
	t.Cleanup(func() { transport.Transport = prior })
	for _, issuer := range []string{brand.Public, brand.Pilot} {
		for _, mcp := range []bool{false, true} {
			suffix, token, endpoint, method := "", "dba_"+strings.Repeat("x", 43), "/v1/workspace", "GET"
			if mcp {
				suffix, token, endpoint, method = ".mcp", "dba_"+strings.Repeat("y", 43), "/mcp", "POST"
			}
			if err := os.WriteFile(path+suffix, []byte(issuer+"\n"+token), 0600); err != nil {
				t.Fatal(err)
			}
			calls := 0
			transport.Transport = mock(func(r *http.Request) (int, any) {
				calls++
				if r.URL.String() != issuer+endpoint || r.Method != method || r.Header.Get("Authorization") != "Bearer "+token {
					t.Fatalf("wrong request for saved issuer %s on call %d", issuer, calls)
				}
				return 200, object{"jsonrpc": "2.0", "id": 1, "result": object{}}
			})
			c := client{origin: brand.Public}
			for range 2 {
				if mcp {
					err = c.bridge(strings.NewReader("{}"), io.Discard)
				} else {
					_, err = c.get(endpoint)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if calls != 2 {
				t.Fatal("expected two calls")
			}
		}
	}
}
