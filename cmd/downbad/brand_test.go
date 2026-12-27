package main

import (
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
