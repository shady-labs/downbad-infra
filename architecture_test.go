package main

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Keep the root executable authoritative and the HTTP layer free of SQL.
func TestArchitecture(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "vendor" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		path = filepath.ToSlash(path)
		switch filepath.Ext(path) {
		case ".js", ".mjs", ".cjs", ".ts", ".tsx":
			t.Errorf("web source in backend: %s", path)
		}
		if d.Name() == "package.json" || d.Name() == "package-lock.json" || strings.HasPrefix(path, "cmd/api-go/") {
			t.Errorf("unexpected backend entry: %s", path)
		}
		if strings.HasPrefix(path, "internal/service/") && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			body, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			for _, call := range []string{".QueryRow(", ".Query(", ".Exec(", "github.com/jackc/pgx"} {
				if strings.Contains(string(body), call) {
					t.Errorf("%s: keep database access in the storage layer", path)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestVercelDeploymentBranches(t *testing.T) {
	data, err := os.ReadFile("vercel.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Git struct {
			DeploymentEnabled map[string]bool
		}
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"**": false, "master": false, "preview/*": true}
	if !maps.Equal(config.Git.DeploymentEnabled, want) {
		t.Fatalf("Vercel deployment branches = %v, want %v", config.Git.DeploymentEnabled, want)
	}
}
