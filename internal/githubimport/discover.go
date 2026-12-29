package githubimport

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Bound the number of requests independently of GitHub's tree and blob limits.
// A manifest is the only content read for most services. No repository code
// is ever evaluated or interpolated into a patch.
const (
	maxServices = 12
	maxReads    = 24
	maxText     = 64 << 10
	healthPath  = "/api/health"
)

var serviceSegment = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)

func serviceRoot(root string) bool {
	if root == "." {
		return true
	}
	if len(root) > 160 || strings.Count(root, "/") > 4 {
		return false
	}
	for _, part := range strings.Split(root, "/") {
		if !serviceSegment.MatchString(part) || strings.HasSuffix(part, ".") {
			return false
		}
		switch strings.ToLower(part) {
		case "node_modules", "vendor", "dist", "build", "coverage", "testdata", "fixtures", "__tests__":
			return false
		}
	}
	return true
}

type discovery struct {
	src       Source
	manifests map[string]packageHints
	tree      map[string]bool
	reads     int
}

func (d *discovery) read(ctx context.Context, name string) (string, error) {
	if d.reads >= maxReads {
		return "", ErrLarge
	}
	d.reads++
	value, err := d.src.Read(ctx, name)
	if err != nil {
		return "", err
	}
	if len(value) > maxText {
		return "", ErrLarge
	}
	return value, nil
}

// Discover inspects one immutable source revision. Ignore manifests outside a
// safe folder grammar, including hidden folders. Return an explicit manual
// option for unrecognized projects.
func Discover(ctx context.Context, src Source) ([]Service, error) {
	return discover(ctx, src, nil)
}

func discover(ctx context.Context, src Source, manifests map[string]packageHints) ([]Service, error) {
	paths, err := src.Paths(ctx)
	if err != nil {
		return nil, err
	}
	if len(paths) > 10000 {
		return nil, ErrLarge
	}
	d := discovery{src: src, manifests: manifests, tree: make(map[string]bool, len(paths))}
	roots := map[string]bool{}
	for _, name := range paths {
		d.tree[name] = true
		if strings.HasSuffix(name, "/") || path.Clean(name) != name {
			continue
		}
		switch path.Base(name) {
		case "package.json", "go.mod", "Dockerfile":
			root := path.Dir(name)
			if serviceRoot(root) {
				roots[root] = true
			}
		}
	}
	if len(roots) > maxServices {
		return nil, ErrLarge
	}
	var order []string
	for root := range roots {
		order = append(order, root)
	}
	sort.Strings(order)
	var services []Service
	for _, root := range order {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s, err := d.service(ctx, root)
		if err != nil {
			return nil, err
		}
		if s.Framework != "" {
			services = append(services, s)
		}
	}
	if len(services) == 0 {
		services = []Service{{Root: ".", Framework: "Other", Kind: "manual"}}
	}
	return services, nil
}

type packageManifest struct {
	Homepage, Pninefive json.RawMessage
	Dependencies        map[string]string
	DevDependencies     map[string]string
	Scripts             map[string]string
	Type                string
}

func (d *discovery) service(ctx context.Context, root string) (Service, error) {
	s := Service{Root: root, Kind: "manual"}
	has := func(name string) bool { return d.tree[path.Join(root, name)] }
	if has("Dockerfile") {
		s.Framework = "Docker"
	}
	if has("go.mod") {
		s.Framework = "Go"
	}
	var p packageManifest
	if has("package.json") {
		content, err := d.read(ctx, path.Join(root, "package.json"))
		if err != nil {
			return s, err
		}
		if json.Unmarshal([]byte(content), &p) != nil {
			return s, nil
		}
		if d.manifests != nil {
			d.manifests[root] = readHints(p)
		}
		next := p.Dependencies["next"] != "" || p.DevDependencies["next"] != ""
		express := p.Dependencies["express"] != "" || p.DevDependencies["express"] != ""
		switch {
		case next:
			s.Framework = "Next.js"
			if has("go.mod") || express || p.Type != "" && p.Type != "module" {
				return s, nil
			}
			return d.next(ctx, s)
		case express:
			s.Framework = "Express"
		case p.Scripts["start"] != "" || p.Scripts["worker"] != "":
			if s.Framework == "" {
				s.Framework = "Node.js"
			}
		}
	}
	// Worker is a hint only, never inferred from the absence of a web route.
	worker := p.Scripts["worker"] != "" || strings.HasSuffix(strings.ToLower(path.Base(root)), "worker") ||
		has("worker.js") || has("worker.ts") || has("cmd/worker/main.go")
	if worker && s.Framework != "Express" {
		s.Kind = "worker"
		if s.Framework == "" {
			s.Framework = "Worker"
		}
	}
	return s, nil
}

// Recognize the empty create-next-app config without evaluating JS.
// Custom configuration can change basePath, extensions, routing, or output.
func emptyConfig(source string) bool {
	text := strings.ReplaceAll(source, "'", `"`)
	text = strings.ReplaceAll(text, "/* config options here */", "")
	text = strings.Join(strings.Fields(text), " ")
	text = strings.TrimPrefix(text, `import type { NextConfig } from "next"; `)
	text = strings.TrimPrefix(text, `/** @type {import("next").NextConfig} */ `)
	text = strings.ReplaceAll(text, "{ }", "{}")
	switch strings.TrimSuffix(text, ";") {
	case "export default {}", "module.exports = {}",
		"const nextConfig = {}; export default nextConfig",
		"const nextConfig: NextConfig = {}; export default nextConfig",
		"const nextConfig = {}; module.exports = nextConfig":
		return true
	}
	return false
}

var (
	routerFile = regexp.MustCompile(`(^|/)(layout|page|route)\.[jt]sx?$`)
	getExport  = regexp.MustCompile(`(?m)^\s*export\s+(?:(?:async\s+)?function\s+GET\s*\(|const\s+GET\s*=)`)
)

func (d *discovery) next(ctx context.Context, s Service) (Service, error) {
	base := ""
	if s.Root != "." {
		base = s.Root + "/"
	}
	routers := map[string]bool{}
	blocked := false
	config := ""
	for name := range d.tree {
		if !strings.HasPrefix(name, base) {
			continue
		}
		rel := strings.TrimPrefix(name, base)
		n := strings.TrimPrefix(rel, "src/")
		// Do not assume where a custom router, middleware or rewrites expose
		// the endpoint. GitHub directories have a trailing slash. A symlink
		// occupying a parent path therefore cannot be mistaken for a folder.
		if strings.HasPrefix(rel, "next.config.") {
			if config != "" || (rel != "next.config.js" && rel != "next.config.ts" && rel != "next.config.mjs") {
				blocked = true
			}
			config = name
		}
		if rel == "src/package.json" || n == "app/package.json" || n == "app/api/package.json" {
			// Do not write inside another package's subtree.
			blocked = true
		}
		if strings.HasPrefix(n, "middleware.") || strings.HasPrefix(n, "proxy.") ||
			strings.HasPrefix(n, "pages/") || strings.HasPrefix(n, "public/api/health") ||
			n == "app" || n == "app/api" || n == "app/api/health" || rel == "src" {
			blocked = true
		}
		if !strings.HasPrefix(n, "app/") {
			continue
		}
		router := strings.TrimSuffix(rel, n) + "app"
		if routerFile.MatchString(n) {
			routers[router] = true
		}
		if strings.ContainsAny(n, "(@") || strings.HasPrefix(n, "app/[") ||
			strings.HasPrefix(n, "app/api/[") || strings.HasPrefix(n, "app/api/health/") {
			blocked = true
		}
	}
	if len(routers) != 1 {
		return s, nil
	}
	router := "app"
	if routers["src/app"] {
		router = "src/app"
		s.Framework = "Next.js (src/app)"
		if d.tree[base+"app/"] {
			return s, nil
		}
	}
	for _, route := range []string{healthPath, "/health", "/api/healthz", "/healthz", "/readyz"} {
		for _, ext := range []string{".ts", ".js"} {
			name := base + router + route + "/route" + ext
			if !d.tree[name] {
				continue
			}
			code, err := d.read(ctx, name)
			if err != nil {
				return s, err
			}
			if getExport.MatchString(code) {
				s.Kind = "existing"
				s.Route = route
				return s, nil
			}
			blocked = true
		}
	}
	if !blocked && config != "" {
		content, err := d.read(ctx, config)
		if err != nil {
			return s, err
		}
		blocked = !emptyConfig(content)
	}
	if !blocked {
		s.Kind = "pr"
		s.Route = healthPath
	}
	return s, nil
}

const healthHandler = `export async function GET() {
  const headers = { 'Cache-Control': 'no-store' }
  const { VERCEL_ENV, VERCEL_URL, VERCEL_GIT_COMMIT_SHA } = process.env
  if (VERCEL_ENV === 'production' && VERCEL_URL && VERCEL_GIT_COMMIT_SHA) {
    const build = 'pninefive:' + VERCEL_URL + ':' + VERCEL_GIT_COMMIT_SHA
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(build))
    headers['X-Pninefive-Build'] = Array.from(new Uint8Array(digest), b => b.toString(16).padStart(2, '0')).join('')
  }
  return Response.json({ ok: true }, { headers })
}
`

const healthTest = `import assert from 'node:assert/strict'
import test from 'node:test'
import { GET } from './route.js'

test('GET returns only a basic availability signal', async () => {
  const response = await GET()
  assert.equal(response.status, 200)
  assert.equal(response.headers.get('cache-control'), 'no-store')
  assert.deepEqual(await response.json(), { ok: true })
})

test('only production identifies the deployed build', async () => {
  const saved = process.env
  try {
    process.env = { ...saved, VERCEL_ENV: 'preview', VERCEL_URL: 'demo.vercel.app', VERCEL_GIT_COMMIT_SHA: 'a'.repeat(40) }
    assert.equal((await GET()).headers.get('x-pninefive-build'), null)
    process.env.VERCEL_ENV = 'production'
    assert.match((await GET()).headers.get('x-pninefive-build'), /^[a-f0-9]{64}$/)
  } finally {
    process.env = saved
  }
})
`

// Preserve the exact bytes of already reviewed PRs during the seven-day setup window.
const originalHandler = `export function GET() {
  return Response.json({ ok: true }, { headers: { 'Cache-Control': 'no-store' } })
}
`

const originalTest = `import assert from 'node:assert/strict'
import test from 'node:test'
import { GET } from './route.js'

test('GET returns only a basic availability signal', async () => {
  const response = await GET()
  assert.equal(response.status, 200)
  assert.equal(response.headers.get('cache-control'), 'no-store')
  assert.deepEqual(await response.json(), { ok: true })
})
`

// Template generates both the preview and the write from the same immutable
// bytes. The caller re-discovers the selected service at the reviewed SHA.
func Template(s Service) ([]File, string, error) {
	return renderTemplate(s, healthHandler, healthTest)
}

func renderTemplate(s Service, handler, test string) ([]File, string, error) {
	if s.Kind != "pr" || s.Route != healthPath || !serviceRoot(s.Root) {
		return nil, "", ErrChanged
	}
	router := "app"
	switch s.Framework {
	case "Next.js":
	case "Next.js (src/app)":
		router = "src/app"
	default:
		return nil, "", ErrChanged
	}
	dir := path.Join(s.Root, router, "api/health")
	files := []File{{path.Join(dir, "route.js"), handler}, {path.Join(dir, "route.test.mjs"), test}}
	var diff strings.Builder
	for _, f := range files {
		lines := strings.Split(strings.TrimSuffix(f.Content, "\n"), "\n")
		fmt.Fprintf(&diff, "diff --git a/%[1]s b/%[1]s\nnew file mode 100644\n--- /dev/null\n+++ b/%[1]s\n@@ -0,0 +1,%[2]d @@\n", f.Path, len(lines))
		for _, line := range lines {
			fmt.Fprintf(&diff, "+%s\n", line)
		}
	}
	return files, diff.String(), nil
}
