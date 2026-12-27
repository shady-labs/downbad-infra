package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A normal build sees the whole module. Also build from the exact isolated
// directory sent to each regional project so new imports cannot break it.
func TestIsolatedProbePackages(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("release packaging uses a POSIX shell")
	}
	for _, region := range []string{"bom1", "sin1"} {
		t.Run(region, func(t *testing.T) {
			tmp := t.TempDir()
			cmd := exec.Command("sh", "scripts/package-probe.sh", region)
			cmd.Env = append(os.Environ(), "TMPDIR="+tmp)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("package probe: %v", err)
			}
			dir := strings.TrimSpace(string(out))
			if filepath.Dir(dir) != filepath.Clean(tmp) {
				t.Fatal("unexpected staging path")
			}
			raw, err := os.ReadFile(filepath.Join(dir, "vercel.json"))
			if err != nil {
				t.Fatal(err)
			}
			var config struct{ Regions []string }
			if json.Unmarshal(raw, &config) != nil || len(config.Regions) != 1 || config.Regions[0] != region {
				t.Fatal("probe must run in only its own region")
			}
			folders, err := os.ReadDir(filepath.Join(dir, "internal"))
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range folders {
				switch entry.Name() {
				case "regional", "network", "outbox", "radar":
				default:
					t.Fatalf("unexpected package in isolated probe: %s", entry.Name())
				}
			}
		})
	}
}
