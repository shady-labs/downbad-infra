package githubimport

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const nextFixture = `{"dependencies":{"next":"^16.0.0"}}`

type discoveryFixture struct {
	files map[string]string
	reads []string
	err   error
}

func (f *discoveryFixture) Paths(context.Context) ([]string, error) {
	var paths []string
	for p := range f.files {
		paths = append(paths, p)
	}
	return paths, nil
}
func (f *discoveryFixture) Read(_ context.Context, name string) (string, error) {
	f.reads = append(f.reads, name)
	if f.err != nil {
		return "", f.err
	}
	if v, ok := f.files[name]; ok {
		return v, nil
	}
	return "", ErrMissing
}

func TestDiscoverScopedMonorepo(t *testing.T) {
	f := &discoveryFixture{files: map[string]string{
		"package.json":                `{"private":true,"workspaces":["apps/*"]}`,
		"apps/store/package.json":     nextFixture,
		"apps/store/src/app/page.tsx": "",
		"apps/store/next.config.ts": `import type { NextConfig } from "next";
const nextConfig: NextConfig = { /* config options here */ };
export default nextConfig;`,
		"apps/store/.env.production":            "",
		"apps/store/src/app/api/admin/route.ts": "",
		"apps/web/package.json":                 nextFixture,
		"apps/web/app/health/route.ts":          "export async function GET() {}",
		"apps/api/package.json":                 `{"dependencies":{"express":"5"}}`,
		"apps/worker/go.mod":                    "",
		"apps/other/Dockerfile":                 "",
		"apps/orders/go.mod":                    "",
		".github/package.json":                  nextFixture,
		"node_modules/web/package.json":         nextFixture,
		"apps/by pass/package.json":             nextFixture,
		"apps/../package.json":                  nextFixture,
	}}
	got, err := Discover(t.Context(), f)
	want := []Service{
		{Root: "apps/api", Framework: "Express", Kind: "manual"},
		{Root: "apps/orders", Framework: "Go", Kind: "manual"},
		{Root: "apps/other", Framework: "Docker", Kind: "manual"},
		{Root: "apps/store", Framework: "Next.js (src/app)", Kind: "pr", Route: healthPath},
		{Root: "apps/web", Framework: "Next.js", Kind: "existing", Route: "/health"},
		{Root: "apps/worker", Framework: "Go", Kind: "worker"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, %v", got, err)
	}
	if !slices.Equal(f.reads, []string{"package.json", "apps/api/package.json", "apps/store/package.json", "apps/store/next.config.ts", "apps/web/package.json", "apps/web/app/health/route.ts"}) {
		t.Fatalf("unexpected reads %v", f.reads)
	}
	files, diff, err := Template(got[3])
	if err != nil || len(files) != 2 || files[0].Path != "apps/store/src/app/api/health/route.js" || files[1].Path != "apps/store/src/app/api/health/route.test.mjs" {
		t.Fatalf("bad file set %+v %v", files, err)
	}
	var wantDiff string
	for _, file := range files {
		f.files[file.Path] = file.Content
		wantDiff += fmt.Sprintf("diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n+%s\n", file.Path, file.Path, file.Path, strings.Count(file.Content, "\n"), strings.ReplaceAll(strings.TrimSuffix(file.Content, "\n"), "\n", "\n+"))
	}
	if diff != wantDiff {
		t.Fatalf("wrong patch %q", diff)
	}
	again, err := Discover(t.Context(), f)
	want[3].Kind = "existing"
	if err != nil || !reflect.DeepEqual(again, want) {
		t.Fatalf("after merge %+v %v", again, err)
	}
}

func TestDiscoverRequiresClearRouter(t *testing.T) {
	for _, test := range []struct{ name, file, content, kind string }{
		{"app", "app/page.tsx", "", "pr"},
		{"app default config", "next.config.mjs", "const nextConfig = {}; export default nextConfig;", "pr"},
		{"custom config", "next.config.js", "module.exports = {basePath:'/store'}", "manual"},
		{"middleware", "middleware.ts", "", "manual"},
		{"mixed layouts", "src/app/page.tsx", "", "manual"},
		{"legacy pages", "pages/api/index.ts", "", "manual"},
		{"route group", "app/(group)/api/health/route.ts", "", "manual"},
		{"dynamic", "app/api/[...slug]/route.js", "", "manual"},
		{"reserved", "app/api/health/page.tsx", "", "manual"},
		{"static asset", "public/api/health", "", "manual"},
		{"test exists", "app/api/health/route.test.mjs", "", "manual"},
		{"existing non GET", "app/api/health/route.js", "export function POST(){}", "manual"},
		{"existing GET", "app/api/health/route.js", "export const GET = () => {}", "existing"},
		{"nested project", "app/package.json", "{}", "manual"},
		{"symlink", "app/api", "", "manual"},
		{"unsupported type", "package.json", `{"type":"commonjs","dependencies":{"next":"16"}}`, "manual"},
		{"malformed manifest", "package.json", "{invalid", "manual"},
		{"worker", "package.json", `{"scripts":{"worker":"node task.js"}}`, "worker"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := &discoveryFixture{files: map[string]string{"package.json": nextFixture, "app/layout.tsx": ""}}
			f.files[test.file] = test.content
			got, err := Discover(t.Context(), f)
			if err != nil || len(got) != 1 || got[0].Root != "." || got[0].Kind != test.kind {
				t.Fatalf("discovery %+v %v", got, err)
			}
			_, _, err = Template(got[0])
			if (err == nil) != (test.kind == "pr") {
				t.Fatalf("template accepted=%t", err == nil)
			}
		})
	}
	for _, root := range []string{"", "/abs", "../service", "apps/.git", "apps/../../site", "service\n+evil", "a\\b", "a//b", "a/", "app/.github", "apps/service..", "a/b/c/d/e/f"} {
		if _, _, err := Template(Service{Root: root, Kind: "pr", Framework: "Next.js", Route: healthPath}); err == nil {
			t.Fatalf("unsafe root accepted %q", root)
		}
	}
}

func TestDiscoverLimits(t *testing.T) {
	f := &discoveryFixture{files: map[string]string{"package.json": nextFixture}, err: ErrAccess}
	if _, err := Discover(t.Context(), f); err != ErrAccess {
		t.Fatal(err)
	}
	f.err = nil
	f.files["package.json"] = strings.Repeat(" ", maxText+1)
	if _, err := Discover(t.Context(), f); err != ErrLarge {
		t.Fatal(err)
	}
	f.files["package.json"] = nextFixture
	for i := 0; i < maxServices; i++ {
		f.files[fmt.Sprintf("apps/a%d/package.json", i)] = nextFixture
	}
	if _, err := Discover(t.Context(), f); err != ErrLarge {
		t.Fatal(err)
	}
	f = &discoveryFixture{files: map[string]string{}}
	for i := 0; i < maxServices; i++ {
		root := fmt.Sprintf("apps/site%d/", i)
		f.files[root+"package.json"] = nextFixture
		f.files[root+"app/health/route.js"] = "export function POST() {}"
		f.files[root+"app/healthz/route.js"] = "export function POST() {}"
	}
	if _, err := Discover(t.Context(), f); err != ErrLarge || len(f.reads) != maxReads {
		t.Fatalf("read limit: got %d, err %v", len(f.reads), err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Discover(cancelled, &discoveryFixture{files: map[string]string{"package.json": nextFixture}}); err != context.Canceled {
		t.Fatal(err)
	}
}
